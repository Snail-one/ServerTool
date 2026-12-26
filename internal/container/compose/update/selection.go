package update

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"snail_tool/internal/input"
	"snail_tool/internal/log"
	"snail_tool/internal/ui"
)

type updateProject struct {
	name, dir, status, counts string
	files                     []string
}

// Keep each ls row intact. One project can have several configuration files,
// and different projects can use the same directory.
func (p updateProject) command(base ComposeCommand) ComposeCommand {
	base.Args = composeArgs(base, "-p", p.name)
	for _, file := range p.files {
		base.Args = append(base.Args, "-f", file)
	}
	return base
}

// Compose reports counts as e.g. "exited(1), running(2)".
// Some providers report only the state. Never invent a total in that case.
func runningSummary(raw string) (string, string, bool) {
	running, total := 0, 0
	known, active := true, false
	for _, part := range strings.Split(strings.ToLower(raw), ",") {
		state, count, hasCount := strings.Cut(strings.TrimSpace(part), "(")
		state = strings.TrimSpace(state)
		n, err := input.Number(strings.TrimSuffix(count, ")"), 0, 1_000_000_000)
		if !hasCount || !strings.HasSuffix(count, ")") || err != nil {
			known = false
			if state == "running" && !hasCount {
				active = true
			}
			continue
		}
		total += n
		if state == "running" && n > 0 {
			active = true
			running += n
		}
	}
	if !active {
		return "", "", false
	}
	if !known {
		return "运行中", "未知", true
	}
	status := "运行中"
	if running < total {
		status = "部分运行"
	}
	return status, fmt.Sprintf("%d/%d", running, total), true
}

func updateProjects(rows []composeLsProject) ([]updateProject, error) {
	var projects []updateProject
	seen := map[string]bool{}
	for _, row := range rows {
		status, counts, active := runningSummary(row.Status)
		if !active {
			continue
		}
		name := strings.TrimSpace(row.Name)
		if name == "" || input.Text(name) != nil || strings.Contains(name, "\t") || seen[name] {
			return nil, fmt.Errorf("运行中的 Compose 项目名称缺失、无效或重复，无法确定更新目标")
		}
		seen[name] = true
		p := updateProject{name: name, status: status, counts: counts}
		for _, file := range strings.Split(row.ConfigFiles, ",") {
			file = strings.TrimSpace(file)
			if !filepath.IsAbs(file) || input.Text(file) != nil || strings.Contains(file, "\t") {
				return nil, fmt.Errorf("项目 %s 的配置文件路径缺失或无效，无法确定更新目标", name)
			}
			p.files = append(p.files, file)
		}
		p.dir = filepath.Dir(p.files[0])
		projects = append(projects, p)
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].name < projects[j].name })
	return projects, nil
}

// Only query individual projects when ls omitted container counts.
func (p *updateProject) fillCounts(base ComposeCommand) {
	if p.counts != "未知" {
		return
	}
	cmd := p.command(base)
	all, err := composeOutput(cmd, p.dir, "ps", "--all", "-q")
	if err != nil {
		return
	}
	live, err := composeOutput(cmd, p.dir, "ps", "--status", "running", "-q")
	if err != nil {
		return
	}
	total, running := len(strings.Fields(all)), len(strings.Fields(live))
	if running == 0 || running > total {
		return
	}
	p.counts = fmt.Sprintf("%d/%d", running, total)
	if running < total {
		p.status = "部分运行"
	}
}

func selectUpdates(raw string, projects []updateProject) ([]updateProject, error) {
	if strings.EqualFold(strings.TrimSpace(raw), "a") {
		return projects, nil
	}
	selected := make([]bool, len(projects))
	for _, group := range strings.Split(strings.ReplaceAll(raw, "，", ","), ",") {
		fields := strings.Fields(group)
		if len(fields) == 0 {
			return nil, fmt.Errorf("请填写项目编号，或输入 a 选择全部")
		}
		for _, value := range fields {
			index, err := input.Number(value, 1, len(projects))
			if err != nil {
				return nil, fmt.Errorf("请输入 1 至 %d 的项目编号，多个编号用空格或逗号分隔", len(projects))
			}
			selected[index-1] = true
		}
	}
	var result []updateProject
	for i, p := range projects {
		if selected[i] {
			result = append(result, p)
		}
	}
	return result, nil
}

func printUpdateProjects(projects []updateProject) {
	width := 12
	for _, p := range projects {
		width = max(width, ui.DisplayWidth(p.name)+2)
	}
	row := func(index, name, status, counts, dir string) string {
		return "  " + ui.TableCell(index, 6) + ui.TableCell(name, width) + ui.TableCell(status, 12) + ui.TableCell(counts, 16) + dir
	}
	fmt.Println(ui.InfoText(row("编号", "项目名称", "运行状态", "容器(运行/总数)", "项目目录")))
	for i, p := range projects {
		status := ui.StateText(p.status, true)
		if p.status == "部分运行" {
			status = ui.WarningText(p.status)
		}
		fmt.Println(row(strconv.Itoa(i+1), p.name, status, p.counts, p.dir))
	}
	fmt.Println()
}

