package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"ding-ssh/internal/i18n"
	"ding-ssh/internal/updatesign"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type updateFixture struct {
	public    ed25519.PublicKey
	private   ed25519.PrivateKey
	manifest  []byte
	signature []byte
	asset     []byte
	name      string
}

func newUpdateFixture(t *testing.T) *updateFixture {
	t.Helper()
	t.Setenv("APPIMAGE", "")
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	f := &updateFixture{public: pub, private: priv, asset: []byte("authentic update package"), name: "ding-ssh-test.zip"}
	hash := sha256.Sum256(f.asset)
	m := Manifest{Commit: strings.Repeat("a", 40), Channel: "dev", BuiltAt: time.Now().UTC().Format(time.RFC3339Nano), Assets: map[string]Asset{runtime.GOOS + "-" + runtime.GOARCH: {Name: f.name, SHA256: hex.EncodeToString(hash[:])}}}
	f.manifest, err = json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	f.signature = ed25519.Sign(priv, f.manifest)
	return f
}

func (f *updateFixture) serve(w http.ResponseWriter, r *http.Request) {
	switch path.Base(r.URL.Path) {
	case "update.json":
		w.Write(f.manifest)
	case updatesign.SignatureName(f.manifest):
		w.Write(f.signature)
	case f.name:
		w.Write(f.asset)
	default:
		http.NotFound(w, r)
	}
}

func fixtureEngine(t *testing.T, f *updateFixture, handler http.HandlerFunc) (*engine, *httptest.Server) {
	t.Helper()
	if handler == nil {
		handler = f.serve
	}
	s := httptest.NewTLSServer(handler)
	t.Cleanup(s.Close)
	return &engine{client: s.Client(), repository: s.URL + "/owner/repo", publicKey: f.public, checkTimeout: 2 * time.Second, downloadIdleTimeout: 2 * time.Second}, s
}

func TestVerifyManifestRejectsUntrustedData(t *testing.T) {
	f := newUpdateFixture(t)
	u, _ := fixtureEngine(t, f, nil)
	otherPublic, otherPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_ = otherPublic
	cases := []struct {
		name            string
		data, signature []byte
		channel         string
	}{
		{"valid", f.manifest, f.signature, "dev"},
		{"missing signature", f.manifest, nil, "dev"},
		{"truncated signature", f.manifest, f.signature[:63], "dev"},
		{"oversized signature", f.manifest, append(append([]byte{}, f.signature...), 0), "dev"},
		{"wrong publisher", f.manifest, ed25519.Sign(otherPrivate, f.manifest), "dev"},
		{"changed bytes", append(append([]byte{}, f.manifest...), ' '), f.signature, "dev"},
		{"wrong channel", f.manifest, f.signature, "main"},
		{"signed malformed JSON", []byte("invalid"), ed25519.Sign(f.private, []byte("invalid")), "dev"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := u.verifyManifest(tc.data, tc.signature, tc.channel)
			if (err == nil) != (tc.name == "valid") {
				t.Fatalf("unexpected signature acceptance: %v", err)
			}
		})
	}
}

func TestSignedManifestStillRejectsUnsafeAssets(t *testing.T) {
	f := newUpdateFixture(t)
	u, _ := fixtureEngine(t, f, nil)
	for _, name := range []string{"", ".", "..", "../app.zip", `..\app.zip`} {
		var m Manifest
		if err := json.Unmarshal(f.manifest, &m); err != nil {
			t.Fatal(err)
		}
		m.Assets[runtime.GOOS+"-"+runtime.GOARCH] = Asset{Name: name, SHA256: strings.Repeat("0", 64)}
		data, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := u.verifyManifest(data, ed25519.Sign(f.private, data), "dev"); err == nil {
			t.Fatalf("accepted asset name %q", name)
		}
	}
}

