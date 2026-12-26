package nodejs

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Run explicitly to smoke-test official archives without touching system paths.
func TestOfficialInstall(t *testing.T) {
	if os.Getenv("SNAIL_TEST_NODEJS_DOWNLOAD") != "1" {
		t.Skip("requires nodejs.org")
	}
	m := manager{t.TempDir() + "/nodejs", t.TempDir()}
	target, err := platform(runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	v, err := resolve(distURL, target, "lts")
	if err != nil {
		t.Fatal(err)
	}
	t.Log(v)
	if err = m.locked(func() error { return m.install(distURL, target, v) }); err != nil {
		t.Fatal(err)
	}
	if got, err := m.active(); err != nil || got != v {
		t.Fatal(got, err)
	}
	for _, name := range commands {
		cmd := exec.Command(filepath.Join(m.bin, name), "--version")
		cmd.Env = []string{"PATH=" + m.bin + ":/usr/bin:/bin", "HOME=" + t.TempDir()}
		cmd.Dir = m.bin
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) == "" {
			t.Fatalf("%s: %v %s", name, err, out)
		}
		t.Log(name, strings.TrimSpace(string(out)))
	}
}
