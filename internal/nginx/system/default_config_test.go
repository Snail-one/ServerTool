package system

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const defaultSiteConfig = `server {
    listen 80 default_server;
    listen [::]:80 default_server;
    server_name _;
}
`

func fixtureDefaultSymlink(t *testing.T, m manager) (string, string) {
	t.Helper()
	available := filepath.Join(m.root(), "sites-available")
	enabled := filepath.Join(m.root(), "sites-enabled")
	if err := os.MkdirAll(available, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(enabled, 0755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(available, "default")
	if err := os.WriteFile(target, []byte(defaultSiteConfig), 0644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(enabled, "default")
	if err := os.Symlink("../sites-available/default", link); err != nil {
		t.Fatal(err)
	}
	return link, target
}

func TestCreatingFallbackDisablesSymlinkDefault(t *testing.T) {
	m := fixture(t)
	link, target := fixtureDefaultSymlink(t, m)
	output := captureSitesOutput(t, m, "d\ny\n\nq\n")
	for _, want := range []string{"╭─ 配置变更", "│ 文件：" + m.fallbackPath(), "│ 操作：新增配置", "╭─ 检测到默认监听冲突", "│ 停用配置：", "仅移除启用软链接", target} {
		if !strings.Contains(output, want) {
			t.Fatalf("output missing %q:\n%s", want, output)
		}
	}
	fallback, err := read(m.fallbackPath())
	if err != nil || fallback.Text != fallbackConfig {
		t.Fatal("fallback not created", err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("enabled symlink still exists: %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != defaultSiteConfig {
		t.Fatal("symlink target was modified or removed", err)
	}
}

func TestFallbackConflictDisableRollback(t *testing.T) {
	m := fixture(t)
	link, target := fixtureDefaultSymlink(t, m)
	m.check = func() error { return os.ErrInvalid }
	captureSitesOutput(t, m, "d\ny\n\nq\n")
	if _, err := os.Lstat(m.fallbackPath()); !os.IsNotExist(err) {
		t.Fatalf("fallback was not rolled back: %v", err)
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("enabled symlink was not restored: %v", err)
	}
	got, err := os.Readlink(link)
	if err != nil || got != "../sites-available/default" {
		t.Fatalf("symlink target changed: %q %v", got, err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != defaultSiteConfig {
		t.Fatal("symlink target changed", err)
	}
}

func TestFallbackConflictCancelKeepsDefault(t *testing.T) {
	m := fixture(t)
	link, target := fixtureDefaultSymlink(t, m)
	captureSitesOutput(t, m, "d\nn\nq\n")
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("cancelled action removed symlink: %v", err)
	}
	if _, err := os.Lstat(m.fallbackPath()); !os.IsNotExist(err) {
		t.Fatalf("cancelled action created fallback: %v", err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != defaultSiteConfig {
		t.Fatal("cancelled action changed target", err)
	}
}

func TestCreatingFallbackDisablesRegularDefault(t *testing.T) {
	m := fixture(t)
	confDir := filepath.Join(m.root(), "conf.d")
	if err := os.MkdirAll(confDir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(confDir, "default.conf")
	if err := os.WriteFile(path, []byte(defaultSiteConfig), 0644); err != nil {
		t.Fatal(err)
	}
	output := captureSitesOutput(t, m, "d\ny\n\nq\n")
	if !strings.Contains(output, "移出启用目录") {
		t.Fatalf("output missing move notice:\n%s", output)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("conflicting config still active: %v", err)
	}
	disabled := filepath.Join(m.dir("disabled"), "conf.d", "default.conf")
	data, err := os.ReadFile(disabled)
	if err != nil || string(data) != defaultSiteConfig {
		t.Fatal("disabled config not preserved", err)
	}
	fallback, err := read(m.fallbackPath())
	if err != nil || fallback.Text != fallbackConfig {
		t.Fatal("fallback not created", err)
	}
}

func TestProxyCreationDisablesDefaultConflict(t *testing.T) {
	m := fixture(t)
	link, target := fixtureDefaultSymlink(t, m)
	c := console{manager: m, v: scripted(t, "example.org\n3000\n\n\n\n\ny\n")}
	if err := c.configure(file{}, site{Kind: "proxy"}); err != nil {
		t.Fatal(err)
	}
	files, err := m.list()
	files = m.siteFiles(files)
	if err != nil || len(files) != 1 || !strings.Contains(files[0].Text, "proxy_pass http://127.0.0.1:3000;") {
		t.Fatal("proxy site not saved", err, files)
	}
	if fallback, err := read(m.fallbackPath()); err != nil || fallback.Text != fallbackConfig {
		t.Fatal("fallback not created with site", err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("default symlink still active: %v", err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != defaultSiteConfig {
		t.Fatal("default target file changed", err)
	}
}

func TestHasDefaultServerDirective(t *testing.T) {
	for _, tc := range []struct {
		text string
		want bool
	}{
		{"server { listen 80 default_server; }", true},
		{"server {\n\tlisten [::]:443 ssl default_server;\n}", true},
		{"server { listen 80; }", false},
		{"# listen 80 default_server;", false},
		{"server { listen 80; # default_server\n}", false},
	} {
		if got := hasDefaultServerDirective(tc.text); got != tc.want {
			t.Fatalf("hasDefaultServerDirective(%q) = %v", tc.text, got)
		}
	}
}
