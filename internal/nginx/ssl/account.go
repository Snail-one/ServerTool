package ssl

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"snail_tool/internal/storage"
)

var emailRE = regexp.MustCompile(`^[A-Za-z0-9._+-]+@[A-Za-z0-9.-]+$`)

// ValidEmail reports whether email has the basic form accepted by acme.sh.
func ValidEmail(email string) bool {
	return emailRE.MatchString(strings.TrimSpace(email))
}

func accountConfPath() string {
	return filepath.Join(AcmeHome, "account.conf")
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
	data, exists, err := storage.ReadRegularFile(accountConfPath())
	if err != nil {
		return "", err
	}
	if !exists {
		return "", nil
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
	if err := storage.EnsurePrivateDir(AcmeHome); err != nil {
		return err
	}
	path := accountConfPath()
	data, exists, err := storage.ReadRegularFile(path)
	if err != nil {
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
	return storage.AtomicWriteFile(path, []byte(content), storage.AtomicWriteOptions{Mode: 0600, ForceMode: true})
}
