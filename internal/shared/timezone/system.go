package timezone

import (
	"os"
	"strings"
)

// Source reads the server's timezone data. A nil Query uses local files only.
type Source struct {
	Query func(string, ...string) (string, error)
}

func (s Source) Current() string {
	if s.Query != nil {
		if out, err := s.Query("timedatectl", "show", "-p", "Timezone", "--value"); err == nil {
			zone := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(out), "Timezone="))
			if Supported(zone) {
				return zone
			}
		}
	}
	return currentFromFiles("/etc/localtime", "/etc/timezone")
}

func currentFromFiles(localtime, timezone string) string {
	if target, err := os.Readlink(localtime); err == nil {
		if _, zone, ok := strings.Cut(target, "zoneinfo/"); ok && Supported(zone) {
			return zone
		}
	}
	if data, err := os.ReadFile(timezone); err == nil {
		if zone := strings.TrimSpace(string(data)); Supported(zone) {
			return zone
		}
	}
	return ""
}

// SystemFirst puts the system timezone first and keeps the remaining order.
func SystemFirst(zones []string, system string) []string {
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
