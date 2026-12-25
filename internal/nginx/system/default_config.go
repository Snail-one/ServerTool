package system

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"snail_tool/internal/storage"
)

var defaultServerRE = regexp.MustCompile(`\blisten\s+[^;{}]*\bdefault_server\b`)

type defaultConfigOp struct {
	Path       string
	Symlink    bool
	LinkTarget string
	Resolved   string
	MoveTo     string
}

func (op defaultConfigOp) summary() string {
	if op.Symlink {
		return fmt.Sprintf("%s（仅移除启用软链接，原文件保留：%s）", op.Path, op.Resolved)
	}
	return fmt.Sprintf("%s（移出启用目录至 %s）", op.Path, op.MoveTo)
}

func (op defaultConfigOp) doneMessage() string {
	if op.Symlink {
		return fmt.Sprintf("已移除启用链接：%s（原文件保留：%s）", op.Path, op.Resolved)
	}
	return fmt.Sprintf("已移出默认配置：%s -> %s", op.Path, op.MoveTo)
}

func hasDefaultServerDirective(text string) bool {
	var b strings.Builder
	for _, line := range strings.Split(text, "\n") {
		b.WriteString(stripConfigComment(line))
		b.WriteByte('\n')
	}
	return defaultServerRE.MatchString(b.String())
}

func (m manager) isManagedConfigPath(path string) bool {
	toolDir := filepath.Join(m.root(), "snailtool")
	return path == m.main || path == toolDir || strings.HasPrefix(path, toolDir+string(os.PathSeparator))
}

func (m manager) readConfigTextSafe(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			return "", err
		}
		if !m.valid(real) {
			return "", fmt.Errorf("配置目标超出 Nginx 配置目录：%s", path)
		}
		info, err = os.Stat(real)
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("配置目标不是普通文件：%s", path)
		}
		data, exists, err := storage.ReadRegularFile(real)
		if err != nil || !exists {
			return "", err
		}
		return string(data), nil
	}
	if !info.Mode().IsRegular() || !m.valid(path) {
		return "", fmt.Errorf("配置路径无效：%s", path)
	}
	data, exists, err := storage.ReadRegularFile(path)
	if err != nil || !exists {
		return "", err
	}
	return string(data), nil
}

func stripConfigComment(line string) string {
	if index := strings.IndexByte(line, '#'); index >= 0 {
		return line[:index]
	}
	return line
}

func (m manager) collectIncludedConfigs(text string, candidates, seen map[string]bool) {
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(stripConfigComment(line))
		if len(fields) < 2 || fields[0] != "include" {
			continue
		}
		pattern := strings.TrimSuffix(fields[1], ";")
		if pattern == "" {
			continue
		}
		if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(m.root(), pattern)
		}
		matches, err := filepath.Glob(pattern)
		if err != nil {
			continue
		}
		for _, match := range matches {
			path := filepath.Clean(match)
			if m.isManagedConfigPath(path) || !m.valid(path) || seen[path] {
				continue
			}
			seen[path] = true
			candidates[path] = true
			child, err := m.readConfigTextSafe(path)
			if err == nil && strings.Contains(child, "include") {
				m.collectIncludedConfigs(child, candidates, seen)
			}
		}
	}
}

