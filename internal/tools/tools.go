package tools

import (
	"fmt"
	"os"
	"strings"

	"snail_tool/internal/app/startup"
	"snail_tool/internal/system"
	"snail_tool/internal/tools/commands"
	"snail_tool/internal/tools/startupinfo"
	"snail_tool/internal/tools/swap"
	"snail_tool/internal/tools/unattended"
	"snail_tool/internal/tools/ups"
	"snail_tool/internal/ui"
)

// Run displays system tools.
func Run(view *ui.UI, report *startup.Report) error {
	inventory := commands.NewInventory()
	distribution := distributionName()
	for {
		ui.ClearScreen()
		ui.MenuTitle("系统工具")
		packageManager := inventory.PackageManagerName()
		if packageManager == "" {
			packageManager = "未识别"
		}
		installed, total, detectionErr := inventory.InstalledCount()
		toolStatus := ui.SoftwareBadge(fmt.Sprintf("已安装 %d/%d", installed, total), installed > 0)
		if detectionErr != nil {
			toolStatus = ui.SoftwareBadge("检测失败", false)
		}
		updates, updatesActive := unattended.StatusField()
		upsBadge := ui.ConfiguredBadge(ups.IsUPSConfigured())
		ui.PrintInfoCard("当前系统",
			ui.CardField{Label: "发行版", Value: distribution},
			ui.CardField{Label: "包管理器", Value: packageManager},
		)
		fmt.Println()
		ui.MenuSection("软件管理")
		ui.MenuOptionStatus("1", "常用命令行工具", toolStatus)
		ui.MenuOptionStatus("2", unattended.Title, ui.SoftwareBadge(updates.Value, updatesActive))
		fmt.Println()
		ui.MenuSection("系统管理")
		ui.MenuOptionStatus("3", "Swap 管理", swap.StatusBadge())
		ui.MenuOptionStatus("4", "UPS（NUT）", upsBadge)
		fmt.Println()
		ui.MenuSection("快捷操作")
		ui.MenuShortcutHint("v", "查看本次启动信息", "")
		ui.MenuExit("0/q", "返回")

		choice, err := view.AskRequired("请选择：")
		if err != nil {
			return err
		}
		fmt.Println()

		if ui.IsReturnChoice(choice) {
			return ui.ErrReturnToMenu
		}
		switch strings.ToLower(strings.TrimSpace(choice)) {
		case "1":
			ui.RunAction(view, "常用命令行工具管理失败，已返回系统工具菜单", func() error {
				return inventory.Run(view)
			})
		case "2":
			ui.RunAction(view, "自动更新管理失败，已返回系统工具菜单", func() error {
				return unattended.Run(view)
			})
		case "3":
			ui.RunAction(view, "Swap 管理失败，已返回系统工具菜单", func() error { return swap.Run(view) })
		case "4":
			ui.RunAction(view, "UPS 配置失败，已返回系统工具菜单", func() error {
				return ups.Run(view)
			})
		case "v":
			ui.RunAction(view, "查看启动信息失败，已返回系统工具菜单", func() error {
				if err := startupinfo.Show(report); err != nil {
					return err
				}
				view.PauseWithPrompt("按回车返回系统工具…")
				return ui.ErrReturnToMenu
			})
		default:
			ui.InvalidChoice()
			view.Pause()
		}
	}
}

func distributionName() string {
	data, err := os.ReadFile("/etc/os-release")
	if os.IsNotExist(err) {
		data, err = os.ReadFile("/usr/lib/os-release")
	}
	if err != nil {
		return "未知"
	}
	fields := system.ParseOSRelease(string(data))
	for _, key := range []string{"PRETTY_NAME", "NAME", "ID"} {
		if fields[key] != "" {
			return fields[key]
		}
	}
	return "未知"
}
