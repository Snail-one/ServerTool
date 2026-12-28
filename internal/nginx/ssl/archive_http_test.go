package ssl

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestArchiveProxyRetryPerRequest(t *testing.T) {
	archive := testAcmeArchive(t)
	for _, tc := range []struct {
		name          string
		api, download int
		disable, fail bool
		want          string
	}{
		{"API fallback only", 502, 200, false, false, "proxy-api direct-api proxy-download"},
		{"download fallback only", 200, 503, false, false, "proxy-api proxy-download direct-download"},
		{"independent retries", 504, 502, false, false, "proxy-api direct-api proxy-download direct-download"},
		{"both proxied", 200, 200, false, false, "proxy-api proxy-download"},
		{"fallback disabled", 502, 200, true, true, "proxy-api"},
		{"API rate limit", 429, 200, false, true, "proxy-api"},
		{"direct override", 502, 502, false, false, "direct-api direct-download"},
		{"custom proxy", 502, 200, false, false, "proxy-api direct-api proxy-download"},
		{"menu disabled fallback", 502, 200, false, true, "proxy-api"},
		{"access denied", 403, 200, false, true, "proxy-api"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupAcmeUpdateTest(t)
			if tc.disable {
				if err := os.WriteFile(filepath.Join(AcmeHome, ".no-direct-fallback"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			var mu sync.Mutex
			var events []string
			handler := func(route string) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					status := tc.api
					step := "api"
					switch r.URL.Path {
					case "/ref/master":
					case "/archive/" + testCommit + ".tar.gz":
						status = tc.download
						step = "download"
					default:
						t.Errorf("unexpected path %s", r.URL.Path)
						http.NotFound(w, r)
						return
					}
					mu.Lock()
					events = append(events, route+"-"+step)
					mu.Unlock()
					if route == "proxy" && status != 200 {
						w.WriteHeader(status)
						return
					}
					if step == "api" {
						_, _ = w.Write([]byte(`{"object":{"sha":"` + testCommit + `"}}`))
						return
					}
					_, _ = w.Write(archive)
				}
			}
			origin := httptest.NewServer(handler("direct"))
			defer origin.Close()
			proxy := httptest.NewServer(handler("proxy"))
			defer proxy.Close()
			t.Setenv("SUDO_USER", "")
			for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
				t.Setenv(key, proxy.URL)
			}
			oldRef, oldArchive := acmeRefURL, acmeArchiveURL
			acmeRefURL, acmeArchiveURL = origin.URL+"/ref/", origin.URL+"/archive/"
			defer func() { acmeRefURL, acmeArchiveURL = oldRef, oldArchive }()
			envProxy := proxy.URL
			var settings UpdateProxy
			switch tc.name {
			case "direct override":
				settings.Direct = true
			case "custom proxy":
				settings.URL = proxy.URL
				envProxy = "http://127.0.0.1:1"
				for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
					t.Setenv(key, envProxy)
				}
			case "menu disabled fallback":
				settings.DisableFallback = true
			}
			if settings != (UpdateProxy{}) {
				if err := SaveUpdateProxy(settings); err != nil {
					t.Fatal(err)
				}
			}
			state, err := UpdateAcme()
			if (err != nil) != tc.fail {
				t.Fatalf("state %+v, err %v", state, err)
			}
			if !tc.fail && state.Commit != testCommit {
				t.Fatal(state)
			}
			if got, e := updateProxyURL(); e != nil || got != envProxy {
				t.Fatal("proxy changed")
			}
			mu.Lock()
			defer mu.Unlock()
			if got := strings.Join(events, " "); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProxyConnectRejectionDoesNotRetry(t *testing.T) {
	setupAcmeUpdateTest(t)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			t.Errorf("expected CONNECT, got %s", r.Method)
		}
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	defer proxy.Close()
	t.Setenv("SUDO_USER", "")
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		t.Setenv(key, proxy.URL)
	}
	_, err := (UpdateProxy{}).getAcmeSource(t.Context(), "测试", "https://127.0.0.1:1/", 1024)
	if err == nil || !strings.Contains(err.Error(), "407") || strings.Contains(err.Error(), "直连") {
		t.Fatal(err)
	}
}
