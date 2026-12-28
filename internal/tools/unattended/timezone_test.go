package unattended

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"snail_tool/internal/timezone"
	"snail_tool/internal/ui"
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

func TestOrderTimezonesPutsSystemZoneFirst(t *testing.T) {
	zones := []string{"Africa/Abidjan", "America/Los_Angeles", "Asia/Shanghai", "UTC"}
	got := orderTimezones(zones, "America/Los_Angeles")
	want := []string{"America/Los_Angeles", "Africa/Abidjan", "Asia/Shanghai", "UTC"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(zones, []string{"Africa/Abidjan", "America/Los_Angeles", "Asia/Shanghai", "UTC"}) {
		t.Fatal("ordering changed the original list")
	}
	missing := orderTimezones(zones, "Europe/Berlin")
	if missing[0] != "Europe/Berlin" || len(missing) != len(zones)+1 {
		t.Fatalf("unknown system zone = %v", missing)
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

func TestAskTimezoneDefaultsToMarkedSystemZone(t *testing.T) {
	t.Setenv("TERM", "dumb")
	t.Setenv("NO_COLOR", "1")
	zones := []string{"America/Los_Angeles", "Africa/Abidjan", "Asia/Shanghai"}
	for _, scenario := range []struct {
		name, input, want string
		back              bool
	}{
		{name: "enter", input: "\n", want: "America/Los_Angeles"},
		{name: "first", input: "1\n", want: "America/Los_Angeles"},
		{name: "other", input: "3\n", want: "Asia/Shanghai"},
		{name: "back", input: "0\n", back: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			input, output := timezoneIO(t, scenario.input)
			previousInput, previousOutput := os.Stdin, os.Stdout
			os.Stdin, os.Stdout = input, output
			view := ui.New()
			os.Stdin = previousInput
			zone, err := askTimezone(view, zones, zones[0], "")
			os.Stdout = previousOutput
			if scenario.back {
				if !errors.Is(err, ui.ErrReturnToMenu) {
					t.Fatalf("back = %v, %v", zone, err)
				}
				return
			}
			if err != nil || zone != scenario.want {
				t.Fatalf("choice = %q, %v; want %q", zone, err, scenario.want)
			}
			text, err := os.ReadFile(output.Name())
			if err != nil {
				t.Fatal(err)
			}
			shown := string(text)
			system := strings.Index(shown, "America/Los_Angeles")
			label := strings.Index(shown, "系统时区")
			next := strings.Index(shown, "Africa/Abidjan")
			if system < 0 || label < system || next < label {
				t.Fatalf("system timezone was not listed first and marked: %s", shown)
			}
		})
	}
}

func TestMatchTimezonesRanksFuzzyNames(t *testing.T) {
	zones := []string{"America/Los_Angeles", "Asia/Ashgabat", "Asia/Shanghai", "Europe/Paris"}
	got := timezone.Match(zones, "sha")
	if len(got) < 2 || got[0] != "Asia/Shanghai" || got[1] != "Asia/Ashgabat" {
		t.Fatalf("sha = %v", got)
	}
	if found := timezone.Match(zones, "asia/sh"); len(found) == 0 || found[0] != "Asia/Shanghai" {
		t.Fatalf("asia/sh = %v", found)
	}
	if found := timezone.Match(zones, "shangai"); len(found) != 1 || found[0] != "Asia/Shanghai" {
		t.Fatalf("missing letter = %v", found)
	}
	if found := timezone.Match(zones, "zzz"); len(found) != 0 {
		t.Fatalf("unmatched = %v", found)
	}
}

func TestAskTimezoneSearchFiltersAndEnterSelectsBestMatch(t *testing.T) {
	t.Setenv("TERM", "dumb")
	t.Setenv("NO_COLOR", "1")
	zones := []string{"America/Los_Angeles", "Asia/Ashgabat", "Asia/Shanghai", "Europe/Paris"}
	input, output := timezoneIO(t, "sha\n\n")
	previousInput, previousOutput := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = input, output
	view := ui.New()
	os.Stdin = previousInput
	zone, err := askTimezone(view, zones, zones[0], "")
	os.Stdout = previousOutput
	if err != nil || zone != "Asia/Shanghai" {
		t.Fatalf("search enter = %q, %v", zone, err)
	}
	text, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	shown := string(text)
	title := strings.Index(shown, "时区搜索「sha」")
	if title < 0 {
		t.Fatalf("search title missing: %s", shown)
	}
	section := shown[title:]
	shanghai := strings.Index(section, "Asia/Shanghai")
	ashgabat := strings.Index(section, "Asia/Ashgabat")
	if shanghai < 0 || ashgabat < shanghai {
		t.Fatalf("search results were not ranked: %s", shown)
	}
}

func TestAskTimezoneClearSearchRestoresSystemDefault(t *testing.T) {
	t.Setenv("TERM", "dumb")
	t.Setenv("NO_COLOR", "1")
	zones := []string{"America/Los_Angeles", "Asia/Shanghai"}
	input, _ := timezoneIO(t, "sha\nc\n\n")
	previousInput := os.Stdin
	os.Stdin = input
	view := ui.New()
	os.Stdin = previousInput
	zone, err := askTimezone(view, zones, zones[0], "")
	if err != nil || zone != "America/Los_Angeles" {
		t.Fatalf("cleared search enter = %q, %v", zone, err)
	}
}

func TestAskTimezoneKeepsListWhenSearchMisses(t *testing.T) {
	t.Setenv("TERM", "dumb")
	t.Setenv("NO_COLOR", "1")
	zones := []string{"America/Los_Angeles", "Asia/Shanghai"}
	input, output := timezoneIO(t, "zzz\n0\n")
	previousInput, previousOutput := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = input, output
	view := ui.New()
	os.Stdin = previousInput
	_, err := askTimezone(view, zones, zones[0], "")
	os.Stdout = previousOutput
	if !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("miss then back = %v", err)
	}
	text, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "没有匹配的时区") || strings.Contains(string(text), "时区搜索「zzz」") {
		t.Fatalf("miss was applied or not reported: %s", text)
	}
}

