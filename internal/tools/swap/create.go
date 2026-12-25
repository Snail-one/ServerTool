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

	"snail_tool/internal/log"
	"snail_tool/internal/storage"
)

const btrfsMagic = 0x9123683e

type swapCommand func(string, ...string) error

func commandRunner(run func(string, ...string) (string, error)) swapCommand {
	return func(name string, args ...string) error {
		output, err := run(name, args...)
		if err != nil {
			if detail := strings.TrimSpace(output); detail != "" {
				return fmt.Errorf("%s 失败 (%s): %w", name, detail, err)
			}
			return fmt.Errorf("%s 失败: %w", name, err)
		}
		return nil
	}
}

func checkSwapPath(path string) error {
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return fmt.Errorf("检查 Swap 文件失败: %w", err)
		}
		return fmt.Errorf("%s 已存在，无法创建同名 Swap 文件", path)
	}
	return nil
}

func create(path, fstab string, size int64, run func(string, ...string) (string, error)) error {
	unlock, err := lockSwapDirectory(path)
	if err != nil {
		return err
	}
	defer unlock()
	if err := checkSwapPath(path); err != nil {
		return err
	}
	if _, err := readFstab(fstab, path); err != nil {
		return err
	}

	command := commandRunner(run)
	original, err := buildSwap(path, size, command, nil, func() error { return command("swapon", path) })
	if err != nil {
		return err
	}
	err = storage.AtomicWrite(fstab, storage.AtomicWriteOptions{Mode: 0644}, func(writer io.Writer) error {
		content, err := readFstab(fstab, path)
		if err != nil {
			return err
		}
		if content != "" && !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
		_, err = fmt.Fprintf(writer, "%s%s none swap sw 0 0\n", content, path)
		return err
	})
	if err == nil {
		return nil
	}
	if storage.AtomicWriteReplaced(err) {
		return fmt.Errorf("Swap 已启用且 %s 已更新，但配置同步失败: %w", fstab, err)
	}
	if rollbackErr := command("swapoff", path); rollbackErr != nil {
		return errors.Join(err, fmt.Errorf("Swap 仍然启用，回滚失败: %w", rollbackErr))
	}
	return errors.Join(err, removeSwapFile(path, original))
}

func buildSwap(path string, size int64, command swapCommand, beforePublish, enable func() error) (os.FileInfo, error) {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(filepath.Dir(path), &fs); err != nil {
		return nil, fmt.Errorf("检查 Swap 所在文件系统失败: %w", err)
	}
	blockSize := uint64(fs.Bsize)
	neededBlocks := (uint64(size) + blockSize - 1) / blockSize
	if neededBlocks >= uint64(fs.Bavail) {
		return nil, fmt.Errorf("剩余磁盘空间不足，无法准备 %d MiB 的 Swap 文件", size/mib)
	}
	btrfs := uint32(fs.Type) == btrfsMagic
	original, retry, err := activate(path, btrfs, command, beforePublish, enable, func(file *os.File) error {
		return command("fallocate", "-l", strconv.FormatInt(size, 10), file.Name())
	})
	if !retry {
		return original, err
	}
	log.Info("使用 /dev/zero 写入 Swap 文件并重试")
	firstErr := err
	original, _, err = activate(path, btrfs, command, beforePublish, enable, func(file *os.File) error {
		return writeZeroes(file, size)
	})
	if err != nil {
		return nil, errors.Join(fmt.Errorf("使用 fallocate 创建 Swap 失败: %w", firstErr),
			fmt.Errorf("使用 /dev/zero 创建 Swap 失败: %w", err))
	}
	return original, nil
}

// activate permits a second allocation attempt only after the first file has been cleaned up.
func activate(path string, btrfs bool, command swapCommand, beforePublish, enable func() error, allocate func(*os.File) error) (original os.FileInfo, retry bool, resultErr error) {
	file, err := os.CreateTemp(filepath.Dir(path), ".servertool-swap-*")
	if err != nil {
		return nil, false, fmt.Errorf("创建临时 Swap 文件失败: %w", err)
	}
	temp := file.Name()
	defer func() {
		_ = file.Close()
		if temp != "" {
			if err := os.Remove(temp); err != nil && !errors.Is(err, os.ErrNotExist) {
				retry = false
				resultErr = errors.Join(resultErr, fmt.Errorf("清理临时 Swap 文件 %s 失败: %w", temp, err))
			}
		}
	}()
	if err := file.Chmod(0600); err != nil {
		return nil, false, fmt.Errorf("设置 Swap 文件权限失败: %w", err)
	}
	if btrfs {
		if err := command("chattr", "+C", temp); err != nil {
			return nil, false, err
		}
	}
	if err := allocate(file); err != nil {
		return nil, true, fmt.Errorf("分配 Swap 文件空间失败: %w", err)
	}
	if err := file.Sync(); err != nil {
		return nil, true, fmt.Errorf("同步 Swap 文件失败: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, true, fmt.Errorf("关闭 Swap 文件失败: %w", err)
	}
	if err := command("mkswap", temp); err != nil {
		return nil, true, err
	}
	original, err = os.Lstat(temp)
	if err != nil {
		return nil, false, fmt.Errorf("检查临时 Swap 文件失败: %w", err)
	}
	if beforePublish != nil {
		if err := beforePublish(); err != nil {
			return nil, false, err
		}
	}
	// Link publishes the initialized file without replacing anything at path.
	if err := os.Link(temp, path); err != nil {
		return nil, false, fmt.Errorf("建立 Swap 文件 %s 失败: %w", path, err)
	}
	// Remove the temporary name before the kernel starts using the inode for swap.
	if err := os.Remove(temp); err != nil {
		return nil, false, errors.Join(fmt.Errorf("移除临时 Swap 文件名失败: %w", err), removeSwapFile(path, original))
	}
	temp = ""
	if enable != nil {
		if err := enable(); err != nil {
			cleanupErr := removeSwapFile(path, original)
			return nil, cleanupErr == nil, errors.Join(err, cleanupErr)
		}
	}
	return original, false, nil
}

func removeSwapFile(path string, original os.FileInfo) error {
	current, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("检查 Swap 文件失败: %w", err)
	}
	if !os.SameFile(original, current) {
		return fmt.Errorf("%s 已发生变化，已保留现有文件", path)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("清理 Swap 文件 %s 失败: %w", path, err)
	}
	return nil
}

func writeZeroes(file *os.File, size int64) error {
	zero, err := os.Open("/dev/zero")
	if err != nil {
		return err
	}
	defer zero.Close()
	_, err = io.CopyN(file, zero, size)
	return err
}

func readFstab(fstab, path string) (string, error) {
	data, _, err := storage.ReadRegularFile(fstab)
	if err != nil {
		return "", fmt.Errorf("读取 %s 失败: %w", fstab, err)
	}
	content := string(data)
	for line := range strings.SplitSeq(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && filepath.Clean(fields[0]) == path {
			return "", fmt.Errorf("%s 已包含 %s 的配置", fstab, path)
		}
	}
	return content, nil
}
