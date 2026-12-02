package temps

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"snail_tool/internal/configuration/swap"
	"snail_tool/internal/storage"
)

var (
	swapStageName   = regexp.MustCompile(`^\.servertool-swap-[0-9]+$`)
	swapBackupName  = regexp.MustCompile(`^\.servertool-swap-backup-[0-9]+$`)
	activeSwapFiles = swap.ActiveFilePaths
)

func classifySwapName(name string) (kind, bool) {
	switch {
	case swapStageName.MatchString(name):
		return kindSwapFile, true
	case swapBackupName.MatchString(name):
		return kindSwapBackup, true
	default:
		return 0, false
	}
}

func scanSwapArtifacts(dir string) ([]Item, []string, error) {
	dir = filepath.Clean(strings.TrimSpace(dir))
	if dir == "." {
		return nil, nil, nil
	}
	found, err := scanNamed(dir, classifySwapName)
	if err != nil || len(found) == 0 {
		return nil, nil, err
	}
	active, statusErr := activeSwapFiles()
	var items []Item
	var preserved []string
	for _, item := range found {
		item.Root = dir
		backup, safe, err := inspectSwapArtifact(item, item.Info, active)
		if err != nil {
			return nil, nil, err
		}
		if !safe || statusErr != nil {
			preserved = append(preserved, item.Path)
			continue
		}
		item.swapBackupFile = backup
		items = append(items, item)
	}
	return items, preserved, nil
}

func inspectSwapArtifact(item Item, info os.FileInfo, active []string) (os.FileInfo, bool, error) {
	if err := requireKind(item.Path, item.Kind, info); err != nil {
		return nil, false, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) {
		return nil, false, nil
	}
	if item.Kind == kindSwapFile {
		return nil, info.Mode().Perm() == 0600 && stat.Nlink == 1 && !slices.Contains(active, item.Path), nil
	}
	if info.Mode().Perm() != 0700 {
		return nil, false, nil
	}
	children, err := os.ReadDir(item.Path)
	if err != nil {
		return nil, false, fmt.Errorf("读取 Swap 回滚目录失败 %s: %w", item.Path, err)
	}
	if len(children) == 0 {
		return nil, true, nil
	}
	if len(children) != 1 || children[0].Name() != "swapfile" {
		return nil, false, nil
	}
	backupPath := filepath.Join(item.Path, "swapfile")
	finalPath := filepath.Join(item.Root, "swapfile")
	if slices.Contains(active, backupPath) || !slices.Contains(active, finalPath) {
		return nil, false, nil
	}
	backup, err := os.Lstat(backupPath)
	if err != nil {
		return nil, false, fmt.Errorf("检查 Swap 回滚文件失败: %w", err)
	}
	final, err := os.Lstat(finalPath)
	if err != nil && !os.IsNotExist(err) {
		return nil, false, fmt.Errorf("检查正式 Swap 文件失败: %w", err)
	}
	if !ownedRegularSwap(backup) || !ownedRegularSwap(final) || os.SameFile(backup, final) {
		return nil, false, nil
	}
	return backup, true, nil
}

func ownedRegularSwap(info os.FileInfo) bool {
	if info == nil || !info.Mode().IsRegular() {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid()) && stat.Nlink == 1
}

func validateSwapArtifact(item Item, latest os.FileInfo) error {
	path, err := childPath(item.Root, item.Name)
	itemKind, recognized := classifySwapName(item.Name)
	if err != nil || path != item.Path || !recognized || itemKind != item.Kind {
		return fmt.Errorf("Swap 残留路径无效，未删除: %s", item.Path)
	}
	active, err := activeSwapFiles()
	if err != nil {
		return err
	}
	backup, safe, err := inspectSwapArtifact(item, latest, active)
	if err != nil {
		return err
	}
	if !safe || ((backup != nil || item.swapBackupFile != nil) && !sameIdentity(item.swapBackupFile, backup)) {
		return fmt.Errorf("Swap 残留在使用、可能用于恢复或已发生变化，未删除: %s", item.Path)
	}
	return storage.CheckRemovalMounts(item.Path)
}
