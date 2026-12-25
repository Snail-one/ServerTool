package common

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/nginx/config"
)

const proposalSite = `server {
    listen 6000;
    listen [::]:6000;

    server_name dw.dantapi.top;

    include /etc/nginx/snailtool/common/ssl.conf;
    include /etc/nginx/snailtool/common/proxy.conf;

    location / {
        proxy_pass http://127.0.0.1:60001;
    }
}
`

func TestInspectNativeSite(t *testing.T) {
	site, err := InspectSource(proposalSite, "dw.dantapi.top.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	if site.Name != "dw.dantapi.top" || site.Port != 6000 || site.Kind != "proxy" || site.Target != "http://127.0.0.1:60001" {
		t.Fatalf("unexpected site: %+v", site)
	}
	if site.Source != SourceShared || site.SourceDetail != "" {
		t.Fatalf("source = %q %q", site.Source, site.SourceDetail)
	}
	if site.Enabled != true || site.TLSPort != 0 || site.Redirect {
		t.Fatalf("unexpected flags: %+v", site)
	}
	if len(site.Servers) != 1 || len(site.Servers[0].Listens) != 2 || site.Servers[0].Listens[1].Addr != "[::]" {
		t.Fatalf("listens: %+v", site.Servers)
	}
}

func TestInspectPartialIndependentAndCustomSources(t *testing.T) {
	partial := strings.Replace(proposalSite, "proxy_pass http://127.0.0.1:60001;", "proxy_pass http://127.0.0.1:60001;\n        client_max_body_size 10G;\n        proxy_read_timeout 600s;\n        proxy_buffering off;", 1)
	site, err := InspectSource(partial, "site.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	if site.Source != SourcePartial || site.SourceDetail != "独立设置：上传限制、读写超时、响应缓冲" {
		t.Fatalf("partial source = %q %q", site.Source, site.SourceDetail)
	}
	if !site.Overrides.SizeSet || site.SizeMB != 10240 || site.Timeout != 600 || site.Buffer {
		t.Fatalf("overrides: %+v", site.Overrides)
	}

	independent := `server {
    listen 6000;
    server_name app.example.com;
    client_max_body_size 1G;
    location / {
        proxy_pass http://127.0.0.1:60001;
        proxy_http_version 1.1;
        proxy_read_timeout 300s;
        proxy_buffering off;
    }
}`
	site, err = InspectSource(independent, "site.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	if site.Source != SourceIndependent {
		t.Fatalf("independent source = %q", site.Source)
	}
	custom := strings.Replace(proposalSite, "include /etc/nginx/snailtool/common/proxy.conf;", "include /etc/nginx/snailtool/common/proxy.conf;\n    include /etc/nginx/custom/headers.conf;", 1)
	site, err = InspectSource(custom, "site.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	if site.Source != SourceCustom {
		t.Fatalf("custom source = %q", site.Source)
	}
}

func TestInspectHTTPSRedirectAndDynamicTarget(t *testing.T) {
	src := `server {
    listen 80;
    listen [::]:80;
    server_name example.com;
    location / {
        return 308 https://$server_name$request_uri;
    }
}
server {
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name example.com;
    ssl_certificate /cert.pem;
    ssl_certificate_key /key.pem;
    location / {
        proxy_pass http://$backend;
    }
}`
	site, err := InspectSource(src, "example.com.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	if site.Kind != "proxy" || site.Port != 80 || site.TLSPort != 443 || site.Cert != "/cert.pem" || site.Key != "/key.pem" || !site.Redirect {
		t.Fatalf("unexpected HTTPS site: %+v", site)
	}
	if !site.Dynamic || site.Target != "http://$backend" {
		t.Fatalf("dynamic target: %+v", site)
	}
}

func TestInspectUpstreamAndMultipleLocations(t *testing.T) {
	src := `upstream backend_pool {
    server 127.0.0.1:6001;
    server 127.0.0.1:6002;
}
server {
    listen 6000;
    server_name app.example.com;
    location / {
        proxy_pass http://backend_pool;
    }
    location /api/ {
        proxy_pass http://127.0.0.1:7000;
    }
}`
	site, err := InspectSource(src, "app.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	if site.UpstreamRef != "backend_pool" || len(site.Upstreams["backend_pool"]) != 2 {
		t.Fatalf("upstreams: %+v", site.Upstreams)
	}
	if len(site.Routes) != 1 || site.Routes[0].Path != "/api/" || site.Routes[0].Target != "http://127.0.0.1:7000" {
		t.Fatalf("routes: %+v", site.Routes)
	}
}

