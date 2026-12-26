package system

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/ui"
)

func TestServiceStatusPage(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := fixture(t)
	bin := t.TempDir()
	systemctl := `#!/bin/sh
case "$1" in
is-active)
  [ "$STOPPED" = "1" ] && exit 3
  exit 0
  ;;
is-enabled) echo enabled ;;
--no-pager)
  echo "● nginx.service - status output"
  [ "$STOPPED" = "1" ] && exit 3
  ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte(systemctl), 0755); err != nil {
		t.Fatal(err)
	}
	nginx := "#!/bin/sh\necho \"nginx version: nginx/1.26.3\" >&2\n"
	if err := os.WriteFile(filepath.Join(bin, "nginx"), []byte(nginx), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("STOPPED", "")

	c := console{manager: m, v: scripted(t, "")}
	output := captureSystemTestOutput(t, func() {
		if err := c.serviceStatus(); err != nil {
			t.Fatalf("serviceStatus() error = %v", err)
		}
	})
	for _, want := range []string{"查看状态", "服务状态", "运行状态：运行中", "开机自启：已开启", "服务单元：nginx.service", "systemctl status nginx", "● nginx.service - status output"} {
		if !strings.Contains(output, want) {
			t.Fatalf("status page missing %q:\n%s", want, output)
		}
	}

	t.Setenv("STOPPED", "1")
	output = captureSystemTestOutput(t, func() {
		if err := c.serviceStatus(); err != nil {
			t.Fatalf("stopped serviceStatus() error = %v", err)
		}
	})
	if !strings.Contains(output, "运行状态：已停止") || !strings.Contains(output, "● nginx.service - status output") {
		t.Fatalf("stopped status page output:\n%s", output)
	}
}

func TestServiceMenuReturnsAfterStatus(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := fixture(t)
	bin := t.TempDir()
	systemctl := `#!/bin/sh
case "$1" in
is-active) exit 0 ;;
is-enabled) echo enabled ;;
--no-pager) echo "● nginx.service - status output" ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte(systemctl), 0755); err != nil {
		t.Fatal(err)
	}
	nginx := "#!/bin/sh\necho \"nginx version: nginx/1.26.3\" >&2\n"
	if err := os.WriteFile(filepath.Join(bin, "nginx"), []byte(nginx), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	c := console{manager: m, v: scripted(t, "1\n\nq\n")}
	var runErr error
	output := captureSystemTestOutput(t, func() {
		runErr = c.service()
	})
	if !errors.Is(runErr, ui.ErrReturnToMenu) {
		t.Fatalf("service() error = %v", runErr)
	}
	for _, want := range []string{"查看状态", "systemctl status nginx", "按回车返回服务管理…"} {
		if !strings.Contains(output, want) {
			t.Fatalf("service status flow missing %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "服务操作失败") {
		t.Fatalf("status view should not report operation failure:\n%s", output)
	}
}

func captureSystemTestOutput(t *testing.T, run func()) string {
	t.Helper()
	output, err := os.CreateTemp(t.TempDir(), "system-output")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	previous := os.Stdout
	os.Stdout = output
	run()
	os.Stdout = previous
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
