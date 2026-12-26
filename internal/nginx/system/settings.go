package system

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/ui"
)

type setting struct {
	key, label, scope string
	format            *valueFormat
}

type valueFormat struct {
	hint  string
	valid *regexp.Regexp
}

var (
	positive     = &valueFormat{"正整数", regexp.MustCompile("^[1-9][0-9]*$")}
	processes    = &valueFormat{"auto 或正整数", regexp.MustCompile("^(auto|[1-9][0-9]*)$")}
	switchFormat = &valueFormat{"on 开启，off 关闭", regexp.MustCompile("^(on|off)$")}
	bodySize     = &valueFormat{"字节或带 k/m/g 的大小，如 100m，=0 不限大小", regexp.MustCompile("^[0-9]+[kKmMgG]?$")}
	timeout      = &valueFormat{"秒数或带单位的时间，如 30s、2m、1h，=0 表示零", regexp.MustCompile("^[0-9]+(ms|[smhdw])?$")}
)

type settingGroup struct {
	title string
	items []setting
}

var settings = []settingGroup{
	{"性能与连接", []setting{
		{"worker_processes", "工作进程数", "", processes},
		{"worker_connections", "单进程连接上限", "events", positive},
		{"worker_rlimit_nofile", "文件描述符上限", "", positive},
		{"multi_accept", "批量接受连接", "events", switchFormat},
	}},
	{"HTTP 设置", []setting{
		{"client_max_body_size", "请求体大小限制", "http", bodySize},
		{"keepalive_timeout", "长连接超时", "http", timeout},
		{"gzip", "Gzip 压缩", "http", switchFormat},
		{"sendfile", "文件直传", "http", switchFormat},
		{"tcp_nopush", "合并发送数据包", "http", switchFormat},
		{"tcp_nodelay", "立即发送小包", "http", switchFormat},
	}},
	{"安全设置", []setting{
		{"server_tokens", "显示版本信息", "http", switchFormat},
		{"client_body_timeout", "请求体读取超时", "http", timeout},
		{"client_header_timeout", "请求头读取超时", "http", timeout},
		{"send_timeout", "响应发送超时", "http", timeout},
	}},
}

func (c console) settingsMenu(group settingGroup) error {
	for !c.v.InputEnded() {
		main, err := read(c.main)
		if err != nil {
			return err
		}
		if !main.Exists {
			return fmt.Errorf("未找到主配置 %s", c.main)
		}
		config, err := scanSettings(main.Text)
		if err != nil {
			return err
		}
		draw := func() {
			c.page()
			fmt.Println("仅显示主配置中直接设置的全局值，未设置时可能使用默认值或包含文件中的配置。")
			fmt.Println()
			for i, item := range group.items {
				value, err := config.lookup(item)
				status := value.text
				switch {
				case err != nil:
					status = "需手动编辑"
				case status == "":
					status = ui.MutedText("未设置")
				case status == "on":
					status = ui.StateText("已开启", true)
				case status == "off":
					status = "已关闭"
				}
				ui.MenuOptionStatusHint(fmt.Sprint(i+1), item.label, status, item.key)
			}
			ui.MenuExit("0/q", "返回")
		}
		i, err := c.chooseDrawing(len(group.items), draw)
		if err != nil {
			return err
		}
		item := group.items[i]
		ui.RunAction(c.v, "修改全局参数失败", func() error {
			old, err := config.lookup(item)
			if err != nil {
				return err
			}
			return c.child(item.label).editSetting(main, item, old)
		})
	}
	return ui.ErrReturnToMenu
}

func (c console) editSetting(main file, item setting, old settingValue) error {
	c.page()
	value := old.text
	for {
		f := common.Form{V: c.v}
		value = f.Ask(item.key+"（"+item.format.hint+"）", value)
		if f.Err != nil {
			return f.Err
		}
		if value == "" || value == old.text {
			return ui.ErrCancelAction
		}
		if value == "=0" {
			value = "0"
		}
		if !item.format.valid.MatchString(value) {
			fmt.Println(ui.WarningText("格式无效，请输入" + item.format.hint))
			value = old.text
			continue
		}
		next := old.replace(main.Text, item, value)
		err := c.save([]change{main.set(next)})
		if !errors.Is(err, ui.ErrReturnToMenu) {
			return err
		}
	}
}

// Byte offsets keep comments, whitespace and site-specific overrides intact.
type settingValue struct {
	text       string
	start, end int
}

func (v settingValue) replace(src string, item setting, value string) string {
	if v.text == "" {
		indent := ""
		if item.scope != "" {
			indent = "    "
		}
		if v.start > 0 && src[v.start-1] != '\n' {
			indent = "\n" + indent
		}
		value = indent + item.key + " " + value + ";\n"
	}
	return src[:v.start] + value + src[v.end:]
}

type settingIndex struct {
	ends   map[string][]int
	values map[string][]settingValue
}

func (idx settingIndex) lookup(item setting) (settingValue, error) {
	ends := idx.ends[item.scope]
	if len(ends) != 1 {
		return settingValue{}, fmt.Errorf("无法唯一定位 %s 块，请手动编辑主配置", item.scope)
	}
	values := idx.values[item.scope+"."+item.key]
	switch len(values) {
	case 0:
		return settingValue{start: ends[0], end: ends[0]}, nil
	case 1:
		if values[0].text != "" {
			return values[0], nil
		}
	}
	return settingValue{}, fmt.Errorf("%s 重复或包含复杂参数，请手动编辑主配置", item.key)
}

// Only index top-level statements and direct children of http and events.
// A quoted delimiter, comment or nested server must never become an edit target.
func scanSettings(src string) (settingIndex, error) {
	idx := settingIndex{map[string][]int{"": {len(src)}}, make(map[string][]settingValue)}
	var words []settingValue
	var scope string
	depth := 0
	invalid := fmt.Errorf("无法识别配置结构，请检查或手动编辑主配置")
	for i := 0; i < len(src); {
		switch src[i] {
		case ' ', '\t', '\r', '\n':
			i++
		case '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case '{':
			if len(words) == 0 {
				return idx, invalid
			}
			if depth == 0 {
				scope = words[0].text
			}
			depth++
			words = words[:0]
			i++
		case '}':
			if len(words) != 0 || depth == 0 {
				return idx, invalid
			}
			depth--
			if depth == 0 {
				idx.ends[scope] = append(idx.ends[scope], i)
				scope = ""
			}
			i++
		case ';':
			if len(words) == 0 {
				return idx, invalid
			}
			if depth == 0 || depth == 1 && (scope == "events" || scope == "http") {
				key := scope + "." + words[0].text
				var value settingValue
				if len(words) == 2 {
					value = words[1]
				}
				idx.values[key] = append(idx.values[key], value)
			}
			words = words[:0]
			i++
		default:
			start := i
			var quote byte
			for i < len(src) {
				ch := src[i]
				if ch == '\\' {
					i += 2
					continue
				}
				if quote != 0 {
					if ch == quote {
						quote = 0
					}
				} else if ch == '"' || ch == '\'' {
					quote = ch
				} else if ch == '$' && strings.HasPrefix(src[i:], "${") {
					end := strings.IndexByte(src[i:], '}')
					if end < 0 {
						return idx, invalid
					}
					i += end
				} else if strings.IndexByte(" \t\r\n{};", ch) >= 0 {
					break
				}
				i++
			}
			if quote != 0 || i > len(src) {
				return idx, invalid
			}
			words = append(words, settingValue{src[start:i], start, i})
		}
	}
	if depth != 0 || len(words) > 0 {
		return idx, invalid
	}
	return idx, nil
}