func TestProxyCheckAndDownloadUseAuthenticatedBytes(t *testing.T) {
	f := newUpdateFixture(t)
	var directRequests atomic.Int32
	u, _ := fixtureEngine(t, f, func(w http.ResponseWriter, r *http.Request) {
		directRequests.Add(1)
		http.Error(w, "direct unavailable", 503)
	})
	var proxyRequests atomic.Int32
	proxy := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyRequests.Add(1)
		if !strings.HasPrefix(r.URL.Path, "/"+u.repository+"/releases/download/dev-latest/") {
			t.Errorf("bad proxy prefix: %s", r.URL.Path)
		}
		f.serve(w, r)
	}))
	defer proxy.Close()
	m, err := u.check(context.Background(), "dev", Options{true, proxy.URL})
	if err != nil {
		t.Fatal(err)
	}
	if m.Source() != proxy.URL+"/" || m.Fallback() {
		t.Fatalf("wrong source: %q fallback=%v", m.Source(), m.Fallback())
	}
	// Public fields may be serialized to the frontend; altering them must never
	// authorize another executable or checksum at the installation boundary.
	m.Assets[runtime.GOOS+"-"+runtime.GOARCH] = Asset{Name: "attacker.zip", SHA256: strings.Repeat("0", 64)}
	file, err := u.download(context.Background(), m, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(file)) })
	data, err := os.ReadFile(file)
	if err != nil || string(data) != string(f.asset) {
		t.Fatalf("incorrect package: %v", err)
	}
	if proxyRequests.Load() != 3 || directRequests.Load() != 0 {
		t.Fatalf("proxy=%d direct=%d", proxyRequests.Load(), directRequests.Load())
	}
}

func TestProxyFailureFallsBackWithoutTrustingUnsignedManifest(t *testing.T) {
	for _, failure := range []string{"unavailable", "unsigned", "bad signature", "oversized manifest", "oversized signature", "wrong channel"} {
		t.Run(failure, func(t *testing.T) {
			f := newUpdateFixture(t)
			u, _ := fixtureEngine(t, f, nil)
			var proxyRequests atomic.Int32
			proxy := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				proxyRequests.Add(1)
				if failure == "unavailable" {
					http.Error(w, "unavailable", 502)
					return
				}
				if path.Base(r.URL.Path) == "update.json" {
					switch failure {
					case "oversized manifest":
						w.Write([]byte(strings.Repeat("x", maxManifestSize+1)))
					case "wrong channel":
						w.Write([]byte(strings.Replace(string(f.manifest), `"dev"`, `"main"`, 1)))
					default:
						w.Write(f.manifest)
					}
					return
				}
				switch failure {
				case "unsigned":
					http.NotFound(w, r)
				case "oversized signature":
					w.Write(make([]byte, ed25519.SignatureSize+1))
				default:
					w.Write(make([]byte, ed25519.SignatureSize))
				}
			}))
			defer proxy.Close()
			m, err := u.check(context.Background(), "dev", Options{true, proxy.URL})
			if err != nil || m.Source() != "GitHub" || !m.Fallback() {
				t.Fatalf("did not fall back to verified origin: source=%s fallback=%v err=%v", m.Source(), m.Fallback(), err)
			}
			requestsAfterCheck := proxyRequests.Load()
			file, err := u.download(context.Background(), m, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(filepath.Dir(file)) })
			if proxyRequests.Load() != requestsAfterCheck {
				t.Fatal("retried a known failed proxy during download")
			}
		})
	}
}

