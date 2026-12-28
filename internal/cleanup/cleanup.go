package cleanup

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"

	cleanupbackups "snail_tool/internal/cleanup/backups"
	"snail_tool/internal/cleanup/softwaredata"
	"snail_tool/internal/cleanup/temps"
	"snail_tool/internal/configuration/bash"
	"snail_tool/internal/configuration/proxy"
	commontmux "snail_tool/internal/configuration/tmux"
	"snail_tool/internal/configuration/vim"
	"snail_tool/internal/container/docker/dockerconfig"
	goenvironment "snail_tool/internal/development/golang"
	"snail_tool/internal/development/nodejs"
	"snail_tool/internal/firewall"
	"snail_tool/internal/input"
	"snail_tool/internal/log"
	"snail_tool/internal/nginx"
	"snail_tool/internal/ssh/keys"
	"snail_tool/internal/ssh/security"
	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/tools/ups"
	"snail_tool/internal/ui"
)

type cleanupStep struct {
	name    string
	label   string
	run     func(*system.Account) error
	detail  string
	confirm func(*ui.UI) error
}

func Run(view *ui.UI) error {
	account, err := system.CurrentTargetUser()
	if err != nil {
		return err
	}

	return runMenu(view, account, allCleanupSteps())
}

func runMenu(view *ui.UI, account *system.Account, steps []cleanupStep) error {
	nodeStep := cleanupStep{name: "Node.js 环境", label: "Node.js 环境配置", run: nodejs.CleanupEnvironment, detail: "移除托管命令链接和 npm 配置，保留版本和用户全局包"}
	nginxStep := cleanupStep{name: "Nginx", label: "Nginx 配置", run: nginx.Cleanup, detail: "断开托管站点和转发规则，重载服务，保留站点配置、证书和网站数据"}
	backupChoice := strconv.Itoa(len(steps) + 1)
	allChoice := strconv.Itoa(len(steps) + 2)
	dataChoice := strconv.Itoa(len(steps) + 3)
	tempChoice := strconv.Itoa(len(steps) + 4)
	for {
		ui.ClearScreen()
		ui.MenuTitle("清理本工具配置")
		ui.PrintInfoCard("清理目标",
			ui.CardField{Label: "当前配置用户", Value: account.Name},
			ui.CardField{Label: "用户主目录", Value: account.Home},
			ui.CardField{Label: "备份主目录", Value: filepath.Join(storage.DataDir, "backups")},
			ui.CardField{Label: "数据目录", Value: storage.DataDir},
		)
		fmt.Println()
		ui.MenuSection("配置清理")
		for index, step := range steps {
			hint := step.detail
			if hint == "" {
				hint = "清理本工具写入的配置"
			}
			ui.MenuOptionHint(strconv.Itoa(index+1), "清理 "+step.label, hint)
		}
		fmt.Println()
		ui.MenuSection("备份与数据")
		ui.MenuOptionHint(backupChoice, "清理备份", "按模块 / 全部")
		ui.MenuOptionHint(allChoice, "清理全部本工具配置", "成功后删除整个软件数据目录")
		ui.MenuOptionHint(dataChoice, "删除软件数据目录", storage.DataDir+"，包含全部备份和隐藏文件")
		fmt.Println()
		ui.MenuSection("其他清理")
		ui.MenuOptionHint(tempChoice, "清理中断临时文件", "清理本工具残留，包括 Swap 临时文件")
		fmt.Println()
		ui.MenuSection("快捷操作")
		ui.MenuShortcutHint("j", "清理 Node.js 环境配置", nodeStep.detail)
		ui.MenuShortcutHint("n", "清理 Nginx 配置", nginxStep.detail)
		ui.MenuExit("0/q", "返回")

		choice, err := view.AskRequired("请选择：")
		if err != nil {
			return err
		}
		fmt.Println()

		if ui.IsReturnChoice(choice) {
			return ui.ErrReturnToMenu
		}
		if key, err := input.Number(choice, 1, len(steps)); err == nil && key >= 1 && key <= len(steps) {
			step := steps[key-1]
			ui.RunAction(view, "配置清理失败，已返回清理配置", func() error {
				return runCleanupStepWithConfirm(view, account, step)
			})
			continue
		}
		switch choice {
		case "j":
			ui.RunAction(view, "Node.js 清理失败", func() error { return runCleanupStepWithConfirm(view, account, nodeStep) })
		case "n":
			ui.RunAction(view, "Nginx 清理失败", func() error { return runCleanupStepWithConfirm(view, account, nginxStep) })
		case allChoice:
			ui.StartPage("清理配置", "清理全部本工具配置")
			ui.PrintField("当前配置用户", account.Name)
			dataInfo, err := softwaredata.Inspect(storage.DataDir)
			if err != nil {
				return err
			}
			if err := storage.CheckRemovalTree(storage.DataDir); err != nil {
				return err
			}
			plan, err := cleanupbackups.PrepareAll()
			if err != nil {
				return err
			}
			ui.PrintDangerCard("清理全部配置风险",
				ui.CardField{Label: "SSH 安全策略", Value: "将移除本工具写入的配置"},
				ui.CardField{Label: "潜在影响", Value: "可能恢复系统默认 SSH 密码登录"},
				ui.CardField{Label: "tmux", Value: "移除目标用户的托管配置块；已有会话保持当前设置"},
				ui.CardField{Label: "防火墙", Value: "恢复首次快照中的配置和自启状态；无快照时移除托管区块；删除 inet snail 表，解除本工具限制"},
				ui.CardField{Label: "Nginx", Value: nginxStep.detail},
				ui.CardField{Label: "UPS", Value: "停用相关 NUT 服务，恢复首次备份或移除可识别的工具配置"},
				ui.CardField{Label: "Docker", Value: "移除日志轮转、服务代理及目标用户的构建与容器代理；服务配置清理可能重启 Docker 并影响容器"},
				ui.CardField{Label: "Node.js 环境", Value: nodeStep.detail},
				ui.CardField{Label: "Go 环境", Value: "移除托管 PATH 和命令链接，保留已安装版本"},
				ui.CardField{Label: "其他范围", Value: "软件、容器数据和旧位置备份使用独立清理入口"},
				ui.CardField{Label: "备份清理", Value: plan.Summary(), Detail: "永久删除全部模块备份，包含防火墙和 UPS 首次快照"},
				ui.CardField{Label: "数据目录", Value: storage.DataDir, Detail: "配置全部清理成功后删除整个目录，包括锁文件、隐藏文件、其他文件和子目录"},
			)
			confirmed, err := view.Confirm("确认清理全部本工具配置并删除整个软件数据目录？(y/N)：")
			if err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) {
					continue
				}
				return err
			}
			if !confirmed {
				fmt.Println("已取消清理")
				continue
			}
			ui.RunAction(view, "配置清理失败，已返回清理配置", func() error {
				return runAllCleanupSteps(account, append(steps, nginxStep, nodeStep), func() error {
					if dataInfo == nil {
						latest, err := softwaredata.Inspect(storage.DataDir)
						if err != nil {
							return err
						}
						if latest != nil {
							return fmt.Errorf("清理期间出现新的软件数据目录，未删除，请检查后重试")
						}
						return nil
					}
					return softwaredata.Delete(storage.DataDir, dataInfo)
				})
			})
		case backupChoice:
			ui.RunAction(view, "备份清理失败，已返回清理配置", func() error { return cleanupbackups.Run(view) })
		case dataChoice:
			ui.RunAction(view, "删除软件数据目录失败，已返回清理配置", func() error {
				return softwaredata.Run(view, storage.DataDir)
			})
		case tempChoice:
			ui.RunAction(view, "中断临时文件清理失败，已返回清理配置", func() error {
				return temps.Run(view)
			})
		default:
			ui.InvalidChoice()
			view.Pause()
		}
	}
}

