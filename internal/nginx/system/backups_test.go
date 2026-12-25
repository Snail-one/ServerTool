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
	for _, want := range []string{"备份文件列表", "序号", "备份时间", "文件数", "备份对象", "HTTP", "dw.dantapi.top.conf", "a   立即备份"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q: %s", want, text)
		}
	}
	if strings.Contains(text, ".bak.") || strings.Contains(text, "查看并恢复此备份") {
		t.Fatal(text)
	}
	text = backupOutput(t, m, "", "1\n\nq\n")
	if !strings.Contains(text, "备份详情") || !strings.Contains(text, path+".bak.") || !strings.Contains(text, "备份包含的文件") {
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
