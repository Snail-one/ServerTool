package common

import (
	"snail_tool/internal/nginx/config"
	"strings"
	"testing"
)

func TestRegenerateGuards(t *testing.T) {
	const src = "server { listen 6000; server_name dw.dantapi.top; location / { proxy_pass http://127.0.0.1:60001; } }"
	for _, custom := range []string{"include snailtool/common/proxy.conf;", "include /my/settings.conf;", "deny all;", "location /a {return 404;}", "add_header X-My-Header custom;", "proxy_set_header X-Auth value;", "auth_basic off;", "rewrite ^ /b;"} {
		if _, err := RegenerateProxy(strings.Replace(src, "location /", custom+" location /", 1)); err == nil {
			t.Errorf("did not skip %s", custom)
		}
	}
	if _, err := RegenerateProxy(strings.Replace(src, "127.0.0.1:60001", "$target", 1)); err == nil {
		t.Fatal("dynamic target")
	}
	cfg, err := config.Parse(proposalSite)
	if err != nil {
		t.Fatal(err)
	}
	text, err := InlineCommonIncludes(proposalSite, cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got, err := RegenerateProxy(text)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "include ") || strings.Count(got, "proxy_read_timeout") != 1 {
		t.Fatal(got)
	}
}
