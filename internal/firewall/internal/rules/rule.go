package rules

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/netip"
	"strings"

	"snail_tool/internal/firewall/configuration"
)

type Rule struct {
	ID         string `json:"id"`
	Kind       string `json:"type"`
	Family     string `json:"family,omitempty"`
	Verdict    string `json:"verdict,omitempty"`
	Source     string `json:"source,omitempty"`
	SourceIPv6 string `json:"source_ipv6,omitempty"`
	Dest       string `json:"dest,omitempty"`
	DestIPv6   string `json:"dest_ipv6,omitempty"`
	Iif        string `json:"iif,omitempty"`
	Oif        string `json:"oif,omitempty"`
	Sport      string `json:"sport,omitempty"`
	Ports      string `json:"ports,omitempty"`
	Protocol   string `json:"protocol"`
}

func SourceRange(source string) string {
	if source == "" {
		return "任意来源（IPv4 / IPv6）"
	}
	prefix := configuration.SourcePrefix(source)
	first := prefix.Addr()
	if prefix.Bits() == first.BitLen() {
		return first.String()
	}
	var last netip.Addr
	if first.Is4() {
		value := first.As4()
		for bit := prefix.Bits(); bit < 32; bit++ {
			value[bit/8] |= 1 << (7 - bit%8)
		}
		last = netip.AddrFrom4(value)
	} else {
		value := first.As16()
		for bit := prefix.Bits(); bit < 128; bit++ {
			value[bit/8] |= 1 << (7 - bit%8)
		}
		last = netip.AddrFrom16(value)
	}
	return first.String() + " 至 " + last.String()
}

func NormalizeAllowRule(rule Rule) (Rule, error) {
	if len(rule.ID) != 8 {
		return rule, fmt.Errorf("规则 ID 无效")
	}
	if _, err := hex.DecodeString(rule.ID); err != nil {
		return rule, fmt.Errorf("规则 ID 无效")
	}
	rule.ID = strings.ToLower(rule.ID)
	if protocolMask(rule.Protocol) == 0 {
		return rule, fmt.Errorf("协议必须为 TCP、UDP 或 TCP+UDP")
	}
	if rule.Family != "" && rule.Family != "ipv4" && rule.Family != "ipv6" && rule.Family != "both" {
		return rule, fmt.Errorf("IP 版本必须为 IPv4、IPv6 或 IPv4+IPv6")
	}
	if rule.Verdict == "accept" {
		rule.Verdict = ""
	}
	if rule.Verdict != "" && rule.Verdict != "drop" {
		return rule, fmt.Errorf("规则动作必须为放行或拒绝")
	}
	var err error
	if rule.Source, rule.SourceIPv6, err = normalizeAddressPair(rule.Family, rule.Source, rule.SourceIPv6, "来源"); err != nil {
		return rule, err
	}
	if rule.Dest, rule.DestIPv6, err = normalizeAddressPair(rule.Family, rule.Dest, rule.DestIPv6, "目标"); err != nil {
		return rule, err
	}
	if rule.Iif, err = configuration.NormalizeInterface(rule.Iif); err != nil {
		return rule, err
	}
	if rule.Oif, err = configuration.NormalizeInterface(rule.Oif); err != nil {
		return rule, err
	}
	if rule.Sport, err = NormalizeOptionalPorts(rule.Sport); err != nil {
		return rule, err
	}
	rule.finalizeKind()
	switch rule.Kind {
	case "port":
		if rule.Source != "" || rule.SourceIPv6 != "" || rule.Dest != "" || rule.DestIPv6 != "" || rule.Iif != "" || rule.Oif != "" || rule.Sport != "" || rule.Verdict == "drop" {
			return rule, fmt.Errorf("旧的全来源端口例外不能附带其他条件")
		}
	case "source":
		if rule.Ports != "" {
			return rule, fmt.Errorf("IP 放行不能指定端口")
		}
	case "source_port":
		if rule.Source == "" {
			return rule, fmt.Errorf("来源规则需要来源地址")
		}
	case "rule":
		if !rule.hasMatch() {
			return rule, fmt.Errorf("至少填写来源、目标、网卡或端口中的一项")
		}
	default:
		return rule, fmt.Errorf("规则类型无效")
	}
	if rule.Kind == "port" {
		rule.Ports, _, _, err = configuration.ParsePortRange(rule.Ports)
	} else if rule.Ports != "" {
		rule.Ports, err = NormalizeOptionalPorts(rule.Ports)
		if err == nil && rule.Ports == "" {
			return rule, fmt.Errorf("端口必须在 1-65535 之间")
		}
	}
	return rule, err
}

