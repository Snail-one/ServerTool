package system

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	platform "snail_tool/internal/system"
	"snail_tool/internal/ui"
)

func globalMenuGroups() []menuGroup {
	return []menuGroup{
		{title: "基础设置",
			items: []string{settings[0].title, settings[1].title, settings[2].title},
			hints: []string{"工作进程、连接数与文件描述符", "请求大小、长连接、压缩与传输", "版本信息与请求超时"}},
		{title: "配置文件",
			items: []string{"查看主配置", "查看完整配置", "编辑主配置"},
			hints: []string{"nginx.conf 原文", "nginx -T 展开所有包含文件", "使用系统编辑器修改 nginx.conf"}},
		{title: "托管管理", items: []string{"托管目录管理", "公共配置管理"}, hints: []string{"查看或接入 HTTP / Stream 托管目录", "查看、编辑、恢复模板或接入已有反代"}},
	}
}

var managedGroups = []struct{ key, label string }{
	{"http", "HTTP（网站与反向代理）"},
	{"stream", "Stream（TCP/UDP 转发）"},
}

// Disabled files (*.conf.off) do not require an include in nginx.conf.
func (m manager) includeWarnings(main string) []ui.CardField {
	var warnings []ui.CardField
	for _, group := range managedGroups {
		if strings.Contains(main, m.block(group.key)) {
			continue
		}
		dir := m.dir(group.key)
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			warnings = append(warnings, ui.CardField{Label: group.label, Value: "目录检查失败", Detail: err.Error()})
			continue
		}
		count := 0
		for _, entry := range entries {
			if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".conf") && !strings.HasPrefix(entry.Name(), ".") {
				count++
			}
		}
		if count == 0 {
			continue
		}
		detail := "选择 7 进入托管目录管理 · " + dir
		if strings.Contains(main, "# BEGIN ServerTool nginx "+group.key) || strings.Contains(main, dir+"/*.conf") || (group.key == "stream" && streamOpen.MatchString(main)) {
			detail = "请先核对主配置中的自定义入口 · " + dir
		}
		warnings = append(warnings, ui.CardField{Label: group.label, Value: fmt.Sprintf("%d 个配置文件未检测到托管入口", count), Detail: detail})
	}
	return warnings
}

func (c console) global() error {
	for !c.v.InputEnded() {
		main, e := read(c.main)
		if e != nil {
			return e
		}
		fields := []ui.CardField{{Label: "主配置", Value: c.main}}
		if main.Exists {
			fields = append(fields, c.configStatus(),
				ui.CardField{Label: "HTTP 接入", Value: c.includeStatus(main.Text, "http")},
				ui.CardField{Label: "Stream 接入", Value: c.includeStatus(main.Text, "stream")})
		} else {
			fields = append(fields, ui.CardField{Label: "状态", Value: "未找到主配置"})
		}
		drawHeader := func() {
			c.page("全局配置")
			ui.PrintInfoCard("全局配置", fields...)
			if main.Exists {
				for _, warning := range c.includeWarnings(main.Text) {
					ui.PrintWarningCard(warning.Label, ui.CardField{Label: "加载提示", Value: warning.Value, Detail: warning.Detail})
				}
			}
			fmt.Println()
		}
		if !main.Exists {
			invalid := false
			for {
				drawHeader()
				ui.MenuExit("0/q", "返回")
				if invalid {
					ui.InvalidChoice()
					invalid = false
				}
				choice, err := c.v.AskRequired("请选择：")
				if err != nil {
					return err
				}
				if ui.IsReturnChoice(choice) {
					return ui.ErrReturnToMenu
				}
				invalid = true
			}
		}
		i, e := c.pickGroupsPage(globalMenuGroups(), drawHeader)
		if e != nil {
			return e
		}
		ui.RunAction(c.v, "全局配置操作失败，已返回全局配置", func() error {
			page := c.child("全局配置")
			switch i {
			case 0, 1, 2:
				group := settings[i]
				return page.child(group.title).settingsMenu(group)
			case 3:
				page.page("查看主配置")
				ui.PrintInfoCard("主配置",
					ui.CardField{Label: "文件", Value: c.main},
					ui.CardField{Label: "内容", Value: "nginx.conf 原文"},
				)
				fmt.Println()
				ui.MenuSection("配置内容")
				fmt.Print(main.Text)
				c.v.PauseWithPrompt("按回车返回全局配置…")
				return ui.ErrReturnToMenu
			case 4:
				page.page("查看完整配置")
				ui.PrintInfoCard("完整配置",
					ui.CardField{Label: "主配置", Value: c.main},
					ui.CardField{Label: "命令", Value: "nginx -T", Detail: "展开所有 include 文件"},
				)
				fmt.Println()
				ui.MenuSection("nginx -T 输出")
				if err := platform.Run("nginx", "-T", "-c", c.main); err != nil {
					return err
				}
				c.v.PauseWithPrompt("按回车返回全局配置…")
				return ui.ErrReturnToMenu
			case 5:
				page.page("编辑主配置")
				return c.edit([]file{main})
			case 6:
				return page.child("托管目录管理").reattach()
			case 7:
				return page.child("公共配置管理").sharedMenu()
			}
			return nil
		})
	}
	return ui.ErrReturnToMenu
}

