package container

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/storage"
)

func sharedDir() string { return filepath.Join(containerDataRoot, "conf.d", "common") }

func containerChanges(edits []common.Edit) []configChange {
	var changes []configChange
	for _, f := range edits {
		changes = append(changes, configChange{path: f.Path, before: f.Before, exists: f.Exists, after: f.After, remove: f.Remove})
	}
	return changes
}

func sharedChanges(merge bool) ([]configChange, error) {
	loader := filepath.Join(containerDataRoot, "conf.d", common.UpgradeFilename)
	edits, err := common.PlanShared(sharedDir(), loader, common.ContainerDir, true, merge)
	return containerChanges(edits), err
}

func (c console) sharedMenu(target nginxContainer) error {
	if err := target.checkMount(); err != nil {
		return err
	}
	menu := common.SharedMenu{View: c.v, Dir: sharedDir(), Page: c.page,
		Save: func(edits []common.Edit) error {
			return c.confirmConfigs(target, containerChanges(edits))
		},
		Migrate: func() error {
			changes, err := migrateContainerProxies()
			if err != nil {
				return err
			}
			return c.confirmConfigs(target, changes)
		},
	}
	return menu.Run()
}

func migrateContainerProxies() ([]configChange, error) {
	dir := filepath.Join(containerDataRoot, "conf.d")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var changes []configChange
	found, merge := false, false
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasSuffix(name, ".conf") || strings.HasPrefix(name, ".") || name == common.UpgradeFilename || name == "default.conf" {
			continue
		}
		path := filepath.Join(dir, name)
		f, err := readChange(path, "")
		if err != nil {
			return nil, err
		}
		parsed, err := common.InspectSource(f.before, path, "http")
		if err != nil || parsed.Kind == "unknown" {
			if common.UsesSplitFiles(f.before) {
				return nil, fmt.Errorf("手动修改的站点仍引用旧版公共文件，请先核对 %s", path)
			}
			fmt.Println("跳过未识别或手动修改的配置", path)
			continue
		}
		if parsed.Kind != "proxy" {
			continue
		}
		split := common.UsesSplitFiles(f.before)
		merge = merge || split
		found = true
		text := f.before
		if split {
			text, err = common.RemoveSplitIncludes(text, parsed.Config)
			if err != nil {
				return nil, err
			}
			parsed, err = common.InspectSource(text, path, "http")
			if err != nil {
				return nil, err
			}
		}
		if split || parsed.Source == common.SourceIndependent {
			text, err = common.RemoveInlinedCommon(text, parsed.PrimaryServer(), sharedDir(), common.ContainerDir)
			if err != nil {
				return nil, err
			}
		}
		f.after = text
		if f.before != f.after {
			changes = append(changes, f)
		}
	}
	if !found {
		return nil, nil
	}
	extra, err := sharedChanges(merge)
	if err != nil {
		return nil, err
	}
	return append(extra, changes...), nil
}

func (c console) overrideProxy(target nginxContainer, site containerSite, path string) error {
	c.page("站点独立参数")
	f := common.Form{V: c.v}
	size, timeout, buffer := 1024, 300, false
	local := common.Overrides{}
	if data, exists, err := storage.ReadRegularFile(path); err == nil && exists {
		if parsed, perr := common.InspectSource(string(data), path, "http"); perr == nil {
			if parsed.Source == common.SourceCustom || parsed.Source == common.SourceUnknown {
				return fmt.Errorf("站点引用了自定义公共配置，无法可靠判断继承关系，请手动编辑高级参数")
			}
			if parsed.Overrides.SizeSet {
				size, local.Size = parsed.SizeMB, true
			}
			if parsed.Overrides.TimeoutSet {
				timeout, local.Timeout = parsed.Timeout, true
			}
			if parsed.Overrides.BufferSet {
				buffer, local.Buffer = parsed.Buffer, true
			}
			site.Independent = parsed.Source == common.SourceIndependent
		}
	}
	if local.Size {
		site.SizeMB = size
	} else {
		site.SizeMB = 1024
	}
	if local.Timeout {
		site.Timeout = timeout
	} else {
		site.Timeout = 300
	}
	site.Buffer = buffer
	site.Local = local
	if site.Independent {
		size = f.Number("请求体上限 MB，=0 不限", size)
		timeout = f.Number("代理读写超时（秒）", timeout)
		if f.Err == nil && (timeout < 1 || timeout > 86400) {
			f.Err = fmt.Errorf("代理读写超时无效，请输入 1-86400")
		}
		buffer = f.Yes("响应缓冲", buffer)
		if f.Err != nil {
			return f.Err
		}
		site.SizeMB, site.Timeout, site.Buffer = size, timeout, buffer
		site.Local = common.Overrides{Size: true, Timeout: true, Buffer: true}
	} else {
		size, site.Local.Size = common.OverrideNumber(&f, "请求体上限 MB，=0 不限", size, 1024, 0, 1000000, local.Size)
		timeout, site.Local.Timeout = common.OverrideNumber(&f, "代理读写超时（秒）", timeout, 300, 1, 86400, local.Timeout)
		buffer, site.Local.Buffer = common.OverrideBuffer(&f, buffer, local.Buffer)
		if f.Err != nil {
			return f.Err
		}
		site.SizeMB, site.Timeout, site.Buffer = size, timeout, buffer
	}
	data, exists, err := storage.ReadRegularFile(path)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("配置文件不存在：%s", path)
	}
	text := string(data)
	parsed, err := common.InspectSource(text, path, "http")
	if err != nil {
		return err
	}
	apply := func(key, value string) error {
		var e error
		text, e = common.SetOverride(text, parsed, key, value)
		if e != nil {
			return e
		}
		parsed, e = common.InspectSource(text, path, "http")
		return e
	}
	sizeVal := fmt.Sprintf("%dm", site.SizeMB)
	if site.SizeMB == 0 {
		sizeVal = "0"
	}
	timeoutVal := fmt.Sprintf("%ds", site.Timeout)
	bufferVal := "off"
	if site.Buffer {
		bufferVal = "on"
	}
	if site.Independent {
		if err := apply("size", sizeVal); err != nil {
			return err
		}
		if err := apply("timeout", timeoutVal); err != nil {
			return err
		}
		if err := apply("buffer", bufferVal); err != nil {
			return err
		}
	} else {
		if site.Local.Size {
			if err := apply("size", sizeVal); err != nil {
				return err
			}
		} else if err := apply("size", ""); err != nil {
			return err
		}
		if site.Local.Timeout {
			if err := apply("timeout", timeoutVal); err != nil {
				return err
			}
		} else if err := apply("timeout", ""); err != nil {
			return err
		}
		if site.Local.Buffer {
			if err := apply("buffer", bufferVal); err != nil {
				return err
			}
		} else if err := apply("buffer", ""); err != nil {
			return err
		}
	}
	change, err := readChange(path, text)
	if err != nil {
		return err
	}
	if change.before == text {
		return nil
	}
	return c.saveContainerConfigs(target, &change)
}
