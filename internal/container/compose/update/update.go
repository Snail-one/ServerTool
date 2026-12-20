package update

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"snail_tool/internal/log"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

type ComposeCommand struct {
	Name             string
	Args             []string
	Display          string
	ConfigFormatJSON bool
}

type ComposeRebuildConfirmer interface {
	Confirm(prompt string) (bool, error)
}

type composeCommandCandidate struct {
	name    string
	args    []string
	display string
}

type composeLsProject struct {
	Name        string `json:"Name"`
	Status      string `json:"Status"`
	ConfigFiles string `json:"ConfigFiles"`
}

type composeRebuildResult struct {
	Dirs     []string
	Rebuilt  int
	Canceled bool
}

type composeRunner func(ComposeCommand, string, ...string) error

type Runtime string

const (
	Docker Runtime = "docker"
	Podman Runtime = "podman"
)

func (r Runtime) label() string {
	if r == Podman {
		return "Podman"
	}
	return "Docker"
}

func (r Runtime) Run(view *ui.UI) error {
	ui.StartPage("容器管理", r.label(), "Compose", "更新运行中应用")
	log.Info("批量更新运行中的 " + r.label() + " Compose 应用")
	fmt.Println()

	compose, err := r.DetectComposeCommand()
	if err != nil {
		return err
	}

	fmt.Println("正在通过 " + compose.Display + " ls 获取运行中的项目...")
	dirs, err := GetComposeProjectDirsFromLS(compose)
	if err != nil {
		return err
	}
	if len(dirs) == 0 {
		log.Warn("未通过 compose ls 发现运行中的项目")
		return nil
	}

	ui.PrintField("来源", compose.Display+" ls")
	ui.PrintField("Compose 命令", compose.Display)
	fmt.Printf("找到 %d 个 Compose 目录：\n", len(dirs))
	for _, dir := range dirs {
		fmt.Printf("- %s\n", dir)
	}
	fmt.Println()

	confirmed, err := view.Confirm(fmt.Sprintf("将依次执行 %s pull 和 %s up -d，只更新运行中的项目。是否继续？(y/N)：", compose.Display, compose.Display))
	if err != nil {
		return err
	}
	if !confirmed {
		fmt.Println("已取消更新")
		return ui.ErrReturnToMenu
	}

	updated, skipped := 0, 0
	for _, dir := range dirs {
		ran, err := updateComposeDir(compose, dir)
		if err != nil {
			return err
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
		ui.CardField{Label: "已跳过", Value: fmt.Sprintf("%d 个", skipped)},
	)
	return nil
}

// GetComposeProjectDirsFromLS only includes running projects for update/rebuild.
func GetComposeProjectDirsFromLS(compose ComposeCommand) ([]string, error) {
	return composeProjectDirsFromLS(compose, true)
}

// GetAllComposeProjectDirsFromLS includes stopped projects for management.
func GetAllComposeProjectDirsFromLS(compose ComposeCommand) ([]string, error) {
	return composeProjectDirsFromLS(compose, false)
}

func composeProjectDirsFromLS(compose ComposeCommand, runningOnly bool) ([]string, error) {
	output, err := composeOutputGlobal(compose, "ls", "--format", "json")
	if err != nil {
		return nil, fmt.Errorf("执行 compose ls 失败: %w", err)
	}
	return parseComposeProjectDirs(output, runningOnly)
}

func parseComposeProjectDirs(output string, runningOnly bool) ([]string, error) {
	output = strings.TrimSpace(output)
	if output == "" || output == "[]" || output == "null" {
		return nil, nil
	}

	var projects []composeLsProject
	if err := json.Unmarshal([]byte(output), &projects); err != nil {
		return nil, fmt.Errorf("解析 compose ls 输出失败: %w (原始: %s)", err, output)
	}

	dirSet := make(map[string]struct{})
	for _, p := range projects {
		statusLower := strings.ToLower(p.Status)
		if runningOnly && !strings.Contains(statusLower, "running") {
			continue // 只处理运行中的项目
		}
		if p.ConfigFiles == "" {
			continue
		}

		// ConfigFiles 可能用逗号分隔多个文件
		for _, f := range strings.Split(p.ConfigFiles, ",") {
			f = strings.TrimSpace(f)
			if f == "" {
				continue
			}
			dir := filepath.Dir(f)
			dir = filepath.Clean(dir)
			if dir == "." || dir == "" {
				continue
			}
			dirSet[dir] = struct{}{}
		}
	}

	result := make([]string, 0, len(dirSet))
	for d := range dirSet {
		result = append(result, d)
	}
	sort.Strings(result)
	return result, nil
}

func (r Runtime) RebuildRunningComposeProjects(view *ui.UI) error {
	ui.StartPage("容器管理", r.label(), "Compose", "重建运行中项目")
	return r.RebuildRunningComposeProjectsWithPrompt(view, "")
}

func (r Runtime) RebuildRunningComposeProjectsWithPrompt(confirmer ComposeRebuildConfirmer, confirmPrompt string) error {
	log.Info("批量重建运行中的 " + r.label() + " Compose 项目")
	fmt.Println()

	compose, err := r.DetectComposeCommand()
	if err != nil {
		return err
	}

	fmt.Println("正在通过 " + compose.Display + " ls 获取运行中的项目...")
	dirs, err := GetComposeProjectDirsFromLS(compose)
	if err != nil {
		return err
	}

	result, err := r.rebuildRunningComposeProjects(confirmer, compose, dirs, RunCompose, confirmPrompt)
	if err == nil && result.Canceled {
		return ui.ErrReturnToMenu
	}
	return err
}

func (r Runtime) rebuildRunningComposeProjects(confirmer ComposeRebuildConfirmer, compose ComposeCommand, dirs []string, runner composeRunner, confirmPrompt string) (composeRebuildResult, error) {
	result := composeRebuildResult{Dirs: append([]string{}, dirs...)}
	if confirmPrompt == "" {
		confirmPrompt = fmt.Sprintf("将依次执行 %s down 和 %s up -d（不会删除卷），是否继续？(y/N)：", compose.Display, compose.Display)
	}

	ui.PrintInfoCard("Compose 重建信息",
		ui.CardField{Label: "Compose 命令", Value: compose.Display},
		ui.CardField{Label: "运行中项目", Value: fmt.Sprintf("%d 个", len(dirs))},
	)
	fmt.Printf("找到 %d 个运行中的 Compose 项目：\n", len(dirs))
	for _, dir := range dirs {
		fmt.Printf("- %s\n", dir)
	}
	ui.PrintField("说明", "只会重建 "+r.label()+" Compose 项目；非 Compose 创建的容器需按原 "+string(r)+" run 参数手动重建")
	fmt.Println()

	if len(dirs) == 0 {
		log.Warn("未发现运行中的 Compose 项目")
		return result, nil
	}

	confirmed, err := confirmer.Confirm(confirmPrompt)
	if err != nil {
		return result, err
	}
	if !confirmed {
		result.Canceled = true
		fmt.Println("已取消重建")
		ui.PrintField("说明", "已有容器通常需要重建后才会应用")
		return result, nil
	}

	for _, dir := range dirs {
		log.Info("重建 Compose 项目：", dir)
		if err := runner(compose, dir, composeRebuildDownArgs()...); err != nil {
			return result, fmt.Errorf("%s down 失败: %w", dir, err)
		}
		if err := runner(compose, dir, composeRebuildUpArgs()...); err != nil {
			return result, fmt.Errorf("%s up -d 失败: %w", dir, err)
		}
		result.Rebuilt++
	}

	fmt.Println()
	ui.PrintSuccessCard("Compose 项目重建完成",
		ui.CardField{Label: "已重建", Value: fmt.Sprintf("%d 个", result.Rebuilt)},
	)
	return result, nil
}

func composeRebuildDownArgs() []string {
	return []string{"down"}
}

func composeRebuildUpArgs() []string {
	return []string{"up", "-d"}
}

func composeOutputGlobal(compose ComposeCommand, args ...string) (string, error) {
	cmd := exec.Command(compose.Name, composeArgs(compose, args...)...)
	out, err := cmd.Output()
	return string(out), err
}

func (r Runtime) DetectComposeCommand() (ComposeCommand, error) {
	compose, err := detectComposeCommand(r.composeCommandCandidates())
	if err != nil {
		return ComposeCommand{}, fmt.Errorf("未找到 %[1]s compose 或 %[1]s-compose", r)
	}
	return compose, nil
}

func detectComposeCommand(candidates []composeCommandCandidate) (ComposeCommand, error) {
	for _, candidate := range candidates {
		compose, ok := detectComposeCommandCandidate(candidate)
		if ok {
			return compose, nil
		}
	}
	return ComposeCommand{}, fmt.Errorf("未找到 docker compose / podman compose 或对应 legacy 工具")
}

func detectComposeCommandCandidate(candidate composeCommandCandidate) (ComposeCommand, bool) {
	if len(candidate.args) > 0 {
		args := append(append([]string{}, candidate.args...), "version")
		if err := exec.Command(candidate.name, args...).Run(); err != nil {
			return ComposeCommand{}, false
		}
	} else if !system.CommandExists(candidate.name) {
		return ComposeCommand{}, false
	}

	compose := ComposeCommand{Name: candidate.name, Args: candidate.args, Display: candidate.display}
	compose.ConfigFormatJSON = composeCommandSupports(compose, "config", "--format")
	return compose, true
}

func (r Runtime) composeCommandCandidates() []composeCommandCandidate {
	name := string(r)
	return []composeCommandCandidate{
		{name: name, args: []string{"compose"}, display: name + " compose"},
		{name: name + "-compose", display: name + "-compose"},
	}
}

func composeCommandSupports(compose ComposeCommand, command, option string) bool {
	output, err := exec.Command(compose.Name, composeArgs(compose, command, "--help")...).CombinedOutput()
	return err == nil && strings.Contains(string(output), option)
}

func updateComposeDir(compose ComposeCommand, dir string) (bool, error) {
	running, err := composeProjectRunning(compose, dir)
	if err != nil {
		return false, err
	}
	if !running {
		log.Info("跳过（未运行）: ", dir)
		return false, nil
	}

	log.Info("更新（运行中）: ", dir)

	hasBuild, err := composeProjectHasBuild(compose, dir)
	if err != nil {
		return true, err
	}
	if hasBuild {
		log.Info("跳过（需要构建）: ", dir)
		return false, nil
	}

	if err := RunCompose(compose, dir, composePullArgs(compose)...); err != nil {
		return true, fmt.Errorf("%s pull 失败: %w", dir, err)
	}
	if err := RunCompose(compose, dir, composeUpArgs()...); err != nil {
		return true, fmt.Errorf("%s up 失败: %w", dir, err)
	}
	return true, nil
}

func composePullArgs(compose ComposeCommand) []string {
	return []string{"pull"}
}

func composeUpArgs() []string {
	return []string{"up", "-d", "--remove-orphans"}
}

type composeConfig struct {
	Services map[string]composeServiceConfig `json:"services"`
}

type composeServiceConfig struct {
	Build json.RawMessage `json:"build"`
}

func composeProjectHasBuild(compose ComposeCommand, dir string) (bool, error) {
	if !compose.ConfigFormatJSON {
		log.Warn("Compose 不支持 config --format json，无法检测 build 配置：", dir)
		return false, nil
	}

	output, err := composeOutput(compose, dir, "config", "--format", "json")
	if err != nil {
		return false, fmt.Errorf("%s config 失败: %w", dir, err)
	}
	hasBuild, err := composeConfigHasBuild([]byte(output))
	if err != nil {
		return false, fmt.Errorf("%s config 解析失败: %w", dir, err)
	}
	return hasBuild, nil
}

func composeConfigHasBuild(raw []byte) (bool, error) {
	var config composeConfig
	if err := json.Unmarshal(raw, &config); err != nil {
		return false, err
	}

	for _, service := range config.Services {
		build := strings.TrimSpace(string(service.Build))
		if build != "" && build != "null" {
			return true, nil
		}
	}
	return false, nil
}

func composeProjectRunning(compose ComposeCommand, dir string) (bool, error) {
	output, err := composeOutput(compose, dir, "ps", "--status", "running", "-q")
	if err != nil {
		return false, nil
	}
	return strings.TrimSpace(output) != "", nil
}

func RunCompose(compose ComposeCommand, dir string, args ...string) error {
	cmd := exec.Command(compose.Name, composeArgs(compose, args...)...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

func composeOutput(compose ComposeCommand, dir string, args ...string) (string, error) {
	cmd := exec.Command(compose.Name, composeArgs(compose, args...)...)
	cmd.Dir = dir
	out, err := cmd.Output()
	return string(out), err
}

func composeArgs(compose ComposeCommand, args ...string) []string {
	allArgs := append([]string{}, compose.Args...)
	return append(allArgs, args...)
}
