package common

import (
	"strings"
	"testing"

	"snail_tool/internal/ui"
)

func TestSiteRowNarrowTerminal(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	r := SiteRow{Group: HTTPGroup, Name: "long-subdomain.with-many-parts.example.com", State: "未接入", Kind: "反向代理", Source: "部分独立", Protocol: "HTTPS", Route: "80 / 443 → https://backend.example.com:8443", Cert: "missing"}
	for _, width := range []int{26, 34, 54, 74, 110} {
		lines := r.lines(width, ui.DisplayWidth(r.Name))
		for _, line := range lines {
			if ui.DisplayWidth(line) > width {
				t.Fatalf("%d columns: %q", width, line)
			}
		}
		if text := strings.Join(lines, "\n"); !strings.Contains(text, r.Source) || !strings.Contains(text, "证书无法读取") {
			t.Fatal(text)
		}
	}
}

func TestSiteSourceShowsEachOverride(t *testing.T) {
	text := "    include snailtool/common/proxy.conf;\n        client_max_body_size 1024m;\n        proxy_read_timeout 300s;\n        proxy_buffering off;"
	field := SourceField(text)
	if field.Value != "部分独立" || field.Detail != "独立设置：上传限制、读写超时、响应缓冲" {
		t.Fatal(field)
	}
	if got := ProxyTarget("8080|https://upstream.example.com"); got != "127.0.0.1:8080 | https://upstream.example.com" {
		t.Fatal(got)
	}
}
