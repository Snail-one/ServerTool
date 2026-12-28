package ssl

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"snail_tool/internal/storage"
)

var emailRE = regexp.MustCompile(`^[A-Za-z0-9._+-]+@[A-Za-z0-9.-]+$`)

// ValidEmail reports whether email has the basic form accepted by acme.sh.
func ValidEmail(email string) bool {
	return emailRE.MatchString(strings.TrimSpace(email))
}

func accountConfPath() string {
	return filepath.Join(StateDir(), "account.conf")
}

func shellValue(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 2 {
		if raw[0] == '\'' && raw[len(raw)-1] == '\'' {
			return strings.ReplaceAll(raw[1:len(raw)-1], `'\''`, `'`)
		}
		if raw[0] == '"' && raw[len(raw)-1] == '"' {
			inner := raw[1 : len(raw)-1]
			inner = strings.ReplaceAll(inner, `\"`, `"`)
			inner = strings.ReplaceAll(inner, `\\`, `\`)
			return inner
		}
	}
	return raw
}

func accountKeyLine(line string) (string, string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", "", false
	}
	trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "export "))
	key, value, ok := strings.Cut(trimmed, "=")
	if !ok {
		return "", "", false
	}
	return strings.TrimSpace(key), value, true
}

// DefaultEmail reads the default account email from acme.sh's account.conf.
// An empty result means no default has been configured.
func DefaultEmail() (string, error) {
	data, err := readWorkerFile(accountConfPath())
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}

	for _, line := range strings.Split(string(data), "\n") {
		if key, value, ok := accountKeyLine(line); ok && key == "ACCOUNT_EMAIL" {
			return shellValue(value), nil
		}
	}
	return "", nil
}

// SetDefaultEmail persists the default account email in acme.sh's
// account.conf while preserving all other account settings. An empty email
// removes the default.
func SetDefaultEmail(email string) error {
	email = strings.TrimSpace(email)
	if email != "" && !ValidEmail(email) {
		return fmt.Errorf("邮箱无效")
	}
	owner, err := prepareWorker()
	if err != nil {
		return err
	}
	path := accountConfPath()
	data, err := readWorkerFile(path)
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var lines []string
	if exists {
		trimmed := strings.TrimRight(string(data), "\n")
		if trimmed != "" {
			lines = strings.Split(trimmed, "\n")
		}
	}
	var out []string
	for _, line := range lines {
		if key, _, ok := accountKeyLine(line); ok && key == "ACCOUNT_EMAIL" {
			continue
		}
		out = append(out, line)
	}
	if email != "" {
		out = append(out, "ACCOUNT_EMAIL='"+strings.ReplaceAll(email, "'", `'\''`)+"'")
	}
	content := strings.Join(out, "\n")
	if content != "" {
		content += "\n"
	}
	return storage.AtomicWriteFile(path, []byte(content), storage.AtomicWriteOptions{Mode: 0600, ForceMode: true, Owner: owner})
}

func parseAcmeRenewTime(unixText, text string) (time.Time, bool) {
	if value, err := strconv.ParseInt(strings.TrimSpace(unixText), 10, 64); err == nil && value > 0 {
		return time.Unix(value, 0), true
	}
	for _, raw := range []string{text, unixText} {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05Z"} {
			if parsed, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
				return parsed, true
			}
		}
	}
	return time.Time{}, false
}

// NextRenewalTime reads acme.sh's recorded next renewal time without executing
// the shell configuration. Records covering the domain through Le_Alt match too.
func NextRenewalTime(domain string) (time.Time, bool, error) {
	dirs, err := os.ReadDir(StateDir())
	if os.IsNotExist(err) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	var next time.Time
	best := 0
	for _, dir := range dirs {
		if dir.Type()&os.ModeSymlink != 0 {
			return time.Time{}, false, fmt.Errorf("无法核对软链接续签目录")
		}
		if !dir.IsDir() {
			continue
		}
		base := strings.TrimSuffix(dir.Name(), "_ecc")
		data, exists, err := storage.ReadRegularFile(filepath.Join(StateDir(), dir.Name(), base+".conf"))
		if err != nil {
			return time.Time{}, false, err
		}
		if !exists {
			continue
		}
		matched := strings.EqualFold(domain, base)
		rank := 1
		if matched {
			rank = 2
			if strings.HasSuffix(dir.Name(), "_ecc") {
				rank = 3
			}
		}
		var unixText, text string
		for _, line := range strings.Split(string(data), "\n") {
			key, value, ok := accountKeyLine(line)
			if !ok {
				continue
			}
			switch key {
			case "Le_Domain", "Le_Alt":
				if matched {
					continue
				}
				for _, name := range strings.Split(shellValue(value), ",") {
					if strings.EqualFold(strings.TrimSpace(name), domain) {
						matched = true
						break
					}
				}
			case "Le_NextRenewTime":
				unixText = shellValue(value)
			case "Le_NextRenewTimeStr":
				text = shellValue(value)
			}
		}
		if !matched {
			continue
		}
		// ServerTool issues ECC certificates. Prefer their own schedule over
		// overlapping RSA or SAN entries, even when the ECC time is missing.
		if rank < best {
			continue
		}
		if rank > best {
			best = rank
			next = time.Time{}
		}
		if parsed, ok := parseAcmeRenewTime(unixText, text); ok && (next.IsZero() || parsed.Before(next)) {
			next = parsed
		}
	}
	if next.IsZero() {
		return time.Time{}, false, nil
	}
	return next, true, nil
}

// HasRenewalRecord reads acme.sh's local domain records without executing
// their shell contents. Include SANs and both RSA and ECC directories.
func HasRenewalRecord(domain string) (bool, error) {
	dirs, err := os.ReadDir(StateDir())
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, dir := range dirs {
		if dir.Type()&os.ModeSymlink != 0 {
			return false, fmt.Errorf("无法核对软链接续签目录")
		}
		if !dir.IsDir() {
			continue
		}
		base := strings.TrimSuffix(dir.Name(), "_ecc")
		data, exists, err := storage.ReadRegularFile(filepath.Join(StateDir(), dir.Name(), base+".conf"))
		if err != nil {
			return false, err
		}
		if !exists {
			continue
		}
		if strings.EqualFold(domain, base) {
			return true, nil
		}
		for _, line := range strings.Split(string(data), "\n") {
			key, value, ok := accountKeyLine(line)
			if !ok || key != "Le_Domain" && key != "Le_Alt" {
				continue
			}
			for _, name := range strings.Split(shellValue(value), ",") {
				if strings.EqualFold(strings.TrimSpace(name), domain) {
					return true, nil
				}
			}
		}
	}
	return false, nil
}
