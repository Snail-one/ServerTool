package app

import (
	"io"
	"os"
	"strings"
	"testing"

	"snail_tool/internal/app/status"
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
			Configured:  2,
			ConfigTotal: 3,
			UPS:         true,
		})
	})

	for _, expected := range []string{
		"ServerTool",
		"[版本 v9.8.7]",
		"安全防护",
		"系统管理",
		"应用服务",
		"开发工具",
		"容器管理",
		"[未安装]",
		"1   防火墙管理",
		"2   SSH 管理",
		"3   配置管理",
		"4   系统工具",
		"5   网络管理",
		"6   容器管理",
		"7   Nginx",
		"[已安装 go1.25.1]",
		"8   开发环境",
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
	if !strings.Contains(output, "安全防护\n\n  1   防火墙管理\n  2   SSH 管理") ||
		!strings.Contains(output, "系统管理\n\n  3   配置管理\n  4   系统工具\n  5   网络管理") ||
		!strings.Contains(output, "应用服务\n\n  6   容器管理") ||
		!strings.Contains(output, "开发工具\n\n  8   开发环境") ||
		!strings.Contains(output, "]\n\n  c   清理配置") {
		t.Fatalf("主菜单分类标题与分组显示异常：\n%s", output)
	}
	if toolbox := strings.Index(output, "4   系统工具"); toolbox < 0 {
		t.Fatalf("系统工具应在第 4 项：\n%s", output)
	} else if cleanup := strings.Index(output, "c   清理配置"); cleanup < 0 || cleanup < toolbox {
		t.Fatalf("清理配置应在系统工具之后：\n%s", output)
	}
	for _, removed := range []string{"通用配置", "WireGuard"} {
		if strings.Contains(output, removed) {
			t.Fatalf("主菜单不应保留独立的%s入口：\n%s", removed, output)
		}
	}
	badgeColumn := -1
	for _, line := range strings.Split(output, "\n") {
		for _, label := range []string{"1   防火墙管理", "3   配置管理", "4   系统工具", "5   网络管理"} {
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

func isMainStatusRow(line string) bool {
	for _, label := range []string{"2   SSH 管理", "6   容器管理", "7   Nginx", "8   开发环境"} {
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