// Filter before assigning numbers so single selection and "a" use the same list.
func checkBuilds(compose ComposeCommand, projects []updateProject) (eligible []updateProject, skipped []string) {
	for _, p := range projects {
		if reason := buildSkipReason(p.command(compose), p.dir); reason != "" {
			skipped = append(skipped, p.name+"  —  "+reason)
			continue
		}
		p.fillCounts(compose)
		eligible = append(eligible, p)
	}
	return eligible, skipped
}

func printBuildSkips(skipped []string) {
	if len(skipped) == 0 {
		return
	}
	fmt.Println(ui.WarningText(fmt.Sprintf("已跳过 %d 个项目", len(skipped))))
	for _, line := range skipped {
		fmt.Println("  " + line)
	}
	fmt.Println()
}

func (r Runtime) Run(view *ui.UI) error {
	title := []string{"容器管理", r.label(), "Compose", "更新运行中应用"}
	ui.StartPage(title...)
	compose, err := r.DetectComposeCommand()
	if err != nil {
		return err
	}
	output, err := composeOutputGlobal(compose, "ls", "--format", "json")
	if err != nil {
		return fmt.Errorf("执行 %s ls 失败: %w", compose.Display, err)
	}
	rows, err := parseComposeProjects(output)
	if err != nil {
		return err
	}
	projects, err := updateProjects(rows)
	if err != nil {
		return err
	}
	if len(projects) == 0 {
		log.Info("未发现运行中的 Compose 项目")
		return nil
	}
	var excluded []string
	ui.NewDetectionProgress(os.Stdout).Step("检查 Compose 项目构建配置", func() {
		projects, excluded = checkBuilds(compose, projects)
	})
	if len(projects) == 0 {
		ui.StartPage(title...)
		printBuildSkips(excluded)
		log.Info("没有可更新的项目")
		return nil
	}
	var selected []updateProject
	err = ui.RunPromptSteps(
		ui.PromptStep{Run: func() error {
			ui.StartPage(title...)
			ui.MenuSection("运行中项目")
			printUpdateProjects(projects)
			printBuildSkips(excluded)
			ui.MenuSection("快捷操作")
			ui.MenuShortcutHint("a", "更新全部可选项目", fmt.Sprintf("共 %d 个", len(projects)))
			ui.MenuExit("0/q", "返回 Compose")
			for {
				raw, err := view.AskRequired("请选择项目编号（多选用空格或逗号分隔）：")
				if err != nil {
					return err
				}
				if ui.IsReturnChoice(raw) {
					return ui.ErrReturnToMenu
				}
				fmt.Println()
				selected, err = selectUpdates(raw, projects)
				if err == nil {
					return nil
				}
				fmt.Println(ui.WarningText(err.Error()))
			}
		}},
		ui.PromptStep{Run: func() error {
			ui.StartPage(append(title, "确认更新")...)
			fmt.Printf("将按顺序更新 %d 个项目\n\n", len(selected))
			for _, p := range selected {
				fmt.Println(ui.PrimaryBoldText(p.name))
				for _, f := range p.files {
					fmt.Println("  " + f)
				}
			}
			fmt.Println()
			ui.PrintWarningCard("更新影响",
				ui.CardField{Label: "执行命令", Value: compose.Display + " pull && " + compose.Display + " " + strings.Join(composeUpArgs(), " ")},
				ui.CardField{Label: "服务", Value: "按整个项目更新，可能启动已停止的服务或重建容器"},
				ui.CardField{Label: "孤立容器", Value: "删除所选项目中已不在配置文件里定义的服务容器"},
			)
			ok, err := view.Confirm("确认更新以上项目？(y/N，0/q 返回重新选择)：")
			fmt.Println()
			if err != nil {
				return err
			}
			if !ok {
				return ui.ErrCancelAction
			}
			return nil
		}},
	)
	if err != nil {
		return err
	}
	updated, skipped := 0, len(excluded)
	for i, p := range selected {
		fmt.Printf("\n[%d/%d] %s\n", i+1, len(selected), p.name)
		ran, err := updateComposeDir(p.command(compose), p.dir)
		if err != nil {
			return fmt.Errorf("项目 %s 更新失败，已更新 %d 个，已跳过 %d 个，剩余 %d 个未执行: %w", p.name, updated, skipped, len(selected)-i-1, err)
		}
		if ran {
			updated++
		} else {
			skipped++
		}
	}
	fmt.Println()
	ui.PrintSuccessCard("Compose 应用更新完成",
		ui.CardField{Label: "已更新", Value: fmt.Sprintf("%d 个", updated)},
		ui.CardField{Label: "已跳过", Value: fmt.Sprintf("%d 个", skipped)})
	return nil
}
