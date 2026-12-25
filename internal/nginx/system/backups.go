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
	size                   int64
}

type backupGroup struct {
	kind, name string
	versions   []backupRow
}

func (m manager) backupObject(f file) (string, string) {
	path := strings.TrimSuffix(f.Path, ".off")
	name := filepath.Base(path)
	switch {
	case path == m.main:
		return "主配置", name
	case path == m.fallbackPath():
		return "默认兜底", name
	case filepath.Dir(path) == m.dir("common") || path == m.upgradePath():
		return "公共配置", name
	case filepath.Dir(path) == m.dir("http"):
		if site, err := common.InspectSource(f.Text, path, "http"); err == nil && common.Domain(strings.TrimPrefix(site.Name, "*.")) {
			return "HTTP", strings.ToLower(site.Name)
		}
		return "HTTP", strings.TrimSuffix(name, ".conf")
	case filepath.Dir(path) == m.dir("stream"):
		kind := "Stream"
		if site, err := common.InspectSource(f.Text, path, "stream"); err == nil && (site.Kind == "tcp" || site.Kind == "udp") {
			kind = strings.ToUpper(site.Kind)
		}
		return kind, strings.TrimSuffix(name, ".conf")
	default:
		return "其他", name
	}
}

// A full snapshot belongs to one group. Other batches can appear under several
// objects but each version always restores its original batch.
func (m manager) backupRows(filter string) ([]backupRow, error) {
	entries, err := m.history()
	if err != nil {
		return nil, err
	}
	dir, err := m.store.Directory(m.main)
	if err != nil {
		return nil, err
	}
	var rows []backupRow
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Path, dir+string(filepath.Separator)) {
			continue
		}
		row := backupRow{path: entry.Path, date: entry.ModTime().Format("2006-01-02 15:04:05"), size: entry.Size()}
		saved, err := loadBatch(entry.Path)
		if err != nil {
			if filter == "" {
				row.kind, row.name = "异常", "无法读取备份"
				rows = append(rows, row)
			}
			continue
		}
		row.count = len(saved)
		snapshot := saved[0].Before.Path == m.main
		matched := filter == ""
		for _, item := range saved {
			if item.Before.Path != item.After.Path || item.Before.Text != item.After.Text || item.Before.Exists != item.After.Exists {
				snapshot = false
			}
			if strings.TrimSuffix(item.Before.Path, ".off") == strings.TrimSuffix(filter, ".off") {
				matched = true
			}
		}
		if !matched {
			continue
		}
		if snapshot {
			row.kind, row.name = "快照", "主配置与全部托管文件"
			rows = append(rows, row)
			continue
		}
		seen := make(map[[2]string]bool)
		for _, item := range saved {
			f := item.Before
			if !f.Exists {
				f = item.After
			}
			if filter != "" && strings.TrimSuffix(f.Path, ".off") != strings.TrimSuffix(filter, ".off") {
				continue
			}
			row.kind, row.name = m.backupObject(f)
			key := [2]string{row.kind, row.name}
			if seen[key] {
				continue
			}
			seen[key] = true
			rows = append(rows, row)
		}
	}
	return rows, nil
}

// history() is newest first. Preserve that order at both navigation levels.
func groupBackups(rows []backupRow) []backupGroup {
	var groups []backupGroup
	index := make(map[[2]string]int)
	for _, r := range rows {
		key := [2]string{r.kind, r.name}
		i, ok := index[key]
		if !ok {
			i = len(groups)
			index[key] = i
			groups = append(groups, backupGroup{kind: r.kind, name: r.name})
		}
		groups[i].versions = append(groups[i].versions, r)
	}
	return groups
}

func printBackupGroups(groups []backupGroup, width int) {
	ui.MenuSection("备份文件列表")
	if len(groups) == 0 {
		fmt.Println("  暂无历史备份")
		return
	}
	nameWidth := 10
	for _, g := range groups {
		nameWidth = max(nameWidth, ui.DisplayWidth(g.name)+2)
	}
	wide := width >= nameWidth+42
	if wide {
		fmt.Println(ui.MutedText("  序号  " + ui.TableCell("备份对象", nameWidth) + ui.TableCell("类型", 10) + ui.TableCell("备份数", 8) + "最近备份时间"))
	}
	for i, g := range groups {
		key := strconv.Itoa(i + 1)
		count := fmt.Sprintf("%d 份", len(g.versions))
		date := g.versions[0].date[:16]
		name, kind := ui.WhiteBoldText(g.name), ui.BlueText(g.kind)
		if g.kind == "异常" {
			kind = ui.WarningText(g.kind)
		}
		if wide {
			fmt.Println("  " + ui.TableCell(ui.PrimaryBoldText(key), 6) + ui.TableCell(name, nameWidth) + ui.TableCell(kind, 10) + ui.TableCell(count, 8) + ui.MutedText(date))
		} else {
			ui.MenuOption(key, name+"  "+kind)
			fmt.Println("      └─ " + count + "  " + ui.MutedText(date))
		}
	}
}

