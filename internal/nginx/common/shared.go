package common

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"snail_tool/internal/nginx/templates"
	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

var SharedFiles = []struct{ Name, Label string }{
	{"ssl.conf", "SSL 与安全配置"},
	{"proxy.conf", "反向代理配置"},
	{"websocket.conf", "WebSocket 配置"},
}

type Edit struct {
	Path, Before, After string
	Exists, Remove      bool
}

func LoadEdit(path, after string) (Edit, error) {
	data, exists, err := storage.ReadRegularFile(path)
	return Edit{Path: path, Before: string(data), After: after, Exists: exists}, err
}

func (e Edit) Matches(text string, exists bool) bool { return e.Exists == exists && e.Before == text }

// PlanShared preserves existing snippets unless explicitly merging the old layout. The old standalone map is
// replaced by an include only if it still matches the original template.
func PlanShared(dir, loader, includeDir string, websocket, merge bool) ([]Edit, error) {
	var changes []Edit
	if merge {
		var err error
		changes, err = mergeShared(dir)
		if err != nil {
			return nil, err
		}
	} else if err := checkLayout(dir); err != nil {
		return nil, err
	}
	for _, spec := range SharedFiles {
		f, err := LoadEdit(filepath.Join(dir, spec.Name), templates.Default(spec.Name))
		if err != nil {
			return nil, err
		}
		if !f.Exists {
			changes = append(changes, f)
		}
	}
	if websocket {
		f, err := LoadEdit(loader, "include "+includeDir+"/websocket.conf;\n")
		if err != nil {
			return nil, err
		}
		if f.Exists && f.Before != f.After && f.Before != UpgradeMap {
			return nil, fmt.Errorf("已有自定义 WebSocket 配置，请核对 %s", loader)
		}
		if !f.Exists || f.Before != f.After {
			changes = append(changes, f)
		}
	}
	return changes, nil
}

func EditDraft(path, text string) (string, error) {
	var editor string
	for _, name := range []string{"vim", "vi", "nano"} {
		if system.CommandExists(name) {
			editor = name
			break
		}
	}
	if editor == "" {
		return "", fmt.Errorf("请安装 vim、vi 或 nano")
	}
	draft, err := os.CreateTemp("", "snail-nginx-*.conf")
	if err != nil {
		return "", err
	}
	tmp := draft.Name()
	defer os.Remove(tmp)
	_, err = draft.WriteString(text)
	if err = errors.Join(err, draft.Close()); err != nil {
		return "", err
	}
	fmt.Println("编辑草稿", path)
	if err = system.Run(editor, tmp); err != nil {
		return "", err
	}
	data, ok, err := storage.ReadRegularFile(tmp)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ui.ErrReturnToMenu
	}
	return string(data), nil
}

type SharedMenu struct {
	View    *ui.UI
	Dir     string
	Page    func(...string)
	Save    func([]Edit) error
	Migrate func() error
}

func (m SharedMenu) Run() error {
	for !m.View.InputEnded() {
		files := make([]Edit, 0, len(SharedFiles))
		group := MenuGroup{Title: "公共配置"}
		for _, spec := range SharedFiles {
			f, err := LoadEdit(filepath.Join(m.Dir, spec.Name), templates.Default(spec.Name))
			if err != nil {
				return err
			}
			files = append(files, f)
			state := "默认"
			if !f.Exists {
				state = "未创建"
			} else if f.Before != f.After {
				state = "自定义"
			}
			group.Items = append(group.Items, spec.Label)
			group.Hints = append(group.Hints, spec.Name+" · "+state)
		}
		draw := func() {
			m.Page()
			ui.PrintInfoCard("公共配置", ui.CardField{Label: "目录", Value: m.Dir}, ui.CardField{Label: "影响范围", Value: "当前实例中引用这些文件的反向代理"})
			fmt.Println()
		}
		i, err := PickGroupsPage(m.View, []MenuGroup{group, {
			Title: "批量操作",
			Items: []string{"已有反代接入公共配置", "恢复全部默认模板", "恢复单个默认模板"},
			Hints: []string{"迁移内联或六文件模板，保留站点独立设置", "替换当前实例的三份公共文件", "选择某一份公共文件恢复内置模板"},
		}}, draw)
		if err != nil {
			return err
		}
		ui.RunAction(m.View, "公共配置操作失败", func() error {
			if i != len(files) {
				if err := checkLayout(m.Dir); err != nil {
					return err
				}
			}
			switch i {
			case len(files):
				return m.Migrate()
			case len(files) + 1:
				var reset []Edit
				for _, f := range files {
					if !f.Exists || f.Before != f.After {
						reset = append(reset, f)
					}
				}
				return m.Save(reset)
			case len(files) + 2:
				return m.restoreOne(files)
			default:
				return m.detail(files[i])
			}
		})
	}
	return ui.ErrReturnToMenu
}

func (m SharedMenu) restoreOne(files []Edit) error {
	items := make([]string, len(files))
	hints := make([]string, len(files))
	for i, f := range files {
		items[i] = filepath.Base(f.Path)
		switch {
		case !f.Exists:
			hints[i] = "未创建，将使用内置模板创建"
		case f.Before == f.After:
			hints[i] = "已是默认模板"
		default:
			hints[i] = "替换为内置默认模板"
		}
	}
	i, err := PickGroupsPage(m.View, []MenuGroup{{Title: "选择要恢复的公共文件", Items: items, Hints: hints}}, nil)
	if err != nil {
		return err
	}
	f := files[i]
	if f.Exists && f.Before == f.After {
		fmt.Println("公共配置已是默认模板", f.Path)
		return nil
	}
	return m.Save([]Edit{f})
}

func (m SharedMenu) detail(f Edit) error {
	for !m.View.InputEnded() {
		text := f.Before
		if !f.Exists {
			text = f.After
		}
		draw := func() {
			m.Page(filepath.Base(f.Path))
			if !f.Exists {
				fmt.Println("文件尚未创建，以下为内置模板。")
			}
			fmt.Println(f.Path)
			fmt.Println(text)
		}
		i, err := PickPage(m.View, []string{"编辑公共配置", "恢复默认模板"}, draw)
		if err != nil {
			return err
		}
		change := f
		if i == 0 {
			change.After, err = EditDraft(f.Path, text)
			if errors.Is(err, ui.ErrReturnToMenu) {
				continue
			}
			if err != nil {
				return err
			}
		}
		if strings.TrimSpace(change.After) == "" {
			return fmt.Errorf("公共配置不能为空")
		}
		if change.Exists && change.Before == change.After {
			return ui.ErrReturnToMenu
		}
		err = m.Save([]Edit{change})
		if errors.Is(err, ui.ErrReturnToMenu) {
			continue
		}
		return err
	}
	return ui.ErrReturnToMenu
}
