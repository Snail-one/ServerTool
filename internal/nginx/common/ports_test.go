package common

import (
	"strings"
	"testing"
)

func TestSplitAndRejoinListeners(t *testing.T) {
	source := `server {
    listen 6000;
    listen [::]:6000;
    listen 7000;
    listen 9443 ssl reuseport;
    server_name app.example.org;
    ssl_certificate /a.pem;
    ssl_certificate_key /b.pem;
    include /etc/nginx/conf.d/common/acme.conf;
    location / { proxy_pass http://localhost:8080; }
}
`
	inspect := func(text string) *Site {
		s, err := InspectSource(text, "test.conf", "http")
		if err != nil || s.PortSummary() != "6000, 7000 / 9443" {
			t.Fatal(text, err)
		}
		return s
	}
	text, err := EnableRedirect(source, inspect(source), 8443)
	if err != nil || !strings.Contains(text, "https://$server_name:8443$request_uri") || strings.Contains(text, "http2 on;") {
		t.Fatal(text, err)
	}
	text, err = UpdateRedirectPort(text, inspect(text), 443)
	if err != nil || !strings.Contains(text, "https://$server_name$request_uri") {
		t.Fatal(text, err)
	}
	text, err = RemoveRedirect(text, inspect(text))
	if err != nil || strings.Count(text, "acme.conf") != 1 || !strings.Contains(text, "listen 9443 ssl reuseport;") || inspect(text).Redirect {
		t.Fatal(text, err)
	}
}

func TestRedirectLeavesCustomLocationAlone(t *testing.T) {
	src := `server {
 listen 8080;
 server_name example.org;
 location / { return 308 "https://$host:9443$request_uri"; }
 location /login { return 302 https://auth.example.org; }
}`
	s, err := InspectSource(src, "test.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	got, err := UpdateRedirectPort(src, s, 8443)
	if err != nil || got != strings.Replace(src, ":9443", ":8443", 1) {
		t.Fatal(got, err)
	}
}
