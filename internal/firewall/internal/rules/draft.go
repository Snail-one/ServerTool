package rules

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"snail_tool/internal/ui"
)

func Summarize(content string, lists []PolicyList) Summary {
	var summary Summary
	for i, list := range lists[:8] {
		value, err := ReadPolicyValue(content, list)
		if err != nil {
			value = err.Error()
		} else if value == "" {
			value = "无"
		}
		summary.Ports[i/4][i%4] = value
	}
	for _, list := range lists[8:] {
		value, err := ReadPolicyValue(content, list)
		if err != nil {
			value = err.Error()
		}
		summary.Ranges = append(summary.Ranges, ui.CardField{Label: list.Label, Value: value})
	}
	return summary
}

func (session Session) ruleChangeFields(before, after string) []ui.CardField {
	old, oldErr := ManagedRulesIn(before, session.block)
	next, nextErr := ManagedRulesIn(after, session.block)
	if oldErr != nil || nextErr != nil || reflect.DeepEqual(old, next) {
		return nil
	}
	previous, current := make(map[string]Rule), make(map[string]Rule)
	var oldIDs, nextIDs []string
	for _, rule := range old {
		previous[rule.ID] = rule
		oldIDs = append(oldIDs, rule.ID)
	}
	for _, rule := range next {
		current[rule.ID] = rule
		nextIDs = append(nextIDs, rule.ID)
	}
	var fields []ui.CardField
	for _, rule := range old {
		if _, exists := current[rule.ID]; !exists {
			fields = append(fields, ui.CardField{Label: "删除放行规则 " + rule.ID, Value: rule.Description(), Changed: true})
		}
	}
	for _, rule := range next {
		prior, exists := previous[rule.ID]
		if !exists {
			fields = append(fields, ui.CardField{Label: "添加放行规则 " + rule.ID, Value: rule.Description(), Changed: true})
		} else if prior != rule {
			fields = append(fields, ui.CardField{Label: "编辑放行规则 " + rule.ID, Value: rule.Description(), Detail: "原设置：" + prior.Description(), Changed: true})
		}
	}
	if !reflect.DeepEqual(oldIDs, nextIDs) {
		value, prior := strings.Join(nextIDs, " → "), strings.Join(oldIDs, " → ")
		if value == "" {
			value = "无规则配置"
		}
		if prior == "" {
			prior = "无规则配置"
		}
		fields = append(fields, ui.CardField{Label: "放行规则顺序", Value: value, Detail: "原顺序：" + prior, Changed: true})
	}
	return fields
}

func (session Session) editSourceRulesDraft(view *ui.UI, original, draft string, generating bool) (string, error) {
	saveHint := "按 0/q 返回" + session.title + "，再按 s 保存并立即生效"
	if generating {
		saveHint = "按 0/q 返回" + session.title + "，再按 s 采用草稿并进入最终确认"
	}
	for {
		rules, err := ManagedRulesIn(draft, session.block)
		if err != nil {
			return "", err
		}
		session.sourceRulePage("", Rule{})
		fields := []ui.CardField{
			{Label: "匹配顺序", Value: "从上到下，先命中的规则生效"},
			{Label: "保存方式", Value: saveHint},
		}
		if len(session.PolicyChangeFields(original, draft)) > 0 {
			fields = append(fields, ui.CardField{Label: "草稿状态", Value: "有未保存的修改", Changed: true})
		}
		ui.PrintInfoCard("规则配置", fields...)
		fmt.Println()
		ui.MenuSection("规则列表")
		PrintRuleOrder(rules, "")
		fmt.Println()
		ui.MenuSection("快捷操作")
		ui.MenuShortcutHint("n", "新建规则", "默认放行，拒绝会插到最前面")
		if len(rules) > 1 {
			ui.MenuShortcutHint("o", "调整规则顺序", "调整附加规则匹配顺序")
		}
		if len(rules) > 0 {
			ui.MenuShortcutHint("f", "按端口查找并删除规则", "按目标端口筛选并删除规则")
		}
		ui.MenuExit("0/q", "返回"+session.title)
		prompt := "请选择："
		if len(rules) > 0 {
			prompt = "请输入规则序号、完整 ID 或操作："
		}
		choice, err := view.AskRequired(prompt)
		if err != nil {
			return "", err
		}
		if ui.IsReturnChoice(choice) {
			return draft, nil
		}
		if index := FindRuleIndex(rules, choice); index >= 0 {
			draft, err = session.editSourceRuleDetails(view, draft, index)
			if err != nil {
				return "", err
			}
			continue
		}
		choice = strings.ToLower(choice)
		if choice != "n" && (choice != "o" || len(rules) < 2) && (choice != "f" || len(rules) == 0) {
			ui.InvalidChoice()
			continue
		}
		ui.RunAction(view, "修改规则配置失败，已返回规则配置", func() error {
			var updated []Rule
			var err error
			switch choice {
			case "n":
				updated, err = session.ChangeAllowRuleDraft(view, rules, "")
			case "o":
				updated, err = session.ReorderAllowRulesDraft(view, rules)
			case "f":
				updated, err = session.DeleteRuleByPortDraft(view, rules)
			}
			if err == nil && !reflect.DeepEqual(rules, updated) {
				var next string
				next, err = ReplaceManagedRulesIn(draft, updated, session.block)
				if err == nil {
					draft = next
				}
			}
			return err
		})
	}
}

