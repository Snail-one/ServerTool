package unattended

import (
	"fmt"
	"strings"

	"snail_tool/internal/shared/timezone"
	"snail_tool/internal/ui"
)

func (service manager) zoneSource() timezone.Source {
	if service.exists == nil || !service.exists("timedatectl") {
		return timezone.Source{}
	}
	return timezone.Source{Query: service.query}
}

func (service manager) timezones() ([]string, string, error) {
	source := service.zoneSource()
	zones, err := source.Available()
	if err != nil {
		return nil, "", err
	}
	system := source.Current()
	if system == "" {
		return nil, "", fmt.Errorf("无法确定当前系统时区")
	}
	return timezone.SystemFirst(zones, system), system, nil
}

func (service manager) systemTimezone() string {
	if zone := service.zoneSource().Current(); zone != "" {
		return zone
	}
	return "未知"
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
