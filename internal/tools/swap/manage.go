package swap

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"snail_tool/internal/storage"
	"snail_tool/internal/tempguard"
)

type swapTarget struct {
	path     string
	info     os.FileInfo
	snapshot *swapEntry
}

func inspectSwap(path string, entries []swapEntry, run func(string, ...string) (string, error)) (swapTarget, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return swapTarget{}, fmt.Errorf("检查 Swap 文件 %s 失败: %w", path, err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || !ok || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 {
		return swapTarget{}, fmt.Errorf("%s 必须是当前管理员拥有的普通文件，且仅有一个链接", path)
	}
	target := swapTarget{path: path, info: info, snapshot: findActiveSwap(path, entries)}
	if target.snapshot == nil {
		signature, err := run("blkid", "-p", "-s", "TYPE", "-o", "value", path)
		if err != nil || strings.TrimSpace(signature) != "swap" {
			return swapTarget{}, fmt.Errorf("无法确认 %s 是有效的 Swap 文件", path)
		}
	}
	return target, nil
}

func findActiveSwap(path string, entries []swapEntry) *swapEntry {
	for _, entry := range entries {
		if entry.path == path && entry.kind == "file" {
			return &entry
		}
	}
	return nil
}

func lockSwapDirectory(path string) (func(), error) {
	release, err := tempguard.Use()
	if err != nil {
		return nil, err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		release()
		return nil, fmt.Errorf("打开 Swap 所在目录失败: %w", err)
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = dir.Close()
		release()
		return nil, fmt.Errorf("无法锁定 Swap 所在目录: %w", err)
	}
	return func() {
		_ = dir.Close()
		release()
	}, nil
}

func (target swapTarget) verify() error {
	info, err := os.Lstat(target.path)
	if err != nil {
		return fmt.Errorf("重新检查 Swap 文件失败: %w", err)
	}
	old := target.info
	oldStat := old.Sys().(*syscall.Stat_t)
	stat := info.Sys().(*syscall.Stat_t)
	if !os.SameFile(old, info) || old.Size() != info.Size() || old.Mode() != info.Mode() || !old.ModTime().Equal(info.ModTime()) ||
		oldStat.Uid != stat.Uid || oldStat.Gid != stat.Gid || oldStat.Nlink != stat.Nlink {
		return fmt.Errorf("%s 在确认后发生变化，操作已停止", target.path)
	}
	return nil
}

// park keeps the original inode available for rollback until the operation commits.
func (target swapTarget) park(command swapCommand, list func() ([]swapEntry, error)) (string, error) {
	if err := target.verify(); err != nil {
		return "", err
	}
	entries, err := list()
	if err != nil {
		return "", err
	}
	current := findActiveSwap(target.path, entries)
	if (current == nil) != (target.snapshot == nil) || (current != nil && current.priority != target.snapshot.priority) {
		return "", fmt.Errorf("%s 的启用状态在确认后发生变化，请重试", target.path)
	}
	dir, err := os.MkdirTemp(filepath.Dir(target.path), ".servertool-swap-backup-*")
	if err != nil {
		return "", fmt.Errorf("创建 Swap 回滚目录失败: %w", err)
	}
	if current != nil {
		if err := command("swapoff", target.path); err != nil {
			_ = os.Remove(dir)
			return "", err
		}
	}
	if err := target.verify(); err != nil {
		_ = os.Remove(dir)
		return "", err
	}
	backup := filepath.Join(dir, "swapfile")
	if err := os.Rename(target.path, backup); err != nil {
		_ = os.Remove(dir)
		cause := fmt.Errorf("保留原 Swap 文件失败: %w", err)
		if current != nil {
			return "", errors.Join(cause, target.enable(command))
		}
		return "", cause
	}
	return backup, nil
}

func (target swapTarget) enable(command swapCommand) error {
	if target.snapshot == nil {
		return nil
	}
	if target.snapshot.priority >= 0 {
		return command("swapon", "-p", strconv.FormatInt(target.snapshot.priority, 10), target.path)
	}
	return command("swapon", target.path)
}

func (target swapTarget) restore(backup string, command swapCommand) error {
	if err := os.Link(backup, target.path); err != nil {
		return fmt.Errorf("恢复原 Swap 文件失败，原文件保留在 %s: %w", backup, err)
	}
	cleanupErr := discardParkedSwap(backup)
	if err := target.enable(command); err != nil {
		return errors.Join(cleanupErr, fmt.Errorf("原 Swap 文件已恢复，重新启用失败: %w", err))
	}
	return cleanupErr
}

func discardParkedSwap(backup string) error {
	if err := os.Remove(backup); err != nil {
		return fmt.Errorf("清理原 Swap 文件失败，文件保留在 %s: %w", backup, err)
	}
	if err := os.Remove(filepath.Dir(backup)); err != nil {
		return fmt.Errorf("清理 Swap 回滚目录失败: %w", err)
	}
	return nil
}

func resizeSwap(target swapTarget, size int64, command swapCommand, list func() ([]swapEntry, error)) error {
	unlock, err := lockSwapDirectory(target.path)
	if err != nil {
		return err
	}
	defer unlock()
	if err := target.verify(); err != nil {
		return err
	}
	if size == target.info.Size() {
		return nil
	}
	var backup string
	_, err = buildSwap(target.path, size, command, func() error {
		if backup != "" {
			return nil
		}
		var err error
		backup, err = target.park(command, list)
		return err
	}, func() error { return target.enable(command) })
	if backup == "" {
		return err
	}
	if err != nil {
		return errors.Join(err, target.restore(backup, command))
	}
	return discardParkedSwap(backup)
}

func deleteSwap(target swapTarget, fstab string, command swapCommand, list func() ([]swapEntry, error)) error {
	unlock, err := lockSwapDirectory(target.path)
	if err != nil {
		return err
	}
	defer unlock()
	data, _, err := storage.ReadRegularFile(fstab)
	if err != nil {
		return fmt.Errorf("读取 %s 失败: %w", fstab, err)
	}
	before := string(data)
	after, err := withoutSwapEntry(before, target.path)
	if err != nil {
		return err
	}
	backup, err := target.park(command, list)
	if err != nil {
		return err
	}
	if before != after {
		err = storage.AtomicWrite(fstab, storage.AtomicWriteOptions{Mode: 0644}, func(writer io.Writer) error {
			current, _, err := storage.ReadRegularFile(fstab)
			if err != nil {
				return err
			}
			if string(current) != before {
				return fmt.Errorf("%s 已发生变化，请重试", fstab)
			}
			_, err = io.WriteString(writer, after)
			return err
		})
		if err != nil {
			if storage.AtomicWriteReplaced(err) {
				return fmt.Errorf("%s 同步失败，原 Swap 文件保留在 %s: %w", fstab, backup, err)
			}
			return errors.Join(err, target.restore(backup, command))
		}
	}
	return discardParkedSwap(backup)
}

func withoutSwapEntry(content, path string) (string, error) {
	var updated strings.Builder
	found := false
	for line := range strings.SplitAfterSeq(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && filepath.Clean(fields[0]) == path {
			if found || len(fields) < 3 || fields[2] != "swap" {
				return "", fmt.Errorf("%s 在 fstab 中存在重复或非 Swap 的条目", path)
			}
			found = true
			continue
		}
		updated.WriteString(line)
	}
	return updated.String(), nil
}
