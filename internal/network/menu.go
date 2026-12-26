package network

import (
	"fmt"

	"snail_tool/internal/network/tcpdump"
	"snail_tool/internal/network/tshark"
	"snail_tool/internal/network/vnstat"
	"snail_tool/internal/network/wireguard"
	"snail_tool/internal/ui"
)

func Run(view *ui.UI) error {
	invalidChoice := false
	for {
		ui.StartPage("网络管理")
		ui.MenuSection("隧道与 VPN")
		ui.MenuOptionStatusHint("1", "WireGuard", wireguard.Badge(), "管理接口、对端与工具")
		fmt.Println()
		ui.MenuSection("抓包分析")
		ui.MenuOptionStatusHint("2", "tcpdump", tcpdump.Badge(), "命令行数据包抓取")
		ui.MenuOptionStatusHint("3", "TShark", tshark.Badge(), "Wireshark 命令行抓包与分析")
		fmt.Println()
		ui.MenuSection("流量监控")
		ui.MenuOptionStatusHint("4", "vnStat", vnstat.Badge(), "网络流量监控")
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
		case "2":
			ui.RunAction(view, "tcpdump 管理失败，已返回网络管理", func() error { return tcpdump.Run(view) })
		case "3":
			ui.RunAction(view, "TShark 管理失败，已返回网络管理", func() error { return tshark.Run(view) })
		case "4":
			ui.RunAction(view, "vnStat 管理失败，已返回网络管理", func() error { return vnstat.Run(view) })
		default:
			invalidChoice = true
		}
	}
}
