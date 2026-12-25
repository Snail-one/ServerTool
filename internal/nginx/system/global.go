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
		{title: "配置查看", items: []string{"查看主配置", "查看完整配置 nginx -T"}},
		{title: "配置修改", items: []string{"手动编辑 nginx.conf", "修改常用全局指令", "管理已有站点配置", "重新接入托管目录"}},
		{title: "配置恢复", items: []string{"恢复主配置"}},
	}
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
			httpStatus, streamStatus := "未接入", "未接入"
			if strings.Contains(main.Text, c.block("http")) {
				httpStatus = "已接入"
			}
			if strings.Contains(main.Text, c.block("stream")) {
				streamStatus = "已接入"
			}
			fields = append(fields,
				ui.CardField{Label: "HTTP 接入", Value: httpStatus},
				ui.CardField{Label: "Stream 接入", Value: streamStatus},
				ui.CardField{Label: "配置大小", Value: fmt.Sprintf("%d 字节", len(main.Text))},
			)
		} else {
			fields = append(fields, ui.CardField{Label: "状态", Value: "未找到主配置"})
		}
		ui.PrintInfoCard("全局配置", fields...)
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
				fmt.Print(main.Text)
				return nil
			case 1:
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
		{title: "进程与连接", items: keys[:2]},
		{title: "请求与安全", items: keys[2:]},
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
	ui.MenuSection("托管目录")
	g, e := c.pick([]string{"http", "stream"})
	if e != nil {
		return e
	}
	batch, e := c.attach([]string{"http", "stream"}[g])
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
			groups = append(groups, menuGroup{title: "日志文件", items: paths})
		}
		groups = append(groups, menuGroup{title: "其他日志", items: []string{"nginx.service 日志", "自定义日志路径"}})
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
