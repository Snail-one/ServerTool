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

func (c console) global() error {
	ui.StartPage("Nginx", "System Nginx", "全局配置")
	i, e := c.pick([]string{"查看主配置", "手动编辑 nginx.conf", "已有配置 / 默认站点 / 导入", "修改常用全局指令", "查看完整配置 nginx -T", "恢复主配置", "重新接入托管目录"})
	if e != nil {
		return e
	}
	main, e := read(c.main)
	if e != nil {
		return e
	}
	if !main.Exists {
		return fmt.Errorf("未找到 %s", c.main)
	}
	switch i {
	case 0:
		fmt.Print(main.Text)
	case 1:
		return c.edit([]file{main})
	case 2:
		return c.existing()
	case 3:
		keys := []string{"worker_processes", "worker_connections", "client_max_body_size", "gzip", "server_tokens", "keepalive_timeout"}
		ui.StartPage("Nginx", "System Nginx", "全局配置", "修改常用全局指令")
		k, e := c.pick(keys)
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
	case 4:
		return platform.Run("nginx", "-T", "-c", c.main)
	case 5:
		return c.backups(c.main)
	case 6:
		ui.StartPage("Nginx", "System Nginx", "全局配置", "重新接入托管目录")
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
	return nil
}
func (c console) logs() error {
	ui.StartPage("Nginx", "System Nginx", "查看日志")
	paths, _ := filepath.Glob("/var/log/nginx/*.log")
	sort.Strings(paths)
	i, e := c.pick(append(paths, "nginx.service 日志", "自定义日志路径"))
	if e != nil {
		return e
	}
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
	}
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
	return tail("/var/log/nginx/snail-" + strings.ReplaceAll(name, "*.", "wildcard-") + ".log")
}
