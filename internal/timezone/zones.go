package timezone

import (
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

func Available() ([]string, error) {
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
	return zones, err
}
