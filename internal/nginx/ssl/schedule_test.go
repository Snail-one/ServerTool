package ssl

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/shared/timezone"
)

func TestRenewalSchedule(t *testing.T) {
	old := CronPath
	CronPath = filepath.Join(t.TempDir(), "job")
	t.Cleanup(func() { CronPath = old })
	if got, err := RenewalSchedule(); err != nil || got.String() != "每天 03:23" {
		t.Fatal(got, err)
	}
	for _, zone := range []string{"../UTC", "/etc/passwd", "Asia/Shanghai;id", "UTC\n* * * * * root id", "Missing/Zone"} {
		if err := SaveRenewalSchedule(UpdateSchedule{Day: 8, Zone: zone}); err == nil {
			t.Fatal(zone)
		}
	}
	if err := SaveRenewalSchedule(UpdateSchedule{Day: 1}); err == nil {
		t.Fatal("weekly renewal accepted")
	}
	s := UpdateSchedule{Day: 8, Hour: 15, Minute: 34}
	if err := os.WriteFile(CronPath, []byte(cronMarker+s.prefix()+"/usr/bin/snail renew-certificates\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if enabled, _, err := RenewalStatus(); !enabled || err != nil {
		t.Fatal(enabled, err)
	}
	if err := DisableRenewal(); err != nil {
		t.Fatal(err)
	}
	if got, err := RenewalSchedule(); err != nil || got != s {
		t.Fatal(got, err)
	}
}

func TestZonedSchedule(t *testing.T) {
	if !timezone.Supported("Asia/Shanghai") {
		t.Skip("tzdata unavailable")
	}
	setupAcmeUpdateTest(t)
	old, bin := AcmeUpdateCronPath, autoUpdateBinary
	AcmeUpdateCronPath = filepath.Join(t.TempDir(), "job")
	autoUpdateBinary = func() (string, error) { return "/usr/bin/snail", nil }
	t.Cleanup(func() { AcmeUpdateCronPath, autoUpdateBinary = old, bin })
	s := UpdateSchedule{Day: 7, Hour: 4, Minute: 17, Zone: "Asia/Shanghai"}
	if err := SaveUpdateSchedule(s); err != nil {
		t.Fatal(err)
	}
	if err := EnableAutoUpdate(); err != nil {
		t.Fatal(err)
	}
	if on, _, err := AutoUpdateStatus(); !on || err != nil {
		t.Fatal(on, err)
	}
	data := string(mustReadFile(t, AcmeUpdateCronPath))
	if !strings.Contains(data, s.prefix()+"/usr/bin/snail update-acme\n") {
		t.Fatal(data)
	}
	if err := DisableAutoUpdate(); err != nil {
		t.Fatal(err)
	}
	if got, err := AutoUpdateSchedule(); err != nil || got != s {
		t.Fatal(got, err)
	}
	if on, _, err := AutoUpdateStatus(); on || err != nil {
		t.Fatal(on, err)
	}
}
func TestCronZoneClock(t *testing.T) {
	if _, err := exec.LookPath("date"); err != nil {
		t.Skip("date unavailable")
	}
	for _, tc := range []struct {
		zone              string
		day, hour, minute int
		want              bool
	}{
		{"Asia/Shanghai", 7, 4, 17, true}, {"Asia/Shanghai", 6, 4, 17, false}, {"Asia/Shanghai", 8, 4, 18, false}, {"Asia/Kathmandu", 8, 2, 2, true},
	} {
		if !timezone.Supported(tc.zone) {
			t.Skip("tzdata unavailable")
		}
		s := UpdateSchedule{Day: tc.day, Hour: tc.hour, Minute: tc.minute, Zone: tc.zone}
		shell := strings.TrimPrefix(s.prefix(), "* * * * * root ")
		shell = strings.ReplaceAll(shell, `\%`, "%")
		shell = strings.Replace(shell, "/bin/date ", "/bin/date -d '2026-01-03 20:17 UTC' ", 1)
		out, err := exec.Command("/bin/sh", "-c", shell+"echo run || echo skip").CombinedOutput()
		if err != nil || (string(out) == "run\n") != tc.want {
			t.Fatalf("%s %s %v", shell, out, err)
		}
	}
}
