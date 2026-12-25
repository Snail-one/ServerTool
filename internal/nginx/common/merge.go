package common

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var oldParts = []string{"security.conf", "client.conf", "headers.conf"}

func UsesSplitFiles(text string) bool {
	for _, name := range oldParts {
		if strings.Contains(text, "/common/"+name+";") {
			return true
		}
	}
	return false
}

func checkLayout(dir string) error {
	for _, name := range oldParts {
		part, err := LoadEdit(filepath.Join(dir, name), "")
		if err != nil {
			return err
		}
		if part.Exists {
			return fmt.Errorf("检测到旧版公共配置，请先选择「4 已有反代接入公共配置」合并文件")
		}
	}
	return nil
}

// Preserve customized header values, but never emit the HTTPS-only headers
// on a plain HTTP site. Bail out instead of guessing at complex directives.
var httpsHeader = regexp.MustCompile(`(?i)^\s*add_header\s+(Strict-Transport-Security|Content-Security-Policy)\s+("[^"]*"|'[^']*'|[^\s;]+)(\s+always)?\s*;\s*(#.*)?$`)

func mergeTLS(ssl, security string) (string, error) {
	lines := strings.Split(ssl, "\n")
	for i, line := range lines {
		raw := strings.TrimSpace(line)
		if strings.HasPrefix(raw, "#") {
			continue
		}
		match := httpsHeader.FindStringSubmatch(line)
		if match == nil {
			lower := strings.ToLower(raw)
			if strings.Contains(lower, "strict-transport-security") || strings.Contains(lower, "content-security-policy") {
				return "", fmt.Errorf("无法安全合并 ssl.conf 中的自定义响应头，请先核对 %s", raw)
			}
			continue
		}
		key := fmt.Sprintf("$snail_https_%d", i)
		lines[i] = fmt.Sprintf("set %s \"\";\nif ($https = on) { set %s %s; }\nadd_header %s %s%s; %s", key, key, match[2], match[1], key, match[3], match[4])
	}
	return strings.Join(lines, "\n") + "\n" + security, nil
}

// Run only after matching a managed six-file site. Removal is in the same
// confirmed transaction as all site rewrites, so failed checks restore it.
func mergeShared(dir string) ([]Edit, error) {
	var parts []Edit
	for _, name := range []string{"ssl.conf", "proxy.conf", "security.conf", "client.conf", "headers.conf"} {
		f, err := LoadEdit(filepath.Join(dir, name), "")
		if err != nil {
			return nil, err
		}
		if !f.Exists {
			return nil, fmt.Errorf("旧版公共配置缺少 %s，已停止合并", f.Path)
		}
		parts = append(parts, f)
	}
	var err error
	parts[0].After, err = mergeTLS(parts[0].Before, parts[2].Before)
	if err != nil {
		return nil, err
	}
	parts[1].After = strings.Join([]string{parts[3].Before, parts[1].Before, parts[4].Before}, "\n")
	for i := 2; i < len(parts); i++ {
		parts[i].Remove = true
	}
	return parts, nil
}
