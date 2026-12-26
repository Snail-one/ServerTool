package golang

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOfficialInstall(t *testing.T) {
	if os.Getenv("SNAIL_TEST_GO_DOWNLOAD") != "1" {
		t.Skip("requires go.dev")
	}
	root, bin := t.TempDir(), t.TempDir()
	releases, err := fetchReleases()
	if err != nil {
		t.Fatal(err)
	}
	available := availableReleases(releases, runtime.GOARCH)
	if len(available) == 0 {
		t.Fatal("missing official release")
	}
	v := available[0].Version
	file, _ := archiveFor(available[0], runtime.GOARCH)
	if err = downloadAndInstall(file, filepath.Join(root, v)); err != nil {
		t.Fatal(err)
	}
	if err = enableVersion(root, bin, v); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(bin, "go"), "version")
	cmd.Env = []string{"HOME=" + root, "GOTOOLCHAIN=local"}
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), v) {
		t.Fatalf("go version: %s %v", out, err)
	}
	t.Log(string(out))
	if err = exec.Command(filepath.Join(bin, "gofmt")).Run(); err != nil {
		t.Fatal(err)
	}
}
