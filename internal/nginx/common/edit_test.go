package common

import (
	"strings"
	"testing"
)

func TestEnableDisableHTTPSPreservesCustomContent(t *testing.T) {
	src := `server {
    listen 6000;
    listen [::]:6000;
    server_name app.example.com;

    # 自定义注释
    access_log /var/log/nginx/app.log;

    location / {
        proxy_pass http://127.0.0.1:60001;
    }

    location /admin {
        allow 192.168.1.0/24;
        deny all;
    }
}
`
	cfg, err := parseSource(src)
	if err != nil {
		t.Fatal(err)
	}
	server := cfg.Servers()[0]
	out, err := EnableHTTPS(src, cfg, server, 8443, "/cert.pem", "/key.pem", "app.example.com", "/acme", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"listen 8443 ssl;", "listen [::]:8443 ssl;", "ssl_certificate /cert.pem;",
		"ssl_certificate_key /key.pem;", "return 308 https://$server_name:8443$request_uri;",
		"# 自定义注释", "location /admin", "listen 6000;",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("enabled HTTPS missing %q:\n%s", want, out)
		}
	}
	parsed, err := InspectSource(out, "app.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Cert != "/cert.pem" || parsed.TLSPort != 8443 || parsed.Port != 6000 || !parsed.Redirect || len(parsed.Servers) != 2 {
		t.Fatalf("unexpected enabled site: %+v", parsed)
	}
	// Disable again and verify the content server is restored with HTTP only.
	out, err = DisableHTTPS(out, parsed.Config, parsed.PrimaryServer())
	if err != nil {
		t.Fatal(err)
	}
	parsed, err = InspectSource(out, "app.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Cert != "" || parsed.TLSPort != 0 || parsed.Redirect || len(parsed.Servers) != 1 {
		t.Fatalf("unexpected disabled site: %+v\n%s", parsed, out)
	}
	if !strings.Contains(out, "listen 6000;") || strings.Contains(out, "ssl_certificate") || strings.Contains(out, "8443") {
		t.Fatalf("HTTPS directives remained:\n%s", out)
	}
	if !strings.Contains(out, "# 自定义注释") || !strings.Contains(out, "location /admin") {
		t.Fatalf("custom content lost:\n%s", out)
	}
}

func TestEnableHTTPSWithoutRedirectKeepsSingleServer(t *testing.T) {
	src := `server {
    listen 80;
    server_name app.example.com;
    location / { proxy_pass http://127.0.0.1:3000; }
}
`
	cfg, err := parseSource(src)
	if err != nil {
		t.Fatal(err)
	}
	out, err := EnableHTTPS(src, cfg, cfg.Servers()[0], 443, "/cert.pem", "/key.pem", "app.example.com", "/acme", false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "return 308") || strings.Count(out, "server {") != 1 {
		t.Fatalf("unexpected redirect or server count:\n%s", out)
	}
	if !strings.Contains(out, "listen 443 ssl;") || !strings.Contains(out, "listen 80;") {
		t.Fatalf("missing listens:\n%s", out)
	}
}
