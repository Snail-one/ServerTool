package system

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"snail_tool/internal/nginx/common"
	platform "snail_tool/internal/system"
	"snail_tool/internal/ui"
)

func globalMenuGroups() []menuGroup {
	return []menuGroup{
		{
			title: "配置查看",
			items: []string{"查看主配置", "查看完整配置 nginx -T"},
			hints: []string{"查看 nginx.conf 原文", "查看最终生效配置"},
		},
		{
			title: "配置修改",
			items: []string{"手动编辑 nginx.conf", "修改常用全局指令", "管理已有站点配置", "重新接入托管目录"},
			hints: []string{
				"用编辑器直接修改主配置",
				"worker_processes / worker_connections 等常用指令",
				"查看、编辑或导入外部配置",
				"将 http / stream 托管入口写回主配置",
			},
		},
		{
			title: "配置恢复",
			items: []string{"恢复主配置"},
			hints: []string{"从历史备份恢复 nginx.conf"},
		},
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
		detail := "选择 6 重新接入托管目录 · " + dir
		if strings.Contains(main, "# BEGIN ServerTool nginx "+group.key) || strings.Contains(main, dir+"/*.conf") || (group.key == "stream" && streamOpen.MatchString(main)) {
			detail = "请先核对主配置中的自定义入口 · " + dir
		}
		warnings = append(warnings, ui.CardField{Label: group.label, Value: fmt.Sprintf("%d 个配置文件未检测到托管入口", count), Detail: detail})
	}
	return warnings
}

func (c console) global() error {
	for !c.v.InputEnded() {
		c.page("全局配置")
		main, e := read(c.main)
		if e != nil {
			return e
		}
		fields := []ui.CardField{{Label: "主配置", Value: c.main}}
		if main.Exists {
			fields = append(fields, ui.CardField{Label: "配置大小", Value: fmt.Sprintf("%d 字节", len(main.Text))})
		} else {
			fields = append(fields, ui.CardField{Label: "状态", Value: "未找到主配置"})
		}
		ui.PrintInfoCard("全局配置", fields...)
		if main.Exists {
			for _, warning := range c.includeWarnings(main.Text) {
				ui.PrintWarningCard(warning.Label, ui.CardField{Label: "加载提示", Value: warning.Value, Detail: warning.Detail})
			}
		}
		fmt.Println()
		if !main.Exists {
			ui.MenuExit("0/q", "返回")
			for {
				choice, err := c.v.Ask("请选择：")
				if err != nil {
					return err
				}
				if ui.IsReturnChoice(choice) {
					return ui.ErrReturnToMenu
				}
				ui.InvalidChoice()
			}
		}
		i, e := c.pickGroups(globalMenuGroups())
		if e != nil {
			return e
		}
		ui.RunAction(c.v, "全局配置操作失败，已返回全局配置", func() error {
			switch i {
			case 0:
				c.child("全局配置", "查看主配置").page()
				fmt.Print(main.Text)
				return nil
			case 1:
				c.child("全局配置", "查看完整配置").page()
				return platform.Run("nginx", "-T", "-c", c.main)
			case 2:
				return c.edit([]file{main})
			case 3:
				return c.child("全局配置", "修改常用全局指令").changeGlobalDirective(main)
			case 4:
				return c.child("全局配置").existing()
			case 5:
				return c.child("全局配置", "重新接入托管目录").reattach()
			case 6:
				return c.child("全局配置").backups(c.main)
			}
			return nil
		})
	}
	return ui.ErrReturnToMenu
}