func TestInspectStream(t *testing.T) {
	src := `server {
    listen 2222;
    proxy_pass 192.168.1.10:22;
    proxy_timeout 60s;
}`
	site, err := InspectSource(src, "ssh.example.com.conf", "")
	if err != nil {
		t.Fatal(err)
	}
	if site.Group != "stream" || site.Kind != "tcp" || site.Port != 2222 || site.Target != "192.168.1.10:22" {
		t.Fatalf("stream site: %+v", site)
	}
}

func TestNativeEditsPreserveCustomContent(t *testing.T) {
	src := `server {
    listen 6000;

    server_name dw.dantapi.top;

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
	site, err := InspectSource(src, "dw.dantapi.top.conf", "http")
	if err != nil {
		t.Fatal(err)
	}
	out, err := SetProxyTargetInSite(src, site, "http://127.0.0.1:60002")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(src, "http://127.0.0.1:60001", "http://127.0.0.1:60002", 1)
	if out != want {
		t.Fatalf("proxy target edit changed more than expected:\n%s", out)
	}
	if !strings.Contains(out, "# 我的自定义配置") || !strings.Contains(out, "location /admin") {
		t.Fatal("custom content lost")
	}

	site, _ = InspectSource(src, "site.conf", "http")
	out, err = SetListenPort(src, site.Config, 6000, 7000)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "listen 7000;") || !strings.Contains(out, "location /admin") {
		t.Fatalf("listen edit failed:\n%s", out)
	}

	// Add, update and remove an override.
	site, _ = InspectSource(src, "site.conf", "http")
	out, err = SetOverride(src, site, "size", "10G")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "client_max_body_size 10G;") || !strings.Contains(out, "# 我的自定义配置") {
		t.Fatalf("insert override failed:\n%s", out)
	}
	site, _ = InspectSource(out, "site.conf", "http")
	out2, err := SetOverride(out, site, "size", "20G")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out2, "client_max_body_size") != 1 || !strings.Contains(out2, "client_max_body_size 20G;") {
		t.Fatalf("update override failed:\n%s", out2)
	}
	site, _ = InspectSource(out2, "site.conf", "http")
	out3, err := SetOverride(out2, site, "size", "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out3, "client_max_body_size") {
		t.Fatalf("remove override failed:\n%s", out3)
	}
}

func TestInlineAndRestoreCommonIncludes(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ssl.conf"), []byte("ssl_protocols TLSv1.2 TLSv1.3;\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "proxy.conf"), []byte("proxy_read_timeout 300s;\nproxy_buffering off;\n"), 0644); err != nil {
		t.Fatal(err)
	}
	src := `server {
    listen 6000;
    server_name example.com;
    include snailtool/common/ssl.conf;
    include snailtool/common/proxy.conf;
    location / {
        proxy_pass http://127.0.0.1:6000;
    }
}
`
	site, _ := InspectSource(src, "site.conf", "http")
	independent, err := InlineCommonIncludes(src, site.Config, dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(independent, "include snailtool/common/") || !strings.Contains(independent, "ssl_protocols") || !strings.Contains(independent, "proxy_read_timeout") {
		t.Fatalf("inline failed:\n%s", independent)
	}
	parsed, err := InspectSource(independent, "site.conf", "http")
	if err != nil || parsed.Source != SourceIndependent {
		t.Fatalf("source after inline = %v, %v", parsed, err)
	}
	shared, err := RemoveInlinedCommon(independent, parsed.PrimaryServer(), dir, "snailtool/common")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(shared, "include snailtool/common/ssl.conf;") || !strings.Contains(shared, "include snailtool/common/proxy.conf;") {
		t.Fatalf("restore includes failed:\n%s", shared)
	}
	if strings.Contains(shared, "ssl_protocols") || strings.Contains(shared, "proxy_read_timeout") {
		t.Fatalf("inlined directives not removed:\n%s", shared)
	}
	parsed, err = InspectSource(shared, "site.conf", "http")
	if err != nil || parsed.Source != SourceShared {
		t.Fatalf("source after restore = %v, %v", parsed, err)
	}
}

func TestDynamicTargetRefusesOverwrite(t *testing.T) {
	src := `server {
    listen 6000;
    server_name app.example.com;
    location / {
        proxy_pass http://$backend;
    }
}`
	site, _ := InspectSource(src, "site.conf", "http")
	if _, err := SetProxyTargetInSite(src, site, "http://127.0.0.1:9000"); err == nil {
		t.Fatal("dynamic target was overwritten")
	}
}

func parseSource(source string) (*config.Config, error) {
	return config.Parse(source)
}
