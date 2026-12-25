package nginx

import (
	"fmt"

	"snail_tool/internal/nginx/common"
	nginxcontainer "snail_tool/internal/nginx/container"
	nginxsystem "snail_tool/internal/nginx/system"
	platform "snail_tool/internal/system"
	"snail_tool/internal/ui"
)

func Badge() string {
	if nginxsystem.Installed() && nginxsystem.Active() {
		return ui.Badge("运行中", true)
	}
	if nginxcontainer.Any() {
		return ui.Badge("容器运行中", true)
	}
	if nginxsystem.Installed() {
		return ui.Badge("已安装", false)
	}
	return ui.InstallationBadge(false)
}

func Cleanup(account *platform.Account) error {
	return nginxsystem.Cleanup(account)
}

func uninstallFromManagement(v *ui.UI) error {
	installed := nginxsystem.Installed()
	hasContainers := nginxcontainer.AnyUninstallable()
	switch {
	case !installed && !hasContainers:
		return fmt.Errorf("未检测到可卸载的 System Nginx 或 Container Nginx")
	case installed && !hasContainers:
		return nginxsystem.Uninstall(v)
	case !installed:
		return nginxcontainer.Uninstall(v)
	}
	ui.StartPage("Nginx", "卸载 Nginx")
	ui.MenuSection("选择卸载对象")
	ui.MenuOption("1", "System Nginx")
	ui.MenuOption("2", "Container Nginx")
	ui.MenuExit("0/q", "返回")
	choice, err := common.Choose(v, 2)
	if err != nil {
		return err
	}
	if choice == 0 {
		return nginxsystem.Uninstall(v)
	}
	return nginxcontainer.Uninstall(v)
}

func Run(v *ui.UI) error {
	for !v.InputEnded() {
		ui.StartPage("Nginx")
		systemField, systemBadge, installed := nginxsystem.Summary()
		containerField, containerBadge, hasContainers := nginxcontainer.Summary()
		ui.PrintInfoCard("Nginx Status", systemField, containerField)
		fmt.Println()
		ui.MenuSection("Management")
		ui.MenuOptionStatus("1", "System Nginx", systemBadge)
		ui.MenuOptionStatus("2", "Container Nginx", containerBadge)
		total := 2
		if installed || hasContainers || nginxcontainer.AnyUninstallable() {
			total = 3
			ui.MenuOption("3", "卸载 Nginx")
		}
		ui.MenuExit("0/q", "返回")
		choice, err := common.Choose(v, total)
		if err != nil {
			return err
		}
		switch choice {
		case 0:
			ui.RunAction(v, "系统 Nginx 操作未完成", func() error {
				return nginxsystem.Run(v)
			})
		case 1:
			ui.RunAction(v, "容器内 Nginx 操作未完成", func() error {
				return nginxcontainer.Run(v)
			})
		case 2:
			ui.RunAction(v, "卸载 Nginx 失败", func() error {
				return uninstallFromManagement(v)
			})
		}
	}
	return ui.ErrReturnToMenu
}