func (m manager) defaultServerConfigs() ([]string, error) {
	candidates := map[string]bool{}
	for _, pattern := range []string{"sites-enabled/*", "conf.d/*.conf", "http.d/*.conf"} {
		matches, err := filepath.Glob(filepath.Join(m.root(), pattern))
		if err != nil {
			return nil, err
		}
		for _, path := range matches {
			path = filepath.Clean(path)
			if !m.isManagedConfigPath(path) && m.valid(path) {
				candidates[path] = true
			}
		}
	}
	if main, err := read(m.main); err == nil && main.Exists {
		m.collectIncludedConfigs(main.Text, candidates, map[string]bool{})
	}
	var paths []string
	for path := range candidates {
		text, err := m.readConfigTextSafe(path)
		if err != nil {
			continue
		}
		if hasDefaultServerDirective(text) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	return paths, nil
}

func uniqueDisabledPath(path string) (string, error) {
	candidate := path
	for index := 1; ; index++ {
		_, err := os.Lstat(candidate)
		if os.IsNotExist(err) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
		candidate = fmt.Sprintf("%s.%d", path, index)
	}
}

func (m manager) defaultConfigDisableOps() ([]defaultConfigOp, error) {
	paths, err := m.defaultServerConfigs()
	if err != nil {
		return nil, err
	}
	var ops []defaultConfigOp
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return nil, err
			}
			real, err := filepath.EvalSymlinks(path)
			if err != nil {
				return nil, err
			}
			ops = append(ops, defaultConfigOp{Path: path, Symlink: true, LinkTarget: target, Resolved: real})
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		rel, err := filepath.Rel(m.root(), path)
		if err != nil || rel == "." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || rel == ".." {
			return nil, fmt.Errorf("无法确定默认配置的停用路径：%s", path)
		}
		dest, err := uniqueDisabledPath(filepath.Join(m.dir("disabled"), rel))
		if err != nil {
			return nil, err
		}
		ops = append(ops, defaultConfigOp{Path: path, MoveTo: dest})
	}
	sort.Slice(ops, func(i, j int) bool { return ops[i].Path < ops[j].Path })
	return ops, nil
}

func (m manager) validateDefaultConfigOps(ops []defaultConfigOp) error {
	seen := map[string]bool{}
	for _, op := range ops {
		if !m.valid(op.Path) || seen[op.Path] {
			return fmt.Errorf("不允许或重复的默认配置路径：%s", op.Path)
		}
		seen[op.Path] = true
		info, err := os.Lstat(op.Path)
		if os.IsNotExist(err) {
			return fmt.Errorf("%s 已变更，请重新预览", op.Path)
		}
		if err != nil {
			return err
		}
		if op.Symlink {
			if info.Mode()&os.ModeSymlink == 0 || op.MoveTo != "" {
				return fmt.Errorf("%s 已变更，请重新预览", op.Path)
			}
			target, err := os.Readlink(op.Path)
			if err != nil {
				return err
			}
			if target != op.LinkTarget {
				return fmt.Errorf("%s 已变更，请重新预览", op.Path)
			}
			continue
		}
		if !info.Mode().IsRegular() || op.LinkTarget != "" || !m.valid(op.MoveTo) {
			return fmt.Errorf("%s 已变更，请重新预览", op.Path)
		}
		if _, err := os.Lstat(op.MoveTo); err == nil {
			return fmt.Errorf("停用目标已存在：%s", op.MoveTo)
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func applyDefaultConfigOps(ops []defaultConfigOp) (int, error) {
	applied := 0
	for _, op := range ops {
		if op.Symlink {
			if err := os.Remove(op.Path); err != nil {
				return applied, fmt.Errorf("移除启用软链接 %s 失败：%w", op.Path, err)
			}
		} else {
			if err := storage.EnsurePrivateDir(filepath.Dir(op.MoveTo)); err != nil {
				return applied, err
			}
			if err := os.Rename(op.Path, op.MoveTo); err != nil {
				return applied, fmt.Errorf("移出默认配置 %s 失败：%w", op.Path, err)
			}
		}
		applied++
	}
	return applied, nil
}

func rollbackDefaultConfigOps(ops []defaultConfigOp, applied int) error {
	var restore error
	for index := applied - 1; index >= 0; index-- {
		op := ops[index]
		if op.Symlink {
			restore = errors.Join(restore, os.Symlink(op.LinkTarget, op.Path))
		} else {
			restore = errors.Join(restore, os.Rename(op.MoveTo, op.Path))
		}
	}
	return restore
}
