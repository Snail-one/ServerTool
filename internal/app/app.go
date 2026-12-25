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
	stopInterrupts := a.ui.WatchInterrupt()
	menuStatus := currentStatus(a.startup)
	stopInterrupts()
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
			ui.RunAction(a.ui, "应用服务管理失败，已返回菜单", func() error {
				return a.runApplicationServices(&menuStatus)
			})
		case "4":
			ui.RunAction(a.ui, "配置管理失败，已返回菜单", func() error {
				return configuration.Run(a.ui)
			})
		case "5":
			ui.RunAction(a.ui, "系统工具菜单执行失败，已返回菜单", func() error {
				return tools.Run(a.ui, a.startup)
			})
		case "6":
			ui.RunAction(a.ui, "网络管理失败，已返回菜单", func() error {
				return network.Run(a.ui)
			})
		case "7":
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
			if choice == "3" || choice == "c" {
				menuStatus.Runtime = container.RuntimeSummary(container.DetectAllWithProgress(nil))
			}
			if choice == "7" {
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

func (a *App) runApplicationServices(menuStatus *status.Status) error {
	invalidChoice := false
	for !a.ui.InputEnded() {
		ui.StartPage("应用服务")
		runtimeConfigured := strings.TrimSpace(menuStatus.Runtime) != "" && menuStatus.Runtime != "未安装"
		ui.MenuSection("选择管理对象")
		ui.MenuOptionStatusHint("1", "容器管理", ui.SoftwareBadge(defaultStatus(menuStatus.Runtime, "未安装"), runtimeConfigured), "管理容器、Compose 与运行时配置")
		ui.MenuOptionStatusHint("2", "Nginx", nginx.Badge(), "管理站点、证书、日志与 stream 转发")
		ui.MenuExit("0/q", "返回")
		if invalidChoice {
			ui.InvalidChoice()
			invalidChoice = false
		}
		choice, err := a.ui.Ask("请选择：")
		if a.ui.InputEnded() {
			return ui.ErrReturnToMenu
		}
		if err != nil {
			return err
		}
		fmt.Println()
		if ui.IsReturnChoice(choice) {
			return ui.ErrReturnToMenu
		}
		switch strings.ToLower(strings.TrimSpace(choice)) {
		case "1":
			ui.RunAction(a.ui, "容器管理失败，已返回应用服务", func() error {
				return container.Manage(a.ui)
			})
			menuStatus.Runtime = container.RuntimeSummary(container.DetectAllWithProgress(nil))
		case "2":
			ui.RunAction(a.ui, "Nginx 管理失败，已返回应用服务", func() error {
				return nginx.Run(a.ui)
			})
		default:
			invalidChoice = true
		}
	}
	return ui.ErrReturnToMenu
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
	ui.HomeTitle(version.Version)
	ui.MenuSection("安全防护")
	ui.MenuOptionHint("1", "防火墙管理", "nftables 规则、端口映射与转发")
	ui.MenuOptionStatusHint("2", "SSH 管理", ui.ConfiguredBadge(status.SSH), "公钥、登录策略与安全配置")
	fmt.Println()
	ui.MenuSection("系统管理")
	ui.MenuOptionStatusHint("3", "应用服务", applicationServicesBadge(status), "容器管理与 Nginx")
	ui.MenuOptionHint("4", "配置管理", "Bash、Vim、tmux 与代理配置")
	ui.MenuOptionHint("5", "系统工具", "命令行工具、更新、Swap、UPS")
	ui.MenuOptionHint("6", "网络管理", "WireGuard 接口与对端")
	fmt.Println()
	ui.MenuSection("开发工具")
	goVersion := strings.TrimSpace(status.GoVersion)
	goInstalled := goVersion != ""
	goStatus := "未安装"
	if goInstalled {
		goStatus = "已安装 " + goVersion
	}
	ui.MenuOptionStatusHint("7", "开发环境", ui.SoftwareBadge(goStatus, goInstalled), "安装、切换与修复 Go 版本")
	fmt.Println()
	ui.MenuShortcutHint("c", "清理配置", "清理模块配置、备份与临时文件")
	ui.MenuExit("0/q", "退出（Ctrl+C）")
}

func applicationServicesBadge(status status.Status) string {
	runtime := strings.TrimSpace(status.Runtime)
	if runtime == "" || runtime == "未安装" {
		return ui.SoftwareBadge("容器未安装", false) + " " + nginx.LabeledBadge()
	}
	return ui.SoftwareBadge(runtime, true) + " " + nginx.LabeledBadge()
}

func defaultStatus(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
