package unattended

import (
	"fmt"
	"strings"
	"testing"
)

func TestCalendarExamplesUseAcceptedExpressions(t *testing.T) {
	fields := calendarExamples()
	if len(fields) != 5 {
		t.Fatalf("examples = %d", len(fields))
	}
	for _, field := range fields {
		if field.Label == "" || strings.ContainsAny(field.Value, "%\r\n") {
			t.Fatalf("example = %+v", field)
		}
	}
	if fields[0].Value != "*-*-* 03:30:00" || fields[2].Value != "Mon *-*-* 03:30:00" {
		t.Fatalf("examples = %+v", fields)
	}
}

func TestSystemTimezoneUsesTimedatectlName(t *testing.T) {
	service := manager{
		exists: func(command string) bool { return command == "timedatectl" },
		query: func(command string, args ...string) (string, error) {
			if command != "timedatectl" {
				return "", fmt.Errorf("unexpected %s", command)
			}
			return "Timezone=America/Los_Angeles\n", nil
		},
	}
	if got := service.systemTimezone(); got != "America/Los_Angeles" {
		t.Fatalf("zone = %q", got)
	}
}

func TestCalendarKeepsClockAndAppliesSelectedZone(t *testing.T) {
	known := zoneSet([]string{"America/Los_Angeles", "Asia/Shanghai", "UTC"})
	current := "{ OnCalendar=*-*-* 06,18:00:00 ; next_elapse=Tue 2026-11-24 18:00:00 PST }"
	if !sameClock(current, "*-*-* 06,18:00:00", known) || sameClock(current, "*-*-* 03:00:00", known) {
		t.Fatal("clock comparison did not ignore the surrounding timer text")
	}
	if !sameTimezone(current, "America/Los_Angeles", "America/Los_Angeles", known) {
		t.Fatal("a calendar without a suffix should follow the system timezone")
	}
	if sameTimezone(current, "Asia/Shanghai", "America/Los_Angeles", known) {
		t.Fatal("another timezone was treated as the system timezone")
	}
	pinned := "{ OnCalendar=*-*-* 03:00:00 Asia/Shanghai ; }"
	if !sameClock(pinned, "*-*-* 03:00:00", known) || !sameTimezone(pinned, "Asia/Shanghai", "America/Los_Angeles", known) {
		t.Fatal("explicit timezone was not separated from the clock")
	}
	if got := withTimezone("*-*-* 03:00:00 Asia/Shanghai", "UTC", known); got != "*-*-* 03:00:00 UTC" {
		t.Fatalf("withTimezone = %q", got)
	}
	zones := []string{"America/Los_Angeles", "Asia/Shanghai", "UTC"}
	if got := inputTimezone("*-*-* 03:30:00 Asia/Shanghai", zones); got != "Asia/Shanghai" {
		t.Fatalf("input timezone = %q", got)
	}
	if got := inputTimezone("Mon *-*-* 03:30:00 asia/shanghai", zones); got != "Asia/Shanghai" {
		t.Fatalf("case-insensitive input timezone = %q", got)
	}
	if got := inputTimezone("*-*-* 03:30:00", zones); got != "" {
		t.Fatalf("clock without timezone = %q", got)
	}
}
