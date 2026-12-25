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

// Never take ownership of an unrelated or deliberately disabled file.
func (m manager) fallbackChange() ([]change, error) {
	f, err := read(m.fallbackPath())
	if err != nil {
		return nil, err
	}
	if f.Exists {
		if f.Text != fallbackConfig {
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

func (m manager) fallbackStatus(files []file, main string) ui.CardField {
	field := ui.CardField{Label: "默认兜底", Value: "未创建"}
	for _, f := range files {
		if strings.TrimSuffix(f.Path, ".off") != m.fallbackPath() {
			continue
		}
		switch {
		case strings.HasSuffix(f.Path, ".off"):
			field.Value = "已停用"
		case f.Text != fallbackConfig:
			field.Value = "同名文件，需核对"
		case !strings.Contains(main, m.block("http")):
			field.Value = "未接入"
		default:
			field.Value = "已接入"
		}
		break
	}
	return field
}