func runAllCleanupSteps(account *system.Account, steps []cleanupStep, deleteData func() error) error {
	if err := runCleanupSteps(account, steps); err != nil {
		log.Warn("配置清理未全部完成，已保留软件数据目录及备份")
		return err
	}
	if err := deleteData(); err != nil {
		return fmt.Errorf("配置已清理，但软件数据目录删除未完成: %w", err)
	}
	return nil
}

func allCleanupSteps() []cleanupStep {
	return []cleanupStep{
		{name: "SSH 公钥", label: "SSH 公钥配置", run: keys.Cleanup},
		{name: "SSH 安全策略", label: "SSH 安全策略配置", run: security.Cleanup},
		{name: "Vim", label: "Vim 配置", run: vim.Cleanup},
		{name: "Bash", label: "Bash 配置", run: bash.Cleanup},
		{name: "tmux", label: "tmux 配置", run: commontmux.Cleanup, detail: "移除托管配置块；已有 tmux 会话保持当前设置"},
		{name: "代理", label: "HTTP/HTTPS 代理配置", run: proxy.Cleanup, detail: "同时移除当前用户保存的 acme.sh 更新代理"},
		{name: "UPS", label: "UPS 配置", run: ups.Cleanup, detail: "停用相关 NUT 服务，恢复首次备份或移除可识别的工具配置"},
		{name: "Docker", label: "Docker 配置", run: dockerconfig.Cleanup, detail: "移除日志轮转、服务代理及目标用户的构建与容器代理；服务配置清理可能重启 Docker 并影响容器"},
		{name: "Go 环境", label: "Go 环境配置", run: goenvironment.CleanupEnvironment, detail: "移除托管 PATH 和命令链接，保留已安装 Go 版本"},
		{name: "防火墙", label: "防火墙配置", run: firewall.Cleanup, confirm: firewall.CleanupWithConfirm, detail: "恢复首次快照中的完整配置和自启状态，覆盖接入后的文件修改；无快照时只移除托管区块；删除 inet snail 表，解除本工具限制"},
	}
}

func runCleanupStepWithConfirm(view *ui.UI, account *system.Account, step cleanupStep) error {
	if step.confirm != nil {
		return step.confirm(view)
	}
	ui.StartPage("清理配置", "清理 "+step.label)
	ui.PrintField("当前配置用户", account.Name)
	if step.detail != "" {
		ui.PrintDangerCard("清理 "+step.label, ui.CardField{Label: "操作范围", Value: step.detail})
	}
	confirmed, err := view.Confirm(fmt.Sprintf("确认清理 %s？(y/N)：", step.label))
	if err != nil {
		return err
	}
	if !confirmed {
		fmt.Println("已取消清理")
		return ui.ErrReturnToMenu
	}
	return runCleanupSteps(account, []cleanupStep{step})
}

func runCleanupSteps(account *system.Account, steps []cleanupStep) error {
	for _, step := range steps {
		fmt.Println()
		log.Info("清理 ", step.name, " 配置...")
		if err := step.run(account); err != nil {
			log.Error(step.name, " 配置清理失败：", err)
			return fmt.Errorf("%s: %w", step.name, err)
		}
	}

	fmt.Println()
	fields := make([]ui.CardField, 0, len(steps))
	for _, step := range steps {
		fields = append(fields, ui.CardField{Label: step.name, Value: ui.Badge("已清理", true)})
	}
	ui.PrintSuccessCard("配置清理完成", fields...)
	return nil
}
