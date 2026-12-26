package docker

import (
	"errors"
	"fmt"
	"strings"

	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

func ChooseInstall(view *ui.UI, checkAvailable func() error) error {
	invalidChoice := false
	for {
		ui.ClearScreen()
		ui.MenuTitle("容器管理", "安装 Docker")
		fmt.Println("未检测到 Docker。")
		fmt.Println()
		ui.MenuSection("请选择安装方式")
		ui.MenuOptionHint("1", "安装 Docker", "Docker 官方签名 stable 仓库")
		ui.MenuOptionHint("2", "安装 Docker", "Docker 官方脚本 get.docker.com")
		ui.MenuExit("0/q", "返回")

		if invalidChoice {
			ui.InvalidChoice()
			invalidChoice = false
		}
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
			ui.StartPage("容器管理", "安装 Docker", "官方仓库")
			err = installFromRepository(view, checkAvailable)
		case "2":
			ui.StartPage("容器管理", "安装 Docker", "官方脚本")
			err = installFromScript(view, checkAvailable)
		default:
			invalidChoice = true
			continue
		}
		if !errors.Is(err, errBackToInstallMethods) {
			return err
		}
	}
}

func installFromRepository(view *ui.UI, checkAvailable func() error) error {
	if err := checkAvailable(); err != nil {
		return err
	}
	if !system.IsRoot() {
		return fmt.Errorf("安装 Docker 需要 root 权限，请使用 sudo 运行本工具")
	}
	return Install(view)
}

func installFromScript(view *ui.UI, checkAvailable func() error) error {
	if err := checkAvailable(); err != nil {
		return err
	}
	if !system.IsRoot() {
		return fmt.Errorf("使用官方脚本安装 Docker 需要 root 权限，请使用 sudo 运行本工具")
	}
	return InstallWithScript(view)
}

var errBackToInstallMethods = errors.New("back to Docker install methods")

func confirmInstall(view *ui.UI, prompt string) (bool, error) {
	ok, err := view.Confirm(prompt)
	if errors.Is(err, ui.ErrReturnToMenu) {
		return false, errBackToInstallMethods
	}
	if err == nil && !ok {
		return false, ui.ErrReturnToMenu
	}
	return ok, err
}
