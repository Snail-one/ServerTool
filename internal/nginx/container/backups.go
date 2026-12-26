package container

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"snail_tool/internal/storage"
	"snail_tool/internal/ui"
)

func containerBackupStore() storage.BackupStore {
	return storage.BackupStore{Root: filepath.Dir(containerDataRoot), Module: "nginx"}
}

func containerBackupDir() string {
	store := containerBackupStore()
	return filepath.Join(store.Root, "backups", store.Module)
}

func containerBackupPrefix() string {
	return filepath.Join(containerBackupDir(), strings.TrimPrefix(filepath.Clean(containerDataRoot), string(filepath.Separator)))
}

type containerBackupRow struct {
	source  string
	path    string
	name    string
	date    string
	modTime time.Time
	size    int64
}

type containerBackupGroup struct {
	source string
	name   string
	rows   []containerBackupRow
}

func containerBackupRows() ([]containerBackupRow, error) {
	entries, err := containerBackupStore().List()
	if err != nil {
		return nil, err
	}
	prefix := containerBackupPrefix()
	var rows []containerBackupRow
	for _, entry := range entries {
		rel, err := filepath.Rel(prefix, entry.Path)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		base := filepath.Base(rel)
		at := strings.LastIndex(base, ".bak.")
		if at <= 0 {
			continue
		}
		source := filepath.Join(containerDataRoot, filepath.Dir(rel), base[:at])
		name, err := filepath.Rel(containerDataRoot, source)
		if err != nil || name == "." || strings.HasPrefix(name, "..") {
			continue
		}
		rows = append(rows, containerBackupRow{
			source:  source,
			path:    entry.Path,
			name:    filepath.ToSlash(name),
			date:    entry.ModTime().Format("2006-01-02 15:04:05"),
			modTime: entry.ModTime(),
			size:    entry.Size(),
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].source != rows[j].source {
			return rows[i].source < rows[j].source
		}
		if !rows[i].modTime.Equal(rows[j].modTime) {
			return rows[i].modTime.After(rows[j].modTime)
		}
		return rows[i].path > rows[j].path
	})
	return rows, nil
}

func groupContainerBackups(rows []containerBackupRow) []containerBackupGroup {
	var groups []containerBackupGroup
	for _, row := range rows {
		if len(groups) > 0 && groups[len(groups)-1].source == row.source {
			groups[len(groups)-1].rows = append(groups[len(groups)-1].rows, row)
			continue
		}
		groups = append(groups, containerBackupGroup{source: row.source, name: row.name, rows: []containerBackupRow{row}})
	}
	return groups
}

func (c console) containerBackups(container nginxContainer) error {
	for !c.v.InputEnded() {
		rows, err := containerBackupRows()
		if err != nil {
			return err
		}
		groups := groupContainerBackups(rows)
		draw := func() {
			c.page("备份与恢复")
			ui.PrintInfoCard("备份状态",
				ui.CardField{Label: "备份目录", Value: containerBackupDir()},
				ui.CardField{Label: "历史记录", Value: fmt.Sprintf("%d 个文件 · %d 份备份", len(groups), len(rows))},
				ui.CardField{Label: "保留策略", Value: fmt.Sprintf("每个来源最多 %d 份", storage.MaxBackupSnapshots)},
			)
			fmt.Println()
			ui.MenuSection("备份文件列表")
			if len(groups) == 0 {
				fmt.Println("  暂无历史备份")
			}
			for index, group := range groups {
				ui.MenuOption(strconv.Itoa(index+1), fmt.Sprintf("%s  %d 份  %s", group.name, len(group.rows), group.rows[0].date))
			}
			fmt.Println()
			ui.MenuSection("备份操作")
			ui.MenuShortcutHint("a", "立即备份", "备份容器内全部配置文件")
			ui.MenuExit("0/q", "返回")
		}
		invalid := false
		for {
			draw()
			if invalid {
				ui.InvalidChoice()
				invalid = false
			}
			raw, err := c.v.AskRequired("请选择：")
			if err != nil {
				return err
			}
			raw = strings.TrimSpace(raw)
			if ui.IsReturnChoice(raw) {
				return ui.ErrReturnToMenu
			}
			if strings.EqualFold(raw, "a") {
				ui.RunAction(c.v, "备份容器配置失败", c.backupContainerConfigs)
				break
			}
			index, err := strconv.Atoi(raw)
			if err != nil || index < 1 || index > len(groups) {
				invalid = true
				continue
			}
			group := groups[index-1]
			ui.RunAction(c.v, "读取历史版本失败", func() error {
				return c.containerBackupVersions(container, group)
			})
			break
		}
	}
	return ui.ErrReturnToMenu
}

