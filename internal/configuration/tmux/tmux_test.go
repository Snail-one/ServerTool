package tmux

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

func TestCleanupRemovesManagedTmuxSettingsAndPreservesManualOnes(t *testing.T) {
	account := &system.Account{Home: t.TempDir(), UID: os.Getuid(), GID: os.Getgid()}
	path := filepath.Join(account.Home, ".tmux.conf")
	const manual = "set -g mouse on\n"
	if err := os.WriteFile(path, []byte(manual), 0600); err != nil {
		t.Fatal(err)
	}
	if err := configureTmux(account); err != nil {
		t.Fatal(err)
	}
	if err := Cleanup(account); err != nil {
		t.Fatal(err)
	}
	if content := storage.ReadFileString(path); content != manual || IsTmuxConfigured(account) {
		t.Fatalf("manual tmux settings changed: %q", content)
	}
	if err := Cleanup(account); err != nil {
		t.Fatal(err)
	}
}

func TestRunRequiresConfirmationBeforeWriting(t *testing.T) {
	previousTargetUser := targetUser
	t.Cleanup(func() { targetUser = previousTargetUser })
	home := t.TempDir()
	account := &system.Account{Name: "tester", Home: home, UID: os.Getuid(), GID: os.Getgid()}
	targetUser = func() (*system.Account, error) { return account, nil }

	path := filepath.Join(home, ".tmux.conf")
	const manual = "set -g mouse on\n"
	if err := os.WriteFile(path, []byte(manual), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Run(newUIWithInput(t, "n\n")); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("Run() cancel error = %v", err)
	}
	if got := storage.ReadFileString(path); got != manual {
		t.Fatalf("cancelled configuration changed file:\n%s", got)
	}

	if err := Run(newUIWithInput(t, "y\n")); err != nil {
		t.Fatalf("Run() confirm error = %v", err)
	}
	content := storage.ReadFileString(path)
	if !strings.HasPrefix(content, manual) || !IsTmuxConfigured(account) {
		t.Fatalf("confirmed configuration missing or manual content changed:\n%s", content)
	}
}

func newUIWithInput(t *testing.T, input string) *ui.UI {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.WriteString(input); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	previousStdin := os.Stdin
	os.Stdin = reader
	view := ui.New()
	os.Stdin = previousStdin
	t.Cleanup(func() { _ = reader.Close() })
	return view
}

func TestConfigureTmuxPreservesManualConfigAndIsIdempotent(t *testing.T) {
	manual := "set -g mouse on\nset -g prefix C-a\n"
	for _, existing := range []string{
		manual,
		manual + "\n" + storage.FormatManagedBlock(tmuxBegin, "set -g status off", tmuxEnd),
	} {
		account := &system.Account{Home: t.TempDir(), UID: os.Getuid(), GID: os.Getgid()}
		path := filepath.Join(account.Home, ".tmux.conf")
		if err := os.WriteFile(path, []byte(existing), 0600); err != nil {
			t.Fatal(err)
		}
		if err := configureTmux(account); err != nil {
			t.Fatal(err)
		}
		first := storage.ReadFileString(path)
		if !strings.HasPrefix(first, manual) || !IsTmuxConfigured(account) {
			t.Fatalf("manual configuration or current template missing:\n%s", first)
		}
		if strings.Contains(first, "set -g status off") || strings.Count(first, tmuxBegin) != 1 || strings.Count(first, tmuxEnd) != 1 {
			t.Fatalf("managed block was not replaced exactly once:\n%s", first)
		}
		if info, err := os.Stat(path); err != nil {
			t.Fatal(err)
		} else if info.Mode().Perm() != 0600 {
			t.Fatalf("file mode = %o, want 600", info.Mode().Perm())
		}
		if err := configureTmux(account); err != nil {
			t.Fatal(err)
		}
		if second := storage.ReadFileString(path); second != first {
			t.Fatalf("repeated configuration changed the file:\n%s", second)
		}
	}
}

func TestConfigureTmuxCreatesFileAndDetectsModifiedConfiguration(t *testing.T) {
	account := &system.Account{Home: t.TempDir(), UID: os.Getuid(), GID: os.Getgid()}
	if IsTmuxConfigured(account) {
		t.Fatal("missing file was reported as configured")
	}
	if err := configureTmux(account); err != nil {
		t.Fatal(err)
	}
	if !IsTmuxConfigured(account) {
		t.Fatal("new configuration was not detected")
	}
	path := filepath.Join(account.Home, ".tmux.conf")
	modified := strings.Replace(storage.ReadFileString(path), "status-position bottom", "status-position top", 1)
	if err := os.WriteFile(path, []byte(modified), 0644); err != nil {
		t.Fatal(err)
	}
	if IsTmuxConfigured(account) {
		t.Fatal("modified configuration was reported as configured")
	}
}