func TestCheckIdentifiesMissingSignatureOnGitHub(t *testing.T) {
	notPublished := i18n.T("当前更新渠道的发布缺少清单签名。请等待该渠道发布签名版，或从 GitHub Releases 手动下载安装。")
	for _, tc := range []struct {
		name             string
		missing          string
		status           int
		wantNotPublished bool
	}{
		{"missing signature", "signature", http.StatusNotFound, true},
		{"missing manifest", "manifest", http.StatusNotFound, false},
		{"signature server error", "signature", http.StatusBadGateway, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newUpdateFixture(t)
			var published atomic.Bool
			u, _ := fixtureEngine(t, f, func(w http.ResponseWriter, r *http.Request) {
				name := path.Base(r.URL.Path)
				missing := (tc.missing == "manifest" && name == "update.json") ||
					(tc.missing == "signature" && name == updatesign.SignatureName(f.manifest))
				if missing && !published.Load() {
					w.WriteHeader(tc.status)
					return
				}
				f.serve(w, r)
			})
			proxy := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if path.Base(r.URL.Path) == "update.json" {
					w.Write(f.manifest)
					return
				}
				http.NotFound(w, r)
			}))
			t.Cleanup(proxy.Close)
			options := Options{UseProxy: true, ProxyURL: proxy.URL}
			m, err := u.check(context.Background(), "dev", options)
			if err == nil || (err.Error() == notPublished) != tc.wantNotPublished || m.Commit != "" {
				t.Fatalf("unexpected unsigned update result: commit=%q err=%v", m.Commit, err)
			}
			published.Store(true)
			m, err = u.check(context.Background(), "dev", options)
			if err != nil || m.Source() != "GitHub" || !m.Fallback() {
				t.Fatalf("did not accept the newly published signature from GitHub: source=%q err=%v", m.Source(), err)
			}
		})
	}
}

func TestDownloadFallsBackOnCorruptionAndStalls(t *testing.T) {
	for _, failure := range []string{"corrupt", "unavailable", "stall"} {
		t.Run(failure, func(t *testing.T) {
			f := newUpdateFixture(t)
			u, _ := fixtureEngine(t, f, nil)
			proxy := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if path.Base(r.URL.Path) != f.name {
					f.serve(w, r)
					return
				}
				switch failure {
				case "corrupt":
					w.Write([]byte("not the signed package"))
				case "unavailable":
					http.Error(w, "down", 503)
				case "stall":
					w.(http.Flusher).Flush()
					<-r.Context().Done()
				}
			}))
			defer proxy.Close()
			m, err := u.check(context.Background(), "dev", Options{true, proxy.URL})
			if err != nil {
				t.Fatal(err)
			}
			u.downloadIdleTimeout = 200 * time.Millisecond
			var seen []string
			var fellBack []bool
			file, err := u.download(context.Background(), m, nil, func(source string, fallback bool) { seen = append(seen, source); fellBack = append(fellBack, fallback) })
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(filepath.Dir(file)) })
			if len(seen) != 2 || seen[1] != "GitHub" || !fellBack[1] {
				t.Fatalf("missing route event: %v %v", seen, fellBack)
			}
		})
	}
}

func TestUnsignedOriginFailsClosed(t *testing.T) {
	f := newUpdateFixture(t)
	u, _ := fixtureEngine(t, f, func(w http.ResponseWriter, r *http.Request) {
		if path.Base(r.URL.Path) == "update.json" {
			w.Write(f.manifest)
			return
		}
		http.NotFound(w, r)
	})
	if _, err := u.check(context.Background(), "dev", Options{}); err == nil {
		t.Fatal("accepted unsigned origin")
	}
	if _, err := u.download(context.Background(), Manifest{Channel: "dev"}, nil, nil); err == nil {
		t.Fatal("downloaded an unverified manifest")
	}
}

func TestProxyOptionsAndCancellation(t *testing.T) {
	for _, prefix := range []string{"http://example.com", "https://u:secret@example.com", "https://example.com/?key=secret", "https://example.com/#x", "https:///missing", "://invalid"} {
		if _, err := normalizeOptions(Options{true, prefix}); err == nil {
			t.Fatalf("accepted invalid proxy: %s", prefix)
		}
	}
	if got, err := normalizeOptions(Options{true, " https://example.com/proxy "}); err != nil || got.ProxyURL != "https://example.com/proxy/" {
		t.Fatalf("normalization: %v %v", got, err)
	}
	if got, err := normalizeOptions(Options{true, ""}); err != nil || got.ProxyURL != DefaultProxyURL {
		t.Fatalf("default: %v %v", got, err)
	}
	if got, err := normalizeOptions(Options{false, "invalid"}); err != nil || got.UseProxy {
		t.Fatalf("disabled: %v %v", got, err)
	}
	f := newUpdateFixture(t)
	u, _ := fixtureEngine(t, f, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := u.check(ctx, "dev", Options{}); err != context.Canceled {
		t.Fatal(err)
	}
}
