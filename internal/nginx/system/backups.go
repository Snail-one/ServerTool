package system

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/storage"
	"snail_tool/internal/ui"
)

func (c console) backupAll() error {
	main, e := read(c.main)
	if e != nil {
		return e
	}
	if !main.Exists {
		return fmt.Errorf("未找到主配置")
	}
	files, e := c.list()
	if e != nil {
		return e
	}
	for _, spec := range common.SharedFiles {
		f, err := read(filepath.Join(c.dir("common"), spec.Name))
		if err != nil {
			return err
		}
		if f.Exists {
			files = append(files, f)
		}
	}
	var batch []change
	for _, f := range append([]file{main}, files...) {
		batch = append(batch, change{f, f})
	}
	if e = c.backup(batch); e != nil {
		return e
	}
	fmt.Println("备份已保存")
	return nil
}

type backupRow struct {
	path, date, kind, name string
	count                  int
}

func (m manager) backupObject(path string) (string, string) {
	name := filepath.Base(path)
	switch {
	case path == m.main:
		return "主配置", name
	case strings.TrimSuffix(path, ".off") == m.fallbackPath():
		return "兜底", name
	case filepath.Dir(path) == m.dir("common") || path == m.upgradePath():
		return "公共", name
	case filepath.Dir(path) == m.dir("http"):
		return "HTTP", name
	case filepath.Dir(path) == m.dir("stream"):
		return "Stream", name
	default:
		return "其他", name
	}
}

func (m manager) backupRows(filter string) ([]backupRow, error) {
	entries, err := m.history()
	if err != nil {
		return nil, err
	}
	// Container snapshots share the backup store but contain raw configuration.
	dir, err := m.store.Directory(m.main)
	if err != nil {
		return nil, err
	}
	var rows []backupRow
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Path, dir+string(filepath.Separator)) {
			continue
		}
		row := backupRow{path: entry.Path, date: entry.ModTime().Format("2006-01-02 15:04:05")}
		saved, err := loadBatch(entry.Path)
		if err != nil {
			if filter == "" {
				row.kind, row.name = "异常", "无法读取备份"
				rows = append(rows, row)
			}
			continue
		}
		source := m.backupSource(saved)
		matched := filter == ""
		snapshot := source == m.main
		for _, item := range saved {
			if item.Before.Path != item.After.Path || item.Before.Text != item.After.Text || item.Before.Exists != item.After.Exists {
				snapshot = false
			}
			if filter != "" && strings.TrimSuffix(item.Before.Path, ".off") == strings.TrimSuffix(filter, ".off") {
				matched = true
				source = item.Before.Path
			}
		}
		if !matched {
			continue
		}
		row.count = len(saved)
		row.kind, row.name = m.backupObject(source)
		if snapshot {
			row.kind, row.name = "快照", "主配置与全部托管文件"
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func printBackupList(rows []backupRow, width int) {
	ui.MenuSection("备份文件列表")
	if len(rows) == 0 {
		fmt.Println("  暂无历史备份")
		return
	}
	wide := width >= 64
	for _, row := range rows {
		if ui.DisplayWidth(row.name)+47 > width {
			wide = false
			break
		}
	}
	if wide {
		fmt.Println(ui.MutedText("  序号  " + ui.TableCell("备份时间", 21) + ui.TableCell("类型", 10) + ui.TableCell("文件数", 8) + "备份对象"))
	}
	for i, row := range rows {
		count := strconv.Itoa(row.count)
		kind := ui.BlueText(row.kind)
		if row.count == 0 {
			count = "—"
			kind = ui.WarningText(row.kind)
		}
		name := ui.WhiteBoldText(row.name)
		key := strconv.Itoa(i + 1)
		if wide {
			fmt.Println("  " + ui.TableCell(ui.PrimaryBoldText(key), 6) + ui.TableCell(row.date, 21) + ui.TableCell(kind, 10) + ui.TableCell(count, 8) + name)
		} else {
			ui.MenuOption(key, row.date+"  "+kind)
			fmt.Println("      └─ " + name + "  " + ui.MutedText(count+" 个文件"))
		}
	}
}

func (c console) backups(filter string) error {
	for !c.v.InputEnded() {
		if filter == "" {
			c.page("备份与恢复")
		} else {
			c.page("查看历史并恢复")
		}
		rows, err := c.backupRows(filter)
		if err != nil {
			return err
		}
		fields := []ui.CardField{
			{Label: "备份目录", Value: filepath.Join(c.store.Root, "backups", "nginx")},
			{Label: "历史记录", Value: fmt.Sprintf("%d 份", len(rows))},
			{Label: "保留策略", Value: fmt.Sprintf("每个来源最多 %d 份", storage.MaxBackupSnapshots)},
		}
		if filter != "" {
			fields = append(fields, ui.CardField{Label: "备份对象", Value: filter})
		}
		ui.PrintInfoCard("备份状态", fields...)
		fmt.Println()
		printBackupList(rows, ui.TerminalWidth())
		if filter == "" {
			fmt.Println()
			ui.MenuSection("备份操作")
			ui.MenuShortcutHint("a", "立即备份", "主配置与全部托管文件")
		}
		ui.MenuExit("0/q", "返回")
		for {
			raw, err := c.v.Ask("请选择：")
			if err != nil {
				return err
			}
			raw = strings.TrimSpace(raw)
			if ui.IsReturnChoice(raw) {
				return ui.ErrReturnToMenu
			}
			if filter == "" && strings.EqualFold(raw, "a") {
				ui.RunAction(c.v, "备份失败", c.backupAll)
				break
			}
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > len(rows) {
				ui.InvalidChoice()
				continue
			}
			row := rows[n-1]
			ui.RunAction(c.v, "备份恢复失败，已返回备份菜单", func() error {
				c.page("备份详情")
				ui.PrintInfoCard("备份详情", ui.CardField{Label: "备份时间", Value: row.date}, ui.CardField{Label: "备份文件", Value: row.path})
				saved, err := loadBatch(row.path)
				if err != nil {
					return err
				}
				ui.MenuSection("备份包含的文件")
				for _, item := range saved {
					note := ""
					if !item.Before.Exists {
						note = ui.WarningText("  恢复时移除")
					}
					fmt.Println("  " + item.Before.Path + note)
				}
				batch, err := c.restoreBatch(saved)
				if err != nil {
					return err
				}
				return c.save(batch)
			})
			break
		}
	}
	return ui.ErrReturnToMenu
}