func (m manager) includeStatus(main, group string) string {
	if strings.Contains(main, m.block(group)) {
		return "已接入"
	}
	if strings.Contains(main, "# BEGIN ServerTool nginx "+group) || strings.Contains(main, m.dir(group)+"/*.conf") {
		return "自定义入口，需核对"
	}
	return "未接入"
}

func (c console) reattach() error {
	for !c.v.InputEnded() {
		main, err := read(c.main)
		if err != nil {
			return err
		}
		draw := func() {
			c.page()
			ui.MenuSection("选择要接入的托管目录")
			for i, group := range managedGroups {
				ui.MenuOptionStatusHint(fmt.Sprint(i+1), group.label, c.includeStatus(main.Text, group.key), c.dir(group.key))
			}
			ui.MenuExit("0/q", "返回")
		}
		g, err := c.chooseDrawing(len(managedGroups), draw)
		if err != nil {
			return err
		}
		ui.RunAction(c.v, "托管目录接入失败", func() error {
			batch, err := c.attach(managedGroups[g].key)
			if err != nil {
				return err
			}
			return c.save(batch)
		})
	}
	return ui.ErrReturnToMenu
}

func (c console) logs() error {
	for !c.v.InputEnded() {
		paths, _ := filepath.Glob("/var/log/nginx/*.log")
		sort.Strings(paths)
		draw := func() {
			c.page("查看日志")
			ui.PrintInfoCard("日志信息",
				ui.CardField{Label: "日志目录", Value: "/var/log/nginx"},
				ui.CardField{Label: "日志文件", Value: fmt.Sprintf("%d 个", len(paths))},
				ui.CardField{Label: "服务日志", Value: "nginx.service（systemd journal）"},
				ui.CardField{Label: "读取行数", Value: "最近 100 行"},
			)
			fmt.Println()
		}
		var groups []menuGroup
		if len(paths) > 0 {
			pathHints := make([]string, len(paths))
			for index := range pathHints {
				pathHints[index] = "查看最近 100 行"
			}
			groups = append(groups, menuGroup{title: "日志文件", items: paths, hints: pathHints})
		}
		groups = append(groups, menuGroup{
			title: "其他日志",
			items: []string{"nginx.service 日志", "自定义日志路径"},
			hints: []string{"查看 nginx.service 的 systemd 日志", "输入绝对路径查看指定日志"},
		})
		i, e := c.pickGroupsPage(groups, draw)
		if e != nil {
			return e
		}
		ui.RunAction(c.v, "查看日志失败，已返回日志菜单", func() error {
			if i == len(paths) {
				if err := c.viewServiceLog(); err != nil {
					return err
				}
				c.v.PauseWithPrompt("按回车返回日志菜单…")
				return ui.ErrReturnToMenu
			}
			var path string
			var askErr error
			if i < len(paths) {
				path = paths[i]
			} else {
				path, askErr = c.v.Ask("日志绝对路径：")
				if askErr != nil {
					return askErr
				}
				if ui.IsReturnChoice(path) {
					return ui.ErrCancelAction
				}
			}
			if err := c.viewLogFile(path); err != nil {
				return err
			}
			c.v.PauseWithPrompt("按回车返回日志菜单…")
			return ui.ErrReturnToMenu
		})
	}
	return ui.ErrReturnToMenu
}

func (c console) viewServiceLog() error {
	c.page("查看日志", "nginx.service 日志")
	ui.PrintInfoCard("服务日志",
		ui.CardField{Label: "服务单元", Value: "nginx.service"},
		ui.CardField{Label: "来源", Value: "systemd journal"},
		ui.CardField{Label: "读取行数", Value: "最近 100 行"},
	)
	fmt.Println()
	ui.MenuSection("日志内容")
	return platform.Run("journalctl", "-u", "nginx", "-n", "100", "--no-pager")
}

func (c console) viewLogFile(path string) error {
	c.page("查看日志", "日志文件")
	ui.PrintInfoCard("日志文件",
		ui.CardField{Label: "文件", Value: path},
		ui.CardField{Label: "读取行数", Value: "最近 100 行"},
	)
	fmt.Println()
	ui.MenuSection("日志内容")
	return tail(path)
}

func tail(path string) error {
	st, e := os.Lstat(path)
	if e != nil {
		return e
	}
	if !st.Mode().IsRegular() || !filepath.IsAbs(path) {
		return fmt.Errorf("请选择普通日志文件")
	}
	out, e := output("tail", "-n", "100", "--", path)
	if e != nil {
		return e
	}
	fmt.Println(strings.Map(func(r rune) rune {
		if r < 32 && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, out))
	return nil
}
func siteLog(name string) error {
	path := "/var/log/nginx/snail-" + strings.ReplaceAll(name, "*.", "wildcard-") + ".log"
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		ui.PrintWarningCard("访问日志尚未生成",
			ui.CardField{Label: "文件", Value: path},
			ui.CardField{Label: "处理", Value: "确认站点已启用并重载 Nginx，访问站点后再试"},
		)
		return nil
	}
	if err != nil {
		return err
	}
	ui.PrintInfoCard("访问日志",
		ui.CardField{Label: "文件", Value: path},
		ui.CardField{Label: "大小", Value: fmt.Sprintf("%d 字节", info.Size())},
		ui.CardField{Label: "读取行数", Value: "最近 100 行"},
	)
	fmt.Println()
	if info.Size() == 0 {
		fmt.Println("日志文件为空：尚无访问记录")
		return nil
	}
	return tail(path)
}
