package nodejs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"snail_tool/internal/log"
	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

func CurrentVersion() string {
	v, _ := systemNode.active()
	return v
}

func Badge() string {
	v, err := systemNode.active()
	if err != nil {
		return ui.StatusBadge("需检查")
	}
	if v != "" {
		return ui.SoftwareBadge("已托管 "+v, true)
	}
	if _, err := exec.LookPath("node"); err == nil {
		return ui.StatusBadge("已有外部安装")
	}
	return ui.SoftwareBadge("未安装", false)
}

func Run(view *ui.UI) error {
	m := systemNode
	for !view.InputEnded() {
		versions, err := m.versions()
		if err != nil {
			return err
		}
		active, linkErr := m.active()
		fields := []ui.CardField{{Label: "当前版本", Value: Badge()}, {Label: "安装目录", Value: m.root}, {Label: "托管版本", Value: fmt.Sprintf("%d 个", len(versions))}}
		if active != "" {
			data, ok, _ := storage.ReadRegularFile(filepath.Join(m.root, active, "lib/node_modules/npm/package.json"))
			var pkg struct{ Version string }
			if ok && json.Unmarshal(data, &pkg) == nil && fullVersion.MatchString("v"+pkg.Version) {
				fields = append(fields, ui.CardField{Label: "npm 版本", Value: pkg.Version})
			}
		}
		if path, err := exec.LookPath("node"); err == nil {
			fields = append(fields, ui.CardField{Label: "当前进程 PATH", Value: path})
		}
		choice, err := ui.AskMenuChoice(view, "请选择", "", map[string]string{"1": "lts", "2": "latest", "3": "spec", "4": "update", "5": "switch", "6": "remove", "7": "repair", "8": "npm"}, func() {
			ui.StartPage("开发环境", "Node.js 环境")
			ui.PrintInfoCard("Node.js 环境状态", fields...)
			if linkErr != nil {
				log.Warn(linkErr)
			}
			ui.MenuSection("版本管理")
			ui.MenuOptionHint("1", "安装最新 LTS", "推荐，长期支持版")
			ui.MenuOptionHint("2", "安装最新正式版", "含 Current，排除预发布版")
			ui.MenuOptionHint("3", "安装指定版本", "例如 22、22.14、v22.14.0")
			ui.MenuOptionHint("4", "更新当前大版本", "保留旧版本")
			ui.MenuOption("5", "切换当前版本")
			ui.MenuOption("6", "卸载指定版本")
			ui.MenuSection("环境管理")
			ui.MenuOptionHint("7", "修复命令软链接", "检查当前版本并补齐 node、npm、npx")
			ui.MenuOptionHint("8", "配置 npm 全局包目录", "按用户和大版本隔离，写入 ~/.bashrc")
			ui.MenuExit("0/q", "返回开发环境")
		})
		if err != nil {
			return err
		}
		ui.RunAction(view, "Node.js 操作失败，已返回菜单", func() error {
			if linkErr != nil {
				return linkErr
			}
			switch choice {
			case "switch", "remove":
				return m.selectInstalled(view, versions, active, choice == "remove")
			case "repair":
				if active == "" {
					return errors.New("请先安装或切换到托管版本")
				}
				return m.change(active, func() error { return m.activate(active) })
			case "npm":
				return configureNPM(view)
			default:
				return m.promptInstall(view, choice, active)
			}
		})
	}
	return nil
}

func (m manager) change(v string, action func() error) error {
	if err := m.locked(action); err != nil {
		return err
	}
	ui.PrintSuccessCard("Node.js 环境已就绪", ui.CardField{Label: "当前版本", Value: v}, ui.CardField{Label: "命令目录", Value: m.bin})
	log.Info("请重新打开终端并用 node -v 确认版本，已运行的服务需重启才会使用新版本")
	return nil
}

