package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"ding-ssh/internal/i18n"
	"ding-ssh/internal/logx"
	"ding-ssh/internal/updatesign"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const maxManifestSize = 1024 * 1024
const maxUpdateSize int64 = 2 << 30

type engine struct {
	client              *http.Client
	repository          string
	publicKey           ed25519.PublicKey
	checkTimeout        time.Duration
	downloadIdleTimeout time.Duration
}

func newEngine() (*engine, error) {
	key, err := updatesign.ParsePublicKey(updatesign.PublicKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("内置更新公钥无效"))
	}
	return &engine{Client(), repository, key, 15 * time.Second, 20 * time.Second}, nil
}

func normalizeOptions(options Options) (Options, error) {
	if !options.UseProxy {
		return Options{}, nil
	}
	prefix := strings.TrimSpace(options.ProxyURL)
	if prefix == "" {
		prefix = DefaultProxyURL
	}
	u, err := url.Parse(prefix)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return Options{}, fmt.Errorf("%s", i18n.T("加速源必须是无账号密码、查询参数和片段的 HTTPS 地址"))
	}
	options.ProxyURL = strings.TrimRight(u.String(), "/") + "/"
	return options, nil
}

type downloadSource struct{ prefix string }

type manifestSignatureFetchError struct{ cause error }

func (e *manifestSignatureFetchError) Error() string {
	return fmt.Sprintf("%s: %v", i18n.T("无法获取更新清单签名"), e.cause)
}

func (e *manifestSignatureFetchError) Unwrap() error { return e.cause }

func (s downloadSource) label() string {
	if s.prefix == "" {
		return "GitHub"
	}
	return s.prefix
}

func (s downloadSource) url(origin string) string { return s.prefix + origin }

func sources(options Options) []downloadSource {
	if options.UseProxy {
		return []downloadSource{{options.ProxyURL}, {}}
	}
	return []downloadSource{{}}
}

func (u *engine) releaseURL(channel, name string) string {
	return u.repository + "/releases/download/" + channel + "-latest/" + url.PathEscape(name)
}

func (u *engine) check(ctx context.Context, channel string, options Options) (Manifest, error) {
	if channel != "dev" && channel != "main" {
		return Manifest{}, fmt.Errorf("%s", i18n.T("无效更新通道"))
	}
	options, err := normalizeOptions(options)
	if err != nil {
		return Manifest{}, err
	}
	var failures []error
	for index, source := range sources(options) {
		if ctx.Err() != nil {
			return Manifest{}, ctx.Err()
		}
		attempt, cancel := context.WithTimeout(ctx, u.checkTimeout)
		m, err := u.checkFrom(attempt, channel, source)
		cancel()
		if err != nil {
			logx.Warnf("[updater] 检查更新源失败: source=%s err=%v", source.label(), err)
			var signatureErr *manifestSignatureFetchError
			var statusErr *updateHTTPError
			if source.prefix == "" && errors.As(err, &signatureErr) &&
				errors.As(signatureErr, &statusErr) && statusErr.code == http.StatusNotFound {
				return Manifest{}, fmt.Errorf("%s", i18n.T("当前更新渠道的发布缺少清单签名。请等待该渠道发布签名版，或从 GitHub Releases 手动下载安装。"))
			}
			failures = append(failures, fmt.Errorf("%s: %w", source.label(), err))
			continue
		}
		m.options, m.source, m.fallback = options, source.label(), index > 0
		logx.Infof("[updater] 更新清单验签成功: source=%s fallback=%v channel=%s commit=%s", m.source, m.fallback, channel, m.Commit)
		return m, nil
	}
	return Manifest{}, fmt.Errorf("%s: %w", i18n.T("所有更新源均不可用"), errors.Join(failures...))
}

func (u *engine) checkFrom(ctx context.Context, channel string, source downloadSource) (Manifest, error) {
	// The query and no-cache header reduce stale mutable manifests. The immutable
	// signature name still works when an intermediary retains an older manifest.
	manifestURL := u.releaseURL(channel, "update.json") + fmt.Sprintf("?check=%d", time.Now().Unix()/60)
	data, err := readBounded(ctx, u.client, source.url(manifestURL), maxManifestSize)
	if err != nil {
		return Manifest{}, err
	}
	signature, err := readBounded(ctx, u.client, source.url(u.releaseURL(channel, updatesign.SignatureName(data))), ed25519.SignatureSize)
	if err != nil {
		return Manifest{}, &manifestSignatureFetchError{cause: err}
	}
	return u.verifyManifest(data, signature, channel)
}

func validHex(value string, size int) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == size
}

