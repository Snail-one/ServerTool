package unattended

import (
	"fmt"
	"os"
	"strings"

	"snail_tool/internal/timezone"
	"snail_tool/internal/ui"
)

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

func (service manager) systemTimezone() string {
	if service.exists != nil && service.exists("timedatectl") && service.query != nil {
		output, err := service.query("timedatectl", "show", "-p", "Timezone", "--value")
		if err == nil {
			if zone := parseTimezoneValue(output); zone != "" {
				return zone
			}
		}
	}
	if zone := timezoneFromLocaltime(); zone != "" {
		return zone
	}
	return "未知"
}

func timezoneFromLocaltime() string {
	if data, err := os.ReadFile("/etc/timezone"); err == nil {
		if zone := strings.TrimSpace(string(data)); validTimezoneName(zone) {
			return zone
		}
	}
	target, err := os.Readlink("/etc/localtime")
	if err != nil {
		return ""
	}
	const marker = "zoneinfo/"
	index := strings.LastIndex(target, marker)
	if index < 0 {
		return ""
	}
	if zone := target[index+len(marker):]; validTimezoneName(zone) {
		return zone
	}
	return ""
}

func validTimezoneName(zone string) bool {
	return zone != "" && !strings.ContainsAny(zone, " \t")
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

func askTimezone(view *ui.UI, zones []string, system, entered string) (string, error) {
	return timezone.Pick(view, zones, system, entered, showPage)
}

func inputTimezone(calendar string, zones []string) string {
	_, zone := splitCalendarZone(calendar, zoneSet(zones))
	return zone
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

func lookupZone(token string, known map[string]struct{}) (string, bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	if _, ok := known[token]; ok {
		return token, true
	}
	for zone := range known {
		if strings.EqualFold(zone, token) {
			return zone, true
		}
	}
	return "", false
}

func splitCalendarZone(expr string, known map[string]struct{}) (string, string) {
	expr = strings.TrimSpace(expr)
	index := strings.LastIndex(expr, " ")
	if index < 0 {
		if zone, ok := lookupZone(expr, known); ok {
			return "", zone
		}
		return expr, ""
	}
	if zone, ok := lookupZone(expr[index+1:], known); ok {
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
