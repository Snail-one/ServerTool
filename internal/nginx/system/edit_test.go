package system

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/nginx/common"
)

const editableSite = `server {
    listen 6000;
    listen [::]:6000;

    server_name dw.dantapi.top;

    include /etc/nginx/snailtool/common/ssl.conf;
    include /etc/nginx/snailtool/common/proxy.conf;

    # 我的自定义配置
    access_log /var/log/nginx/dw.log;

    location / {
        # 后端服务
        proxy_pass http://127.0.0.1:60001;
    }

    location /admin {
        allow 192.168.1.0/24;
        deny all;
    }
}
`

func TestApplySiteChangesLocalEdits(t *testing.T) {
	parsed, err := common.InspectSource(editableSite, "dw.dantapi.top.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	old := siteFromParsed(parsed)
	next := old
	next.Target = "60002"
	next.Port = 7000
	next.Local.Size, next.Size = true, 10
	next.Local.Timeout, next.Timeout = true, 600
	next.Local.Buffer, next.Buffer = true, false
	next.Routes = "/api/=8080"
	next.Allow = "10.0.0.0/8"
	out, err := applySiteChanges(editableSite, old, next)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"proxy_pass http://127.0.0.1:60002;",
		"listen 7000;", "listen [::]:7000;",
		"client_max_body_size 10m;",
		"proxy_read_timeout 600s;", "proxy_send_timeout 600s;",
		"proxy_buffering off;",
		"location /api/", "proxy_pass http://127.0.0.1:8080;",
		"allow 10.0.0.0/8;", "deny all;",
		"# 我的自定义配置", "location /admin",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q after edit:\n%s", want, out)
		}
	}
	if strings.Contains(out, "127.0.0.1:60001") {
		t.Fatalf("old proxy target remained:\n%s", out)
	}
	// The edited config must still parse as the same site.
	updated, err := common.InspectSource(out, "dw.dantapi.top.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Target != "http://127.0.0.1:60002" || updated.Port != 7000 || updated.SizeMB != 10 || updated.Timeout != 600 || updated.Buffer {
		t.Fatalf("unexpected updated site: %+v", updated)
	}
	if updated.Source != common.SourcePartial {
		t.Fatalf("source = %q", updated.Source)
	}
}

func TestApplySiteChangesRejectsUnsafeOverwrites(t *testing.T) {
	dynamic := strings.Replace(editableSite, "http://127.0.0.1:60001", "http://$backend", 1)
	parsed, err := common.InspectSource(dynamic, "site.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	old := siteFromParsed(parsed)
	next := old
	next.Target = "60002"
	if _, err := applySiteChanges(dynamic, old, next); err == nil || !strings.Contains(err.Error(), "动态") {
		t.Fatalf("dynamic target overwrite allowed: %v", err)
	}

	upstream := "upstream backend {\n    server 127.0.0.1:60001;\n}\n" + strings.Replace(editableSite, "http://127.0.0.1:60001", "http://backend", 1)
	parsed, err = common.InspectSource(upstream, "site.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	old = siteFromParsed(parsed)
	next = old
	next.Target = "60002"
	if _, err := applySiteChanges(upstream, old, next); err == nil || !strings.Contains(err.Error(), "upstream") {
		t.Fatalf("upstream target overwrite allowed: %v", err)
	}
}

func TestApplySiteChangesEnableHTTPS(t *testing.T) {
	parsed, err := common.InspectSource(editableSite, "site.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	old := siteFromParsed(parsed)
	next := old
	next.Cert, next.Key, next.TLS, next.Redirect = "/cert.pem", "/key.pem", 8443, true
	out, err := applySiteChanges(editableSite, old, next)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"listen 8443 ssl;", "ssl_certificate /cert.pem;", "return 308 https://$server_name:8443$request_uri;", "# 我的自定义配置", "location /admin"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	updated, err := common.InspectSource(out, "site.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Cert != "/cert.pem" || updated.TLSPort != 8443 || !updated.Redirect {
		t.Fatalf("HTTPS not enabled: %+v", updated)
	}
}

func TestConfigureExistingSitePreservesCustomContent(t *testing.T) {
	m := fixture(t)
	if err := os.MkdirAll(m.dir("http"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(m.dir("http"), "dw.dantapi.top.conf")
	if err := os.WriteFile(path, []byte(editableSite), 0644); err != nil {
		t.Fatal(err)
	}
	x, err := read(path)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := common.InspectSource(x.Text, path, "http")
	if err != nil {
		t.Fatal(err)
	}
	c := console{manager: m, v: scripted(t, "\n60002\n\n\nn\n\ny\n")}
	if err := c.configure(x, siteFromParsed(parsed)); err != nil {
		t.Fatal(err)
	}
	updated, err := read(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(updated.Text, "proxy_pass http://127.0.0.1:60002;") {
		t.Fatalf("target not updated:\n%s", updated.Text)
	}
	if !strings.Contains(updated.Text, "# 我的自定义配置") || !strings.Contains(updated.Text, "location /admin") {
		t.Fatalf("custom content lost:\n%s", updated.Text)
	}
}
