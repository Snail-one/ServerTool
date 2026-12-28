package vnstat

import (
	"fmt"
	"os/exec"
	"strings"

	"snail_tool/internal/system"
	"snail_tool/internal/system/packagemanager"
	"snail_tool/internal/ui"
)

const vnstatPackage = "vnstat"

var (
	commandExists = system.CommandExists
	programOutput = system.Output
	packageRun    = system.Run
	serviceRun    = system.Run
	isRoot        = system.IsRoot
)

type Status struct {
	Installed      bool
	Path           string
	Version        string
	Manager        string
	ManagerErr     error
	Systemd        bool
	ServiceActive  bool
	ServiceEnabled bool
}

func Badge() string {
	return ui.InstallationBadge(commandExists("vnstat"))
}

func inspect() Status {
	status := Status{
		Installed: commandExists("vnstat"),
		Systemd:   commandExists("systemctl"),
	}
	if status.Installed {
		status.Path = "vnstat"
		if path, err := exec.LookPath("vnstat"); err == nil {
			status.Path = path
		}
		if output, err := programOutput("vnstat", "--version"); err == nil {
			status.Version = firstLine(output)
		}
		if status.Version == "" {
			status.Version = "读取失败"
		}
	}
	if manager, err := packagemanager.Detect(commandExists); err == nil {
		status.Manager = manager.Name
	} else {
		status.ManagerErr = err
	}
	if status.Systemd {
		if output, _ := programOutput("systemctl", "is-active", "vnstat"); strings.TrimSpace(output) == "active" {
			status.ServiceActive = true
		}
		if output, _ := programOutput("systemctl", "is-enabled", "vnstat"); strings.TrimSpace(output) == "enabled" {
			status.ServiceEnabled = true
		}
	}
	return status
}

func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

func Run(view *ui.UI) error {
	status := inspect()
	invalid := false
	for !view.InputEnded() {
		draw(status)
		if invalid {
			ui.InvalidChoice()
			invalid = false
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
			if status.Installed {
				ui.RunAction(view, "查看 vnStat 流量失败", func() error {
					if err := showTraffic(status); err != nil {
						return err
					}
					view.PauseWithPrompt("按回车返回 vnStat…")
					return ui.ErrReturnToMenu
				})
			} else {
				ui.RunAction(view, "安装 vnStat 失败，已返回 vnStat", func() error { return install(view) })
			}
			status = inspect()
		case "2":
			if !status.Installed {
				invalid = true
				continue
			}
			status = inspect()
		case "e":
			if !status.Installed || !status.Systemd || status.ServiceActive && status.ServiceEnabled {
				invalid = true
				continue
			}
			ui.RunAction(view, "启用 vnStat 服务失败，已返回 vnStat", func() error { return enableService(view) })
			status = inspect()
		case "x":
			if !status.Installed || !status.Systemd || !(status.ServiceActive || status.ServiceEnabled) {
				invalid = true
				continue
			}
			ui.RunAction(view, "停止 vnStat 服务失败，已返回 vnStat", func() error { return disableService(view) })
			status = inspect()
		default:
			invalid = true
		}
	}
	return ui.ErrReturnToMenu
}

func draw(status Status) {
	ui.StartPage("网络管理", "vnStat")
	state := "未安装"
	if status.Installed {
		state = "已安装"
	}
	fields := []ui.CardField{{Label: "状态", Value: state}}
	if status.Installed {
		fields = append(fields,
			ui.CardField{Label: "程序", Value: status.Path},
			ui.CardField{Label: "版本", Value: status.Version},
		)
	}
	packageDetail := status.Manager
	if packageDetail == "" && status.ManagerErr != nil {
		packageDetail = status.ManagerErr.Error()
	}
	fields = append(fields, ui.CardField{Label: "软件包", Value: vnstatPackage, Detail: packageDetail})
	if status.Systemd {
		service := "未运行"
		detail := "开机自启：未开启"
		if status.ServiceActive {
			service = "运行中"
		}
		if status.ServiceEnabled {
			detail = "开机自启：已开启"
		}
		fields = append(fields, ui.CardField{Label: "服务", Value: service, Detail: detail})
	}
	fields = append(fields, ui.CardField{Label: "用途", Value: "网络流量监控"})
	ui.PrintInfoCard("vnStat", fields...)
	fmt.Println()
	ui.MenuSection("工具操作")
	if status.Installed {
		ui.MenuOptionHint("1", "查看流量", "执行 vnstat 查看流量概览")
		ui.MenuOptionHint("2", "重新检测工具", "重新读取程序路径、版本和服务状态")
	} else {
		ui.MenuOptionHint("1", "安装 vnStat", "使用系统软件源安装 "+vnstatPackage)
	}
	canEnableService := status.Installed && status.Systemd && !(status.ServiceActive && status.ServiceEnabled)
	canDisableService := status.Installed && status.Systemd && (status.ServiceActive || status.ServiceEnabled)
	if canEnableService || canDisableService {
		fmt.Println()
		ui.MenuSection("快捷操作")
		if canEnableService {
			ui.MenuShortcutHint("e", "启用并启动 vnStat 服务", "执行 systemctl enable --now vnstat")
		}
		if canDisableService {
			ui.MenuShortcutHint("x", "停止并禁用 vnStat 服务", "执行 systemctl disable --now vnstat，保留数据库")
		}
	}
	ui.MenuExit("0/q", "返回网络管理")
}