func TestAskTimezoneEnterUsesZoneTypedInCalendar(t *testing.T) {
	t.Setenv("TERM", "dumb")
	t.Setenv("NO_COLOR", "1")
	zones := make([]string, timezone.PageSize+1)
	zones[0] = "America/Los_Angeles"
	for index := 1; index < len(zones); index++ {
		zones[index] = "Zone/Item" + strings.Repeat("x", index)
	}
	entered := zones[len(zones)-1]
	input, output := timezoneIO(t, "\n")
	previousInput, previousOutput := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = input, output
	view := ui.New()
	os.Stdin = previousInput
	zone, err := askTimezone(view, zones, zones[0], entered)
	os.Stdout = previousOutput
	if err != nil || zone != entered {
		t.Fatalf("enter = %q, %v; want %q", zone, err, entered)
	}
	text, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	shown := string(text)
	name := strings.Index(shown, entered)
	label := strings.Index(shown, "已输入")
	if !strings.Contains(shown, "第 2/") || name < 0 || label < name || strings.Contains(shown, "第 1/") {
		t.Fatalf("typed timezone was not the default on its page: %s", shown)
	}
	if !strings.Contains(shown, "回车使用已输入的 "+entered) {
		t.Fatalf("prompt did not name the typed timezone: %s", shown)
	}
}

func TestAskTimezonePagesAndEnterStillUsesSystemZone(t *testing.T) {
	t.Setenv("TERM", "dumb")
	t.Setenv("NO_COLOR", "1")
	zones := make([]string, timezone.PageSize+1)
	zones[0] = "America/Los_Angeles"
	for index := 1; index < len(zones); index++ {
		zones[index] = "Zone/Item" + strings.Repeat("x", index)
	}
	input, output := timezoneIO(t, "n\n\n")
	previousInput, previousOutput := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = input, output
	view := ui.New()
	os.Stdin = previousInput
	zone, err := askTimezone(view, zones, zones[0], "")
	os.Stdout = previousOutput
	if err != nil || zone != "America/Los_Angeles" {
		t.Fatalf("enter on the next page = %q, %v", zone, err)
	}
	text, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "第 2/") || !strings.Contains(string(text), zones[timezone.PageSize]) {
		t.Fatalf("second page was not shown: %s", text)
	}
}

func timezoneIO(t *testing.T, script string) (input, output *os.File) {
	t.Helper()
	var err error
	input, err = os.CreateTemp(t.TempDir(), "timezone-input")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { input.Close() })
	if _, err := input.WriteString(script); err != nil {
		t.Fatal(err)
	}
	if _, err := input.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	output, err = os.CreateTemp(t.TempDir(), "timezone-output")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { output.Close() })
	return input, output
}
