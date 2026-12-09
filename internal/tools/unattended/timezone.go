package unattended

import (
	"fmt"
	"strconv"
	"strings"

	"snail_tool/internal/input"
	"snail_tool/internal/ui"
)

const timezonePageSize = 15

func (service manager) timezones() ([]string, string, error) {
	if !service.exists("timedatectl") {
		return nil, "", fmt.Errorf("选择时区需要 timedatectl")
	}
	listed, err := service.query("timedatectl", "list-timezones")
	if err != nil {
		return nil, "", fmt.Errorf("读取系统时区列表失败: %w", err)
	}
	zones := parseTimezones(listed)
	if len(zones) == 0 {
		return nil, "", fmt.Errorf("系统没有可用时区")
	}
	output, err := service.query("timedatectl", "show", "-p", "Timezone", "--value")
	if err != nil {
		return nil, "", fmt.Errorf("读取当前系统时区失败: %w", err)
	}
	system := parseTimezoneValue(output)
	if system == "" {
		return nil, "", fmt.Errorf("无法确定当前系统时区")
	}
	return orderTimezones(zones, system), system, nil
}

func parseTimezones(output string) []string {
	var zones []string
	seen := map[string]struct{}{}
	for _, line := range strings.Split(output, "\n") {
		zone := strings.TrimSpace(line)
		if zone == "" {
			continue
		}
		if _, ok := seen[zone]; ok {
			continue
		}
		seen[zone] = struct{}{}
		zones = append(zones, zone)
	}
	return zones
}

func parseTimezoneValue(output string) string {
	output = strings.TrimSpace(output)
	if value, ok := strings.CutPrefix(output, "Timezone="); ok {
		return strings.TrimSpace(value)
	}
	return output
}

// orderTimezones puts the system timezone first and keeps the remaining order.
func orderTimezones(zones []string, system string) []string {
	ordered := make([]string, 0, len(zones)+1)
	if system != "" {
		ordered = append(ordered, system)
	}
	for _, zone := range zones {
		if zone == "" || zone == system {
			continue
		}
		ordered = append(ordered, zone)
	}
	return ordered
}

func zoneSet(zones []string) map[string]struct{} {
	known := make(map[string]struct{}, len(zones))
	for _, zone := range zones {
		known[zone] = struct{}{}
	}
	return known
}

func askTimezone(view *ui.UI, zones []string, system string) (string, error) {
	if len(zones) == 0 {
		return "", fmt.Errorf("系统没有可用时区")
	}
	if system == "" {
		system = zones[0]
	}
	page := 0
	pageCount := (len(zones) + timezonePageSize - 1) / timezonePageSize
	for {
		start := page * timezonePageSize
		end := start + timezonePageSize
		if end > len(zones) {
			end = len(zones)
		}
		showPage("选择时区")
		fmt.Println(ui.PrimaryBoldText(fmt.Sprintf("系统支持的时区（第 %d/%d 页，共 %d 个）", page+1, pageCount, len(zones))))
		for index, zone := range zones[start:end] {
			key := strconv.Itoa(index + 1)
			if zone == system {
				ui.MenuOptionHint(key, zone, "系统时区")
			} else {
				ui.MenuOption(key, zone)
			}
		}
		fmt.Println()
		if page+1 < pageCount {
			ui.MenuOption("n", "下一页")
		}
		if page > 0 {
			ui.MenuOption("p", "上一页")
		}
		ui.MenuExit("0/q", "返回上一步")
		raw, err := view.Ask("请选择时区（回车使用系统时区，n/p 翻页，0/q 返回）：")
		if err != nil {
			return "", err
		}
		if ui.IsReturnChoice(raw) {
			return "", ui.ErrReturnToMenu
		}
		if strings.TrimSpace(raw) == "" {
			return system, nil
		}
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "n":
			if page+1 < pageCount {
				page++
				continue
			}
		case "p":
			if page > 0 {
				page--
				continue
			}
		default:
			index, parseErr := input.Number(raw, 1, end-start)
			if parseErr == nil {
				return zones[start+index-1], nil
			}
		}
		ui.InvalidChoice()
	}
}

func timezoneLabel(zone, system string) string {
	if zone != "" && zone == system {
		return zone + "（系统时区）"
	}
	return zone
}

func effectiveZone(explicit, system string) string {
	if explicit == "" {
		return system
	}
	return explicit
}

func withTimezone(calendar, zone string, known map[string]struct{}) string {
	clock, _ := splitCalendarZone(calendar, known)
	clock = strings.TrimSpace(clock)
	zone = strings.TrimSpace(zone)
	if clock == "" {
		return zone
	}
	if zone == "" {
		return clock
	}
	return clock + " " + zone
}

func splitCalendarZone(expr string, known map[string]struct{}) (string, string) {
	expr = strings.TrimSpace(expr)
	index := strings.LastIndex(expr, " ")
	if index < 0 {
		if _, ok := known[expr]; ok {
			return "", expr
		}
		return expr, ""
	}
	zone := expr[index+1:]
	if _, ok := known[zone]; ok {
		return strings.TrimSpace(expr[:index]), zone
	}
	return expr, ""
}

func explicitCalendarZone(value string, known map[string]struct{}) string {
	found := onCalendars(value)
	if len(found) == 0 {
		_, zone := splitCalendarZone(strings.TrimSpace(value), known)
		return zone
	}
	zone := ""
	for _, expr := range found {
		_, item := splitCalendarZone(expr, known)
		if zone == "" {
			zone = item
			continue
		}
		if item != zone {
			return ""
		}
	}
	return zone
}

func sameClock(current, next string, known map[string]struct{}) bool {
	nextClock, _ := splitCalendarZone(next, known)
	nextClock = strings.TrimSpace(nextClock)
	if nextClock == "" {
		return false
	}
	found := onCalendars(current)
	if len(found) == 0 {
		clock, _ := splitCalendarZone(current, known)
		return strings.TrimSpace(clock) == nextClock
	}
	if len(found) != 1 {
		return false
	}
	clock, _ := splitCalendarZone(found[0], known)
	return strings.TrimSpace(clock) == nextClock
}

func sameTimezone(current, selected, system string, known map[string]struct{}) bool {
	if selected == "" {
		return false
	}
	found := onCalendars(current)
	if len(found) == 0 {
		_, zone := splitCalendarZone(current, known)
		return effectiveZone(zone, system) == selected
	}
	for _, expr := range found {
		_, zone := splitCalendarZone(expr, known)
		if effectiveZone(zone, system) != selected {
			return false
		}
	}
	return len(found) > 0
}
