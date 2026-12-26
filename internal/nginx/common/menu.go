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

// ProxyTargetHintCard prints supported proxy target forms above the target prompt.
func ProxyTargetHintCard(multiple, allowStatic bool) {
	var fields []ui.CardField
	if allowStatic {
		fields = append(fields, ui.CardField{Label: "静态首页", Value: "留空", Detail: "不代理，使用默认静态首页"})
	}
	fields = append(fields,
		ui.CardField{Label: "端口", Value: "8080", Detail: "快捷写法，等价于 http://127.0.0.1:8080"},
		ui.CardField{Label: "主机 / URL", Value: "127.0.0.1:3000 或 https://backend.example.com", Detail: "省略协议默认 http；只填协议、主机和端口，不含路径"},
	)
	if multiple {
		fields = append(fields, ui.CardField{Label: "多目标", Value: "8080|127.0.0.1:3000", Detail: "用 | 分隔且不加空格，仅支持 HTTP 目标"})
	}
	fields = append(fields, ui.CardField{Label: "选择容器", Value: "d", Detail: "选择运行中容器已发布的 TCP 端口映射"})
	ui.PrintInfoCard("代理目标提示", fields...)
}

// DomainHintCard prints accepted domain forms above the domain prompt.
func DomainHintCard() {
	ui.PrintInfoCard("域名规则",
		ui.CardField{Label: "普通域名", Value: "www.example.com", Detail: "只填域名，不含 http://、路径和端口"},
		ui.CardField{Label: "泛域名", Value: "*.example.com", Detail: "匹配所有子域名，HTTPS 需泛域名证书"},
		ui.CardField{Label: "格式限制", Value: "字母、数字、连字符", Detail: "自动转小写；不支持下划线、空格和连续点"},
	)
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
	drawMenuItems(items)
	return Choose(view, len(items))
}

// PickPage redraws the page header and items before retrying an invalid choice.
func PickPage(view *ui.UI, items []string, drawPage func()) (int, error) {
	if len(items) == 0 {
		return 0, fmt.Errorf("暂无可选项目")
	}
	return ChooseDrawing(view, len(items), func() {
		if drawPage != nil {
			drawPage()
		}
		drawMenuItems(items)
	})
}

func drawMenuItems(items []string) {
	for i, name := range items {
		ui.MenuOption(strconv.Itoa(i+1), name)
	}
	ui.MenuExit("0/q", "返回")
}

type MenuGroup struct {
	Title string
	Items []string
	Hints []string
}

func PickGroups(view *ui.UI, groups []MenuGroup) (int, error) {
	total, err := drawMenuGroups(groups)
	if err != nil {
		return 0, err
	}
	return Choose(view, total)
}

// PickGroupsPage redraws the page header and grouped menu before retrying.
func PickGroupsPage(view *ui.UI, groups []MenuGroup, drawPage func()) (int, error) {
	total := 0
	for _, group := range groups {
		total += len(group.Items)
	}
	if total == 0 {
		return 0, fmt.Errorf("暂无可选项目")
	}
	return ChooseDrawing(view, total, func() {
		if drawPage != nil {
			drawPage()
		}
		_, _ = drawMenuGroups(groups)
	})
}

func drawMenuGroups(groups []MenuGroup) (int, error) {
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
	return len(items), nil
}

func Choose(view *ui.UI, total int) (int, error) {
	for {
		s, e := view.AskRequired("请选择：")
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

// ChooseDrawing redraws the full page and reports the invalid choice before
// prompting again. draw must render the page including its menu rows.
func ChooseDrawing(view *ui.UI, total int, draw func()) (int, error) {
	invalid := false
	for {
		if draw != nil {
			draw()
		}
		if invalid {
			ui.InvalidChoice()
			invalid = false
		}
		s, e := view.AskRequired("请选择：")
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
		invalid = true
	}
}
