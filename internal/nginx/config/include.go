package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// IncludePattern returns the pattern argument of an include directive.
func IncludePattern(d *Directive) (string, bool) {
	if d == nil || d.Name != "include" || len(d.Args) == 0 {
		return "", false
	}
	return d.Args[0].Value, true
}

// ResolveInclude expands an include pattern relative to baseDir and returns
// sorted regular file paths. Relative patterns are resolved against baseDir.
func ResolveInclude(pattern, baseDir string) ([]string, error) {
	if strings.TrimSpace(pattern) == "" {
		return nil, fmt.Errorf("include 路径为空")
	}
	p := pattern
	if !filepath.IsAbs(p) {
		p = filepath.Join(baseDir, p)
	}
	matches, err := filepath.Glob(p)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, match := range matches {
		info, err := os.Stat(match)
		if err != nil {
			continue
		}
		if info.Mode().IsRegular() {
			out = append(out, filepath.Clean(match))
		}
	}
	sort.Strings(out)
	return out, nil
}

// ResolveIncludes resolves all include directives in c relative to baseDir.
func ResolveIncludes(c *Config, baseDir string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	var resolve func(dirs []*Directive) error
	resolve = func(dirs []*Directive) error {
		for _, d := range dirs {
			if d.Name == "include" {
				pattern, _ := IncludePattern(d)
				matches, err := ResolveInclude(pattern, baseDir)
				if err != nil {
					return err
				}
				for _, m := range matches {
					if seen[m] {
						continue
					}
					seen[m] = true
					out = append(out, m)
				}
				continue
			}
			if d.Block {
				if err := resolve(d.Children); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if c != nil {
		if err := resolve(c.Directives); err != nil {
			return nil, err
		}
	}
	sort.Strings(out)
	return out, nil
}
