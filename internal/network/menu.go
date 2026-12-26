package network

import (
	"snail_tool/internal/network/wireguard"
	"snail_tool/internal/ui"
)

func Run(view *ui.UI) error {
	invalidChoice := false
	for {
		ui.StartPage("网络管理")
		ui.MenuSection("网络工具")
		ui.MenuOptionStatusHint("1", "WireGuard", wireguard.Badge(), "管理接口、对端与工具")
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
		switch choice {
		case "1":
			ui.RunAction(view, "WireGuard 管理失败，已返回网络管理", func() error { return wireguard.Run(view) })
		default:
			invalidChoice = true
		}
	}
}
