package system

import (
	"fmt"
	"path/filepath"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/ui"
)

var fallbackConfig = common.FallbackConfig

const fallbackName = "00-default"

func (m manager) fallbackPath() string {
	return filepath.Join(m.dir("http"), fallbackName+".conf")
}

type fallbackState struct {
	exists   bool
	disabled bool
	current  bool
	outdated bool
	attached bool
	path     string
	text     string
}

func (m manager) inspectFallback(files []file, main string) fallbackState {
	state := fallbackState{
		path:     m.fallbackPath(),
		attached: strings.Contains(main, m.block("http")),
	}
	for _, f := range files {
		if strings.TrimSuffix(f.Path, ".off") != m.fallbackPath() {
			continue
		}
		state.exists = true
		state.disabled = strings.HasSuffix(f.Path, ".off")
		state.path = f.Path
		state.text = f.Text
		break
	}
	if state.exists {
		state.current = state.text == fallbackConfig
		state.outdated = common.IsOutdatedFallback(state.text, fallbackConfig)
	}
	return state
}

func (s fallbackState) field() ui.CardField {
	field := ui.CardField{Label: "默认兜底"}
	switch {
	case !s.exists:
		field.Value = "未创建"
		field.Detail = "可执行 d 创建默认兜底配置"
	case s.disabled:
		field.Value = "已停用"
		switch {
		case s.current:
			field.Detail = "可执行 e 启用默认兜底配置"
		case s.outdated:
			field.Detail = "默认模板已更新；可执行 d 恢复模板（保持停用）"
		default:
			field.Detail = "当前为同名自定义文件；可执行 d 恢复模板或 e 启用"
		}
	case s.outdated:
		field.Value = "默认模板已更新"
		field.Detail = "可执行 d 恢复默认兜底配置"
	case !s.current:
		field.Value = "同名文件，需核对"
		field.Detail = "可执行 d 恢复默认兜底配置"
	case !s.attached:
		field.Value = "未接入"
		field.Detail = "可执行 d 接入 HTTP 托管入口"
	default:
		field.Value = "已接入"
	}
	return field
}

func (s fallbackState) action() (label, hint string, ok bool) {
	switch {
	case !s.exists:
		return "创建默认兜底配置", "拒绝未匹配的 HTTP 请求与 TLS 握手", true
	case s.disabled:
		if s.current {
			return "", "", false
		}
		return "恢复默认兜底模板", "更新已停用模板，恢复后保持停用", true
	case s.current:
		if s.attached {
			return "", "", false
		}
		return "接入默认兜底配置", "将 HTTP 托管入口写入主配置", true
	case s.outdated:
		return "恢复默认兜底配置", "默认模板已更新，覆盖前会备份", true
	default:
		return "恢复默认兜底配置", "用默认模板覆盖同名文件，覆盖前会备份", true
	}
}

// Never take ownership of an unrelated or deliberately disabled file.
func (m manager) fallbackChange() ([]change, error) {
	f, err := read(m.fallbackPath())
	if err != nil {
		return nil, err
	}
	if f.Exists {
		if f.Text != fallbackConfig {
			if common.IsOutdatedFallback(f.Text, fallbackConfig) {
				return nil, fmt.Errorf("默认兜底模板已更新，请先在站点与转发中恢复默认兜底配置：%s", f.Path)
			}
			return nil, fmt.Errorf("已有同名配置，内容与兜底模板不同，请先核对 %s", f.Path)
		}
		return nil, nil
	}
	off, err := read(f.Path + ".off")
	if err != nil {
		return nil, err
	}
	if off.Exists {
		return nil, fmt.Errorf("存在已停用的兜底配置，请先核对 %s", off.Path)
	}
	return []change{f.set(fallbackConfig)}, nil
}

func (c console) createFallback() error {
	c.page("创建默认兜底配置")
	batch, err := c.fallbackChange()
	if err != nil {
		return err
	}
	if len(batch) == 0 {
		fmt.Println("默认兜底配置已存在", c.fallbackPath())
		main, err := read(c.main)
		if err != nil {
			return err
		}
		if !strings.Contains(main.Text, c.block("http")) {
			fmt.Println("请在「全局配置 → 托管目录管理」中检查 HTTP 接入。")
		}
		return nil
	}
	extra, err := c.newConfigInclude("http")
	if err != nil {
		return err
	}
	return c.save(append(batch, extra...))
}

func (c console) handleFallback() error {
	files, err := c.list()
	if err != nil {
		return err
	}
	main, err := read(c.main)
	if err != nil {
		return err
	}
	state := c.inspectFallback(files, main.Text)
	switch {
	case !state.exists:
		return c.createFallback()
	case state.disabled:
		if state.current {
			fmt.Println("已停用的默认兜底配置已是最新模板", state.path)
			return nil
		}
		c.page("恢复默认兜底模板")
		fmt.Println("将更新已停用的默认兜底配置，保持停用状态。")
		f, err := read(state.path)
		if err != nil {
			return err
		}
		return c.save([]change{f.set(fallbackConfig)})
	case !state.current:
		c.page("恢复默认兜底配置")
		if state.outdated {
			fmt.Println("默认兜底模板已更新，将用最新模板覆盖当前文件，原内容会先进入备份历史。")
		} else {
			fmt.Println("将用默认模板覆盖同名文件，原内容会先进入备份历史。")
		}
		f, err := read(c.fallbackPath())
		if err != nil {
			return err
		}
		extra, err := c.attach("http")
		if err != nil {
			return err
		}
		return c.save(append([]change{f.set(fallbackConfig)}, extra...))
	case !state.attached:
		c.page("接入默认兜底配置")
		extra, err := c.attach("http")
		if err != nil {
			return err
		}
		return c.save(extra)
	default:
		fmt.Println("默认兜底配置已是最新模板", state.path)
		return nil
	}
}

func (c console) enableFallback() error {
	src := c.fallbackPath() + ".off"
	dst := c.fallbackPath()
	off, err := read(src)
	if err != nil {
		return err
	}
	if !off.Exists {
		return fmt.Errorf("未找到已停用的默认兜底配置：%s", src)
	}
	target, err := read(dst)
	if err != nil {
		return err
	}
	if target.Exists {
		return fmt.Errorf("默认兜底配置已存在：%s", dst)
	}
	extra, err := c.attach("http")
	if err != nil {
		return err
	}
	next := off
	next.Path = dst
	batch := []change{off.remove(), {target, next}}
	batch = append(batch, extra...)
	c.page("启用默认兜底配置")
	if off.Text != fallbackConfig {
		fmt.Println("提示：当前停用的默认兜底不是最新模板，启用后可执行 d 恢复默认兜底配置。")
	}
	return c.save(batch)
}

func (m manager) fallbackStatus(files []file, main string) ui.CardField {
	return m.inspectFallback(files, main).field()
}
