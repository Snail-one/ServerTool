package development

import (
	"strings"

	"snail_tool/internal/tools/golang"
	"snail_tool/internal/ui"
)

func Run(view *ui.UI) error {
	invalidChoice := false
	for !view.InputEnded() {
		ui.StartPage("开发环境")
		ui.MenuSection("开发工具")
		ui.MenuOptionStatusHint("1", "Go 语言环境", golang.Badge(), "安装、切换、修复和卸载 Go")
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
		default:
			invalidChoice = true
		}
	}
	return ui.ErrReturnToMenu
}