func (m manager) promptInstall(view *ui.UI, mode, active string) error {
	target, err := platform(runtime.GOARCH)
	if err != nil {
		return err
	}
	query := mode
	if mode == "update" {
		if active == "" {
			return errors.New("请先安装或切换到托管版本")
		}
		query, _, _ = strings.Cut(active, ".")
	}
	var v string
	err = ui.RunPromptSteps(
		ui.PromptStep{Enabled: func() bool { return mode == "spec" }, Run: func() error {
			ui.StartPage("开发环境", "Node.js 环境", "安装指定版本")
			raw, err := view.AskRequired("版本号、lts 或 latest（0/q 返回）：")
			query = raw
			if err == nil && ui.IsReturnChoice(raw) {
				return ui.ErrReturnToMenu
			}
			return err
		}},
		ui.PromptStep{Run: func() error {
			log.Info("正在获取 Node.js 官方版本列表…")
			selected, err := resolve(distURL, target, query)
			if err != nil {
				return err
			}
			v = selected
			if mode == "update" && compareVersion(v, active) <= 0 {
				ui.PrintSuccessCard("已是当前大版本的最新版本", ui.CardField{Label: "当前版本", Value: active})
				return nil
			}
			if err := m.links().Check(); err != nil {
				return err
			}
			if path, err := exec.LookPath("node"); err == nil && path != filepath.Join(m.bin, "node") {
				log.Warn("检测到其他 node：", path, "，请注意 PATH 优先级")
			}
			log.Info("将使用 ", m.bin, " 下的 node、npm、npx，不覆盖已有外部命令。nvm/fnm 可能优先于系统版本。")
			ok, err := view.Confirm(fmt.Sprintf("确认安装并在系统范围启用 Node.js %s（%s）？(y/N)：", v, target))
			if err != nil {
				return err
			}
			if !ok {
				return ui.ErrCancelAction
			}
			return nil
		}})
	if err != nil {
		return err
	}
	if mode == "update" && compareVersion(v, active) <= 0 {
		return nil
	}
	return m.change(v, func() error { return m.install(distURL, target, v) })
}

func (m manager) selectInstalled(view *ui.UI, versions []string, active string, remove bool) error {
	if len(versions) == 0 {
		return errors.New("没有托管的 Node.js 版本")
	}
	title := "切换当前版本"
	if remove {
		title = "卸载指定版本"
	}
	choices := map[string]string{}
	for i, v := range versions {
		choices[strconv.Itoa(i+1)] = v
	}
	var v string
	var info os.FileInfo
	err := ui.RunPromptSteps(ui.PromptStep{Run: func() error {
		selected, err := ui.AskMenuChoice(view, "请选择版本", "", choices, func() {
			ui.StartPage("开发环境", "Node.js 环境", title)
			for i, item := range versions {
				hint := ""
				if item == active {
					hint = "当前版本"
				}
				ui.MenuOptionHint(strconv.Itoa(i+1), item, hint)
			}
			ui.MenuExit("0/q", "返回")
		})
		if err != nil {
			return err
		}
		v = selected
		info, err = os.Lstat(filepath.Join(m.root, v))
		return err
	}}, ui.PromptStep{Enabled: func() bool { return remove }, Run: func() error {
		if v == active {
			log.Warn("将切换到剩余最高版本，若无其他版本则移除托管命令链接")
		}
		ok, err := view.Confirm(fmt.Sprintf("确认删除 %s 及目录中的所有文件？(y/N)：", filepath.Join(m.root, v)))
		if err != nil {
			return err
		}
		if !ok {
			return ui.ErrCancelAction
		}
		return nil
	}})
	if err != nil {
		return err
	}
	if !remove {
		return m.change(v, func() error { return m.activate(v) })
	}
	if err = m.locked(func() error { return m.remove(v, info) }); err != nil {
		return err
	}
	log.Info("已卸载 Node.js ", v, "，保留用户 npm 全局包和配置")
	return nil
}

func configureNPM(view *ui.UI) error {
	account, err := system.CurrentTargetUser()
	if err != nil {
		return err
	}
	ok, err := view.Confirm(fmt.Sprintf("为 %s 配置 ~/.local/share/nodejs/v<大版本> 作为 npm 全局目录？(y/N)：", account.Name))
	if err != nil {
		return err
	}
	if !ok {
		return ui.ErrCancelAction
	}
	if err = writeNPM(account); err != nil {
		return err
	}
	log.Info("已配置，首次使用及切换大版本后请重新打开 Bash 终端")
	return nil
}