func (session Session) editSourceRuleDetails(view *ui.UI, draft string, index int) (string, error) {
	for {
		rules, err := ManagedRulesIn(draft, session.block)
		if err != nil {
			return "", err
		}
		rule := rules[index]
		session.sourceRulePage(fmt.Sprintf("规则 %d", index+1), rule)
		ui.MenuSection("规则操作")
		ui.MenuOptionHint("1", "完整编辑规则", "包括动作、网卡和来源端口")
		ui.MenuOption("2", "修改 IP 版本")
		ui.MenuOption("3", "修改来源地址")
		ui.MenuOption("4", "修改目标地址")
		ui.MenuOption("5", "修改目标端口")
		ui.MenuOption("6", "修改协议")
		ui.MenuOptionHint("7", "删除规则", "仅从当前草稿移除该规则")
		options := map[string]string{"1": "edit", "2": "family", "3": "source", "4": "dest", "5": "ports", "6": "protocol", "7": "delete"}
		if rule.Kind == "port" && session.migrate != nil {
			ui.MenuOptionHint("8", "旧规则转入基础端口", "将端口加入公网和内网列表，再移除此规则")
			options["8"] = "migrate"
		}
		ui.MenuExit("0/q", "返回规则配置")
		action, err := ui.AskChoice(view, "请选择", "", options)
		if errors.Is(err, ui.ErrReturnToMenu) {
			return draft, nil
		}
		if err != nil {
			return "", err
		}

		var updated string
		ui.RunAction(view, "修改规则配置失败", func() error {
			var err error
			switch action {
			case "migrate":
				converted, err := session.migrate(draft, rule.ID)
				if err != nil {
					return err
				}
				updated = converted
				ui.PrintInfoCard("转换已加入草稿", ui.CardField{Label: "生效方式", Value: "统一保存后按基础端口及来源分流匹配，仍受其他手写规则约束"})
			case "delete":
				updated, err = ReplaceManagedRulesIn(draft, session.deleteAllowRuleDraft(rules, index), session.block)
			default:
				var candidate Rule
				if action == "edit" {
					candidate, err = session.AskAllowRule(view, rule)
				} else {
					candidate, err = session.askRuleField(view, rule, action)
				}
				if err != nil {
					return err
				}
				var next []Rule
				next, err = session.applyRuleDraft(rules, rule, candidate)
				if err == nil && !reflect.DeepEqual(rules, next) {
					updated, err = ReplaceManagedRulesIn(draft, next, session.block)
				}
			}
			return err
		})
		if updated != "" {
			draft = updated
			if action == "delete" || action == "migrate" {
				return draft, nil
			}
		}
	}
}