func (c console) backupContainerConfigs() error {
	dir := filepath.Join(containerDataRoot, "conf.d")
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		if err != nil {
			return fmt.Errorf("未找到容器配置目录：%s", dir)
		}
		return fmt.Errorf("容器配置路径不是目录：%s", dir)
	}
	store := containerBackupStore()
	count := 0
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("容器配置不是普通文件：%s", path)
		}
		if _, err := store.Snapshot(path); err != nil {
			return err
		}
		count++
		return nil
	})
	if err != nil {
		return fmt.Errorf("备份容器配置失败：%w", err)
	}
	if count == 0 {
		return fmt.Errorf("未找到可备份的容器配置")
	}
	fmt.Printf("已备份 %d 个容器配置文件\n", count)
	return nil
}

func (c console) containerBackupVersions(container nginxContainer, group containerBackupGroup) error {
	for !c.v.InputEnded() {
		draw := func() {
			c.page("备份与恢复", "历史版本")
			ui.PrintInfoCard("备份信息",
				ui.CardField{Label: "备份对象", Value: group.name},
				ui.CardField{Label: "备份来源", Value: group.source},
				ui.CardField{Label: "历史记录", Value: fmt.Sprintf("%d 份", len(group.rows))},
				ui.CardField{Label: "保留策略", Value: fmt.Sprintf("每个来源最多 %d 份", storage.MaxBackupSnapshots)},
			)
			fmt.Println()
			ui.MenuSection("历史版本")
			for index, row := range group.rows {
				ui.MenuOption(strconv.Itoa(index+1), fmt.Sprintf("%s  %d B", row.date, row.size))
			}
			ui.MenuExit("0/q", "返回")
		}
		invalid := false
		for {
			draw()
			if invalid {
				ui.InvalidChoice()
				invalid = false
			}
			raw, err := c.v.AskRequired("请选择：")
			if err != nil {
				return err
			}
			if ui.IsReturnChoice(raw) {
				return ui.ErrReturnToMenu
			}
			index, err := strconv.Atoi(strings.TrimSpace(raw))
			if err != nil || index < 1 || index > len(group.rows) {
				invalid = true
				continue
			}
			row := group.rows[index-1]
			ui.RunAction(c.v, "恢复备份失败", func() error {
				return c.restoreContainerBackup(container, row)
			})
			return ui.ErrReturnToMenu
		}
	}
	return ui.ErrReturnToMenu
}

func (c console) containerSiteBackups(container nginxContainer, confPath string) error {
	rows, err := containerBackupRows()
	if err != nil {
		return err
	}
	key := strings.TrimSuffix(confPath, ".off")
	var filtered []containerBackupRow
	for _, row := range rows {
		if strings.TrimSuffix(row.source, ".off") != key {
			continue
		}
		row.source = confPath
		filtered = append(filtered, row)
	}
	if len(filtered) == 0 {
		c.page("查看历史并恢复")
		ui.PrintInfoCard("历史备份",
			ui.CardField{Label: "配置文件", Value: confPath},
			ui.CardField{Label: "历史记录", Value: "0 份"},
			ui.CardField{Label: "保留策略", Value: fmt.Sprintf("每个来源最多 %d 份", storage.MaxBackupSnapshots)},
		)
		fmt.Println()
		fmt.Println("  暂无历史备份")
		fmt.Println()
		c.v.PauseWithPrompt("按回车返回站点详情…")
		return ui.ErrReturnToMenu
	}
	group := containerBackupGroup{source: confPath, name: filepath.Base(confPath), rows: filtered}
	return c.containerBackupVersions(container, group)
}

func (c console) restoreContainerBackup(container nginxContainer, row containerBackupRow) error {
	if err := container.checkMount(); err != nil {
		return err
	}
	configDir := filepath.Join(containerDataRoot, "conf.d") + string(filepath.Separator)
	if !strings.HasPrefix(row.source, configDir) {
		return fmt.Errorf("备份不属于容器配置目录：%s", row.source)
	}
	data, exists, err := storage.ReadRegularFile(row.path)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("备份文件不存在：%s", row.path)
	}
	c.page("恢复备份")
	ui.PrintInfoCard("恢复容器配置",
		ui.CardField{Label: "配置文件", Value: row.source},
		ui.CardField{Label: "备份时间", Value: row.date},
		ui.CardField{Label: "备份来源", Value: row.path},
	)
	fmt.Println()
	change, err := readChange(row.source, string(data))
	if err != nil {
		return err
	}
	if change.exists && change.before == change.after {
		return fmt.Errorf("当前配置已与所选备份一致")
	}
	return c.confirmConfigs(container, []configChange{change})
}
