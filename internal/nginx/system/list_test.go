package system

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/ui"
)

func TestGroupedSiteSelection(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := fixture(t)
	if err := os.MkdirAll(m.dir("http"), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(f file) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(f.Path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.Path, []byte(f.Text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	raw := file{Path: filepath.Join(m.dir("http"), "00-manual.conf"), Text: "server {}"}
	write(raw)
	write(file{Path: m.upgradePath(), Text: common.UpgradeMap})
	write(file{Path: m.fallbackPath(), Text: fallbackConfig})
	add := func(s site, layout common.Layout, suffix string) {
		t.Helper()
		group := "http"
		if s.stream() {
			group = "stream"
		}
		text, err := s.renderFor(layout)
		if err != nil {
			t.Fatal(err)
		}
		write(file{Path: filepath.Join(m.dir(group), s.Name+".conf"+suffix), Text: text})
	}
	s := example()
	s.Name, s.Port, s.Size, s.Timeout, s.Buffer = "app.example.com", 80, 1024, 300, false
	add(s, common.Shared, "")
	s.Name, s.Local.Size = "old.example.com", true
	add(s, common.Shared, ".off")
	s.Name, s.Local.Size = "www.example.com", false
	add(s, common.Inline, "")
	s.Name, s.Kind, s.Port, s.Target = "ssh.example.com", "tcp", 2222, "192.168.1.10:22"
	add(s, common.Shared, "")
	main := "events {}\nhttp {" + m.block("http") + "}\n"
	write(file{Path: m.main, Text: main})
	files, err := m.list()
	if err != nil {
		t.Fatal(err)
	}
	list := m.siteList(m.siteFiles(files), main)
	if len(list.rows) != 5 || len(list.files) != 5 {
		t.Fatal(list.rows)
	}
	for i, want := range []struct{ name, source, state string }{
		{"app.example.com", "公共配置", "启用"},
		{"old.example.com", "部分独立", "停用"},
		{"www.example.com", "独立配置", "启用"},
		{"ssh.example.com", "独立配置", "未接入"},
		{"00-manual.conf", "待核对", "启用"},
	} {
		row := list.rows[i]
		if row.Name != want.name || row.State != want.state || row.Source != want.source || !strings.HasPrefix(filepath.Base(list.files[i].Path), want.name) {
			t.Fatal(i, row, list.files[i].Path)
		}
	}
	if list.rows[0].Route != "80 → 127.0.0.1:3000" || list.rows[3].Kind != "TCP" {
		t.Fatal(list.rows)
	}
	c := console{manager: m, v: scripted(t, "2\nq\nt\n2,4\ny\n\nq\n")}
	if err := c.sites(); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	for _, path := range []string{strings.TrimSuffix(list.files[1].Path, ".off"), list.files[3].Path + ".off", raw.Path, list.files[0].Path} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
}
