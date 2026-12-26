package configuration

import (
	"fmt"
	"strings"

	commonbash "snail_tool/internal/configuration/bash"
	commoncompletion "snail_tool/internal/configuration/completion"
	"snail_tool/internal/configuration/markerupgrade"
	commonproxy "snail_tool/internal/configuration/proxy"
	commontmux "snail_tool/internal/configuration/tmux"
	commonvim "snail_tool/internal/configuration/vim"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

func Run(view *ui.UI) error {
	for {
		ui.ClearScreen()
		account, err := system.CurrentTargetUser()
		status := currentStatus(account)
		ui.MenuTitle("配置管理")
		if err != nil {
			ui.PrintInfoCard("配置目标", ui.CardField{Label: "用户", Value: "检测失败", Detail: err.Error()})
		} else {
			ui.PrintInfoCard("配置目标",
				ui.CardField{Label: "用户", Value: account.Name},
				ui.CardField{Label: "主目录", Value: account.Home},
			)
		}
		fmt.Println()
		ui.MenuSection("终端环境")
		ui.MenuOptionStatusHint("1", "Bash 配置", ui.ConfiguredBadge(status.bash), "~/.bashrc")
		ui.MenuOptionStatusHint("2", "Bash 自动补全", ui.InstallationBadge(status.completion), "bash-completion")
		ui.MenuOptionStatusHint("3", "Vim 配置", ui.ConfiguredBadge(status.vim), "~/.vimrc")
		ui.MenuOptionStatusHint("4", "tmux 配置", ui.ConfiguredBadge(status.tmux), "~/.tmux.conf")
		fmt.Println()
		ui.MenuSection("网络环境")
		ui.MenuOptionStatusHint("5", "HTTP/HTTPS 代理", ui.ConfiguredBadge(status.proxy), "~/.bashrc")
		fmt.Println()
		ui.MenuSection("快捷操作")
		ui.MenuShortcutHint("m", "升级配置标记", "预览并批量升级旧标记")
		ui.MenuExit("0/q", "返回")

		choice, err := view.AskRequired("请选择：")
		if err != nil {
			return err
		}
		fmt.Println()

		if ui.IsReturnChoice(choice) {
			return ui.ErrReturnToMenu
		}
		switch strings.ToLower(choice) {
		case "1":
			ui.RunAction(view, "Bash 配置失败，已返回配置管理", func() error {
				return commonbash.Run(view)
			})
		case "2":
			ui.RunAction(view, "Bash 自动补全安装失败，已返回配置管理", func() error {
				return commoncompletion.Run(view)
			})
		case "3":
			ui.RunAction(view, "Vim 配置失败，已返回配置管理", func() error {
				return commonvim.Run(view)
			})
		case "4":
			ui.RunAction(view, "tmux 配置失败，已返回配置管理", func() error {
				return commontmux.Run(view)
			})
		case "5":
			ui.RunAction(view, "代理配置失败，已返回配置管理", func() error {
				return commonproxy.Run(view)
			})
		case "m":
			ui.RunAction(view, "配置标记升级失败，已返回配置管理", func() error {
				return markerupgrade.Run(view, account)
			})
		default:
			ui.InvalidChoice()
			view.Pause()
		}
	}
}

type configStatus struct {
	vim        bool
	bash       bool
	completion bool
	proxy      bool
	tmux       bool
}

func currentStatus(account *system.Account) configStatus {
	if account == nil {
		return configStatus{completion: commoncompletion.IsInstalled()}
	}
	return configStatus{
		vim:        commonvim.IsVimConfigured(account),
		bash:       commonbash.IsBashConfigured(account),
		completion: commoncompletion.IsInstalled(),
		proxy:      commonproxy.IsProxyConfigured(account),
		tmux:       commontmux.IsTmuxConfigured(account),
	}
}
