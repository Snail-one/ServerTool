package common

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"snail_tool/internal/ui"
)

// RunSteps runs prompt steps with 0 going back to the previous page and
// q/cancel returning ErrCancelAction without replaying earlier pages.
func RunSteps(steps ...ui.PromptStep) error {
	var history []int
	for index := 0; index < len(steps); {
		step := steps[index]
		if step.Enabled != nil && !step.Enabled() {
			index++
			continue
		}
		err := step.Run()
		if errors.Is(err, ui.ErrCancelAction) {
			return ui.ErrCancelAction
		}
		if errors.Is(err, ui.ErrReturnToMenu) {
			if len(history) == 0 {
				return ui.ErrReturnToMenu
			}
			index = history[len(history)-1]
			history = history[:len(history)-1]
			continue
		}
		if err != nil {
			return err
		}
		history = append(history, index)
		index++
	}
	return nil
}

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
	s, e := f.V.Ask(label + "（0/q 返回）：")
	if e != nil {
		f.Err = e
		return def
	}
	s = strings.TrimSpace(s)
	if s == "0" {
		f.Err = ui.ErrReturnToMenu
		return def
	}
	if ui.IsReturnChoice(s) {
		f.Err = ui.ErrCancelAction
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
	for {
		value, err := view.Ask(label + " (y/N)：")
		if err != nil {
			return err
		}
		value = strings.TrimSpace(value)
		if value == "0" {
			return ui.ErrReturnToMenu
		}
		if ui.IsReturnChoice(value) {
			return ui.ErrCancelAction
		}
		switch strings.ToLower(value) {
		case "y", "yes":
			return nil
		case "", "n", "no":
			return ui.ErrCancelAction
		default:
			fmt.Println(ui.WarningText("请输入 y 或 n，或输入 0/q 返回"))
		}
	}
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
	Hints []string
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
		for index, name := range group.Items {
			items = append(items, name)
			key := strconv.Itoa(len(items))
			hint := ""
			if index < len(group.Hints) {
				hint = group.Hints[index]
			}
			if hint != "" {
				ui.MenuOptionHint(key, name, hint)
			} else {
				ui.MenuOption(key, name)
			}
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
