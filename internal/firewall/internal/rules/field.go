package rules

import "snail_tool/internal/ui"

func (session Session) askRuleField(view *ui.UI, current Rule, field string) (Rule, error) {
	rule := current
	var err error
	switch field {
	case "family":
		rule, err = session.askRuleFamily(view, current, rule)
		if err != nil || rule.FamilyMask() == current.FamilyMask() {
			return current, err
		}
		rule.Source, rule.SourceIPv6, err = session.changeAddressFamily(view, current, rule, "来源", current.Source, current.SourceIPv6)
		if err == nil {
			rule.Dest, rule.DestIPv6, err = session.changeAddressFamily(view, current, rule, "目标", current.Dest, current.DestIPv6)
		}
	case "source", "dest":
		if rule.Family == "" {
			rule.Family = map[int]string{1: "ipv4", 2: "ipv6", 3: "both"}[current.FamilyMask()]
		}
		ask := session.askMatchSource
		first, second := &rule.Source, &rule.SourceIPv6
		if field == "dest" {
			ask = session.askMatchDest
			first, second = &rule.Dest, &rule.DestIPv6
		}
		*first, err = ask(view, current, rule, false)
		*second = ""
		if err == nil && rule.Family == "both" && *first != "" {
			*second, err = ask(view, current, rule, true)
		}
		if rule.Source == current.Source && rule.SourceIPv6 == current.SourceIPv6 && rule.Dest == current.Dest && rule.DestIPv6 == current.DestIPv6 {
			return current, err
		}
	case "ports":
		session.sourceRulePage("填写目标端口", rule)
		if rule.Kind == "port" {
			rule.Ports, err = askRulePorts(view, current.Ports)
		} else {
			ui.PrintField("说明", "多个端口或范围用逗号分隔，例如 80,443,8000-8100。输入 - 清除目标端口限制")
			rule.Ports, err = askOptionalPorts(view, current.Ports, "目标端口")
		}
	case "protocol":
		rule, err = session.askRuleProtocol(view, current, rule)
	}
	if err != nil {
		return current, err
	}
	return NormalizeAllowRule(rule)
}

// Preserve existing restrictions and ask only for missing addresses.
func (session Session) changeAddressFamily(view *ui.UI, current, rule Rule, role, first, second string) (string, string, error) {
	if first == "" {
		return "", "", nil
	}
	if current.FamilyMask() == 2 {
		first, second = "", first
	}
	var err error
	if rule.Family != "ipv6" && first == "" {
		session.sourceRulePage("填写 IPv4 "+role+"地址", rule)
		first, err = askOptionalAddress(view, "", "ipv4", role, true)
	}
	if rule.Family != "ipv4" && second == "" && err == nil {
		session.sourceRulePage("填写 IPv6 "+role+"地址", rule)
		second, err = askOptionalAddress(view, "", "ipv6", role, true)
	}
	switch rule.Family {
	case "ipv4":
		return first, "", err
	case "ipv6":
		return second, "", err
	default:
		return first, second, err
	}
}