func normalizeAddressPair(family, v4, v6, label string) (string, string, error) {
	var err error
	if v4 != "" {
		if v4, err = configuration.NormalizeSource(v4); err != nil {
			return "", "", fmt.Errorf("%s地址无效: %w", label, err)
		}
	}
	if v6 != "" {
		if v6, err = configuration.NormalizeSource(v6); err != nil {
			return "", "", fmt.Errorf("%s地址无效: %w", label, err)
		}
	}
	if v4 == "" && v6 == "" {
		return "", "", nil
	}
	if v4 != "" && v6 != "" {
		if !configuration.SourcePrefix(v4).Addr().Is4() || configuration.SourcePrefix(v6).Addr().Is4() {
			return "", "", fmt.Errorf("%s地址需要分别填写 IPv4 和 IPv6", label)
		}
		if family != "both" {
			return "", "", fmt.Errorf("%s地址与所选 IP 版本不一致", label)
		}
		return v4, v6, nil
	}
	single := v4
	if single == "" {
		single = v6
		v4, v6 = v6, ""
	}
	is4 := configuration.SourcePrefix(single).Addr().Is4()
	switch family {
	case "ipv4":
		if !is4 {
			return "", "", fmt.Errorf("%s地址与所选 IP 版本不一致", label)
		}
	case "ipv6":
		if is4 {
			return "", "", fmt.Errorf("%s地址与所选 IP 版本不一致", label)
		}
	case "both":
		return "", "", fmt.Errorf("IPv4+IPv6 规则的%s需要同时填写两个版本", label)
	}
	return v4, "", nil
}

func NormalizeOptionalPorts(raw string) (string, error) {
	ports, err := configuration.ParsePorts(raw)
	return configuration.PortsText(ports), err
}

func (rule *Rule) finalizeKind() {
	extra := rule.Verdict == "drop" || rule.Dest != "" || rule.DestIPv6 != "" || rule.Iif != "" || rule.Oif != "" || rule.Sport != ""
	if extra {
		rule.Kind = "rule"
		return
	}
	if rule.Kind == "port" && rule.Source == "" && rule.SourceIPv6 == "" {
		return
	}
	if rule.Source == "" && rule.SourceIPv6 == "" {
		rule.Kind = "rule"
		return
	}
	if rule.Ports == "" {
		rule.Kind = "source"
		return
	}
	rule.Kind = "source_port"
}

func (rule Rule) hasMatch() bool {
	return rule.Source != "" || rule.SourceIPv6 != "" || rule.Dest != "" || rule.DestIPv6 != "" || rule.Iif != "" || rule.Oif != "" || rule.Sport != "" || rule.Ports != ""
}

func (rule Rule) EffectiveVerdict() string {
	if rule.Verdict == "drop" {
		return "drop"
	}
	return "accept"
}

func newRuleID(rules []Rule) (string, error) {
	for {
		var value [4]byte
		if _, err := rand.Read(value[:]); err != nil {
			return "", err
		}
		id := hex.EncodeToString(value[:])
		found := false
		for _, rule := range rules {
			found = found || rule.ID == id
		}
		if !found {
			return id, nil
		}
	}
}

func protocolMask(protocol string) int {
	switch protocol {
	case "tcp":
		return 1
	case "udp":
		return 2
	case "both":
		return 3
	}
	return 0
}

// Empty family preserves existing rules: unrestricted port rules cover both
// versions, and source rules derive their version from the source address.
func (rule Rule) FamilyMask() int {
	switch rule.Family {
	case "ipv4":
		return 1
	case "ipv6":
		return 2
	case "both":
		return 3
	}
	if rule.Source != "" {
		if configuration.SourcePrefix(rule.Source).Addr().Is4() {
			return 1
		}
		return 2
	}
	return 3
}

func (rule Rule) FamilyLabel() string {
	return map[int]string{1: "IPv4", 2: "IPv6", 3: "IPv4+IPv6"}[rule.FamilyMask()]
}

func (rule Rule) sourceForFamily(family int) string {
	if family == 2 && rule.SourceIPv6 != "" {
		return rule.SourceIPv6
	}
	return rule.Source
}

func (rule Rule) SourceLabel() string {
	if rule.Source == "" {
		return "任意来源（" + rule.FamilyLabel() + "）"
	}
	if rule.SourceIPv6 != "" {
		return rule.Source + " / " + rule.SourceIPv6
	}
	return rule.Source
}

func (rule Rule) SourceRange() string {
	if rule.Source == "" {
		return rule.SourceLabel()
	}
	if rule.SourceIPv6 != "" {
		return "IPv4：" + SourceRange(rule.Source) + "\nIPv6：" + SourceRange(rule.SourceIPv6)
	}
	return SourceRange(rule.Source)
}

