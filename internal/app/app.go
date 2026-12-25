package app

import (
	"fmt"
	"os"
	"strings"
	"time"

	"snail_tool/internal/app/startup"
	"snail_tool/internal/app/status"
	"snail_tool/internal/cleanup"
	"snail_tool/internal/configuration"
	"snail_tool/internal/container"
	"snail_tool/internal/development"
	"snail_tool/internal/firewall"
	"snail_tool/internal/network"
	"snail_tool/internal/nginx"
	"snail_tool/internal/ssh"
	"snail_tool/internal/system"
	"snail_tool/internal/tools"
	"snail_tool/internal/tools/golang"
	"snail_tool/internal/ui"
	"snail_tool/internal/version"
)

type App struct {
	ui      *ui.UI
	startup *startup.Report
}

func NewWithStartupReport(report *startup.Report) *App {
	if report == nil {
		report = startup.New(version.Version)
	}
	return &App{ui: ui.New(), startup: report}
}

func (a *App) Run() error {
	ui.ClearScreen()
	ui.MenuTitle("状态检测")
	menuStatus := currentStatus(a.startup)
	invalidChoice := false
	for !a.ui.InputEnded() {
		ui.ClearScreen()
		showMenu(menuStatus)
		if invalidChoice {
			ui.InvalidChoice()
			invalidChoice = false
		}

		choice, err := a.ui.Ask("请选择：")
		if a.ui.InputEnded() {
			break
		}
		if err != nil {
			return err
		}
		fmt.Println()

		if ui.IsReturnChoice(choice) {
			break
		}

		choice = strings.ToLower(choice)
		switch choice {
		case "1":
			ui.RunAction(a.ui, "防火墙配置失败，已返回菜单", func() error {
				return firewall.Run(a.ui)
			})
		case "2":
			ui.RunAction(a.ui, "SSH 管理失败，已返回菜单", func() error {
				return ssh.Run(a.ui)
			})
		case "3":
			ui.RunAction(a.ui, "配置管理失败，已返回菜单", func() error {
				return configuration.Run(a.ui)
			})
		case "4":
			ui.RunAction(a.ui, "系统工具菜单执行失败，已返回菜单", func() error {
				return tools.Run(a.ui, a.startup)
			})
		case "5":
			ui.RunAction(a.ui, "网络管理失败，已返回菜单", func() error {
				return network.Run(a.ui)
			})
		case "6":
			ui.RunAction(a.ui, "容器管理失败，已返回菜单", func() error {
				return container.Manage(a.ui)
			})
		case "7":
			ui.RunAction(a.ui, "Nginx 管理失败，已返回菜单", func() error { return nginx.Run(a.ui) })
		case "8":
			ui.RunAction(a.ui, "开发环境管理失败，已返回菜单", func() error { return development.Run(a.ui) })
		case "c":
			ui.RunAction(a.ui, "清理配置失败，已返回菜单", func() error {
				return cleanup.Run(a.ui)
			})
		default:
			invalidChoice = true
		}
		if !a.ui.InputEnded() {
			if choice == "2" || choice == "c" {
				account, _ := system.CurrentTargetUser()
				menuStatus.RefreshSSH(account)
			}
			if choice == "6" || choice == "c" {
				menuStatus.Runtime = container.RuntimeSummary(container.DetectAllWithProgress(nil))
			}
			if choice == "8" {
				menuStatus.GoVersion = golang.CurrentVersion()
			}
		}
	}
	if a.ui.InputEnded() {
		fmt.Println()
	}
	fmt.Println("已退出")
	return nil
}

func currentStatus(report *startup.Report) status.Status {
	started := time.Now()
	progress := ui.NewDetectionProgress(os.Stdout)
	step := func(label string, detect func()) {
		report.Record(label, func() { progress.Step(label, detect) })
	}
	var account *system.Account
	var userErr error
	step("用户信息（getent passwd）", func() {
		account, userErr = system.CurrentTargetUser()
		if userErr != nil {
			account = nil
		}
	})
	result := status.DetectStatusWithProgress(account, step)
	report.Complete(account, userErr, result)
	fmt.Printf("状态检测完成，总耗时 %.1f 秒\n\n", time.Since(started).Seconds())
	return result
}

func showMenu(status status.Status) {
	runtimeConfigured := strings.TrimSpace(status.Runtime) != "" && status.Runtime != "未安装"
	ui.HomeTitle(version.Version)
	ui.MenuSection("安全防护")
	ui.MenuOption("1", "防火墙管理")
	ui.MenuOptionStatus("2", "SSH 管理", ui.ConfiguredBadge(status.SSH))
	fmt.Println()
	ui.MenuSection("系统管理")
	ui.MenuOption("3", "配置管理")
	ui.MenuOption("4", "系统工具")
	ui.MenuOption("5", "网络管理")
	fmt.Println()
	ui.MenuSection("应用服务")
	ui.MenuOptionStatus("6", "容器管理", ui.SoftwareBadge(defaultStatus(status.Runtime, "未安装"), runtimeConfigured))
	ui.MenuOptionStatus("7", "Nginx", nginx.Badge())
	fmt.Println()
	ui.MenuSection("开发工具")
	goVersion := strings.TrimSpace(status.GoVersion)
	goInstalled := goVersion != ""
	goStatus := "未安装"
	if goInstalled {
		goStatus = "已安装 " + goVersion
	}
	ui.MenuOptionStatus("8", "开发环境", ui.SoftwareBadge(goStatus, goInstalled))
	fmt.Println()
	ui.MenuShortcutHint("c", "清理配置", "")
	ui.MenuExit("0/q", "退出")
}

func defaultStatus(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