func (c console) changeGlobalDirective(main file) error {
	c.page()
	keys := []string{"worker_processes", "worker_connections", "client_max_body_size", "gzip", "server_tokens", "keepalive_timeout"}
	k, e := c.pickGroups([]menuGroup{
		{
			title: "进程与连接",
			items: keys[:2],
			hints: []string{
				"工作进程数，auto 自动检测 CPU",
				"每个工作进程的最大连接数",
			},
		},
		{
			title: "请求与安全",
			items: keys[2:],
			hints: []string{
				"客户端请求体大小上限，如 100m",
				"是否启用响应压缩，on / off",
				"是否显示 Nginx 版本信息，on / off",
				"长连接保持时间，如 65 或 65s",
			},
		},
	})
	if e != nil {
		return e
	}
	key := keys[k]
	pattern := regexp.MustCompile(`(?m)^([ \t]*` + key + `[ \t]+)([^;#\n]+);`)
	matches := pattern.FindAllStringSubmatchIndex(main.Text, -1)
	if len(matches) > 1 {
		return fmt.Errorf("存在多处配置，请手动编辑")
	}
	depth, err := braceDepth(main.Text)
	if err != nil {
		return err
	}
	start, pos, level := 0, 0, 0
	if k > 0 {
		re := httpOpen
		if k == 1 {
			re = regexp.MustCompile(`(?m)^[ \t]*events\s*\{`)
		}
		start, pos, err = blockEnd(main.Text, re)
		if err != nil {
			return err
		}
		level = 1
	}
	old := ""
	if len(matches) == 1 {
		at := matches[0][0]
		if depth[at] != level || k > 0 && (at < start || at >= pos) {
			return fmt.Errorf("已有局部指令，请手动编辑以免覆盖")
		}
		old = main.Text[matches[0][4]:matches[0][5]]
	}
	f := common.Form{V: c.v}
	val := f.Ask("设置 "+key+"（整数、auto、on/off 或带单位数值）", old)
	if f.Err != nil {
		return f.Err
	}
	if !regexp.MustCompile(`^(auto|on|off|[0-9]+[kKmMgGsh]?)$`).MatchString(val) {
		return fmt.Errorf("参数格式无效")
	}
	var next string
	if len(matches) == 1 {
		next = main.Text[:matches[0][4]] + val + main.Text[matches[0][5]:]
	} else {
		next = main.Text[:pos] + "\n" + key + " " + val + ";\n" + main.Text[pos:]
	}
	return c.save([]change{main.set(next)})
}

func (c console) reattach() error {
	c.page()
	var labels []string
	for _, group := range managedGroups {
		labels = append(labels, group.label)
	}
	g, e := c.pickGroups([]menuGroup{
		{
			title: "托管目录",
			items: labels,
			hints: []string{"网站与反向代理配置入口", "TCP / UDP stream 配置入口"},
		},
	})
	if e != nil {
		return e
	}
	batch, e := c.attach(managedGroups[g].key)
	if e != nil {
		return e
	}
	return c.save(batch)
}

func (c console) logs() error {
	for !c.v.InputEnded() {
		c.page("查看日志")
		paths, _ := filepath.Glob("/var/log/nginx/*.log")
		sort.Strings(paths)
		ui.PrintInfoCard("日志信息",
			ui.CardField{Label: "日志目录", Value: "/var/log/nginx"},
			ui.CardField{Label: "日志文件", Value: fmt.Sprintf("%d 个", len(paths))},
			ui.CardField{Label: "服务日志", Value: "nginx.service（systemd journal）"},
			ui.CardField{Label: "读取行数", Value: "最近 100 行"},
		)
		fmt.Println()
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
		i, e := c.pickGroups(groups)
		if e != nil {
			return e
		}
		ui.RunAction(c.v, "查看日志失败，已返回日志菜单", func() error {
			if i == len(paths) {
				return platform.Run("journalctl", "-u", "nginx", "-n", "100", "--no-pager")
			}
			var path string
			if i < len(paths) {
				path = paths[i]
			} else {
				path, e = c.v.Ask("日志绝对路径：")
				if e != nil {
					return e
				}
				if ui.IsReturnChoice(path) {
					return ui.ErrCancelAction
				}
			}
			return tail(path)
		})
	}
	return ui.ErrReturnToMenu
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
	return tail("/var/log/nginx/snail-" + strings.ReplaceAll(name, "*.", "wildcard-") + ".log")
}
