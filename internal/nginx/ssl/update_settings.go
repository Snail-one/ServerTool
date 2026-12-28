package ssl

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	configproxy "snail_tool/internal/configuration/proxy"
	"snail_tool/internal/storage"
	"snail_tool/internal/system"
)

// Day is 1 (Monday) through 7 (Sunday), or 8 for every day.
type UpdateSchedule struct {
	Day    int
	Hour   int
	Minute int
}

func (s UpdateSchedule) String() string {
	if !s.valid() {
		return "时间无效"
	}
	label := []string{"", "每周一", "每周二", "每周三", "每周四", "每周五", "每周六", "每周日", "每天"}[s.Day]
	return fmt.Sprintf("%s %02d:%02d", label, s.Hour, s.Minute)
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

// Keep the schedule in the cron file, including while disabled. Existing
// installations without a saved schedule retain the Sunday 04:17 default.
func AutoUpdateSchedule() (UpdateSchedule, error) {
	data, _, err := storage.ReadRegularFile(AcmeUpdateCronPath)
	return parseUpdateSchedule(string(data)), err
}

func parseUpdateSchedule(data string) UpdateSchedule {
	current := UpdateSchedule{Day: 7, Hour: 4, Minute: 17}
	if !strings.HasPrefix(data, autoUpdateCronMarker) {
		return current
	}
	for line := range strings.SplitSeq(data, "\n") {
		line = strings.TrimPrefix(line, "# schedule ")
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
		if s.valid() {
			return s
		}
	}
	return current
}

func SaveUpdateSchedule(s UpdateSchedule) error {
	enabled, _, err := AutoUpdateStatus()
	if err != nil {
		return err
	}
	return writeUpdateJob(s, enabled)
}

func writeUpdateJob(s UpdateSchedule, enabled bool) error {
	if !s.valid() {
		return fmt.Errorf("自动更新执行时间无效")
	}
	job := autoUpdateCronDisabled + "# schedule " + s.cron() + "\n"
	if enabled {
		if _, err := AcmeBinary(); err != nil {
			return err
		}
		bin, err := autoUpdateBinary()
		if err != nil {
			return err
		}
		job = autoUpdateCronMarker + "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n" +
			fmt.Sprintf("%s root %s update-acme\n", s.cron(), bin)
	}
	return storage.AtomicWriteFile(AcmeUpdateCronPath, []byte(job), storage.AtomicWriteOptions{Mode: 0644, ForceMode: true})
}

// The zero value inherits the normal installation proxy. Overrides are
// loaded only by update-acme, never by manual installation or renewal.
type UpdateProxy struct {
	URL             string `json:"url,omitempty"`
	Direct          bool   `json:"direct,omitempty"`
	DisableFallback bool   `json:"disable_fallback,omitempty"`
}

func updateProxyFile() string {
	return filepath.Join(filepath.Dir(AcmeUpdateStatePath), "acme-update-proxy.json")
}

func (p UpdateProxy) normalized() (UpdateProxy, error) {
	if p.URL != "" {
		if p.Direct {
			return UpdateProxy{}, fmt.Errorf("直连模式不能指定代理地址")
		}
		value, err := configproxy.NormalizeProxy(p.URL)
		if err != nil {
			return UpdateProxy{}, err
		}
		p.URL = value
	}
	return p, nil
}

// A separate certificate address keeps cron independent of the interactive
// environment and of later changes to the program update route.
type acmeProxySettings struct {
	UpdateProxy
	CertificateURL string `json:"certificate_url,omitempty"`
}

func readProxySettings() (acmeProxySettings, error) {
	var settings acmeProxySettings
	data, exists, err := storage.ReadRegularFile(updateProxyFile())
	if err != nil || !exists {
		return settings, err
	}
	if json.Unmarshal(data, &settings) != nil {
		return acmeProxySettings{}, fmt.Errorf("acme.sh 代理配置损坏，请检查 %s", updateProxyFile())
	}
	return settings, nil
}

func ReadUpdateProxy() (UpdateProxy, error) {
	settings, err := readProxySettings()
	if err != nil {
		return UpdateProxy{}, err
	}
	return settings.UpdateProxy.normalized()
}

func SaveUpdateProxy(p UpdateProxy) error {
	settings, err := readProxySettings()
	if err != nil {
		return err
	}
	settings.UpdateProxy, err = p.normalized()
	if err != nil {
		return err
	}
	return settings.save()
}

func CertificateProxy() (string, error) {
	settings, err := readProxySettings()
	if err != nil || settings.CertificateURL == "" {
		return "", err
	}
	return configproxy.NormalizeProxy(settings.CertificateURL)
}

func SaveCertificateProxy(address string) error {
	settings, err := readProxySettings()
	if err != nil {
		return err
	}
	if address != "" {
		address, err = configproxy.NormalizeProxy(address)
		if err != nil {
			return err
		}
	}
	settings.CertificateURL = address
	return settings.save()
}

// SuggestedCertificateProxy is only used to preselect an address for explicit confirmation.
func SuggestedCertificateProxy() string {
	p, err := ReadUpdateProxy()
	if err != nil {
		return ""
	}
	address, _ := configproxy.NormalizeProxy(p.resolve())
	return address
}

func (settings acmeProxySettings) save() error {
	path := updateProxyFile()
	if settings == (acmeProxySettings{}) {
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			return nil
		}
		return storage.RemoveRegularFile(path)
	}
	if err := storage.EnsurePrivateDir(filepath.Dir(path)); err != nil {
		return err
	}
	data, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	return storage.AtomicWriteFile(path, append(data, '\n'), storage.AtomicWriteOptions{Mode: 0600, ForceMode: true})
}

func (p UpdateProxy) resolve() string {
	if p.Direct {
		return ""
	}
	if p.URL != "" {
		return p.URL
	}
	account, _ := system.CurrentTargetUser()
	value, _ := configproxy.CurrentProxyURL(account)
	return value
}

func FallbackBlocked() bool {
	_, err := os.Lstat(filepath.Join(AcmeHome, ".no-direct-fallback"))
	return !os.IsNotExist(err)
}
