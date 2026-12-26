package rules

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"snail_tool/internal/firewall/configuration"
	"snail_tool/internal/input"
	"snail_tool/internal/ui"
)

func PrintRuleOrder(rules []Rule, selected string) {
	if len(rules) == 0 {
		fmt.Println("暂无附加规则")
		return
	}
	requiredHeadings := []string{"顺序", "规则 ID", "IP 版本", "协议", "动作", "来源", "目标", "目标端口"}
	headings := append(requiredHeadings, "来源端口", "来源网卡", "目标网卡")
	widths := make([]int, len(headings))
	visible := make([]bool, len(headings))
	for i, heading := range headings {
		widths[i] = ui.DisplayWidth(heading)
		visible[i] = i < len(requiredHeadings)
	}
	rows := make([][]string, 0, len(rules))
	for index, rule := range rules {
		source, destination, ports := rule.SourceLabel(), rule.destinationLabel(), rule.Ports
		if rule.Kind == "port" {
			source = "任意来源（旧规则）"
		}
		if destination == "" {
			destination = "任意"
		}
		action := "放行"
		if rule.Verdict == "drop" {
			action = "拒绝"
		}
		if ports == "" {
			ports = "全部端口"
		}
		row := []string{
			strconv.Itoa(index + 1), rule.ID, rule.FamilyLabel(), configuration.ProtocolLabel(rule.Protocol),
			action, source, destination, ports, rule.Sport, rule.Iif, rule.Oif,
		}
		for i, cell := range row {
			widths[i] = max(widths[i], ui.DisplayWidth(cell))
			visible[i] = visible[i] || cell != ""
		}
		rows = append(rows, row)
	}
	formatRow := func(cells []string) string {
		var row strings.Builder
		for i, cell := range cells {
			if visible[i] {
				row.WriteString(ui.TableCell(cell, widths[i]+2))
			}
		}
		return strings.TrimRight(row.String(), " ")
	}
	fmt.Println(ui.InfoText("   " + formatRow(headings)))
	for index, row := range rows {
		prefix := "   "
		if rules[index].ID == selected {
			prefix = ui.PrimaryText(" > ")
		}
		fmt.Println(prefix + formatRow(row))
	}
}

func (session Session) ReorderAllowRulesDraft(view *ui.UI, rules []Rule) ([]Rule, error) {
	if len(rules) < 2 {
		ui.PrintInfoCard("无需调整顺序", ui.CardField{Label: "规则数量", Value: "至少需要两条附加规则"})
		return rules, nil
	}
	draft := append([]Rule(nil), rules...)
	selected := draft[0].ID
	notice := ""
	for {
		session.sourceRulePage("调整规则顺序", Rule{})
		state := "与进入本页时的顺序一致"
		exit := "返回规则配置"
		if !reflect.DeepEqual(draft, rules) {
			state = "有未保存的调整"
			exit = "放弃本次调整并返回"
		}
		ui.PrintInfoCard("规则顺序",
			ui.CardField{Label: "状态", Value: state},
			ui.CardField{Label: "选中规则", Value: selected},
			ui.CardField{Label: "匹配顺序", Value: "从上到下；TCP+UDP 规则作为一个整体移动"},
			ui.CardField{Label: "调整范围", Value: "采用顺序后返回" + session.title + "，统一保存才生效"},
		)
		fmt.Println()
		ui.MenuSection("规则列表")
		PrintRuleOrder(draft, selected)
		fmt.Println()
		if notice != "" {
			ui.PrintField("提示", notice)
			fmt.Println()
			notice = ""
		}
		ui.PrintField("选择规则", "输入列表序号或完整规则 ID")
		ui.MenuSection("移动规则")
		ui.MenuShortcutHint("u", "上移", "规则上移一位")
		ui.MenuShortcutHint("d", "下移", "规则下移一位")
		ui.MenuShortcutHint("t", "置顶", "规则移动到最前")
		ui.MenuShortcutHint("b", "置底", "规则移动到最后")
		fmt.Println()
		ui.MenuSection("快捷操作")
		ui.MenuShortcutHint("r", "还原进入本页时的顺序", "撤销本次排序调整")
		ui.MenuShortcutHint("s", "采用顺序并返回", "返回"+session.title+"后统一保存")
		ui.MenuExit("0/q", exit)
		choice, err := view.AskRequired("请选择操作或规则：")
		if err != nil {
			return nil, err
		}
		if ui.IsReturnChoice(choice) {
			return nil, ui.ErrReturnToMenu
		}
		choice = strings.ToLower(choice)
		from := 0
		found := false
		for index, rule := range draft {
			if choice == rule.ID {
				selected, found = rule.ID, true
			}
			if rule.ID == selected {
				from = index
			}
		}
		if found {
			continue
		}
		if number, err := input.Number(choice, 1, len(draft)); err == nil && number >= 1 && number <= len(draft) {
			selected = draft[number-1].ID
			continue
		}
		switch choice {
		case "r":
			draft = append([]Rule(nil), rules...)
			notice = "已还原为进入页面时的顺序"
			continue
		case "s":
			if reflect.DeepEqual(draft, rules) {
				notice = "顺序未变化"
				continue
			}
			ui.PrintSuccessCard("规则顺序已加入草稿", ui.CardField{Label: "规则数量", Value: fmt.Sprintf("%d 条", len(draft))})
			return draft, nil
		case "u", "d", "t", "b":
			to := from
			switch choice {
			case "u":
				to--
			case "d":
				to++
			case "t":
				to = 0
			case "b":
				to = len(draft) - 1
			}
			if to < 0 || to >= len(draft) || to == from {
				notice = "已在该方向的边界，顺序保持原样"
				continue
			}
			moving := draft[from]
			if to < from {
				copy(draft[to+1:from+1], draft[to:from])
			} else {
				copy(draft[from:to], draft[from+1:to+1])
			}
			draft[to] = moving
		default:
			notice = "请输入有效序号、规则 ID 或操作快捷键"
		}
	}
}
