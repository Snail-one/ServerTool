package system

import (
	"errors"
	"strings"
	"testing"

	"snail_tool/internal/ui"
)

func TestSettingsRoundTrip(t *testing.T) {
	src := "events {}\nhttp { server { gzip off; } }\n"
	cases := map[string]struct{ scope, value, invalid string }{
		"worker_processes":      {"", "auto", "on"},
		"worker_rlimit_nofile":  {"", "65535", "1m"},
		"worker_connections":    {"events", "1024", "auto"},
		"multi_accept":          {"events", "off", "0"},
		"client_max_body_size":  {"http", "100m", "10s"},
		"keepalive_timeout":     {"http", "65s", "10k"},
		"gzip":                  {"http", "on", "yes"},
		"sendfile":              {"http", "off", "1"},
		"tcp_nopush":            {"http", "on", "no"},
		"tcp_nodelay":           {"http", "on", "on;"},
		"server_tokens":         {"http", "off", "false"},
		"client_body_timeout":   {"http", "500ms", "off"},
		"client_header_timeout": {"http", "1m", "-1"},
		"send_timeout":          {"http", "2h", "3g"},
	}
	for _, group := range settings {
		for _, item := range group.items {
			tc, ok := cases[item.key]
			if !ok || tc.scope != item.scope || !item.format.valid.MatchString(tc.value) || item.format.valid.MatchString(tc.invalid) {
				t.Fatalf("wrong scope or format for %s", item.key)
			}
			delete(cases, item.key)
			idx, err := scanSettings(src)
			if err != nil {
				t.Fatal(err)
			}
			old, err := idx.lookup(item)
			if err != nil || old.text != "" {
				t.Fatalf("%s: %+v, %v", item.key, old, err)
			}
			src = old.replace(src, item, tc.value)
			idx, err = scanSettings(src)
			if err != nil {
				t.Fatal(err)
			}
			got, err := idx.lookup(item)
			if err != nil || got.text != tc.value {
				t.Fatalf("%s: %+v, %v\n%s", item.key, got, err, src)
			}
		}
	}
	if len(cases) != 0 || !strings.Contains(src, "server { gzip off; }") {
		t.Fatalf("missing settings: %v, config: %s", cases, src)
	}
}

func TestSettingOnlyReplacesGlobalValue(t *testing.T) {
	src := `# gzip off;
events {}
http {
    log_format example "gzip off; { # }";
    server { gzip off; location / { return 200 ${host}; } }
    gzip # keep this
        off ; # global
}
stream { server { listen 1234; } }
`
	idx, err := scanSettings(src)
	if err != nil {
		t.Fatal(err)
	}
	item := settings[1].items[2]
	old, err := idx.lookup(item)
	if err != nil {
		t.Fatal(err)
	}
	if got := old.replace(src, item, "on"); got != strings.Replace(src, "off ; # global", "on ; # global", 1) {
		t.Fatalf("unexpected edit: %s", got)
	}
	for _, text := range []string{"events {}", "http {} http {}", "http { gzip on; gzip off; }", "http { gzip on off; }", "http { gzip on;", "http { gzip \"off; }"} {
		idx, err := scanSettings(text)
		if err == nil {
			if _, err := idx.lookup(item); err == nil {
				t.Errorf("allowed ambiguous edit: %s", text)
			}
		}
	}
}

func TestGlobalSettingsNavigationAndSave(t *testing.T) {
	m := fixture(t)
	// Retry an invalid size, go back from the preview and set the limit to zero.
	v := scripted(t, "2\n1\non\n10m\n0\n=0\ny\n\n0\n3\n1\nq\n0\n7\n0\nq\nparent\n")
	c := console{manager: m, v: v}
	if err := c.global(); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	if got, err := v.ReadLine(); err != nil || got != "parent" {
		t.Fatalf("parent input = %q, %v", got, err)
	}
	main, err := read(m.main)
	if err != nil || main.Text != "events {}\nhttp {\n    client_max_body_size 0;\n}\n" {
		t.Fatalf("main=%q, %v", main.Text, err)
	}
	history, err := m.history()
	if err != nil || len(history) != 1 {
		t.Fatalf("history=%v, %v", history, err)
	}
}

func TestManagedIncludesSeparateStatus(t *testing.T) {
	m := fixture(t)
	main := "http {" + m.block("http") + "}"
	if m.includeStatus(main, "http") != "已接入" || m.includeStatus(main, "stream") != "未接入" {
		t.Fatal("unexpected include status")
	}
	if m.includeStatus("include "+m.dir("http")+"/*.conf;", "http") != "自定义入口，需核对" {
		t.Fatal("should flag custom includes")
	}
}
