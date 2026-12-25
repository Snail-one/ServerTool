package system

import (
	"fmt"
	"path/filepath"
	"strings"

	"snail_tool/internal/nginx/common"
)

func changesFor(edits []common.Edit) ([]change, error) {
	var batch []change
	for _, e := range edits {
		f, err := read(e.Path)
		if err != nil {
			return nil, err
		}
		if !e.Matches(f.Text, f.Exists) {
			return nil, fmt.Errorf("%s 已变更，请重新预览", e.Path)
		}
		if e.Remove {
			batch = append(batch, f.remove())
		} else {
			batch = append(batch, f.set(e.After))
		}
	}
	return batch, nil
}

func (m manager) withShared(batch []change, websocket bool) ([]change, error) {
	return m.planShared(batch, websocket, false)
}

func (m manager) planShared(batch []change, websocket, merge bool) ([]change, error) {
	edits, err := common.PlanShared(m.dir("common"), m.upgradePath(), common.SystemDir, websocket, merge)
	if err != nil {
		return nil, err
	}
	extra, err := changesFor(edits)
	if err != nil {
		return nil, err
	}
	return append(batch, extra...), nil
}

func (m manager) withUpgradeMap(batch []change, text string) ([]change, error) {
	ws := common.NeedsUpgradeMap(text)
	if !ws && !strings.Contains(text, "include "+common.SystemDir+"/proxy.conf;") {
		return batch, nil
	}
	return m.withShared(batch, ws)
}

func (c console) sharedMenu() error {
	menu := common.SharedMenu{View: c.v, Dir: c.dir("common"), Page: c.page,
		Save: func(edits []common.Edit) error {
			batch, err := changesFor(edits)
			if err != nil {
				return err
			}
			return c.save(batch)
		},
		Migrate: func() error {
			batch, err := c.migrateProxies()
			if err != nil {
				return err
			}
			return c.save(batch)
		},
	}
	return menu.Run()
}

func (m manager) migrateProxies() ([]change, error) {
	files, err := m.list()
	if err != nil {
		return nil, err
	}
	var batch []change
	ws, found, merge := false, false, false
	for _, f := range m.siteFiles(files) {
		if filepath.Dir(f.Path) != m.dir("http") {
			continue
		}
		parsed, err := common.InspectSource(f.Text, f.Path, "http")
		if err != nil || parsed.Kind == "unknown" {
			if common.UsesSplitFiles(f.Text) {
				return nil, fmt.Errorf("手动修改的站点仍引用旧版公共文件，请先核对 %s", f.Path)
			}
			fmt.Println("跳过未识别或手动修改的配置", f.Path)
			continue
		}
		if parsed.Kind != "proxy" {
			continue
		}
		split := common.UsesSplitFiles(f.Text)
		merge = merge || split
		found = true
		ws = ws || parsed.Socket || common.NeedsUpgradeMap(f.Text)
		text := f.Text
		if split {
			text, err = common.RemoveSplitIncludes(text, parsed.Config)
			if err != nil {
				return nil, err
			}
			parsed, err = common.InspectSource(text, f.Path, "http")
			if err != nil {
				return nil, err
			}
		}
		if split || parsed.Source == common.SourceIndependent {
			text, err = common.RemoveInlinedCommon(text, parsed.PrimaryServer(), m.dir("common"), common.SystemDir)
			if err != nil {
				return nil, err
			}
		}
		if text != f.Text {
			batch = append(batch, f.set(text))
		}
	}
	if !found {
		return nil, nil
	}
	return m.planShared(batch, ws, merge)
}
