package container

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/config"
	"snail_tool/internal/storage"
	"snail_tool/internal/ui"
)

type containerSetting struct {
	key, label, hint string
	valid            *regexp.Regexp
}

var (
	containerSwitchFormat = regexp.MustCompile("^(on|off)$")
	containerBodySize     = regexp.MustCompile("^[0-9]+[kKmMgG]?$")
	containerTimeout      = regexp.MustCompile("^[0-9]+(ms|[smhdw])?$")
)

var containerHTTPSettings = []containerSetting{
	{"client_max_body_size", "请求体大小限制", "字节或带 k/m/g 的大小，如 100m，=0 不限大小", containerBodySize},
	{"keepalive_timeout", "长连接超时", "秒数或带单位的时间，如 30s、2m、1h，=0 表示零", containerTimeout},
	{"gzip", "Gzip 压缩", "on 开启，off 关闭", containerSwitchFormat},
	{"sendfile", "文件直传", "on 开启，off 关闭", containerSwitchFormat},
	{"tcp_nopush", "合并发送数据包", "on 开启，off 关闭", containerSwitchFormat},
	{"tcp_nodelay", "立即发送小包", "on 开启，off 关闭", containerSwitchFormat},
}

var containerSecuritySettings = []containerSetting{
	{"server_tokens", "显示版本信息", "on 开启，off 关闭", containerSwitchFormat},
	{"client_body_timeout", "请求体读取超时", "秒数或带单位的时间，如 30s、2m、1h，=0 表示零", containerTimeout},
	{"client_header_timeout", "请求头读取超时", "秒数或带单位的时间，如 30s、2m、1h，=0 表示零", containerTimeout},
	{"send_timeout", "响应发送超时", "秒数或带单位的时间，如 30s、2m、1h，=0 表示零", containerTimeout},
}

func containerGlobalSettingPath() string {
	return filepath.Join(containerDataRoot, "conf.d", "00-global.conf")
}

func containerSettingValue(src, key string) (string, error) {
	if strings.TrimSpace(src) == "" {
		return "", nil
	}
	cfg, err := config.Parse(src)
	if err != nil {
		return "", err
	}
	var values []string
	for _, directive := range cfg.Directives {
		if directive.Name != key {
			continue
		}
		if directive.Block || len(directive.Args) != 1 {
			return "", fmt.Errorf("%s 配置形式无法识别，请手动编辑", key)
		}
		values = append(values, directive.Arg(0))
	}
	switch len(values) {
	case 0:
		return "", nil
	case 1:
		return values[0], nil
	default:
		return "", fmt.Errorf("%s 重复配置，请手动编辑", key)
	}
}

func setContainerSetting(src, key, value string) (string, error) {
	if strings.TrimSpace(src) == "" {
		src = "# ServerTool container global HTTP settings\n"
	}
	cfg, err := config.Parse(src)
	if err != nil {
		return "", err
	}
	var matches []*config.Directive
	for _, directive := range cfg.Directives {
		if directive.Name == key {
			matches = append(matches, directive)
		}
	}
	if len(matches) > 1 {
		return "", fmt.Errorf("%s 重复配置，请手动编辑", key)
	}
	if len(matches) == 1 {
		edit, err := config.SetDirective(src, matches[0], key, value)
		if err != nil {
			return "", err
		}
		return config.ApplyEdits(src, []config.Edit{edit})
	}
	if !strings.HasSuffix(src, "\n") {
		src += "\n"
	}
	return src + key + " " + value + ";\n", nil
}

func removeContainerSetting(src, key string) (string, error) {
	if strings.TrimSpace(src) == "" {
		return src, nil
	}
	cfg, err := config.Parse(src)
	if err != nil {
		return "", err
	}
	var matches []*config.Directive
	for _, directive := range cfg.Directives {
		if directive.Name == key {
			matches = append(matches, directive)
		}
	}
	if len(matches) == 0 {
		return src, nil
	}
	if len(matches) > 1 {
		return "", fmt.Errorf("%s 重复配置，请手动编辑", key)
	}
	return config.ApplyEdits(src, []config.Edit{config.RemoveDirective(src, matches[0])})
}

func (c console) containerSettingsMenu(container nginxContainer, title string, items []containerSetting) error {
	path := containerGlobalSettingPath()
	for !c.v.InputEnded() {
		data, exists, err := storage.ReadRegularFile(path)
		if err != nil {
			return err
		}
		text := string(data)
		draw := func() {
			c.page("全局配置", title)
			fmt.Println("仅显示容器全局配置文件中直接设置的值，未设置时使用镜像默认值。")
			fmt.Println()
			for i, item := range items {
				value, err := containerSettingValue(text, item.key)
				status := value
				switch {
				case !exists || value == "":
					if err != nil {
						status = "需手动编辑"
					} else {
						status = ui.MutedText("未设置")
					}
				case err != nil:
					status = "需手动编辑"
				case value == "on":
					status = ui.StateText("已开启", true)
				case value == "off":
					status = "已关闭"
				}
				ui.MenuOptionStatusHint(fmt.Sprint(i+1), item.label, status, item.key)
			}
			ui.MenuExit("0/q", "返回")
		}
		choice, err := c.chooseDrawing(len(items), draw)
		if err != nil {
			return err
		}
		item := items[choice]
		ui.RunAction(c.v, "修改全局参数失败", func() error {
			return c.editContainerSetting(container, title, item)
		})
	}
	return ui.ErrReturnToMenu
}

func (c console) editContainerSetting(container nginxContainer, title string, item containerSetting) error {
	path := containerGlobalSettingPath()
	data, exists, err := storage.ReadRegularFile(path)
	if err != nil {
		return err
	}
	text := string(data)
	old, err := containerSettingValue(text, item.key)
	if err != nil {
		return err
	}
	c.page("全局配置", title, item.label)
	display := old
	if display == "" {
		display = "未设置"
	}
	ui.PrintInfoCard(item.label,
		ui.CardField{Label: "配置项", Value: item.key},
		ui.CardField{Label: "当前值", Value: display},
		ui.CardField{Label: "格式", Value: item.hint},
		ui.CardField{Label: "配置文件", Value: path},
	)
	fmt.Println()
	f := common.Form{V: c.v}
	value := strings.TrimSpace(f.Ask(item.key+"（"+item.hint+"，输入 - 清除设置）", old))
	if f.Err != nil {
		return f.Err
	}
	if value == old {
		return ui.ErrCancelAction
	}
	var next string
	if value == "" {
		next, err = removeContainerSetting(text, item.key)
	} else {
		if value == "=0" {
			value = "0"
		}
		if !item.valid.MatchString(value) {
			return fmt.Errorf("格式无效，请输入%s", item.hint)
		}
		next, err = setContainerSetting(text, item.key, value)
	}
	if err != nil {
		return err
	}
	if next == text {
		return ui.ErrCancelAction
	}
	change := configChange{path: path, before: text, exists: exists, after: next}
	return c.confirmConfigs(container, []configChange{change})
}
