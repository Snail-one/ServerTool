package status

import (
	"fmt"
	"strings"

	"snail_tool/internal/ui"
)

type Row struct{ Name, Value, State, Directive, Raw string }
type Report struct {
	Source string
	Rows   []Row
}

func Run(view *ui.UI, load func() (Report, error)) error {
	report, loadErr := load()
	details := false
	for {
		ui.ClearScreen()
		choices := map[string]string{"r": "refresh"}
		if loadErr == nil {
			choices["d"] = "details"
		}
		draw := func() {
			ui.MenuTitle("SSH 管理", "查看生效配置")
			if loadErr != nil {
				ui.PrintWarningCard("无法读取 SSH 生效配置", ui.CardField{Label: "原因", Value: loadErr.Error()})
			} else {
				fmt.Print(formatReport(report, details))
				fmt.Println()
				label := "查看指令与原始值"
				if details {
					label = "返回中文概览"
				}
				ui.MenuSection("快捷操作")
				ui.MenuShortcutHint("d", label, "切换中文概览与原始指令值")
			}
			if loadErr != nil {
				ui.MenuSection("快捷操作")
			}
			ui.MenuShortcutHint("r", "刷新配置", "重新读取 sshd 生效配置")
			ui.MenuExit("0/q", "返回 SSH 管理")
		}
		choice, err := ui.AskMenuChoice(view, "请选择", "", choices, draw)
		if err != nil {
			return err
		}
		if choice == "details" {
			details = !details
		} else {
			report, loadErr = load()
		}
	}
}

func formatReport(report Report, details bool) string {
	var b strings.Builder
	groups := []struct {
		title string
		rows  []Row
	}{{title: "连接与认证"}, {title: "登录限制"}, {title: "转发与环境"}}
	counts := map[string]int{}
	labelWidth, valueWidth := 0, 0
	for _, row := range report.Rows {
		group := 0
		switch row.Directive {
		case "PermitRootLogin", "PermitEmptyPasswords", "AllowUsers", "AllowGroups", "MaxAuthTries":
			group = 1
		case "AllowTcpForwarding", "X11Forwarding", "PermitUserEnvironment":
			group = 2
		}
		if details {
			row.Name, row.Value = row.Directive, row.Raw
			if row.Value == "" {
				row.Value = ui.MutedText("未返回")
			}
		}
		if row.State == "信息" {
			row.State = ""
		}
		if row.State != "" {
			counts[row.State]++
			valueWidth = max(valueWidth, ui.DisplayWidth(row.Value))
		}
		labelWidth = max(labelWidth, ui.DisplayWidth(row.Name))
		groups[group].rows = append(groups[group].rows, row)
	}
	fmt.Fprintf(&b, "%s  ·  %d 项", ui.MutedText(report.Source), len(report.Rows))
	for _, state := range []string{"风险", "需确认", "未知"} {
		if n := counts[state]; n > 0 {
			fmt.Fprintf(&b, "  %s %d", ui.StatusBadge(state), n)
		}
	}
	fmt.Fprintln(&b)
	for _, group := range groups {
		if len(group.rows) == 0 {
			continue
		}
		fmt.Fprintln(&b, ui.PrimaryBoldText(group.title))
		for _, row := range group.rows {
			fmt.Fprintf(&b, "  %s  ", ui.TableCell(ui.WhiteText(row.Name), labelWidth))
			if row.State != "" {
				fmt.Fprintf(&b, "%s  %s", ui.TableCell(row.Value, valueWidth), ui.StatusBadge(row.State))
			} else {
				b.WriteString(row.Value)
			}
			fmt.Fprintln(&b)
		}
	}
	return b.String()
}

func PrintRows(rows []Row) {
	for _, row := range rows {
		switch row.Value {
		case "已开启", "已允许":
			row.Value = ui.StateText(row.Value, true)
		case "已关闭", "已禁用", "已禁止":
			row.Value = ui.StateText(row.Value, false)
		}
		if row.State == "" {
			fmt.Printf("%s %s：%s\n", ui.PrimaryText("-"), ui.InfoText(row.Name), row.Value)
		} else {
			fmt.Printf("%s %s：%s %s\n", ui.PrimaryText("-"), ui.InfoText(row.Name), row.Value, ui.StatusBadge(row.State))
		}
		if row.Directive != "" {
			fmt.Printf("  %s%s\n", ui.MutedText("配置项："), ui.MutedText(row.Directive))
		}
	}
}
