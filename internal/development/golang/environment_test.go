package golang

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/storage"
)

func TestOfficialInstallDetectionAndRemoval(t *testing.T) {
	root := filepath.Join(t.TempDir(), "go")
	if officialInstallDetected(root) {
		t.Fatal("empty path should not be detected as an official install")
	}
	goBinary := filepath.Join(root, "bin", "go")
	if err := os.MkdirAll(filepath.Dir(goBinary), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(goBinary, []byte("binary"), 0755); err != nil {
		t.Fatal(err)
	}
	if !officialInstallDetected(root) {
		t.Fatal("expected Go binary to be detected")
	}
	if err := removeOfficialInstall(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("official install directory still exists: %v", err)
	}
}

func TestRemoveOfficialGoEnvFromBashrc(t *testing.T) {
	input := `export EDITOR=vim
export PATH="$PATH:/usr/local/go/bin"
export GOROOT=/usr/local/go
# export PATH="/usr/local/go/bin:$PATH"
alias goversion='/usr/local/go/bin/go version'
export GOPATH="$HOME/go"
export PATH="/opt/go/current/bin:$PATH"
`
	cleaned, changed := removeOfficialGoEnv(input)
	if !changed {
		t.Fatal("expected official Go environment lines to be detected")
	}
	if strings.Contains(cleaned, `PATH="$PATH:/usr/local/go/bin"`) || strings.Contains(cleaned, "GOROOT=/usr/local/go") {
		t.Fatalf("official Go environment remained:\n%s", cleaned)
	}
	for _, wanted := range []string{
		"export EDITOR=vim",
		`# export PATH="/usr/local/go/bin:$PATH"`,
		`alias goversion='/usr/local/go/bin/go version'`,
		`export GOPATH="$HOME/go"`,
		`export PATH="/opt/go/current/bin:$PATH"`,
	} {
		if !strings.Contains(cleaned, wanted) {
			t.Fatalf("unrelated line %q was removed:\n%s", wanted, cleaned)
		}
	}
}

func TestOfficialGoCleanupKeepsOtherPATHEntriesAndCommands(t *testing.T) {
	input := "export PATH=\"/custom/bin:/usr/local/go/bin:$PATH\"\nexport PATH=/usr/local/golang/bin:$PATH\nexport PATH=/usr/local/go/bin:$PATH; echo keep-command\nexport GOROOT=/usr/local/golden\n"
	cleaned, changed := removeOfficialGoEnv(input)
	want := "export PATH=\"/custom/bin:$PATH\"\nexport PATH=/usr/local/golang/bin:$PATH\nexport PATH=/usr/local/go/bin:$PATH; echo keep-command\nexport GOROOT=/usr/local/golden\n"
	if !changed || cleaned != want {
		t.Fatalf("unrelated shell configuration removed: %q", cleaned)
	}
}

func TestManagedPathIsIdempotentAndCleanable(t *testing.T) {
	bashrc := filepath.Join(t.TempDir(), ".bashrc")
	if err := os.WriteFile(bashrc, []byte("export EDITOR=vim\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := writeManagedPath(bashrc); err != nil {
		t.Fatal(err)
	}
	if err := writeManagedPath(bashrc); err != nil {
		t.Fatal(err)
	}
	content := readFile(t, bashrc)
	if strings.Count(content, pathBegin) != 1 || strings.Count(content, pathBody) != 1 {
		t.Fatalf("managed PATH block is not idempotent:\n%s", content)
	}
	if !strings.Contains(content, "export EDITOR=vim") {
		t.Fatalf("unrelated bashrc content was removed:\n%s", content)
	}
	changed, err := cleanupManagedPath(bashrc)
	if err != nil || !changed {
		t.Fatalf("cleanup = %v, %v", changed, err)
	}
	content = readFile(t, bashrc)
	if strings.Contains(content, pathBegin) || strings.Contains(content, pathBody) {
		t.Fatalf("managed PATH block remained:\n%s", content)
	}
	if !strings.Contains(content, "export EDITOR=vim") {
		t.Fatalf("unrelated bashrc content was removed:\n%s", content)
	}
}

func TestLegacyGoEnvironmentMarkers(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".bashrc")
	legacy := "export KEEP=yes\n# ===== BEGIN SNAIL GO ENVIRONMENT =====\n" + pathBody + "\n# ===== END SNAIL GO ENVIRONMENT =====\n"
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writeManagedPath(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Count(string(data), pathBody) != 1 || !strings.Contains(string(data), "BEGIN SNAIL GO CONFIG") || strings.Contains(string(data), "GO ENVIRONMENT") {
		t.Fatalf("migration %s %v", data, err)
	}
}

// Reproduce the shell block written by older installations.
func writeManagedPath(bashrc string) error {
	data, err := os.ReadFile(bashrc)
	if err != nil {
		return err
	}
	content, err := pathMarkers.Remove(string(data))
	if err != nil {
		return err
	}
	block := storage.FormatManagedBlock(pathBegin, pathBody, pathEnd)
	if err := storage.AtomicWriteFile(bashrc, []byte(storage.AppendBlock(content, block)), storage.AtomicWriteOptions{Mode: 0644}); err != nil {
		return err
	}
	return nil
}
