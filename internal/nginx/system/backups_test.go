package system

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/ui"
)

func backupOutput(t *testing.T, m manager, filter, answers string) string {
	t.Helper()
	t.Setenv("NO_COLOR", "1")
	c := console{manager: m, v: scripted(t, answers)}
	out, err := os.CreateTemp(t.TempDir(), "backups")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	old := os.Stdout
	os.Stdout = out
	defer func() { os.Stdout = old }()
	if err = c.backups(filter); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestBackupListShortcutsAndDetails(t *testing.T) {
	m := fixture(t)
	path := filepath.Join(m.dir("http"), "dw.dantapi.top.conf")
	if err := os.MkdirAll(m.dir("http"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("server {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	f, err := read(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.backup([]change{f.set("server {listen 6000;}")}); err != nil {
		t.Fatal(err)
	}
	text := backupOutput(t, m, "", "q\n")
	for _, want := range []string{"备份文件列表", "序号", "最近备份时间", "备份数", "备份对象", "HTTP", "dw.dantapi.top", "a   立即备份"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q: %s", want, text)
		}
	}
	if strings.Contains(text, "dw.dantapi.top.conf") || strings.Contains(text, ".bak.") || strings.Contains(text, "查看并恢复此备份") {
		t.Fatal(text)
	}
	text = backupOutput(t, m, "", "1\n1\n\nq\nq\n")
	if !strings.Contains(text, "历史版本") || !strings.Contains(text, "备份大小") || !strings.Contains(text, "备份详情") || !strings.Contains(text, path+".bak.") || !strings.Contains(text, "备份包含的文件") {
		t.Fatal(text)
	}
	text = backupOutput(t, m, "", "a\n\nq\n")
	if !strings.Contains(text, "备份已保存") {
		t.Fatal(text)
	}
	rows, err := m.backupRows("")
	if err != nil || len(rows) != 2 || rows[0].kind != "快照" || rows[0].count != 2 {
		t.Fatal(rows, err)
	}
	text = backupOutput(t, m, m.main, "q\n")
	if !strings.Contains(text, "历史记录：1 份") || strings.Contains(text, "立即备份") {
		t.Fatal(text)
	}
}

func TestBackupListFilteredRestore(t *testing.T) {
	m := fixture(t)
	f, err := read(m.main)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.backup([]change{f.set("events {}")}); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(m.main, []byte("events {}"), 0640); err != nil {
		t.Fatal(err)
	}
	backupOutput(t, m, m.main, "1\ny\n\nq\n")
	restored, err := read(m.main)
	if err != nil || restored.Text != f.Text {
		t.Fatal(restored, err)
	}
}

func TestBackupDomainGroups(t *testing.T) {
	m := fixture(t)
	http := file{Path: filepath.Join(m.dir("http"), "custom.conf"), Exists: true, Text: "server { listen 80; server_name app.example.org; }"}
	off := http
	off.Path += ".off"
	stream := file{Path: filepath.Join(m.dir("stream"), "app.example.org.conf"), Exists: true, Text: "server { listen 2222; proxy_pass 127.0.0.1:22; }"}
	for _, batch := range [][]change{{http.remove()}, {http.remove(), file{Path: off.Path}.set(off.Text)}, {off.remove(), stream.remove()}} {
		if err := m.backup(batch); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := m.backupRows("")
	if err != nil {
		t.Fatal(err)
	}
	groups := groupBackups(rows)
	if len(groups) != 2 {
		t.Fatal(groups)
	}
	for _, g := range groups {
		if g.name != "app.example.org" || g.kind == "HTTP" && len(g.versions) != 3 || g.kind == "TCP" && len(g.versions) != 1 {
			t.Fatal(g)
		}
	}
	text := backupOutput(t, m, "", "1\nq\nq\n")
	for _, want := range []string{"2 个对象 · 3 份备份", "HTTP", "TCP", "历史版本", "备份大小"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q: %s", want, text)
		}
	}
	if strings.Contains(text, "备份详情") || strings.Count(text, "备份文件列表") != 2 {
		t.Fatal(text)
	}
}

func TestBackupVersionSelection(t *testing.T) {
	m := fixture(t)
	f, err := read(m.main)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"events { worker_connections 500; }", "events { worker_connections 900; }"} {
		f.Text = text
		if err = m.backup([]change{f.set("events {}")}); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := m.history()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := loadBatch(entries[1].Path)
	if err != nil {
		t.Fatal(err)
	}
	text := backupOutput(t, m, "", "1\n2\ny\n\nq\nq\n")
	got, err := read(m.main)
	if err != nil || got.Text != saved[0].Before.Text || !strings.Contains(text, entries[1].Path) {
		t.Fatal(err, text)
	}
}