func printVersions(rows []backupRow, width int) {
	ui.MenuSection("历史版本")
	if len(rows) == 0 {
		fmt.Println("  暂无历史备份")
		return
	}
	if width >= 50 {
		fmt.Println(ui.MutedText("  序号  " + ui.TableCell("备份时间", 21) + ui.TableCell("备份大小", 13) + "文件数"))
	}
	for i, row := range rows {
		size := fmt.Sprintf("%d B", row.size)
		if row.size >= 1024*1024 {
			size = fmt.Sprintf("%.1f MiB", float64(row.size)/(1024*1024))
		} else if row.size >= 1024 {
			size = fmt.Sprintf("%.1f KiB", float64(row.size)/1024)
		}
		count := fmt.Sprintf("%d 个", row.count)
		if row.count == 0 {
			count = ui.WarningText("异常")
		}
		key := strconv.Itoa(i + 1)
		if width >= 50 {
			fmt.Println("  " + ui.TableCell(ui.PrimaryBoldText(key), 6) + ui.TableCell(row.date, 21) + ui.TableCell(size, 13) + count)
		} else {
			ui.MenuOption(key, row.date)
			fmt.Println("      └─ " + size + "  " + count)
		}
	}
}

func (c console) backupDetails(row backupRow) error {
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
	if len(saved) > 1 {
		fmt.Println(ui.WarningText("此版本包含多个文件，确认后将整批恢复。"))
	}
	batch, err := c.restoreBatch(saved)
	if err != nil {
		return err
	}
	return c.save(batch)
}

func (c console) backupVersions(filter string, g backupGroup) error {
	for !c.v.InputEnded() {
		title := g.name
		if filter != "" {
			title = "查看历史并恢复"
		}
		c.page(title)
		fields := []ui.CardField{
			{Label: "备份对象", Value: g.name},
			{Label: "历史记录", Value: fmt.Sprintf("%d 份", len(g.versions))},
			{Label: "保留策略", Value: fmt.Sprintf("每个来源最多 %d 份", storage.MaxBackupSnapshots)},
		}
		if filter == "" {
			fields = append(fields, ui.CardField{Label: "类型", Value: g.kind})
		}
		ui.PrintInfoCard("备份信息", fields...)
		fmt.Println()
		printVersions(g.versions, ui.TerminalWidth())
		ui.MenuExit("0/q", "返回")
		i, err := c.choose(len(g.versions))
		if err != nil {
			return err
		}
		ui.RunAction(c.v, "备份恢复失败，已返回历史版本", func() error { return c.child(title).backupDetails(g.versions[i]) })
		rows, err := c.backupRows(filter)
		if err != nil {
			return err
		}
		if filter != "" {
			g.versions = rows
			continue
		}
		g.versions = nil
		for _, item := range groupBackups(rows) {
			if item.kind == g.kind && item.name == g.name {
				g = item
				break
			}
		}
		if len(g.versions) == 0 {
			return ui.ErrReturnToMenu
		}
	}
	return ui.ErrReturnToMenu
}

func (c console) backups(filter string) error {
	for !c.v.InputEnded() {
		rows, err := c.backupRows(filter)
		if err != nil {
			return err
		}
		if filter != "" {
			return c.backupVersions(filter, backupGroup{name: filter, versions: rows})
		}
		groups := groupBackups(rows)
		files := map[string]bool{}
		for _, row := range rows {
			files[row.path] = true
		}
		c.page("备份与恢复")
		ui.PrintInfoCard("备份状态",
			ui.CardField{Label: "备份目录", Value: filepath.Join(c.store.Root, "backups", "nginx")},
			ui.CardField{Label: "历史记录", Value: fmt.Sprintf("%d 个对象 · %d 份备份", len(groups), len(files))},
			ui.CardField{Label: "保留策略", Value: fmt.Sprintf("每个来源最多 %d 份", storage.MaxBackupSnapshots)})
		fmt.Println()
		printBackupGroups(groups, ui.TerminalWidth())
		fmt.Println()
		ui.MenuSection("备份操作")
		ui.MenuShortcutHint("a", "立即备份", "主配置与全部托管文件")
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
			if strings.EqualFold(raw, "a") {
				ui.RunAction(c.v, "备份失败", c.backupAll)
				break
			}
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > len(groups) {
				ui.InvalidChoice()
				continue
			}
			ui.RunAction(c.v, "读取历史版本失败", func() error { return c.child("备份与恢复").backupVersions("", groups[n-1]) })
			break
		}
	}
	return ui.ErrReturnToMenu
}
