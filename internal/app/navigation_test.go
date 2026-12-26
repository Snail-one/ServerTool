package app

import (
	"errors"
	"os"
	"strings"
	"testing"

	"snail_tool/internal/configuration"
	"snail_tool/internal/development"
	"snail_tool/internal/network"
	"snail_tool/internal/tools"
	"snail_tool/internal/ui"
)

func TestModuleMenus(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("PATH", t.TempDir())
	for _, tt := range []struct {
		name, answers string
		run           func(*ui.UI) error
		want, absent  []string
	}{
		{"configuration", "q\n", configuration.Run, []string{"终端环境", "1   Bash 配置", "2   Bash 自动补全", "3   Vim 配置", "4   tmux 配置", "网络环境", "5   HTTP/HTTPS 代理", "m   升级配置标记"}, []string{"Swap 管理", "SSH 公钥"}},
		{"tools", "3\nq\nq\n", func(v *ui.UI) error { return tools.Run(v, nil) }, []string{"软件管理", "1   常用命令行工具", "2   软件包自动更新", "系统管理", "3   Swap 管理", "4   UPS（NUT）", "系统工具  ›  Swap 管理", "软件管理"}, []string{"WireGuard", "Go 语言环境", "配置管理  ›  Swap 管理"}},
		{"development", "1\nq\n2\n3\nq\nq\nq\n", development.Run, []string{"开发环境", "语言环境", "1   Go 语言环境", "2   Node.js 环境", "3   C/C++ 编译工具", "4   汇编开发工具", "远程开发", "5   彻底删除 VS Code Server", "开发环境  ›  Go 语言环境", "安装与更新", "3   更新当前次版本", "已安装版本管理", "4   切换当前版本", "5   修复命令软链接", "6   配置 Go 工具 PATH", "维护与卸载", "7   清理 Go 安装残留", "8   重新安装当前 Go", "9   卸载 Go 版本", "开发环境  ›  Node.js 环境", "安装最新 LTS", "安装指定版本"}, []string{"系统工具", "Swap 管理"}},
		{"network", "1\nq\nq\n", network.Run, []string{"隧道与 VPN", "1   WireGuard", "抓包分析", "2   tcpdump", "3   TShark", "流量监控", "4   vnStat", "网络管理  ›  WireGuard", "返回网络管理", "1   WireGuard"}, []string{"Swap 管理", "vnStat 流量统计"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input, err := os.CreateTemp(t.TempDir(), "input")
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close()
			if _, err = input.WriteString(tt.answers + "parent-next\n"); err != nil {
				t.Fatal(err)
			}
			if _, err = input.Seek(0, 0); err != nil {
				t.Fatal(err)
			}
			prev := os.Stdin
			os.Stdin = input
			v := ui.New()
			os.Stdin = prev
			output := captureStdout(t, func() { err = tt.run(v) })
			if !errors.Is(err, ui.ErrReturnToMenu) {
				t.Fatal(err)
			}
			if next, e := v.ReadLine(); e != nil || next != "parent-next" {
				t.Fatalf("unexpected parent input %q: %v", next, e)
			}
			rest := output
			for _, label := range tt.want {
				_, after, ok := strings.Cut(rest, label)
				if !ok {
					t.Fatalf("缺少菜单项 %q 或顺序错误：\n%s", label, output)
				}
				rest = after
			}
			for _, label := range tt.absent {
				if strings.Contains(output, label) {
					t.Fatalf("多余菜单项 %q", label)
				}
			}
		})
	}
}
