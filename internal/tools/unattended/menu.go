package unattended

import (
	"fmt"
	"strings"

	"snail_tool/internal/ui"
)

const Title = "软件包自动更新"

func (service manager) menu(view *ui.UI) error {
	choices := map[string]string{
		"1": "scope", "2": "options", "3": "schedule",
		"6": "simulate", "7": "run", "8": "logs",
		"a": "toggle", "e": "edit", "v": "effective", "r": "refresh", "x": "reset",
	}
	var releaseNotice ui.CardField
	for {
		ui.ClearScreen()
		installed := service.exists("unattended-upgrade")
		current, settingsErr := service.settings()
		policy, timers, canRetry := service.overview(current, settingsErr, installed)
		if canRetry {
			choices["t"] = "retry-timers"
		} else {
			delete(choices, "t")
		}
		history := service.updateHistory()
		enable := !installed || !current.automaticUpdatesConfigured()
		toggleLabel, toggleHint := "关闭自动更新", ""
		toggleStatus := "已配置"
		if settingsErr != nil {
			toggleLabel = "切换自动更新"
			toggleStatus = "检测失败"
		} else if enable {
			toggleLabel = "开启自动更新"
			toggleStatus = "关闭"
			if !installed {
				toggleHint = "先安装 unattended-upgrades"
				toggleStatus = "未安装"
			}
		}
		scope, _, _, scopeErr := service.readScope()
		if scopeErr != nil {
			policy = append(policy, ui.CardField{Label: "更新范围", Value: "读取失败", Detail: scopeErr.Error()})
			releaseNotice = ui.CardField{}
		} else {
			if scope.Managed {
				policy = append(policy, ui.CardField{Label: "更新范围", Value: "使用 ServerTool 策略"})
			}
			if scope.Reminder {
				if releaseNotice.Label == "" {
					releaseNotice = debianReleaseNotice()
				}
				policy = append(policy, releaseNotice)
			} else {
				releaseNotice = ui.CardField{}
			}
		}
		zone := service.systemTimezone()
		draw := func() {
			ui.MenuTitle("系统工具", Title)
			ui.PrintInfoCard("更新策略", policy...)
			fmt.Println()
			ui.PrintInfoCard("系统时间",
				ui.CardField{Label: "当前时间", Value: systemClock()},
				ui.CardField{Label: "当前时区", Value: zone},
			)
			fmt.Println()
			ui.PrintInfoCard("系统定时器", timers...)
			fmt.Println()
			ui.PrintInfoCard("最近更新结果", history.fields(false)...)
			fmt.Println()
			ui.MenuSection("更新设置")
			ui.MenuOptionHint("1", "更新范围与开关", "安全更新、内核与 Docker")
			ui.MenuOptionHint("2", "APT 策略与开关", "更新频率、重启时间、软件包清理、邮件报告")
			ui.MenuOptionHint("3", "设置定时器", "触发时刻、时区、随机延迟、补跑")
			fmt.Println()
			ui.MenuSection("运行与日志")
			ui.MenuOptionHint("6", "模拟运行", "查看当前策略会选择哪些更新")
			ui.MenuOptionHint("7", "立即执行一次更新", "立即触发 unattended-upgrades 执行更新")
			ui.MenuOptionHint("8", "查看最近更新日志", "查看最近一次更新结果和软件包")
			fmt.Println()
			ui.MenuSection("快捷操作")
			ui.MenuShortcutStatusHint("a", toggleLabel, ui.SoftwareBadge(toggleStatus, toggleStatus == "已配置"), toggleHint)
			if canRetry {
				ui.MenuShortcutHint("t", "重试启动定时器", "启用并启动尚未就绪的定时器")
			}
			ui.MenuShortcutHint("v", "查看生效配置", "查看 APT 与自动更新的生效策略")
			ui.MenuShortcutHint("r", "刷新状态", "重新检测自动更新状态")
			fmt.Println()
			nativeHint := "软件源、软件包名单与其他参数"
			if scope.Managed {
				nativeHint = "更新来源由「更新范围与开关」管理"
			}
			ui.MenuShortcutHint("e", "编辑原生 APT 配置", nativeHint)
			ui.MenuShortcutHint("x", "恢复基础 APT 策略", "移除本工具写入的基础配置")
			ui.MenuExit("0/q", "返回系统工具")
		}
		choice, err := ui.AskMenuChoice(view, "请选择", "", choices, draw)
		if err != nil {
			return err
		}
		if choice == "refresh" {
			releaseNotice = ui.CardField{}
			continue
		}
		ui.RunAction(view, "自动更新操作失败，已返回管理菜单", func() error {
			switch choice {
			case "options":
				return service.optionMenu(view)
			case "schedule":
				return service.scheduleMenu(view)
			case "edit":
				return service.editNative(view)
			case "effective":
				return service.showEffective()
			case "simulate", "run":
				return service.runUpdate(view, choice == "simulate")
			case "logs":
				return service.logMenu(view)
			case "retry-timers":
				return service.retryTimers(view)
			case "scope":
				return service.scopeMenu(view)
			case "reset":
				return service.resetNative(view)
			case "toggle":
				if settingsErr != nil {
					return settingsErr
				}
				if err := service.change(view, enable); err != nil {
					return err
				}
				ui.PrintSuccessCard("已" + toggleLabel)
			}
			return nil
		})
	}
}

func (service manager) showEffective() error {
	output, err := service.query("apt-config", "dump")
	if err != nil {
		return err
	}
	showPage("查看生效配置")
	for _, name := range []string{refreshTimer, upgradeTimer} {
		ui.PrintInfoCard(timerLabel(name), service.scheduleOverview(name)...)
		fmt.Println()
	}
	ui.MenuSection("APT 生效配置")
	found := false
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "APT::Periodic ") || strings.HasPrefix(line, "APT::Periodic::") ||
			strings.HasPrefix(line, "Unattended-Upgrade ") || strings.HasPrefix(line, "Unattended-Upgrade::") {
			fmt.Println(line)
			found = true
		}
	}
	if !found {
		fmt.Println("暂无显式设置")
	}
	return nil
}

func (service manager) runUpdate(view *ui.UI, simulate bool) error {
	if !service.root() {
		return fmt.Errorf("运行 unattended-upgrade 需要 root 权限")
	}
	if !service.exists("unattended-upgrade") {
		return fmt.Errorf("未安装 unattended-upgrades，请先安装")
	}
	if simulate {
		showPage("模拟运行")
		ui.PrintInfoCard("模拟范围", ui.CardField{Label: "更新计划", Value: "根据当前 APT 索引和生效策略计算"})
		fmt.Println()
		return service.run("unattended-upgrade", "--dry-run", "--verbose")
	}
	current, err := service.settings()
	if err != nil {
		return err
	}
	if current.shutdown == "true" {
		return fmt.Errorf("当前策略在关机时安装更新。要立即安装，请先关闭关机安装")
	}
	showPage("立即执行一次更新")
	ui.PrintInfoCard("执行策略",
		ui.CardField{Label: "更新范围", Value: "按当前生效策略选择软件包"},
		ui.CardField{Label: "自动重启", Value: switchLabel(current.reboot)},
	)
	fmt.Println()
	if err := confirm(view, "确认按生效策略立即更新？已开启的自动重启和软件包清理设置也会生效。(y/N)："); err != nil {
		return err
	}
	return service.run("unattended-upgrade", "--verbose")
}
