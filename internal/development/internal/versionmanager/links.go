package versionmanager

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// Links routes system commands through a single current symlink.
type Links struct {
	Bin, Current string
	Commands     []string
}

func (l Links) target(name string) string { return filepath.Join(l.Current, "bin", name) }

func (l Links) owned(name string) (bool, error) {
	path := filepath.Join(l.Bin, name)
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return false, nil
	}
	target, err := os.Readlink(path)
	if err != nil {
		return false, err
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(l.Bin, target)
	}
	return filepath.Clean(target) == l.target(name), nil
}

func (l Links) Check() error {
	for _, name := range l.Commands {
		ok, err := l.owned(name)
		if err != nil {
			return err
		}
		if ok {
			continue
		}
		path := filepath.Join(l.Bin, name)
		if _, err = os.Lstat(path); err == nil {
			return fmt.Errorf("%s 已存在且不指向 %s，拒绝覆盖", path, l.target(name))
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// Apply rolls back only links created here if switching current fails.
func (l Links) Apply(commit func() error) (err error) {
	if err = l.Check(); err != nil {
		return err
	}
	if err = os.MkdirAll(l.Bin, 0755); err != nil {
		return err
	}
	created := Links{Bin: l.Bin, Current: l.Current}
	defer func() {
		if err != nil {
			err = errors.Join(err, created.Cleanup())
		}
	}()
	for _, name := range l.Commands {
		ok, err := l.owned(name)
		if err != nil {
			return err
		}
		if ok {
			continue
		}
		if err = os.Symlink(l.target(name), filepath.Join(l.Bin, name)); err != nil {
			return err
		}
		created.Commands = append(created.Commands, name)
	}
	if commit != nil {
		return commit()
	}
	return nil
}

func (l Links) Cleanup() error {
	for _, name := range l.Commands {
		ok, err := l.owned(name)
		if err != nil {
			return err
		}
		if ok {
			if err = os.Remove(filepath.Join(l.Bin, name)); err != nil {
				return err
			}
		}
	}
	return nil
}

func Installed(root string, managed func(string) bool, compare func(string, string) int) ([]string, error) {
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var versions []string
	for _, entry := range entries {
		if entry.IsDir() && managed(entry.Name()) {
			versions = append(versions, entry.Name())
		}
	}
	slices.SortFunc(versions, func(a, b string) int { return compare(b, a) })
	return versions, nil
}