func (rule Rule) Description() string {
	if rule.Kind == "rule" || rule.Verdict == "drop" {
		action := "放行"
		if rule.Verdict == "drop" {
			action = "拒绝"
		}
		return action + " " + rule.MatchLabel() + " / " + configuration.ProtocolLabel(rule.Protocol)
	}
	source, ports := rule.SourceLabel(), rule.Ports
	if ports == "" {
		ports = "全部端口"
	}
	return source + " → " + ports + " / " + configuration.ProtocolLabel(rule.Protocol)
}

func (rule Rule) MatchLabel() string {
	var parts []string
	if rule.Source != "" || rule.SourceIPv6 != "" {
		parts = append(parts, "来源 "+rule.SourceLabel())
	}
	if dest := rule.destinationLabel(); dest != "" {
		parts = append(parts, "目标 "+dest)
	}
	parts = append(parts, rule.otherMatchConditions()...)
	if rule.Ports != "" {
		parts = append(parts, "端口 "+rule.Ports)
	}
	if len(parts) == 0 {
		return "未限制"
	}
	return strings.Join(parts, " ")
}

func (rule Rule) destinationLabel() string {
	if rule.Dest == "" {
		return rule.DestIPv6
	}
	if rule.DestIPv6 == "" {
		return rule.Dest
	}
	return rule.Dest + " / " + rule.DestIPv6
}

func (rule Rule) otherMatchConditions() []string {
	var parts []string
	if rule.Iif != "" {
		parts = append(parts, "入 "+rule.Iif)
	}
	if rule.Oif != "" {
		parts = append(parts, "出 "+rule.Oif)
	}
	if rule.Sport != "" {
		parts = append(parts, "源端口 "+rule.Sport)
	}
	return parts
}

func (rule Rule) NftLines() []string {
	if rule.Kind == "rule" {
		return rule.fullLines()
	}
	prefixes := []string{""}
	if rule.Source != "" {
		family := "ip6"
		if configuration.SourcePrefix(rule.Source).Addr().Is4() {
			family = "ip"
		}
		prefixes = []string{family + " saddr " + rule.Source + " "}
		if rule.SourceIPv6 != "" {
			prefixes = append(prefixes, "ip6 saddr "+rule.SourceIPv6+" ")
		}
	} else if rule.FamilyMask() != 3 {
		prefixes = []string{"meta nfproto " + strings.ToLower(rule.FamilyLabel()) + " "}
	}
	var result []string
	for _, prefix := range prefixes {
		for _, protocol := range []string{"tcp", "udp"} {
			if protocolMask(rule.Protocol)&protocolMask(protocol) == 0 {
				continue
			}
			match := "meta l4proto " + protocol
			if rule.Ports != "" {
				match = protocol + " dport " + nftPortMatch(rule.Ports)
			}
			result = append(result, prefix+match+` counter accept comment "snail-rule:`+rule.ID+`"`)
		}
	}
	return result
}

func (rule Rule) fullLines() []string {
	verdict := "accept"
	if rule.Verdict == "drop" {
		verdict = "drop"
	}
	// A single-family address is stored in Source/Dest even when it is IPv6.
	v4src, v4dst := rule.Source, rule.Dest
	v6src, v6dst := rule.SourceIPv6, rule.DestIPv6
	if v4src != "" && !configuration.SourcePrefix(v4src).Addr().Is4() {
		v6src, v4src = v4src, ""
	}
	if v4dst != "" && !configuration.SourcePrefix(v4dst).Addr().Is4() {
		v6dst, v4dst = v4dst, ""
	}
	var heads []string
	if v4src != "" || v4dst != "" {
		heads = append(heads, addressHead("ip", v4src, v4dst))
	}
	if v6src != "" || v6dst != "" {
		heads = append(heads, addressHead("ip6", v6src, v6dst))
	}
	if len(heads) == 0 {
		switch rule.FamilyMask() {
		case 1:
			heads = []string{"meta nfproto ipv4 "}
		case 2:
			heads = []string{"meta nfproto ipv6 "}
		default:
			heads = []string{""}
		}
	}
	iface := ""
	if rule.Iif != "" {
		iface += `iifname "` + rule.Iif + `" `
	}
	if rule.Oif != "" {
		iface += `oifname "` + rule.Oif + `" `
	}
	var result []string
	for _, head := range heads {
		for _, protocol := range []string{"tcp", "udp"} {
			if protocolMask(rule.Protocol)&protocolMask(protocol) == 0 {
				continue
			}
			var matches []string
			if rule.Sport != "" {
				matches = append(matches, protocol+" sport "+nftPortMatch(rule.Sport))
			}
			if rule.Ports != "" {
				matches = append(matches, protocol+" dport "+nftPortMatch(rule.Ports))
			}
			l4 := "meta l4proto " + protocol
			if len(matches) > 0 {
				l4 = strings.Join(matches, " ")
			}
			result = append(result, iface+head+l4+` counter `+verdict+` comment "snail-rule:`+rule.ID+`"`)
		}
	}
	return result
}