func validAsset(asset Asset) bool {
	return asset.Name != "" && asset.Name != "." && asset.Name != ".." && len(asset.Name) <= 512 &&
		filepath.Base(asset.Name) == asset.Name && !strings.ContainsAny(asset.Name, "/\\") && validHex(asset.SHA256, sha256.Size)
}

func (u *engine) verifyManifest(data, signature []byte, channel string) (Manifest, error) {
	var m Manifest
	if len(u.publicKey) != ed25519.PublicKeySize || len(data) == 0 || len(data) > maxManifestSize || !ed25519.Verify(u.publicKey, data, signature) {
		return m, fmt.Errorf("%s", i18n.T("更新清单签名验证失败"))
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("%s", i18n.T("更新清单无效"))
	}
	if m.Channel != channel || (channel != "dev" && channel != "main") || !validHex(m.Commit, 20) || len(m.Assets) == 0 {
		return Manifest{}, fmt.Errorf("%s", i18n.T("更新清单无效"))
	}
	if _, err := time.Parse(time.RFC3339Nano, m.BuiltAt); err != nil {
		return Manifest{}, fmt.Errorf("%s", i18n.T("更新清单无效"))
	}
	for _, asset := range m.Assets {
		if !validAsset(asset) {
			return Manifest{}, fmt.Errorf("%s", i18n.T("更新包信息无效"))
		}
	}
	m.signedData, m.signature = data, signature
	return m, nil
}

func (u *engine) download(ctx context.Context, m Manifest, progress func(int64, int64), onSource func(string, bool)) (string, error) {
	// Only data authorized by the release key may choose an executable to install.
	authorized, err := u.verifyManifest(m.signedData, m.signature, m.Channel)
	if err != nil {
		return "", err
	}
	key := runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "linux" && os.Getenv("APPIMAGE") != "" {
		key += "-appimage"
	}
	asset, ok := authorized.Assets[key]
	if !ok {
		return "", fmt.Errorf("%s", i18n.T("当前平台暂无更新包"))
	}
	candidates := sources(m.options)
	if m.fallback {
		// Do not retry a proxy that already failed during this update check.
		candidates = []downloadSource{{}}
	}
	var failures []error
	for index, source := range candidates {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		fallback := m.fallback || index > 0
		if onSource != nil {
			onSource(source.label(), fallback)
		}
		if progress != nil {
			progress(0, 0)
		}
		file, err := u.downloadFrom(ctx, authorized.Channel, asset, source, progress)
		if err == nil {
			logx.Infof("[updater] 更新包下载并校验成功: source=%s asset=%s fallback=%v", source.label(), asset.Name, fallback)
			return file, nil
		}
		logx.Warnf("[updater] 下载更新源失败: source=%s asset=%s err=%v", source.label(), asset.Name, err)
		failures = append(failures, fmt.Errorf("%s: %w", source.label(), err))
	}
	return "", fmt.Errorf("%s: %w", i18n.T("所有更新源均不可用"), errors.Join(failures...))
}

func (u *engine) downloadFrom(ctx context.Context, channel string, asset Asset, source downloadSource, progress func(int64, int64)) (string, error) {
	attempt, cancel := context.WithCancel(ctx)
	defer cancel()
	idle := time.AfterFunc(u.downloadIdleTimeout, cancel)
	defer idle.Stop()
	res, err := get(attempt, u.client, source.url(u.releaseURL(channel, asset.Name)))
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.ContentLength > maxUpdateSize {
		return "", fmt.Errorf("%s", i18n.T("更新包过大"))
	}
	dir, err := os.MkdirTemp("", "ding-ssh-update-")
	if err != nil {
		return "", err
	}
	success := false
	defer func() {
		if !success {
			// dir is the absolute, freshly-created directory returned by MkdirTemp.
			os.RemoveAll(dir)
		}
	}()
	file := filepath.Join(dir, asset.Name)
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha256.New()
	writer := io.MultiWriter(f, hash)
	buf := make([]byte, 128*1024)
	var total int64
	for {
		n, readErr := res.Body.Read(buf)
		if n > 0 {
			idle.Reset(u.downloadIdleTimeout)
			total += int64(n)
			if total > maxUpdateSize {
				return "", fmt.Errorf("%s", i18n.T("更新包过大"))
			}
			if _, err := writer.Write(buf[:n]); err != nil {
				return "", err
			}
			if progress != nil {
				progress(total, res.ContentLength)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), asset.SHA256) {
		return "", fmt.Errorf("%s", i18n.T("更新包校验失败"))
	}
	success = true
	return file, nil
}
