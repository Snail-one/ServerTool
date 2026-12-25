package system

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/templates"
	"snail_tool/internal/ui"
)

func TestSharedMigrationAndRestore(t *testing.T) {
	m := fixture(t)
	if err := os.MkdirAll(m.dir("http"), 0700); err != nil {
		t.Fatal(err)
	}
	s := example()
	s.Socket = true
	legacy, err := s.renderFor(common.Inline)
	if err != nil {
		t.Fatal(err)
	}
	dir := m.dir("http")
	manualSite := s
	manualSite.Name = "manual.example.org"
	manualSite.Port = 8081
	manual, err := manualSite.renderFor(common.Inline)
	if err != nil {
		t.Fatal(err)
	}
	original := map[string]string{
		"first.conf":           legacy,
		"disabled.conf.off":    legacy,
		"manual.conf":          manual + "# manually modified\n",
		common.UpgradeFilename: common.UpgradeMap,
	}
	for name, body := range original {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	batch, err := m.migrateProxies()
	if err != nil || len(batch) != len(common.SharedFiles)+4 {
		t.Fatal("migration", len(batch), err)
	}
	count := 0
	m.reload = func() error { count++; return nil }
	if err := m.apply(batch); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatal("reloaded more than once")
	}
	for _, name := range []string{"first.conf", "disabled.conf.off"} {
		f, err := read(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		decoded, ok := decode(f.Text)
		if !ok || decoded.Name != s.Name || decoded.Target != s.Target || decoded.Port != s.Port || decoded.Size != s.Size || decoded.Timeout != s.Timeout || !decoded.Local.Size || !decoded.Local.Timeout || !strings.Contains(f.Text, "include snailtool/common/proxy.conf;") || !strings.Contains(f.Text, "client_max_body_size 100m;") || !strings.Contains(f.Text, "proxy_read_timeout 60s;") {
			t.Fatalf("settings lost: %s", f.Text)
		}
	}
	f, _ := read(filepath.Join(dir, "manual.conf"))
	if !strings.Contains(f.Text, "include snailtool/common/proxy.conf;") || !strings.Contains(f.Text, "# manually modified") {
		t.Fatal("manual config not migrated while preserving comment", f.Text)
	}
	if next, err := m.migrateProxies(); err != nil || len(next) != 0 {
		t.Fatal("repeat migration", err, next)
	}
	history, err := m.history()
	if err != nil || len(history) != 1 {
		t.Fatal(err, history)
	}
	undo, err := m.restore(history[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.apply(undo); err != nil {
		t.Fatal(err)
	}
	for name, body := range original {
		got, err := read(filepath.Join(dir, name))
		if err != nil || got.Text != body {
			t.Fatal("restore", name, err)
		}
	}
}

func TestSharedEditLeavesSiteUnchanged(t *testing.T) {
	m := fixture(t)
	s := example()
	text, _ := s.render()
	batch, err := m.newConfig("http", s.Name, text)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.apply(batch); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(m.dir("common"), "proxy.conf")
	draft := filepath.Join(t.TempDir(), "vim")
	if err = os.WriteFile(draft, []byte("#!/bin/sh\nprintf 'client_max_body_size 20m;\\n' > \"$1\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(draft)+":"+os.Getenv("PATH"))
	for i, action := range []string{"1", "2"} {
		v := scripted(t, "8\n2\n"+action+"\ny\n\nq\nq\nparent\n")
		c := console{manager: m, v: v}
		if err := c.global(); !errors.Is(err, ui.ErrReturnToMenu) {
			t.Fatal(err)
		}
		if next, _ := v.ReadLine(); next != "parent" {
			t.Fatalf("next: %q", next)
		}
		want := "client_max_body_size 20m;\n"
		if i == 1 {
			want = templates.Default("proxy.conf")
		}
		got, err := read(path)
		if err != nil || got.Text != want {
			t.Fatal(got, err)
		}
		siteFile, _ := read(filepath.Join(m.dir("http"), s.Name+".conf"))
		if siteFile.Text != text {
			t.Fatal("rewrote site during a shared edit")
		}
		extra, err := m.withShared(nil, false)
		if err != nil || len(extra) != 0 {
			t.Fatal("would overwrite custom configuration", err, extra)
		}
	}
}

func TestMergeSplitProxyAndRollback(t *testing.T) {
	m := fixture(t)
	for _, dir := range []string{m.dir("common"), m.dir("http")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	s := example()
	s.Headers = "X-Extra=site"
	legacy, err := s.renderFor(common.SplitLayout)
	if err != nil {
		t.Fatal(err)
	}
	original := map[string]string{
		"common/ssl.conf":       "ssl_protocols TLSv1.3;\nadd_header Strict-Transport-Security \"max-age=3600\" always;\nadd_header Content-Security-Policy \"frame-ancestors 'self'; object-src 'none'\" always;\n",
		"common/security.conf":  "add_header X-Test enabled always;\n",
		"common/client.conf":    "client_max_body_size 7m;\n",
		"common/proxy.conf":     "proxy_read_timeout 42s;\n",
		"common/headers.conf":   "proxy_set_header X-Original $host;\n",
		"common/websocket.conf": common.UpgradeMap,
		"http/app.conf":         legacy,
	}
	for name, body := range original {
		if err := os.WriteFile(filepath.Join(m.dir(""), name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	batch, err := m.migrateProxies()
	if err != nil || len(batch) != 6 {
		t.Fatal(len(batch), err)
	}
	m.check = func() error { return errors.New("invalid") }
	if err = m.apply(batch); err == nil {
		t.Fatal("accepted invalid merge")
	}
	for name, body := range original {
		got, err := read(filepath.Join(m.dir(""), name))
		if err != nil || got.Text != body {
			t.Fatal("rollback", name, err)
		}
	}
	m.check = func() error { return nil }
	if err = m.apply(batch); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(m.dir("common"))
	if err != nil || len(entries) != 3 {
		t.Fatal(entries, err)
	}
	for path, wants := range map[string][]string{
		"common/ssl.conf":   {"ssl_protocols TLSv1.3;", "max-age=3600", "X-Test enabled", "if ($https = on)"},
		"common/proxy.conf": {"client_max_body_size 7m;", "proxy_read_timeout 42s;", "X-Original $host;"},
		"http/app.conf":     {"include snailtool/common/ssl.conf;", "proxy_set_header X-Extra", "client_max_body_size 100m;"},
	} {
		got, err := read(filepath.Join(m.dir(""), path))
		if err != nil || common.UsesSplitFiles(got.Text) {
			t.Fatal(path, err)
		}
		for _, want := range wants {
			if !strings.Contains(got.Text, want) {
				t.Fatal(path, want, got.Text)
			}
		}
	}
	if batch, err = m.migrateProxies(); err != nil || len(batch) != 0 {
		t.Fatal("repeat", batch, err)
	}
}
