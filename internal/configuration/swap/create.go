package swap

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"snail_tool/internal/storage"
)

const btrfsMagic = 0x9123683e

func checkSwapPath(path string) error {
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return fmt.Errorf("检查 Swap 文件失败: %w", err)
		}
		return fmt.Errorf("%s 已存在，无法创建同名 Swap 文件", path)
	}
	return nil
}

func create(path, fstab string, size int64, run func(string, ...string) (string, error)) (resultErr error) {
	if err := checkSwapPath(path); err != nil {
		return err
	}
	if _, err := readFstab(fstab, path); err != nil {
		return err
	}

	dir := filepath.Dir(path)
	var fs syscall.Statfs_t
	if err := syscall.Statfs(dir, &fs); err != nil {
		return fmt.Errorf("检查 Swap 所在文件系统失败: %w", err)
	}
	blockSize := uint64(fs.Bsize)
	neededBlocks := (uint64(size) + blockSize - 1) / blockSize
	if neededBlocks >= uint64(fs.Bavail) {
		return fmt.Errorf("剩余磁盘空间不足，无法创建 %d MiB 的 Swap", size/mib)
	}

	file, err := os.CreateTemp(dir, ".servertool-swap-*")
	if err != nil {
		return fmt.Errorf("创建临时 Swap 文件失败: %w", err)
	}
	temp := file.Name()
	defer func() {
		_ = file.Close()
		if err := os.Remove(temp); err != nil && !errors.Is(err, os.ErrNotExist) {
			resultErr = errors.Join(resultErr, fmt.Errorf("清理临时 Swap 文件 %s 失败: %w", temp, err))
		}
	}()
	if err := file.Chmod(0600); err != nil {
		return fmt.Errorf("设置 Swap 文件权限失败: %w", err)
	}

	command := func(name string, args ...string) error {
		output, err := run(name, args...)
		if err != nil {
			if detail := strings.TrimSpace(output); detail != "" {
				return fmt.Errorf("%s 失败 (%s): %w", name, detail, err)
			}
			return fmt.Errorf("%s 失败: %w", name, err)
		}
		return nil
	}
	if uint32(fs.Type) == btrfsMagic {
		if err := command("chattr", "+C", temp); err != nil {
			return err
		}
	}
	if err := allocate(file, size); err != nil {
		return fmt.Errorf("写入 Swap 文件失败: %w", err)
	}
	if err := command("mkswap", temp); err != nil {
		return err
	}
	original, err := os.Lstat(temp)
	if err != nil {
		return fmt.Errorf("检查临时 Swap 文件失败: %w", err)
	}

	// Link publishes the initialized file without replacing anything at path.
	if err := os.Link(temp, path); err != nil {
		return fmt.Errorf("建立 Swap 文件 %s 失败: %w", path, err)
	}
	remove := func(cause error) error {
		current, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return cause
		}
		if err != nil {
			return errors.Join(cause, fmt.Errorf("检查 Swap 文件失败: %w", err))
		}
		if !os.SameFile(original, current) {
			return errors.Join(cause, fmt.Errorf("%s 已发生变化，已保留现有文件", path))
		}
		if err := os.Remove(path); err != nil {
			return errors.Join(cause, fmt.Errorf("清理 Swap 文件 %s 失败: %w", path, err))
		}
		return cause
	}
	// Remove the temporary name before the kernel starts using the inode for swap.
	if err := os.Remove(temp); err != nil {
		return remove(fmt.Errorf("移除临时 Swap 文件名失败: %w", err))
	}
	if err := command("swapon", path); err != nil {
		return remove(err)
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
	return remove(err)
}

func allocate(file *os.File, size int64) error {
	zero, err := os.Open("/dev/zero")
	if err != nil {
		return err
	}
	defer zero.Close()
	if _, err := io.CopyN(file, zero, size); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	return file.Close()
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
