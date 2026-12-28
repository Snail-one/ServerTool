package ssl

import (
	"fmt"
	"strings"
	"time"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/shared/timezone"
	"snail_tool/internal/storage"
)

// Day is 1 (Monday) through 7 (Sunday), or 8 for every day.
type UpdateSchedule struct {
	Day    int
	Hour   int
	Minute int
	Zone   string
}

func (s UpdateSchedule) String() string {
	if !s.valid() {
		return "时间无效"
	}
	label := []string{"", "每周一", "每周二", "每周三", "每周四", "每周五", "每周六", "每周日", "每天"}[s.Day]
	value := fmt.Sprintf("%s %02d:%02d", label, s.Hour, s.Minute)
	if s.Zone != "" {
		value += " · " + s.Zone
	}
	return value
}

func (s UpdateSchedule) valid() bool {
	return s.Day >= 1 && s.Day <= 8 && s.Hour >= 0 && s.Hour < 24 && s.Minute >= 0 && s.Minute < 60
}

func (s UpdateSchedule) cron() string {
	day := "*"
	if s.Day != 8 {
		day = fmt.Sprint(s.Day % 7)
	}
	return fmt.Sprintf("%d %d * * %s", s.Minute, s.Hour, day)
}

func (s UpdateSchedule) AlertAfter() time.Duration {
	if s.Day == 8 {
		return 36 * time.Hour
	}
	return 8 * 24 * time.Hour
}

func (s UpdateSchedule) ZoneLabel() string {
	if s.Zone == "" {
		return "跟随服务器"
	}
	return s.Zone
}

// A local schedule uses native cron. For explicit zones, test the wall clock
// independently of the cron daemon's timezone and CRON_TZ support.
func (s UpdateSchedule) prefix() string {
	if s.Zone == "" {
		return s.cron() + " root "
	}
	format, target := "+\\%H:\\%M", fmt.Sprintf("%02d:%02d", s.Hour, s.Minute)
	if s.Day != 8 {
		format += ":\\%w"
		target += fmt.Sprintf(":%d", s.Day%7)
	}
	file := timezone.Root + "/" + s.Zone
	return fmt.Sprintf(`* * * * * root [ -r %s ] && [ "$(TZ=:%s /bin/date %s)" = %s ] && `, file, file, format, target)
}

type cronJob struct {
	path, marker, command string
	defaults              UpdateSchedule
}

func renewalJob() cronJob {
	return cronJob{CronPath, cronMarker, "renew-certificates", UpdateSchedule{Day: 8, Hour: 3, Minute: 23}}
}
func updateJob() cronJob {
	return cronJob{AcmeUpdateCronPath, autoUpdateCronMarker, "update-acme", UpdateSchedule{Day: 7, Hour: 4, Minute: 17}}
}

// Read legacy native cron lines as well as saved schedules for disabled
// and timezone-specific jobs.
func (j cronJob) parse(data string) UpdateSchedule {
	if !strings.HasPrefix(data, j.marker) {
		return j.defaults
	}
	for line := range strings.SplitSeq(data, "\n") {
		line, saved := strings.CutPrefix(line, "# schedule ")
		fields := strings.Fields(line)
		if len(fields) < 5 || (saved && len(fields) > 6) {
			continue
		}
		var s UpdateSchedule
		var day string
		if _, err := fmt.Sscanf(line, "%d %d * * %s", &s.Minute, &s.Hour, &day); err != nil {
			continue
		}
		switch day {
		case "*":
			s.Day = 8
		case "0":
			s.Day = 7
		case "1", "2", "3", "4", "5", "6":
			s.Day = int(day[0] - '0')
		default:
			continue
		}
		if saved && len(fields) == 6 {
			s.Zone = fields[5]
		}
		if s.valid() && (j.command != "renew-certificates" || s.Day == 8) {
			return s
		}
	}
	return j.defaults
}

func (j cronJob) schedule() (UpdateSchedule, error) {
	data, _, err := storage.ReadRegularFile(j.path)
	return j.parse(string(data)), err
}

func (j cronJob) status() (enabled, exists bool, err error) {
	raw, exists, err := storage.ReadRegularFile(j.path)
	if err != nil || !exists {
		return false, exists, err
	}
	data := string(raw)
	if !strings.HasPrefix(data, j.marker) || !strings.HasSuffix(data, "\n") {
		return false, true, nil
	}
	s := j.parse(data)
	if s.Zone != "" && !timezone.Supported(s.Zone) {
		return false, true, nil
	}
	prefix := s.prefix()
	for line := range strings.SplitSeq(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "PATH=") {
			continue
		}
		rest, ok := strings.CutPrefix(line, prefix)
		fields := strings.Fields(rest)
		if enabled || !ok || len(fields) != 2 || !common.PathOK(fields[0]) || fields[1] != j.command {
			return false, true, nil
		}
		enabled = true
	}
	return enabled, true, nil
}

func (j cronJob) save(s UpdateSchedule) error {
	enabled, _, err := j.status()
	if err != nil {
		return err
	}
	return j.write(s, enabled)
}

func (j cronJob) toggle(enabled bool) error {
	s, err := j.schedule()
	if err != nil {
		return err
	}
	return j.write(s, enabled)
}

func (j cronJob) write(s UpdateSchedule, enabled bool) error {
	if !s.valid() || (j.command == "renew-certificates" && s.Day != 8) {
		return fmt.Errorf("定时任务时间无效")
	}
	if s.Zone != "" && !timezone.Supported(s.Zone) {
		return fmt.Errorf("服务器不支持该时区")
	}
	job := j.marker
	if !enabled {
		job += "# disabled\n"
	}
	if !enabled || s.Zone != "" {
		job += strings.TrimSpace("# schedule "+s.cron()+" "+s.Zone) + "\n"
	}
	if enabled {
		if _, err := AcmeBinary(); err != nil {
			return err
		}
		var bin string
		var err error
		if j.command == "renew-certificates" {
			if _, err := prepareWorker(); err != nil {
				return err
			}
			bin, err = serverBinaryForCron("自动续签")
		} else {
			bin, err = autoUpdateBinary()
		}
		if err != nil {
			return err
		}
		job += "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n" + s.prefix() + bin + " " + j.command + "\n"
	}
	return storage.AtomicWriteFile(j.path, []byte(job), storage.AtomicWriteOptions{Mode: 0644, ForceMode: true})
}

func RenewalStatus() (bool, bool, error)          { return renewalJob().status() }
func RenewalSchedule() (UpdateSchedule, error)    { return renewalJob().schedule() }
func SaveRenewalSchedule(s UpdateSchedule) error  { return renewalJob().save(s) }
func EnableRenewal() error                        { return renewalJob().toggle(true) }
func DisableRenewal() error                       { return renewalJob().toggle(false) }
func AutoUpdateStatus() (bool, bool, error)       { return updateJob().status() }
func AutoUpdateSchedule() (UpdateSchedule, error) { return updateJob().schedule() }
func SaveUpdateSchedule(s UpdateSchedule) error   { return updateJob().save(s) }
func EnableAutoUpdate() error                     { return updateJob().toggle(true) }
func DisableAutoUpdate() error                    { return updateJob().toggle(false) }