func addressHead(family, source, dest string) string {
	head := ""
	if source != "" {
		head += family + " saddr " + source + " "
	}
	if dest != "" {
		head += family + " daddr " + dest + " "
	}
	return head
}

func nftPortMatch(ports string) string {
	if strings.Contains(ports, ",") {
		return "{ " + ports + " }"
	}
	return ports
}

func matchPortIntervals(ports string) configuration.PortIntervals {
	if ports == "" {
		return configuration.AllPorts()
	}
	intervals, _ := configuration.ParsePorts(ports)
	return intervals
}

func (rule Rule) Covers(other Rule) bool {
	if protocolMask(rule.Protocol)&protocolMask(other.Protocol) != protocolMask(other.Protocol) || rule.FamilyMask()&other.FamilyMask() != other.FamilyMask() {
		return false
	}
	for _, family := range []int{1, 2} {
		if other.FamilyMask()&family != 0 {
			source, otherSource := rule.sourceForFamily(family), other.sourceForFamily(family)
			if !prefixCovers(source, otherSource) || !prefixCovers(rule.destForFamily(family), other.destForFamily(family)) {
				return false
			}
		}
	}
	if !textCovers(rule.Iif, other.Iif) || !textCovers(rule.Oif, other.Oif) {
		return false
	}
	return len(configuration.SubtractPorts(matchPortIntervals(other.Ports), matchPortIntervals(rule.Ports))) == 0 &&
		len(configuration.SubtractPorts(matchPortIntervals(other.Sport), matchPortIntervals(rule.Sport))) == 0
}

func (rule Rule) destForFamily(family int) string {
	if family == 2 && rule.DestIPv6 != "" {
		return rule.DestIPv6
	}
	return rule.Dest
}

func prefixCovers(general, specific string) bool {
	if general == "" {
		return true
	}
	if specific == "" {
		return false
	}
	wide, narrow := configuration.SourcePrefix(general), configuration.SourcePrefix(specific)
	return wide.Bits() <= narrow.Bits() && wide.Contains(narrow.Addr())
}

func textCovers(general, specific string) bool {
	return general == "" || general == specific
}

func (rule Rule) Overlaps(other Rule) bool {
	if protocolMask(rule.Protocol)&protocolMask(other.Protocol) == 0 {
		return false
	}
	familiesOverlap := false
	for _, family := range []int{1, 2} {
		if rule.FamilyMask()&other.FamilyMask()&family != 0 {
			source, otherSource := rule.sourceForFamily(family), other.sourceForFamily(family)
			if prefixOverlaps(source, otherSource) && prefixOverlaps(rule.destForFamily(family), other.destForFamily(family)) {
				familiesOverlap = true
			}
		}
	}
	if !familiesOverlap || !textOverlaps(rule.Iif, other.Iif) || !textOverlaps(rule.Oif, other.Oif) {
		return false
	}
	return len(configuration.IntersectPorts(matchPortIntervals(rule.Ports), matchPortIntervals(other.Ports))) > 0 &&
		len(configuration.IntersectPorts(matchPortIntervals(rule.Sport), matchPortIntervals(other.Sport))) > 0
}

func prefixOverlaps(left, right string) bool {
	if left == "" || right == "" {
		return true
	}
	return configuration.SourcePrefix(left).Overlaps(configuration.SourcePrefix(right))
}

func textOverlaps(left, right string) bool {
	return left == "" || right == "" || left == right || strings.Contains(left, "*") || strings.Contains(right, "*")
}

func (rule Rule) SameSpec(other Rule) bool {
	return rule.FamilyMask() == other.FamilyMask() && rule.EffectiveVerdict() == other.EffectiveVerdict() &&
		rule.Source == other.Source && rule.SourceIPv6 == other.SourceIPv6 &&
		rule.Dest == other.Dest && rule.DestIPv6 == other.DestIPv6 &&
		rule.Iif == other.Iif && rule.Oif == other.Oif &&
		rule.Sport == other.Sport && rule.Ports == other.Ports && rule.Protocol == other.Protocol
}

func CheckRuleRelations(candidate Rule, rules []Rule) ([]string, error) {
	var warnings []string
	for _, other := range rules {
		if other.ID == candidate.ID {
			continue
		}
		if candidate.SameSpec(other) {
			return nil, fmt.Errorf("与规则 %s 完全重复，未保存", other.ID)
		}
		if !candidate.Overlaps(other) {
			continue
		}
		relation := "部分重叠"
		if other.Covers(candidate) {
			relation = "已有规则覆盖新规则"
		} else if candidate.Covers(other) {
			relation = "新规则覆盖已有规则"
		}
		warnings = append(warnings, other.ID+" · "+relation+" · "+other.Description())
	}
	return warnings, nil
}
