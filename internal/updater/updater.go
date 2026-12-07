package updater

import (
	"context"
	"ding-ssh/internal/i18n"
	"ding-ssh/internal/logx"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/net/http/httpproxy"
)

var BuildChannel = "main"

// BuildCommit is injected by CI because Wails builds may omit Go VCS metadata.
var BuildCommit string

const repository = "https://github.com/FunkyPantsSa/ding-ssh"
const DefaultProxyURL = "https://gh-proxy.org/"

// Options applies only to public update downloads; it never changes SSH or system proxy settings.
type Options struct {
	UseProxy bool
	ProxyURL string
}

type Manifest struct {
	Commit  string           `json:"commit"`
	Channel string           `json:"channel"`
	BuiltAt string           `json:"builtAt"`
	Assets  map[string]Asset `json:"assets"`

	// Retain the authenticated bytes and route selected during Check. Download
	// re-verifies these bytes instead of trusting mutable exported asset fields.
	signedData []byte
	signature  []byte
	options    Options
	source     string
	fallback   bool
}

type Asset struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}

func (m Manifest) Source() string { return m.source }
func (m Manifest) Fallback() bool { return m.fallback }

func Client() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = 5 * time.Second
	transport.ResponseHeaderTimeout = 8 * time.Second
	transport.Proxy = func(r *http.Request) (*url.URL, error) {
		p, err := http.ProxyFromEnvironment(r)
		if err != nil || p != nil {
			return p, err
		}
		if os.Getenv("HTTPS_PROXY") != "" || os.Getenv("https_proxy") != "" || os.Getenv("HTTP_PROXY") != "" || os.Getenv("http_proxy") != "" {
			return nil, nil
		}
		p, err = systemProxy()
		if err != nil || p == nil {
			return p, err
		}
		noProxy := os.Getenv("NO_PROXY")
		if noProxy == "" {
			noProxy = os.Getenv("no_proxy")
		}
		config := httpproxy.Config{HTTPProxy: p.String(), HTTPSProxy: p.String(), NoProxy: noProxy}
		return config.ProxyFunc()(r.URL)
	}
	logx.Debugf("[updater] 创建更新 HTTP 客户端: timeout=30m envProxy=%v",
		os.Getenv("HTTPS_PROXY") != "" || os.Getenv("https_proxy") != "" ||
			os.Getenv("HTTP_PROXY") != "" || os.Getenv("http_proxy") != "")
	return &http.Client{
		Transport: transport,
		Timeout:   30 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 || req.URL.Scheme != "https" || req.URL.User != nil {
				return fmt.Errorf("%s", i18n.T("更新下载重定向无效"))
			}
			return nil
		},
	}
}

type updateHTTPError struct {
	code   int
	status string
}

func (e *updateHTTPError) Error() string {
	return fmt.Sprintf(i18n.T("更新服务器返回 %s"), e.status)
}

func get(ctx context.Context, c *http.Client, u string) (*http.Response, error) {
	logx.Debugf("[updater] 发起更新请求: url=%s", u)
	r, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(r.URL.Path, "/update.json") {
		r.Header.Set("Cache-Control", "no-cache")
	}
	res, err := c.Do(r)
	if err != nil {
		logx.Warnf("[updater] 更新请求失败: url=%s err=%v", u, err)
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		logx.Warnf("[updater] 更新请求返回非 200: url=%s status=%s", u, res.Status)
		return nil, &updateHTTPError{code: res.StatusCode, status: res.Status}
	}
	return res, nil
}

func readBounded(ctx context.Context, c *http.Client, u string, max int64) ([]byte, error) {
	res, err := get(ctx, c, u)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("%s", i18n.T("更新清单或签名过大"))
	}
	return data, nil
}

func Check(ctx context.Context, channel string) (Manifest, error) {
	return CheckWithOptions(ctx, channel, Options{})
}

func CheckWithOptions(ctx context.Context, channel string, options Options) (Manifest, error) {
	u, err := newEngine()
	if err != nil {
		return Manifest{}, err
	}
	defer u.client.CloseIdleConnections()
	return u.check(ctx, channel, options)
}

func Download(ctx context.Context, m Manifest, progress func(int64, int64)) (string, error) {
	return DownloadWithSource(ctx, m, progress, nil)
}

func DownloadWithSource(ctx context.Context, m Manifest, progress func(int64, int64), onSource func(string, bool)) (string, error) {
	u, err := newEngine()
	if err != nil {
		return "", err
	}
	return u.download(ctx, m, progress, onSource)
}
