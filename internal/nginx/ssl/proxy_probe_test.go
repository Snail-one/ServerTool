package ssl

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProbeUsesOnlyProxy(t *testing.T) {
	var direct, via atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { direct.Add(1) }))
	defer target.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		via.Add(1)
		switch r.URL.Path {
		case "/ok":
			w.WriteHeader(204)
		case "/redirect":
			http.Redirect(w, r, target.URL+"/ok", 302)
		default:
			w.WriteHeader(503)
		}
	}))
	defer proxy.Close()
	if err := probeProxy(proxy.URL, target.URL+"/ok"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/fail", "/redirect"} {
		if err := probeProxy(proxy.URL, target.URL+path); err == nil {
			t.Fatal(path)
		}
	}
	if err := probeProxy("", target.URL); err == nil {
		t.Fatal("missing proxy accepted")
	}
	if via.Load() != 3 || direct.Load() != 0 {
		t.Fatal(via.Load(), direct.Load())
	}
	proxy.Close()
	address := strings.Replace(proxy.URL, "://", "://admin:private-pass@", 1)
	if err := probeProxy(address, target.URL); err == nil || strings.Contains(err.Error(), "private-pass") {
		t.Fatal("unexpected result or credentials disclosed")
	}
	if direct.Load() != 0 {
		t.Fatal("retried directly")
	}
}
