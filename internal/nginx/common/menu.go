package common

import (
	"fmt"
	"strconv"
	"strings"

	"snail_tool/internal/ui"
)

type Form struct {
	V   *ui.UI
	Err error
}

func (f *Form) Ask(label, def string) string {
	if f.Err != nil {
		return def
	}
	if def != "" {
		label += " [" + def + "]"
	}
	s, e := f.V.Ask(label + "：")
	if e != nil {
		f.Err = e
		return def
	}
	if ui.IsReturnChoice(s) {
		f.Err = ui.ErrReturnToMenu
		return def
	}
	if s == "-" {
		return ""
	}
	if s == "" {
		return def
	}
	return s
}

func (f *Form) Number(label string, def int) int {
	raw := f.Ask(label, strconv.Itoa(def))
	if f.Err != nil {
		return def
	}
	if raw == "" {
		return 0
	}
	n, e := strconv.Atoi(raw)
	if e != nil || n < 0 || n > 1000000 {
		f.Err = fmt.Errorf("%s 数值无效", label)
	}
	return n
}

func (f *Form) Yes(label string, def bool) bool {
	d := "n"
	if def {
		d = "y"
	}
	switch strings.ToLower(f.Ask(label+" (y/n)", d)) {
	case "y", "yes":
		return true
	case "n", "no":
		return false
	}
	f.Err = fmt.Errorf("请输入 y 或 n")
	return false
}

func Confirm(view *ui.UI, label string) error {
	yes, e := view.Confirm(label + " (y/N)：")
	if e != nil {
		return e
	}
	if !yes {
		return ui.ErrReturnToMenu
	}
	return nil
}

func Pick(view *ui.UI, items []string) (int, error) {
	if len(items) == 0 {
		return 0, fmt.Errorf("暂无可选项目")
	}
	for i, name := range items {
		ui.MenuOption(strconv.Itoa(i+1), name)
	}
	ui.MenuExit("0/q", "返回")
	return Choose(view, len(items))
}

type MenuGroup struct {
	Title string
	Items []string
}

func PickGroups(view *ui.UI, groups []MenuGroup) (int, error) {
	var items []string
	for i, group := range groups {
		if i > 0 {
			fmt.Println()
		}
		if group.Title != "" {
			ui.MenuSection(group.Title)
		}
		for _, name := range group.Items {
			items = append(items, name)
			ui.MenuOption(strconv.Itoa(len(items)), name)
		}
	}
	if len(items) == 0 {
		return 0, fmt.Errorf("暂无可选项目")
	}
	ui.MenuExit("0/q", "返回")
	return Choose(view, len(items))
}

func Choose(view *ui.UI, total int) (int, error) {
	for {
		s, e := view.Ask("请选择：")
		if e != nil {
			return 0, e
		}
		if ui.IsReturnChoice(s) {
			return 0, ui.ErrReturnToMenu
		}
		n, e := strconv.Atoi(s)
		if e == nil && n > 0 && n <= total {
			return n - 1, nil
		}
		ui.InvalidChoice()
	}
}
