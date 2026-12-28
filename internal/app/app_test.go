package app

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/app/startup"
	"snail_tool/internal/app/status"
	"snail_tool/internal/ui"
	"snail_tool/internal/version"
)

func TestShowMenuIncludesVersionAndStatus(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	previousVersion := version.Version
	version.Version = "v9.8.7"
	t.Cleanup(func() { version.Version = previousVersion })

	output := captureStdout(t, func() {
		showMenu(status.Status{
			Runtime:     "未安装",
			GoVersion:   "go1.25.1",
			NodeVersion: "v22.14.0",
			Configured:  2,
			ConfigTotal: 3,
			UPS:         true,
		})
	})

	for _, expected := range []string{
		"ServerTool",
		"[版本 v9.8.7]",
		"常用",
		"系统管理",
		"开发工具",
		"应用服务",
		"[容器未安装] [Nginx ",
		"1   防火墙管理",
		"2   SSH 管理",
		"3   应用服务",
		"4   配置管理",
		"5   系统工具",
		"6   网络管理",
		"[已安装 go1.25.1]", "[Node.js v22.14.0]",
		"7   开发环境",
		"c   清理配置",
		"0/q 退出",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("菜单输出缺少 %q：\n%s", expected, output)
		}
	}
	if strings.Contains(output, "\033[") {
		t.Fatalf("NO_COLOR 模式不应包含 ANSI 转义序列：%q", output)
	}
	commonIndex := strings.Index(output, "常用\n\n  1   防火墙管理\n")
	appIndex := strings.Index(output, "3   应用服务")
	systemIndex := strings.Index(output, "系统管理\n\n  4   配置管理\n  5   系统工具\n  6   网络管理")
	if commonIndex < 0 || appIndex < 0 || systemIndex < 0 || !(commonIndex < appIndex && appIndex < systemIndex) ||
		!strings.Contains(output, "开发工具\n\n  7   开发环境") ||
		!strings.Contains(output, "快捷操作\n\n  c   清理配置") {
		t.Fatalf("主菜单分类标题与分组显示异常：\n%s", output)
	}
	if strings.Contains(output, "-- ") {
		t.Fatalf("主菜单不应显示 -- 说明：\n%s", output)
	}
	if toolbox := strings.Index(output, "5   系统工具"); toolbox < 0 {
		t.Fatalf("系统工具应在第 5 项：\n%s", output)
	} else if cleanup := strings.Index(output, "c   清理配置"); cleanup < 0 || cleanup < toolbox {
		t.Fatalf("清理配置应在系统工具之后：\n%s", output)
	}
	for _, removed := range []string{"通用配置", "6   WireGuard"} {
		if strings.Contains(output, removed) {
			t.Fatalf("主菜单不应保留独立的%s入口：\n%s", removed, output)
		}
	}
	badgeColumn := -1
	for _, line := range strings.Split(output, "\n") {
		for _, label := range []string{"1   防火墙管理", "4   配置管理", "5   系统工具", "6   网络管理"} {
			if strings.Contains(line, label) && strings.Contains(line, "[") {
				t.Fatalf("主菜单 %s 不应显示状态徽标：%q", label, line)
			}
		}
		if !isMainStatusRow(line) {
			continue
		}
		badge := strings.Index(line, "[")
		if badge < 0 {
			t.Fatalf("主菜单状态徽标缺失：%q", line)
		}
		column := testDisplayWidth(line[:badge])
		if badgeColumn < 0 {
			badgeColumn = column
		} else if column != badgeColumn {
			t.Fatalf("主菜单状态徽标未对齐：\n%s", output)
		}
	}
}

func TestApplicationServicesBadgeLabelsEachService(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if got := applicationServicesBadge(status.Status{Runtime: "Docker"}); !strings.HasPrefix(got, "[Docker] [Nginx ") {
		t.Fatalf("runtime status = %q", got)
	}
	if got := applicationServicesBadge(status.Status{}); !strings.HasPrefix(got, "[容器未安装] [Nginx ") {
		t.Fatalf("missing runtime status = %q", got)
	}
}

func TestApplicationServicesMenuCategories(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("PATH", t.TempDir())
	answers := filepath.Join(t.TempDir(), "answers")
	if err := os.WriteFile(answers, []byte("q\n"), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(answers)
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdin
	os.Stdin = file
	view := ui.New()
	os.Stdin = previous
	defer file.Close()

	app := &App{ui: view}
	var runErr error
	output := captureStdout(t, func() {
		runErr = app.runApplicationServices(&status.Status{Runtime: "Docker"})
	})
	if runErr != ui.ErrReturnToMenu {
		t.Fatalf("runApplicationServices() = %v, want ErrReturnToMenu", runErr)
	}
	web := strings.Index(output, "Web 服务\n\n  1   Nginx")
	container := strings.Index(output, "容器服务\n\n  2   Containers")
	if web < 0 || container < 0 || web > container || strings.Contains(output, "选择管理对象") {
		t.Fatalf("应用服务菜单分类异常：\n%s", output)
	}
	if !strings.Contains(output, "[Docker]") || !strings.Contains(output, "管理站点、证书、日志与 stream 转发") || !strings.Contains(output, "管理容器、Compose 与运行时配置") {
		t.Fatalf("应用服务菜单缺少状态或说明：\n%s", output)
	}
}

func TestRunExitsGracefullyOnCtrlC(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("PATH", t.TempDir())
	answer := filepath.Join(t.TempDir(), "answers")
	if err := os.WriteFile(answer, []byte("\x03\nnext\n"), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(answer)
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdin
	os.Stdin = file
	view := ui.New()
	os.Stdin = previous
	defer file.Close()

	app := &App{ui: view, startup: startup.New("test")}
	var runErr error
	output := captureStdout(t, func() { runErr = app.Run() })
	if runErr != nil || !view.InputEnded() {
		t.Fatalf("Run() = %v, ended=%v", runErr, view.InputEnded())
	}
	if !strings.Contains(output, "已退出") || strings.Contains(output, "错误") {
		t.Fatalf("Ctrl+C should exit gracefully:\n%s", output)
	}
}

func isMainStatusRow(line string) bool {
	for _, label := range []string{"2   SSH 管理", "3   应用服务", "7   开发环境"} {
		if strings.Contains(line, label) {
			return true
		}
	}
	return false
}

func testDisplayWidth(text string) int {
	width := 0
	for _, current := range text {
		if current >= 0x2e80 {
			width += 2
		} else {
			width++
		}
	}
	return width
}

func captureStdout(t *testing.T, run func()) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = writer
	defer func() { os.Stdout = previous }()
	run()
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	return string(data)
}
