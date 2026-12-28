package vnstat

import (
	"fmt"
	"regexp"
	"strings"

	"snail_tool/internal/ui"
)

// trafficValuePattern matches the human-readable sizes printed by vnStat,
// for example "168 B", "73.33 MiB" or the "--" placeholder used for estimates.
const trafficValuePattern = `(?:--|[0-9]+(?:\.[0-9]+)?\s+[A-Za-z]+)`

var trafficRowPattern = regexp.MustCompile(
	`^\s*(.+?)\s+(` + trafficValuePattern + `)\s*/\s*(` + trafficValuePattern + `)\s*/\s*(` + trafficValuePattern + `)(?:\s*/\s*(` + trafficValuePattern + `))?\s*$`,
)

type trafficInterface struct {
	Name     string
	Disabled bool
	Rows     []trafficRow
}

type trafficRow struct {
	Period   string
	RX       string
	TX       string
	Total    string
	Estimate string
}

func readTraffic() ([]trafficInterface, string, error) {
	listOutput, err := programOutput("vnstat", "--dbiflist", "1")
	if err != nil {
		return nil, listOutput, fmt.Errorf("读取 vnStat 接口列表失败: %w: %s", err, strings.TrimSpace(listOutput))
	}
	var names []string
	for _, line := range strings.Split(listOutput, "\n") {
		if name := strings.TrimSpace(line); name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil, "", nil
	}

	interfaces := make([]trafficInterface, 0, len(names))
	var raw strings.Builder
	parsedAll := true
	for _, name := range names {
		output, err := programOutput("vnstat", "--short", "--style", "1", "--locale", "C", "-i", name)
		if err != nil {
			return nil, output, fmt.Errorf("读取接口 %s 的 vnStat 流量失败: %w: %s", name, err, strings.TrimSpace(output))
		}
		raw.WriteString(output)
		if !strings.HasSuffix(output, "\n") {
			raw.WriteByte('\n')
		}
		if !parsedAll {
			continue
		}
		parsed, parseErr := parseTrafficOutput(output)
		if parseErr != nil || len(parsed) == 0 {
			parsedAll = false
			continue
		}
		interfaces = append(interfaces, parsed...)
	}
	if !parsedAll {
		// Keep the screen useful if a custom vnStat configuration produces an
		// output layout that cannot be parsed.
		return nil, raw.String(), nil
	}
	return interfaces, "", nil
}

func parseTrafficOutput(output string) ([]trafficInterface, error) {
	var interfaces []trafficInterface
	current := -1
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasSuffix(trimmed, ":") {
			name := strings.TrimSpace(strings.TrimSuffix(trimmed, ":"))
			disabled := false
			if before, ok := strings.CutSuffix(name, "[disabled]"); ok {
				disabled = true
				name = strings.TrimSpace(before)
			}
			if name == "" {
				return nil, fmt.Errorf("vnStat 接口名称为空")
			}
			interfaces = append(interfaces, trafficInterface{Name: name, Disabled: disabled})
			current = len(interfaces) - 1
			continue
		}
		if current < 0 {
			if strings.Contains(trimmed, "rx") && strings.Contains(trimmed, "tx") && strings.Contains(trimmed, "total") {
				continue
			}
			return nil, fmt.Errorf("无法解析 vnStat 输出：%s", trimmed)
		}
		if strings.EqualFold(trimmed, "no data available") {
			continue
		}
		row, ok := parseTrafficRow(line)
		if !ok {
			return nil, fmt.Errorf("无法解析 vnStat 流量行：%s", trimmed)
		}
		interfaces[current].Rows = append(interfaces[current].Rows, row)
	}
	if len(interfaces) == 0 {
		return nil, fmt.Errorf("vnStat 输出中没有接口数据")
	}
	return interfaces, nil
}

func parseTrafficRow(line string) (trafficRow, bool) {
	match := trafficRowPattern.FindStringSubmatch(line)
	if match == nil {
		return trafficRow{}, false
	}
	return trafficRow{
		Period:   strings.TrimSpace(match[1]),
		RX:       strings.Join(strings.Fields(match[2]), " "),
		TX:       strings.Join(strings.Fields(match[3]), " "),
		Total:    strings.Join(strings.Fields(match[4]), " "),
		Estimate: strings.Join(strings.Fields(match[5]), " "),
	}, true
}

func trafficPeriodLabel(period string) string {
	switch strings.ToLower(period) {
	case "today":
		return "今日"
	case "yesterday":
		return "昨日"
	default:
		return period
	}
}

func formatTraffic(interfaces []trafficInterface) string {
	if len(interfaces) == 0 {
		return "  暂无流量数据\n"
	}
	var b strings.Builder
	for index, iface := range interfaces {
		if index > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("  " + ui.WhiteBoldText(iface.Name))
		if iface.Disabled {
			b.WriteString(ui.MutedText("（已停用）"))
		}
		b.WriteByte('\n')
		if len(iface.Rows) == 0 {
			b.WriteString("    " + ui.MutedText("暂无流量数据") + "\n")
			continue
		}
		formatTrafficRows(&b, iface.Rows)
	}
	return b.String()
}

func formatTrafficRows(b *strings.Builder, rows []trafficRow) {
	periods := make([]string, len(rows))
	periodWidth := ui.DisplayWidth("周期")
	rxWidth := ui.DisplayWidth("接收")
	txWidth := ui.DisplayWidth("发送")
	totalWidth := ui.DisplayWidth("合计")
	estimateWidth := ui.DisplayWidth("预计")
	hasEstimate := false
	for index, row := range rows {
		periods[index] = trafficPeriodLabel(row.Period)
		periodWidth = max(periodWidth, ui.DisplayWidth(periods[index]))
		rxWidth = max(rxWidth, ui.DisplayWidth(row.RX))
		txWidth = max(txWidth, ui.DisplayWidth(row.TX))
		totalWidth = max(totalWidth, ui.DisplayWidth(row.Total))
		estimateWidth = max(estimateWidth, ui.DisplayWidth(row.Estimate))
		hasEstimate = hasEstimate || row.Estimate != ""
	}

	header := []string{
		ui.TableCell(ui.MutedText("周期"), periodWidth),
		rightAlign(ui.MutedText("接收"), rxWidth),
		rightAlign(ui.MutedText("发送"), txWidth),
		rightAlign(ui.MutedText("合计"), totalWidth),
	}
	if hasEstimate {
		header = append(header, rightAlign(ui.MutedText("预计"), estimateWidth))
	}
	b.WriteString("    " + strings.Join(header, "  ") + "\n")

	for index, row := range rows {
		estimate := row.Estimate
		if estimate == "--" {
			estimate = ui.MutedText("--")
		}
		cells := []string{
			ui.TableCell(periods[index], periodWidth),
			rightAlign(row.RX, rxWidth),
			rightAlign(row.TX, txWidth),
			rightAlign(row.Total, totalWidth),
		}
		if hasEstimate {
			cells = append(cells, rightAlign(estimate, estimateWidth))
		}
		b.WriteString("    " + strings.TrimRight(strings.Join(cells, "  "), " ") + "\n")
	}
}

func rightAlign(text string, width int) string {
	padding := width - ui.DisplayWidth(text)
	if padding < 0 {
		padding = 0
	}
	return strings.Repeat(" ", padding) + text
}
