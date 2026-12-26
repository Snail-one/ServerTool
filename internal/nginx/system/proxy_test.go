package system

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
)

func TestNewHTTPSProxyDefaults(t *testing.T) {
	m := fixture(t)
	for _, name := range []string{"app.example.com", "api.example.com"} {
		if err := os.MkdirAll(ssl.Dir(name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ssl.CertPath(name), []byte("cert"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ssl.KeyPath(name), []byte("key"), 0600); err != nil {
			t.Fatal(err)
		}
		v := scripted(t, strings.Join([]string{name, "8080", "", "", "y", "", "", "", "y", ""}, "\n"))
		if err := (console{manager: m, v: v}).configure(file{}, site{Kind: "proxy"}); err != nil {
			t.Fatal(err)
		}
		f, err := read(filepath.Join(m.dir("http"), name+".conf"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(f.Text, "acme-challenge") || strings.Contains(f.Text, "acme.conf") {
			t.Fatal("unexpected HTTP-01 handler")
		}
		expanded := f.Text
		for _, spec := range common.SharedFiles {
			if spec.Name == "websocket.conf" {
				continue
			}
			part, err := read(filepath.Join(m.dir("common"), spec.Name))
			if err != nil || !part.Exists {
				t.Fatal("missing", spec.Name, err)
			}
			include := "include " + common.SystemDir + "/" + spec.Name + ";"
			if !strings.Contains(f.Text, include) {
				t.Fatal("missing", include)
			}
			expanded = strings.ReplaceAll(expanded, include, "\n"+part.Text)
		}
		for _, want := range []string{
			"listen [::]:80;", "listen [::]:443 ssl;", "http2 on;", "return 308 https://$server_name$request_uri;",
			"ssl_certificate " + ssl.CertPath(name) + ";",
			"ssl_certificate_key " + ssl.KeyPath(name) + ";", "ssl_protocols TLSv1.2 TLSv1.3;",
			"ssl_session_cache shared:SSL:10m;", "ssl_session_timeout 1d;", "ssl_session_tickets off;",
			"ssl_ciphers HIGH:!aNULL:!MD5:!3DES;", "ssl_prefer_server_ciphers off;", "server_tokens off;",
			"client_max_body_size 1G;", "client_header_timeout 60s;", "client_body_timeout 300s;", "send_timeout 300s;", "keepalive_timeout 65s;",
			"proxy_pass http://127.0.0.1:8080;", "proxy_http_version 1.1;", "proxy_redirect off;",
			"proxy_set_header X-Forwarded-For $remote_addr;", "proxy_set_header X-Forwarded-Host $host;", "proxy_set_header X-Forwarded-Port $server_port;",
			"proxy_set_header Upgrade $http_upgrade;", "proxy_set_header Connection $connection_upgrade;",
			"proxy_connect_timeout 10s;", "proxy_send_timeout 300s;", "proxy_read_timeout 300s;",
			"proxy_request_buffering off;", "proxy_buffering off;", "proxy_buffer_size 64k;", "proxy_buffers 8 16k;", "proxy_busy_buffers_size 64k;",
		} {
			if !strings.Contains(expanded, want) {
				t.Errorf("missing %s", want)
			}
		}
		for _, header := range []string{"Strict-Transport-Security", "X-Content-Type-Options", "Referrer-Policy", "Permissions-Policy", "X-Permitted-Cross-Domain-Policies", "X-XSS-Protection", "X-Frame-Options", "Content-Security-Policy", "Cross-Origin-Opener-Policy", "Cross-Origin-Resource-Policy"} {
			if strings.Count(expanded, "\nadd_header "+header+" ") != 1 {
				t.Errorf("missing or duplicate header %s", header)
			}
		}
		if _, ok := decode(f.Text); !ok || strings.Contains(f.Text, "map $http_upgrade") {
			t.Fatal("invalid proxy template")
		}
	}
	files, err := m.list()
	if err != nil || len(files) != 4 || len(m.siteFiles(files)) != 2 {
		t.Fatal("expected two sites, fallback and one map", err)
	}
	ws, err := read(m.upgradePath())
	if err != nil || ws.Text != "include snailtool/common/websocket.conf;\n" {
		t.Fatal("missing map", err)
	}
	if err := os.WriteFile(ws.Path, []byte("# custom"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.withUpgradeMap(nil, "proxy_set_header Connection $connection_upgrade;"); err == nil {
		t.Fatal("ignored custom map")
	}
}

func TestCreateIndependentProxy(t *testing.T) {
	m := fixture(t)
	c := console{manager: m, v: scripted(t, "example.org\n3000\n\n\nn\n\ny\n")}
	if err := c.configure(file{}, site{Kind: "proxy", Independent: true}); err != nil {
		t.Fatal(err)
	}
	f, err := read(filepath.Join(m.dir("http"), "example.org.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"proxy_pass http://127.0.0.1:3000;", "client_max_body_size 1G;", "proxy_http_version 1.1;"} {
		if !strings.Contains(f.Text, want) {
			t.Fatalf("independent config missing %q:\n%s", want, f.Text)
		}
	}
	if strings.Contains(f.Text, "include snailtool/common/proxy.conf;") {
		t.Fatalf("independent config references shared proxy config:\n%s", f.Text)
	}
	decoded, ok := decode(f.Text)
	if !ok || !decoded.Independent {
		t.Fatal("independent layout not preserved in metadata")
	}
	if source, _ := common.SiteSource(f.Text); source != "独立配置" {
		t.Fatalf("source = %q", source)
	}
}

func TestPickAddConfigLayoutChoice(t *testing.T) {
	for _, tc := range []struct {
		answers string
		want    string
	}{
		{"1\n1\n", "proxy"},
		{"1\n2\n", "proxy-independent"},
		{"2\n", "static"},
		{"3\n", "stream"},
		{"4\n", "fallback"},
	} {
		c := console{manager: fixture(t), v: scripted(t, tc.answers)}
		got, err := c.pickAddConfig(fallbackState{})
		if err != nil || got != tc.want {
			t.Fatalf("%q -> %q, %v", tc.answers, got, err)
		}
	}
}

func TestSiteDetailLetterShortcuts(t *testing.T) {
	m := fixture(t)
	if err := os.MkdirAll(m.dir("http"), 0700); err != nil {
		t.Fatal(err)
	}
	s := example()
	s.Name = "example.org"
	text, err := s.render()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(m.dir("http"), "example.org.conf")
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	output := captureSitesOutput(t, m, "1\na\ny\n\nq\nq\n")
	for _, want := range []string{"快捷操作\n\n  d   删除配置", "v   查看访问日志", "a   改为独立配置", "a   改为共享配置"} {
		if !strings.Contains(output, want) {
			t.Fatalf("site detail menu missing %q:\n%s", want, output)
		}
	}
	for _, removed := range []string{"删除与日志", "配置方式"} {
		if strings.Contains(output, removed) {
			t.Fatalf("site detail menu should not contain section %q:\n%s", removed, output)
		}
	}
	updated, err := read(path)
	if err != nil {
		t.Fatal(err)
	}
	decoded, ok := decode(updated.Text)
	if !ok || !decoded.Independent {
		t.Fatalf("shortcut a did not switch to independent:\n%s", updated.Text)
	}
}

func TestToggleSiteLayout(t *testing.T) {
	m := fixture(t)
	if err := os.MkdirAll(m.dir("http"), 0700); err != nil {
		t.Fatal(err)
	}
	s := example()
	s.Name = "example.org"
	text, err := s.render()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(m.dir("http"), "example.org.conf")
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	x, err := read(path)
	if err != nil {
		t.Fatal(err)
	}
	c := console{manager: m, v: scripted(t, "y\n")}
	if err := c.toggleSiteLayout(x, s); err != nil {
		t.Fatal(err)
	}
	x, err = read(path)
	if err != nil {
		t.Fatal(err)
	}
	independent, ok := decode(x.Text)
	if !ok || !independent.Independent || strings.Contains(x.Text, "include snailtool/common/proxy.conf;") {
		t.Fatalf("layout was not switched to independent:\n%s", x.Text)
	}
	if source, _ := common.SiteSource(x.Text); source != "独立配置" {
		t.Fatalf("source = %q", source)
	}
	c.v = scripted(t, "y\n")
	if err := c.toggleSiteLayout(x, independent); err != nil {
		t.Fatal(err)
	}
	x, err = read(path)
	if err != nil {
		t.Fatal(err)
	}
	shared, ok := decode(x.Text)
	if !ok || shared.Independent || !strings.Contains(x.Text, "include snailtool/common/proxy.conf;") {
		t.Fatalf("layout was not switched back to shared:\n%s", x.Text)
	}
}

func TestProxyWildcardAndCustomPorts(t *testing.T) {
	s := example()
	s.Name, s.Cert, s.Key, s.Redirect = "*.example.org", "/cert.pem", "/key.pem", true
	text, err := s.render()
	if err != nil || !strings.Contains(text, "return 308 https://$host:8443$request_uri;") || common.NeedsUpgradeMap(text) {
		t.Fatal(text, err)
	}
}
