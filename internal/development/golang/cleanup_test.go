package golang

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

func TestCleanupEnvironmentPreservesVersionsAndUnrelatedConfiguration(t *testing.T) {
	root, current, binDir := commandLinkTestInstall(t)
	if err := ensureGoCommandLinks(binDir, current); err != nil {
		t.Fatal(err)
	}
	account := &system.Account{Home: t.TempDir()}
	bashrc := filepath.Join(account.Home, ".bashrc")
	const manual = "export CUSTOM=keep\n"
	if err := os.WriteFile(bashrc, []byte(manual), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writeManagedPath(bashrc); err != nil {
		t.Fatal(err)
	}
	if err := cleanupEnvironment(account, binDir, current); err != nil {
		t.Fatal(err)
	}
	if content := storage.ReadFileString(bashrc); strings.Contains(content, pathBegin) || !strings.Contains(content, manual) {
		t.Fatalf("unrelated shell configuration changed: %s", content)
	}
	for _, name := range []string{"go", "gofmt"} {
		if _, err := os.Lstat(filepath.Join(binDir, name)); !os.IsNotExist(err) {
			t.Fatalf("managed command link remains: %s %v", name, err)
		}
	}
	if !isManagedVersion(filepath.Join(root, "go1.24.1")) {
		t.Fatal("configuration cleanup must preserve installed Go versions")
	}
	if err := cleanupEnvironment(account, binDir, current); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateGoPathAndOptionalTools(t *testing.T) {
	account := &system.Account{Home: t.TempDir(), UID: os.Getuid(), GID: os.Getgid()}
	path := filepath.Join(account.Home, ".bashrc")
	if changed, err := cleanupManagedPath(path); err != nil || changed {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("created shell file")
	}
	manual := "export KEEP=1\n" + pathBody + "\n"
	for _, marker := range []storage.BlockMarker{pathMarkers, storage.CommentMarker("#", "GO ENVIRONMENT")} {
		if err := os.WriteFile(path, []byte(manual+storage.FormatManagedBlock(marker.Begin, pathBody, marker.End)), 0644); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := setToolsPath(account, true); err != nil {
				t.Fatal(err)
			}
		}
		if changed, err := cleanupManagedPath(path); err != nil || !changed {
			t.Fatal(changed, err)
		}
		got := readFile(t, path)
		if strings.Count(got, toolsMarker.Begin) != 1 || !strings.Contains(got, manual) || strings.Count(got, pathBody) != 1 {
			t.Fatal(got)
		}
		if err := cleanupEnvironment(account, t.TempDir(), t.TempDir()); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, path); got != manual {
			t.Fatalf("manual lines lost %q", got)
		}
	}
	edited := storage.FormatManagedBlock(pathBegin, pathBody+"\nexport CUSTOM=1", pathEnd)
	if err := os.WriteFile(path, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	if changed, err := cleanupManagedPath(path); changed || err == nil || readFile(t, path) != edited {
		t.Fatal("custom block should be preserved")
	}
}

func TestToolsPathInBash(t *testing.T) {
	account := &system.Account{Home: t.TempDir(), UID: os.Getuid(), GID: os.Getgid()}
	for range 2 {
		if err := setToolsPath(account, true); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", "--norc", "--noprofile", "-c", `source ~/.bashrc && source ~/.bashrc && printf %s "$PATH"`)
	cmd.Env = []string{"HOME=" + account.Home, "PATH=/usr/bin:/bin"}
	if got, err := cmd.CombinedOutput(); err != nil || string(got) != "/usr/bin:/bin:"+account.Home+"/go/bin" {
		t.Fatalf("%s %v", got, err)
	}
	path := filepath.Join(account.Home, ".bashrc")
	custom := storage.FormatManagedBlock(toolsMarker.Begin, "export CUSTOM=1", toolsMarker.End)
	if err := os.WriteFile(path, []byte(custom), 0600); err != nil {
		t.Fatal(err)
	}
	if err := setToolsPath(account, true); err == nil || readFile(t, path) != custom {
		t.Fatal("modified custom block")
	}
}

func TestToolsPathRequiresOptIn(t *testing.T) {
	account := &system.Account{Home: t.TempDir(), UID: os.Getuid(), GID: os.Getgid()}
	path := filepath.Join(account.Home, ".bashrc")
	if err := promptToolsPath(navigationUI(t, "\n"), account); err != ui.ErrCancelAction {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("default created .bashrc")
	}
	const manual = "export KEEP=1\n"
	if err := os.WriteFile(path, []byte(manual), 0600); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{true, false} {
		if err := promptToolsPath(navigationUI(t, "y\n"), account); err != nil {
			t.Fatal(err)
		}
		got := readFile(t, path)
		if toolsMarker.Present(got) != enabled || !strings.Contains(got, manual) {
			t.Fatal(got)
		}
	}
}
