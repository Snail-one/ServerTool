package vim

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

func TestReplaceVimConfigPreservesManualConfigAndIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".vimrc")
	manual := "set number\ncolorscheme desert\n"
	if err := os.WriteFile(path, []byte(manual), 0600); err != nil {
		t.Fatal(err)
	}

	if err := replaceVimConfig(path); err != nil {
		t.Fatal(err)
	}
	first := readTestVimFile(t, path)
	wantBlock := storage.FormatManagedBlock(vimrcBegin, vimrcContent, vimrcEnd)
	if !strings.HasPrefix(first, manual) {
		t.Fatalf("manual Vim configuration was changed:\n%s", first)
	}
	if !strings.Contains(first, wantBlock) {
		t.Fatalf("managed Vim block was not written:\n%s", first)
	}
	if strings.Count(first, vimrcBegin) != 1 || strings.Count(first, vimrcEnd) != 1 {
		t.Fatalf("managed Vim markers were duplicated:\n%s", first)
	}
	if info, err := os.Stat(path); err != nil {
		t.Fatal(err)
	} else if info.Mode().Perm() != 0600 {
		t.Fatalf("file mode = %o, want 600", info.Mode().Perm())
	}

	if err := replaceVimConfig(path); err != nil {
		t.Fatal(err)
	}
	if second := readTestVimFile(t, path); second != first {
		t.Fatalf("second write changed Vim configuration:\nfirst:\n%s\nsecond:\n%s", first, second)
	}
}

func TestReplaceVimConfigMigratesLegacyWholeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".vimrc")
	if err := os.WriteFile(path, []byte(legacyVimrcContent), 0644); err != nil {
		t.Fatal(err)
	}

	if err := replaceVimConfig(path); err != nil {
		t.Fatal(err)
	}
	got := readTestVimFile(t, path)
	want := storage.FormatManagedBlock(vimrcBegin, vimrcContent, vimrcEnd)
	if got != want {
		t.Fatalf("legacy Vim configuration was not migrated:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestIsManagedVimConfigContentAllowsManualConfigOutsideBlock(t *testing.T) {
	content := "set number\n\n" + storage.FormatManagedBlock(vimrcBegin, vimrcContent, vimrcEnd)
	if !IsManagedVimConfigContent(content) {
		t.Fatal("managed Vim block with surrounding manual config was not detected")
	}

	modified := strings.Replace(content, "set mouse=", "set mouse=a", 1)
	if IsManagedVimConfigContent(modified) {
		t.Fatal("modified managed Vim block should not be reported as configured")
	}
}

func TestRunCancelsWithoutInstallingOrWriting(t *testing.T) {
	restoreVimRunDependencies(t)
	home := t.TempDir()
	account := &system.Account{Name: "tester", Home: home, UID: os.Getuid(), GID: os.Getgid()}
	targetUser = func() (*system.Account, error) { return account, nil }
	commandExists = func(name string) bool { return name == "apt" }
	commandRun = func(string, ...string) error {
		t.Fatal("cancelled Vim configuration must not install packages")
		return nil
	}

	if err := Run(newUIWithInput(t, "n\n")); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("Run() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".vimrc")); !os.IsNotExist(err) {
		t.Fatalf("cancelled configuration wrote .vimrc: %v", err)
	}
}

func TestRunRequiresConfirmationBeforeWriting(t *testing.T) {
	restoreVimRunDependencies(t)
	home := t.TempDir()
	account := &system.Account{Name: "tester", Home: home, UID: os.Getuid(), GID: os.Getgid()}
	targetUser = func() (*system.Account, error) { return account, nil }
	commandExists = func(name string) bool { return name == "vim" }
	commandRun = func(string, ...string) error {
		t.Fatal("installed vim should not run package commands")
		return nil
	}

	path := filepath.Join(home, ".vimrc")
	const manual = "set number\n"
	if err := os.WriteFile(path, []byte(manual), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Run(newUIWithInput(t, "n\n")); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("Run() cancel error = %v", err)
	}
	if got := readTestVimFile(t, path); got != manual {
		t.Fatalf("cancelled configuration changed file:\n%s", got)
	}

	if err := Run(newUIWithInput(t, "y\n")); err != nil {
		t.Fatalf("Run() confirm error = %v", err)
	}
	content := readTestVimFile(t, path)
	if !strings.HasPrefix(content, manual) || !IsVimConfigured(account) {
		t.Fatalf("confirmed configuration missing or manual content changed:\n%s", content)
	}
}

func restoreVimRunDependencies(t *testing.T) {
	t.Helper()
	previousTargetUser, previousExists, previousRun := targetUser, commandExists, commandRun
	t.Cleanup(func() {
		targetUser, commandExists, commandRun = previousTargetUser, previousExists, previousRun
	})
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

func readTestVimFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}
