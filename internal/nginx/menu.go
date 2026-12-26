package nginx

import (
	"errors"
	"fmt"

	"snail_tool/internal/nginx/common"
	nginxcontainer "snail_tool/internal/nginx/container"
	"snail_tool/internal/nginx/ssl"
	nginxsystem "snail_tool/internal/nginx/system"
	platform "snail_tool/internal/system"
	"snail_tool/internal/ui"
)

func stateBadge(prefix string) string {
	if nginxsystem.Installed() && nginxsystem.Active() {
		return ui.Badge(prefix+"运行中", true)
	}
	if nginxcontainer.Any() {
		return ui.Badge(prefix+"容器运行中", true)
	}
	if nginxsystem.Installed() {
		return ui.Badge(prefix+"已安装", false)
	}
	return ui.SoftwareBadge(prefix+"未安装", false)
}

func Badge() string { return stateBadge("") }

// LabeledBadge includes the Nginx name for combined menu summaries.
func LabeledBadge() string { return stateBadge("Nginx ") }

func Cleanup(account *platform.Account) error {
	return nginxsystem.Cleanup(account)
}

func uninstallFromManagement(v *ui.UI) error {
	for !v.InputEnded() {
		_, systemBadge, installed := nginxsystem.Summary()
		_, containerBadge, running := nginxcontainer.Summary()
		hasContainers := running || nginxcontainer.AnyUninstallable()
		draw := func() {
			ui.StartPage("Nginx", "卸载 Nginx")
			ui.MenuSection("选择卸载对象")
			ui.MenuOptionStatusHint("1", "系统 Nginx", systemBadge, "卸载系统 nginx 软件包，保留配置")
			ui.MenuOptionStatusHint("2", "容器 Nginx", containerBadge, "停止并删除容器 Nginx")
			ui.MenuExit("0/q", "返回")
		}
		choice, err := common.ChooseDrawing(v, 2, draw)
		if err != nil {
			return err
		}
		if choice == 0 {
			if !installed {
				ui.RunAction(v, "无法卸载系统 Nginx", func() error {
					return fmt.Errorf("未检测到可卸载的系统 Nginx")
				})
				continue
			}
			if err := nginxsystem.Uninstall(v); err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
					continue
				}
				return err
			}
			return nil
		}
		if !hasContainers {
			ui.RunAction(v, "无法卸载容器 Nginx", func() error {
				return fmt.Errorf("未检测到可卸载的容器 Nginx")
			})
			continue
		}
		if err := nginxcontainer.Uninstall(v); err != nil {
			if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
				continue
			}
			return err
		}
		return nil
	}
	return ui.ErrReturnToMenu
}

func Run(v *ui.UI) error {
	for !v.InputEnded() {
		systemField, systemBadge, installed := nginxsystem.Summary()
		containerField, containerBadge, hasContainers := nginxcontainer.Summary()
		certs, _ := ssl.List()
		total := 3
		if installed || hasContainers || nginxcontainer.AnyUninstallable() {
			total = 4
		}
		draw := func() {
			ui.StartPage("Nginx")
			ui.PrintInfoCard("Nginx 状态", systemField, containerField)
			fmt.Println()
			ui.MenuSection("管理方式")
			ui.MenuOptionStatusHint("1", "系统 Nginx", systemBadge, "管理站点、服务、全局配置与 stream")
			ui.MenuOptionStatusHint("2", "容器 Nginx", containerBadge, "管理容器内 Nginx 与 HTTPS 站点")
			fmt.Println()
			ui.MenuSection("证书管理")
			ui.MenuOptionStatusHint("3", "SSL 证书管理", ui.SoftwareBadge(fmt.Sprintf("%d 张", len(certs)), len(certs) > 0), "统一证书库、申请与自动续签")
			if total == 4 {
				fmt.Println()
				ui.MenuSection("维护")
				ui.MenuOptionHint("4", "卸载 Nginx", "卸载系统或容器 Nginx")
			}
			ui.MenuExit("0/q", "返回")
		}
		choice, err := common.ChooseDrawing(v, total, draw)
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
			ui.RunAction(v, "SSL 证书管理失败", func() error {
				return sslManagement(v)
			})
		case 3:
			ui.RunAction(v, "卸载 Nginx 失败", func() error {
				return uninstallFromManagement(v)
			})
		}
	}
	return ui.ErrReturnToMenu
}
