package development

import (
	"fmt"
	"strings"

	"snail_tool/internal/development/assemblytools"
	"snail_tool/internal/development/buildtools"
	"snail_tool/internal/development/golang"
	"snail_tool/internal/development/nodejs"
	"snail_tool/internal/development/vscodeserver"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

func Run(view *ui.UI) error {
	buildTools := buildtools.NewInventory()
	assemblyTools := assemblytools.NewInventory()
	invalidChoice := false
	for !view.InputEnded() {
		ui.StartPage("开发环境")
		ui.MenuSection("语言环境")
		ui.MenuOptionStatusHint("1", "Go 语言环境", golang.Badge(), "安装、切换、修复和卸载 Go")
		ui.MenuOptionStatusHint("2", "Node.js 环境", nodejs.Badge(), "安装、更新、切换和卸载 Node.js")
		ui.MenuOptionStatusHint("3", "C/C++ 编译工具", buildTools.Badge(), "gcc / g++ / make · C/C++ 编译工具")
		ui.MenuOptionStatusHint("4", "汇编开发工具", assemblyTools.SummaryBadge(), "NASM、GNU Binutils、GDB、交叉工具链与 QEMU")
		fmt.Println()
		ui.MenuSection("远程开发")
		ui.MenuOptionHint("5", "彻底删除 VS Code Server", "删除当前配置用户的 Remote-SSH 服务端及其数据")
		ui.MenuExit("0/q", "返回主菜单")
		if invalidChoice {
			ui.InvalidChoice()
			invalidChoice = false
		}
		choice, err := view.AskRequired("请选择：")
		if err != nil {
			return err
		}
		if ui.IsReturnChoice(choice) {
			return ui.ErrReturnToMenu
		}
		switch strings.ToLower(strings.TrimSpace(choice)) {
		case "1":
			ui.RunAction(view, "Go 语言环境管理失败，已返回开发环境", func() error {
				return golang.Run(view)
			})
		case "2":
			ui.RunAction(view, "Node.js 环境管理失败，已返回开发环境", func() error { return nodejs.Run(view) })
		case "3":
			ui.RunAction(view, "C/C++ 编译工具管理失败，已返回开发环境", func() error {
				return buildTools.Run(view)
			})
		case "4":
			ui.RunAction(view, "汇编开发工具管理失败，已返回开发环境", func() error {
				return assemblytools.RunInventory(view, assemblyTools)
			})
		case "5":
			ui.RunAction(view, "VS Code Server 卸载失败，已返回开发环境", func() error {
				account, err := system.CurrentTargetUser()
				if err != nil {
					return err
				}
				return vscodeserver.Run(view, account)
			})
		default:
			invalidChoice = true
		}
	}
	return ui.ErrReturnToMenu
}
