package common

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"snail_tool/internal/ui"
)

const (
	HTTPGroup   = "HTTP 站点"
	StreamGroup = "Stream 转发"
	OtherGroup  = "其他配置"
)

// SiteSource is only called for verified templates. Inspect the emitted
// directives so an explicit override equal to the default is still visible.
func SiteSource(text string) (string, string) {
	if !strings.Contains(text, "include "+SystemDir+"/proxy.conf;") && !strings.Contains(text, "include "+ContainerDir+"/proxy.conf;") {
		return "独立配置", ""
	}
	var local []string
	for _, item := range []struct{ directive, label string }{
		{"client_max_body_size", "上传限制"}, {"proxy_read_timeout", "读写超时"}, {"proxy_buffering", "响应缓冲"},
	} {
		if strings.Contains(text, "\n        "+item.directive+" ") {
			local = append(local, item.label)
		}
	}
	if len(local) > 0 {
		return "部分独立", "独立设置：" + strings.Join(local, "、")
	}
	return "公共配置", ""
}

func SourceField(text string) ui.CardField {
	mode, detail := SiteSource(text)
	return ui.CardField{Label: "配置来源", Value: mode, Detail: detail}
}

func ProxyTarget(raw string) string {
	parts := strings.Split(raw, "|")
	for i, p := range parts {
		if normalized, err := Normalize(p); err == nil {
			parts[i] = strings.TrimPrefix(normalized, "http://")
		}
	}
	return strings.Join(parts, " | ")
}

type SiteRow struct {
	Group, State, Name, Kind, Protocol, Source string
	Route, Cert                                string
}

func rowState(state string) string {
	switch state {
	case "启用":
		return ui.PrimaryText(state)
	case "停用":
		return ui.MutedText(state)
	default:
		return ui.WarningText(state)
	}
}

func certSummary(path string) string {
	end, err := certExpiry(path)
	if err != nil {
		return ui.WarningText("证书无法读取")
	}
	left := time.Until(end)
	if left <= 0 {
		return ui.DangerText("证书已过期")
	}
	days := int(left / (24 * time.Hour))
	text := fmt.Sprintf("证书剩余 %d 天", days)
	if days == 0 {
		text = "证书不足 1 天"
	}
	if days < 30 {
		return ui.WarningText(text)
	}
	return ui.SuccessText(text)
}

func (r SiteRow) metadata() string {
	kind, protocol, source := r.Kind, r.Protocol, r.Source
	switch protocol {
	case "HTTPS":
		protocol = ui.SuccessText(protocol)
	case "HTTP":
		protocol = ui.MutedText(protocol)
	}
	if r.Group == StreamGroup {
		kind = ui.BlueText(kind)
	}
	switch source {
	case "部分独立":
		source = ui.PrimaryText(source)
	case "待核对":
		source = ui.WarningText(source)
	}
	if protocol != "" {
		kind = ui.TableCell(kind, 8) + "  " + ui.TableCell(protocol, 5)
	}
	return kind + "  " + source
}

// Wrap names and targets before styling to avoid breaking ANSI sequences.
func wrapSiteText(text string, width int) []string {
	var lines []string
	var line strings.Builder
	n := 0
	for _, ch := range text {
		if unicode.IsControl(ch) {
			ch = '�'
		}
		w := ui.DisplayWidth(string(ch))
		if n > 0 && n+w > width {
			lines = append(lines, line.String())
			line.Reset()
			n = 0
		}
		line.WriteRune(ch)
		n += w
	}
	return append(lines, line.String())
}

func (r SiteRow) lines(width, nameWidth int) []string {
	state := ""
	if r.State != "" {
		state = ui.TableCell(rowState(r.State), 6) + "  "
	}
	indent := strings.Repeat(" ", ui.DisplayWidth(state))
	if width < 42 {
		indent = ""
	}
	available := max(1, width-ui.DisplayWidth(state))
	meta := r.metadata()
	names := wrapSiteText(r.Name, available)
	lines := []string{state + ui.WhiteBoldText(names[0])}
	for _, part := range names[1:] {
		lines = append(lines, indent+ui.WhiteBoldText(part))
	}
	if len(names) == 1 && nameWidth+2+ui.DisplayWidth(meta) <= available {
		lines[0] = state + ui.TableCell(ui.WhiteBoldText(names[0]), nameWidth) + "  " + meta
	} else if ui.DisplayWidth(indent+meta) <= width {
		lines = append(lines, indent+meta)
	} else {
		lines = append(lines, r.Kind+" "+r.Protocol, r.Source)
	}
	if r.Route != "" {
		branch := "└─ "
		if r.Cert != "" {
			branch = "├─ "
		}
		for _, part := range wrapSiteText(r.Route, max(1, width-ui.DisplayWidth(indent)-3)) {
			lines = append(lines, indent+ui.MutedText(branch+part))
			branch = "   "
		}
	}
	if r.Cert != "" {
		lines = append(lines, indent+ui.MutedText("└─ ")+certSummary(r.Cert))
	}
	return lines
}

// Callers pass rows in selection order. The renderer never reorders them.
func PrintSites(rows []SiteRow) {
	width := ui.TerminalWidth()
	nameWidth := 0
	for _, r := range rows {
		nameWidth = max(nameWidth, min(30, ui.DisplayWidth(r.Name)))
	}
	group := ""
	for i, r := range rows {
		if i != 0 {
			fmt.Println()
		}
		if group != r.Group {
			group = r.Group
			ui.MenuSection(group)
		}
		key := strconv.Itoa(i + 1)
		prefix := 3 + max(3, len(key))
		lines := r.lines(width-prefix, max(nameWidth, ui.DisplayWidth(r.Name)))
		ui.MenuOption(key, lines[0])
		for _, line := range lines[1:] {
			fmt.Println(strings.Repeat(" ", prefix) + line)
		}
	}
}
