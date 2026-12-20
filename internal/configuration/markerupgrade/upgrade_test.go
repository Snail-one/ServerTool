package markerupgrade

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"snail_tool/internal/storage"
	"snail_tool/internal/ui"
)

func fixture(t *testing.T) ([]target, string) {
	t.Helper()
	root := t.TempDir()
	files := targets("/home/test")
	for i := range files {
		files[i].path = filepath.Join(root, files[i].path)
	}
	return files, root
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0640); err != nil {
		t.Fatal(err)
	}
}

func input(t *testing.T, s string) *ui.UI {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	if _, err := w.WriteString(s); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	old := os.Stdin
	os.Stdin = r
	view := ui.New()
	os.Stdin = old
	return view
}

func block(name string) string {
	return "  # ===== BEGIN SNAIL " + name + " =====\r\n  keep=secret-value\r\n  # ===== END SNAIL " + name + " =====\r\n"
}

func TestUpgradeAllTargets(t *testing.T) {
	files, root := fixture(t)
	names := [][][2]string{
		{{"BASH ALIASES", "BASH CONFIG"}, {"GO ENVIRONMENT", "GO CONFIG"}, {"PROXY CONFIG", "PROXY CONFIG"}, {"COMMAND", "COMMAND"}},
		{{"SSH AUTHORIZED KEYS", "SSH AUTHORIZED KEYS CONFIG"}},
		{{"SSH INCLUDE", "SSH INCLUDE CONFIG"}},
		{{"TOOL SERVERTOOL SSHD CONFIG", "SSHD CONFIG"}},
		{{"FIREWALL RULES", "FIREWALL RULES CONFIG"}, {"FORWARD RULES", "FORWARD RULES CONFIG"}, {"DOCKER FORWARD", "DOCKER FORWARD CONFIG"}, {"PORT MAPPINGS", "PORT MAPPINGS CONFIG"}, {"PING", "PING CONFIG"}, {"SSH PORTS", "SSH PORTS"}},
		{{"IP FORWARDING", "IP FORWARDING CONFIG"}},
	}
	expected := map[string]string{}
	stats := map[string]*syscall.Stat_t{}
	for i, file := range files {
		before, after := "# keep\n", "# keep\n"
		for _, pair := range names[i] {
			before += block(pair[0])
			after += block(pair[1])
		}
		if i == 4 {
			before = storage.FormatManagedBlock("# ===== BEGIN SNAIL NFTABLES CONFIG =====", before, "# ===== END SNAIL NFTABLES CONFIG =====")
			after = storage.FormatManagedBlock("# ===== BEGIN SNAIL NFTABLES CONFIG =====", after, "# ===== END SNAIL NFTABLES CONFIG =====")
		}
		expected[file.path] = after + "# no final newline"
		write(t, file.path, before+"# no final newline")
		info, err := os.Stat(file.path)
		if err != nil {
			t.Fatal(err)
		}
		stats[file.path] = info.Sys().(*syscall.Stat_t)
	}
	view := input(t, "yes\nparent\n")
	out, err := os.CreateTemp(t.TempDir(), "output")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	saved := os.Stdout
	os.Stdout = out
	err = run(view, files)
	os.Stdout = saved
	if err != nil {
		t.Fatal(err)
	}
	text := storage.ReadFileString(out.Name())
	if strings.Contains(text, "secret-value") || !strings.Contains(text, "SNAIL BASH ALIASES → SNAIL BASH CONFIG") || !strings.Contains(text, "6 个文件，11 对标记") {
		t.Fatal(text)
	}
	for _, file := range files {
		if storage.ReadFileString(file.path) != expected[file.path] {
			t.Fatalf("unexpected change in %s", file.path)
		}
		info, err := os.Stat(file.path)
		if err != nil {
			t.Fatal(err)
		}
		old, now := stats[file.path], info.Sys().(*syscall.Stat_t)
		if old.Mode != now.Mode || old.Uid != now.Uid || old.Gid != now.Gid {
			t.Fatal("metadata changed", file.path)
		}
	}
	if err := run(view, files); err != nil {
		t.Fatal(err)
	}
	if next, err := view.ReadLine(); err != nil || next != "parent" {
		t.Fatalf("unexpected re-prompt: %q %v", next, err)
	}
	// No snapshots or temporary files should remain anywhere in the test tree.
	if err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if _, ok := expected[path]; !entry.IsDir() && !ok {
			t.Errorf("unexpected file after migration: %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCancelAndInvalidMarkers(t *testing.T) {
	files, _ := fixture(t)
	original := block("BASH ALIASES")
	write(t, files[0].path, original)
	for _, answer := range []string{"q\n", "n\n", "\n", ""} {
		err := run(input(t, answer), files)
		if !errors.Is(err, ui.ErrReturnToMenu) && !errors.Is(err, io.EOF) {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{block("SSH AUTHORIZED KEYS") + block("SSH AUTHORIZED KEYS CONFIG"), "# ===== BEGIN SNAIL SSH AUTHORIZED KEYS =====\n"} {
		write(t, files[1].path, bad)
		if err := run(input(t, "y\n"), files); err == nil {
			t.Fatal("accepted damaged markers")
		}
	}
	if storage.ReadFileString(files[0].path) != original {
		t.Fatal("unexpected side effect")
	}
}

func TestRecheckEntireBatchBeforeWriting(t *testing.T) {
	files, _ := fixture(t)
	original := block("BASH ALIASES")
	write(t, files[0].path, original)
	write(t, files[1].path, block("SSH AUTHORIZED KEYS"))
	pending, err := scan(files)
	if err != nil || len(pending) != 2 {
		t.Fatalf("scan: %v", err)
	}
	write(t, files[1].path, "# changed")
	if err := apply(pending); err == nil {
		t.Fatal("overwrote changed file")
	}
	if storage.ReadFileString(files[0].path) != original || storage.ReadFileString(files[1].path) != "# changed" {
		t.Fatal("stale preview must stop the entire batch before writing")
	}
}

func TestScanRejectsSymlink(t *testing.T) {
	files, _ := fixture(t)
	write(t, files[0].path, block("BASH ALIASES"))
	if err := os.MkdirAll(filepath.Dir(files[2].path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(files[0].path, files[2].path); err != nil {
		t.Fatal(err)
	}
	if _, err := scan(files); err == nil {
		t.Fatal("followed symlink")
	}
}