func install(view *ui.UI) error {
	if !isRoot() {
		return fmt.Errorf("安装 vnStat 需要 root 权限，请使用 sudo 运行本工具")
	}
	manager, err := packagemanager.Detect(commandExists)
	if err != nil {
		return err
	}
	confirmed, err := view.Confirm(fmt.Sprintf("使用 %s 安装 %s？(y/N)：", manager.Name, vnstatPackage))
	if err != nil {
		return err
	}
	if !confirmed {
		fmt.Println("已取消安装")
		return ui.ErrReturnToMenu
	}
	if err := manager.Install(packageRun, []string{vnstatPackage}); err != nil {
		return err
	}
	if !commandExists("vnstat") {
		return fmt.Errorf("安装完成后仍未找到 vnstat，请检查软件包和 PATH")
	}
	ui.PrintSuccessCard("vnStat 已安装",
		ui.CardField{Label: "包管理器", Value: manager.Name},
		ui.CardField{Label: "软件包", Value: vnstatPackage},
		ui.CardField{Label: "程序", Value: inspect().Path},
	)
	return nil
}

func showTraffic(status Status) error {
	if !commandExists("vnstat") {
		return fmt.Errorf("未安装 vnstat")
	}
	ui.StartPage("网络管理", "vnStat", "查看流量")
	version := status.Version
	if strings.TrimSpace(version) == "" {
		version = "未知"
	}
	ui.PrintInfoCard("流量概览",
		ui.CardField{Label: "程序", Value: status.Path},
		ui.CardField{Label: "版本", Value: version},
		ui.CardField{Label: "命令", Value: "vnstat"},
	)
	fmt.Println()
	ui.MenuSection("流量统计")
	interfaces, raw, err := readTraffic()
	if err != nil {
		if system.IsInterrupted(err) {
			return nil
		}
		return err
	}
	if len(interfaces) == 0 {
		if strings.TrimSpace(raw) == "" {
			fmt.Print(formatTraffic(nil))
			return nil
		}
		if !strings.HasSuffix(raw, "\n") {
			raw += "\n"
		}
		fmt.Print(raw)
		return nil
	}
	fmt.Print(formatTraffic(interfaces))
	return nil
}

func enableService(view *ui.UI) error {
	if !isRoot() {
		return fmt.Errorf("启用 vnStat 服务需要 root 权限，请使用 sudo 运行本工具")
	}
	if !commandExists("systemctl") {
		return fmt.Errorf("未检测到 systemd")
	}
	confirmed, err := view.Confirm("启用并启动 vnStat 服务，设置开机自启？(y/N)：")
	if err != nil {
		return err
	}
	if !confirmed {
		return ui.ErrCancelAction
	}
	if err := serviceRun("systemctl", "enable", "--now", "vnstat"); err != nil {
		return err
	}
	output, err := programOutput("systemctl", "is-active", "vnstat")
	if err != nil || strings.TrimSpace(output) != "active" {
		return fmt.Errorf("vnStat 服务未处于运行状态")
	}
	ui.PrintSuccessCard("vnStat 服务已启动", ui.CardField{Label: "开机自启", Value: "已开启"})
	return nil
}

func disableService(view *ui.UI) error {
	if !isRoot() {
		return fmt.Errorf("停止 vnStat 服务需要 root 权限，请使用 sudo 运行本工具")
	}
	if !commandExists("systemctl") {
		return fmt.Errorf("未检测到 systemd")
	}
	confirmed, err := view.Confirm("停止并禁用 vnStat 服务？数据库和历史流量不会删除。(y/N)：")
	if err != nil {
		return err
	}
	if !confirmed {
		return ui.ErrCancelAction
	}
	if err := serviceRun("systemctl", "disable", "--now", "vnstat"); err != nil {
		return err
	}
	output, _ := programOutput("systemctl", "is-active", "vnstat")
	if strings.TrimSpace(output) == "active" {
		return fmt.Errorf("vnStat 服务仍在运行")
	}
	ui.PrintSuccessCard("vnStat 服务已停止", ui.CardField{Label: "开机自启", Value: "已关闭"})
	return nil
}
