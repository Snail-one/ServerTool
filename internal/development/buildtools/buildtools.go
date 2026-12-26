package buildtools

import (
	"fmt"
	"strings"

	"snail_tool/internal/system"
	"snail_tool/internal/system/packagemanager"
	"snail_tool/internal/ui"
)

var (
	commandExists = system.CommandExists
	commandRun    = system.Run
	commandOutput = packagemanager.QueryOutput
	isRoot        = system.IsRoot
)

func packagesFor(manager string) []string {
	switch manager {
	case "dnf", "yum", "zypper":
		return []string{"gcc", "gcc-c++", "make"}
	case "pacman":
		return []string{"base-devel"}
	case "apk":
		return []string{"build-base"}
	default:
		return []string{"build-essential"}
	}
}

type Inventory struct {
	manager   packagemanager.Manager
	installed bool
	err       error
}

func NewInventory() *Inventory {
	manager, err := packagemanager.Detect(commandExists)
	inventory := &Inventory{manager: manager, err: err}
	if err == nil {
		_ = inventory.Refresh()
	}
	return inventory
}

func (inventory *Inventory) Refresh() error {
	if inventory.manager.Name == "" {
		return inventory.err
	}
	installed, err := packagemanager.Installed(inventory.manager, commandOutput)
	if err != nil {
		inventory.installed = false
		inventory.err = err
		return err
	}
	inventory.installed = true
	for _, name := range packagesFor(inventory.manager.Name) {
		if !installed[name] {
			inventory.installed = false
			break
		}
	}
	inventory.err = nil
	return nil
}

func (inventory *Inventory) Badge() string {
	if inventory.err != nil {
		return ui.SoftwareBadge("检测失败", false)
	}
	return ui.InstallationBadge(inventory.installed)
}

func (inventory *Inventory) Run(view *ui.UI) error {
	ui.StartPage("开发环境", "C/C++ 编译工具")
	if inventory.err != nil {
		ui.PrintInfoCard("C/C++ 编译工具",
			ui.CardField{Label: "状态", Value: "检测失败", Detail: inventory.err.Error()},
		)
		return inventory.err
	}
	packages := packagesFor(inventory.manager.Name)
	status := "未安装"
	if inventory.installed {
		status = "已安装"
	}
	ui.PrintInfoCard("C/C++ 编译工具",
		ui.CardField{Label: "状态", Value: status},
		ui.CardField{Label: "包管理器", Value: inventory.manager.Name},
		ui.CardField{Label: "软件包", Value: strings.Join(packages, "、")},
		ui.CardField{Label: "命令", Value: "gcc / g++ / make"},
		ui.CardField{Label: "用途", Value: "C/C++ 编译工具"},
	)
	fmt.Println()
	if inventory.installed {
		fmt.Println("C/C++ 编译工具已安装，无需操作")
		return nil
	}
	if !isRoot() {
		return fmt.Errorf("安装系统软件包需要 root 权限，请使用 sudo 运行本工具")
	}
	confirmed, err := view.Confirm(fmt.Sprintf("将使用 %s 安装 %s，是否继续？(y/N)：", inventory.manager.Name, strings.Join(packages, "、")))
	if err != nil {
		return err
	}
	if !confirmed {
		fmt.Println("已取消安装")
		return ui.ErrReturnToMenu
	}
	if err := inventory.manager.Install(commandRun, packages); err != nil {
		return err
	}
	if err := inventory.Refresh(); err != nil {
		return fmt.Errorf("安装完成，但检测失败: %w", err)
	}
	if !inventory.installed {
		return fmt.Errorf("安装完成后仍未检测到 C/C++ 编译工具")
	}
	ui.PrintSuccessCard("C/C++ 编译工具安装完成",
		ui.CardField{Label: "包管理器", Value: inventory.manager.Name},
		ui.CardField{Label: "已安装", Value: strings.Join(packages, "、")},
		ui.CardField{Label: "命令", Value: "gcc / g++ / make"},
	)
	return nil
}
