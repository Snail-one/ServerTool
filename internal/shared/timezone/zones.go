package timezone

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const Root = "/usr/share/zoneinfo"

// Names are also used in root cron commands. Only accept zoneinfo names.
var namePattern = regexp.MustCompile("^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+)*$")

func Supported(name string) bool {
	if !namePattern.MatchString(name) || name == "localtime" || name == "posixrules" || strings.HasPrefix(name, "right/") || strings.HasPrefix(name, "posix/") {
		return false
	}
	f, err := os.Open(filepath.Join(Root, name))
	if err != nil {
		return false
	}
	defer f.Close()
	var header [4]byte
	n, err := f.Read(header[:])
	return err == nil && n == 4 && string(header[:]) == "TZif"
}

// Available prefers timedatectl and falls back to the installed TZif files.
func (s Source) Available() ([]string, error) {
	if s.Query != nil {
		if out, err := s.Query("timedatectl", "list-timezones"); err == nil {
			var zones []string
			seen := map[string]bool{}
			for line := range strings.SplitSeq(out, "\n") {
				zone := strings.TrimSpace(line)
				if !seen[zone] && Supported(zone) {
					zones = append(zones, zone)
					seen[zone] = true
				}
			}
			if len(zones) > 0 {
				return zones, nil
			}
		}
	}
	return installedZones()
}

func installedZones() ([]string, error) {
	var zones []string
	err := filepath.WalkDir(Root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(path, Root+"/")
		if entry.IsDir() {
			if name == "posix" || name == "right" {
				return fs.SkipDir
			}
			return nil
		}
		if Supported(name) {
			zones = append(zones, name)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("读取服务器时区失败: %w", err)
	}
	if len(zones) == 0 {
		return nil, fmt.Errorf("服务器没有可用时区，请检查 tzdata")
	}
	return zones, nil
}
