package container

import (
	"fmt"
	"path/filepath"

	"snail_tool/internal/nginx/common"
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
	paths, err := filepath.Glob(filepath.Join(containerDataRoot, "conf.d", "snail-*.conf"))
	if err != nil {
		return nil, err
	}
	var changes []configChange
	found, merge := false, false
	for _, path := range paths {
		f, err := readChange(path, "")
		if err != nil {
			return nil, err
		}
		s, ok := decodeContainerSite(f.before)
		if !ok {
			if common.UsesSplitFiles(f.before) {
				return nil, fmt.Errorf("手动修改的站点仍引用旧版公共文件，请先核对 %s", path)
			}
			fmt.Println("跳过未识别或手动修改的配置", path)
			continue
		}
		if s.Target == "" {
			continue
		}
		merge = merge || common.UsesSplitFiles(f.before)
		found = true
		s.Independent = false
		f.after, err = s.render()
		if err != nil {
			return nil, err
		}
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
	size, timeout := 1024, 300
	if site.Local.Size {
		size = site.SizeMB
	}
	if site.Local.Timeout {
		timeout = site.Timeout
	}
	if site.Independent {
		size = f.Number("请求体上限 MB，=0 不限", size)
		timeout = f.Number("代理读写超时（秒）", timeout)
		if f.Err == nil && (timeout < 1 || timeout > 86400) {
			f.Err = fmt.Errorf("代理读写超时无效，请输入 1-86400")
		}
		buffer := f.Yes("响应缓冲", site.Buffer)
		if f.Err != nil {
			return f.Err
		}
		site.SizeMB, site.Timeout, site.Buffer = size, timeout, buffer
		site.Local = common.Overrides{Size: true, Timeout: true, Buffer: true}
	} else {
		site.SizeMB, site.Local.Size = common.OverrideNumber(&f, "请求体上限 MB，=0 不限", size, 1024, 0, 1000000, site.Local.Size)
		site.Timeout, site.Local.Timeout = common.OverrideNumber(&f, "代理读写超时（秒）", timeout, 300, 1, 86400, site.Local.Timeout)
		site.Buffer, site.Local.Buffer = common.OverrideBuffer(&f, site.Buffer, site.Local.Buffer)
		if f.Err != nil {
			return f.Err
		}
	}
	if !site.Local.Size {
		site.SizeMB = 0
	}
	if !site.Local.Timeout {
		site.Timeout = 0
	}
	text, err := site.render()
	if err != nil {
		return err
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
