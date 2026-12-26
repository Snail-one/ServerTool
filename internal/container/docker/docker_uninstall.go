package docker

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"sort"
	"strings"

	"snail_tool/internal/firewall"
	"snail_tool/internal/log"
	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

var dockerDebUninstallPackages = []string{
	"docker-ce",
	"docker-ce-cli",
	"docker-buildx-plugin",
	"docker-compose-plugin",
	"docker-ce-rootless-extras",
	"docker-scan-plugin",
	"docker.io",
	"docker-compose",
	"docker-engine",
}

var dockerRPMUninstallPackages = []string{
	"docker-ce",
	"docker-ce-cli",
	"docker-buildx-plugin",
	"docker-compose-plugin",
	"docker-ce-rootless-extras",
	"docker-scan-plugin",
	"docker",
	"docker-client",
	"docker-client-latest",
	"docker-common",
	"docker-latest",
	"docker-latest-logrotate",
	"docker-logrotate",
	"docker-engine",
}

type dockerUninstallPlan struct {
	distribution dockerDistribution
	manager      string
	packages     []string
	repoFiles    []string
	removeData   bool
	dataPaths    []string
	removeGroup  bool
}

type dockerUninstaller struct {
	removeData           bool
	osReleasePath        string
	readFile             func(string) ([]byte, error)
	commandExists        func(string) bool
	output               func(string, ...string) (string, error)
	run                  func(string, ...string) error
	fileExists           func(string) bool
	pathExists           func(string) bool
	removeFile           func(string) error
	removeTree           func(string) error
	removeForwardService func() error
	groupExists          func() (bool, error)
	confirm              func(dockerUninstallPlan) (bool, error)
}

type dockerUninstallPrompter interface {
	Ask(string) (string, error)
	AskRequired(string) (string, error)
	Confirm(string) (bool, error)
}

func Uninstall(view *ui.UI) (bool, error) {
	if !system.IsRoot() {
		return false, fmt.Errorf("卸载 Docker 需要 root 权限，请使用 sudo 运行本工具")
	}
	return runUninstallMode(view, selectDockerUninstallMode, func(removeData bool) (bool, error) {
		return newDockerUninstaller(view, removeData).uninstall()
	})
}

func runUninstallMode(view dockerUninstallPrompter, choose func(dockerUninstallPrompter) (bool, bool, error), remove func(bool) (bool, error)) (bool, error) {
	for {
		removeData, proceed, err := choose(view)
		if err != nil || !proceed {
			return false, err
		}
		removed, err := remove(removeData)
		if errors.Is(err, ui.ErrReturnToMenu) || err == nil && !removed {
			continue
		}
		return removed, err
	}
}

func selectDockerUninstallMode(view dockerUninstallPrompter) (bool, bool, error) {
	ui.StartPage("容器管理", "Docker", "卸载方式")
	ui.MenuSection("请选择 Docker 卸载方式")
	ui.MenuOptionHint("1", "卸载运行时", "保留容器、镜像和卷数据")
	ui.MenuOptionHint("2", "完全卸载", "永久删除容器、镜像、卷数据及 docker 用户组")
	ui.MenuExit("0/q", "返回")
	for {
		choice, err := view.AskRequired("请选择：")
		if err != nil {
			return false, false, err
		}
		if ui.IsReturnChoice(choice) {
			return false, false, nil
		}
		switch strings.ToLower(strings.TrimSpace(choice)) {
		case "1":
			return false, true, nil
		case "2":
			return true, true, nil
		default:
			ui.InvalidChoice()
			fmt.Println()
		}
	}
}

func newDockerUninstaller(view *ui.UI, removeData bool) *dockerUninstaller {
	return &dockerUninstaller{
		osReleasePath: "/etc/os-release",
		readFile:      os.ReadFile,
		commandExists: system.CommandExists,
		output:        system.Output,
		run:           system.Run,
		fileExists: func(path string) bool {
			info, err := os.Lstat(path)
			return err == nil && info.Mode().IsRegular()
		},
		pathExists: func(path string) bool {
			_, err := os.Lstat(path)
			return err == nil
		},
		removeFile:           storage.RemoveRegularFile,
		removeTree:           storage.RemovePathTree,
		removeForwardService: firewall.RemoveDockerForwardService,
		groupExists:          dockerGroupExists,
		confirm:              func(plan dockerUninstallPlan) (bool, error) { return confirmDockerUninstall(view, plan) },
		removeData:           removeData,
	}
}

func confirmDockerUninstall(view dockerUninstallPrompter, plan dockerUninstallPlan) (bool, error) {
	ui.StartPage("容器管理", "Docker", "卸载方式", "确认卸载")
	fmt.Println(ui.PrimaryBoldText("即将卸载 Docker："))
	if len(plan.packages) > 0 {
		fmt.Println("软件包：")
		for _, name := range plan.packages {
			fmt.Println("- " + name)
		}
	}
	if len(plan.repoFiles) > 0 {
		fmt.Println("仓库配置和密钥：")
		for _, path := range plan.repoFiles {
			fmt.Println("- " + path)
		}
	}
	fmt.Println()
	if !plan.removeData {
		ui.PrintInfoCard("Docker 数据将保留",
			ui.CardField{Label: "容器数据", Value: "/var/lib/docker（镜像、容器、卷）"},
			ui.CardField{Label: "运行时数据", Value: "保留 containerd 软件包及 /var/lib/containerd"},
			ui.CardField{Label: "自定义配置", Value: "/etc/docker 与 Docker systemd 配置"},
			ui.CardField{Label: "用户组", Value: "保留 docker 组及成员关系"},
		)
		fmt.Println()
		return view.Confirm("确认卸载 Docker 运行时并保留数据？请输入 y 确认，默认取消 (y/N)：")
	}
	fields := make([]ui.CardField, 0, len(plan.dataPaths)+1)
	fields = append(fields, ui.CardField{Label: "影响", Value: "/var/lib/docker 中的镜像、容器和卷无法恢复"})
	for _, path := range plan.dataPaths {
		fields = append(fields, ui.CardField{Label: "永久删除", Value: path})
	}
	if plan.removeGroup {
		fields = append(fields, ui.CardField{Label: "用户组", Value: "删除 docker 组及成员关系，保留用户账号"})
	}
	fields = append(fields, ui.CardField{Label: "共享运行时", Value: "保留 containerd 软件包及 /var/lib/containerd"})
	ui.PrintDangerCard("Docker 数据将被永久删除", fields...)
	fmt.Println()
	answer, err := view.Ask("请输入 DELETE DOCKER DATA 确认完全卸载：")
	if err != nil {
		return false, err
	}
	return answer == "DELETE DOCKER DATA", nil
}

func (uninstaller *dockerUninstaller) uninstall() (bool, error) {
	plan, err := uninstaller.plan()
	if err != nil {
		return false, err
	}
	if len(plan.packages) == 0 && len(plan.repoFiles) == 0 && len(plan.dataPaths) == 0 && !plan.removeGroup {
		return false, fmt.Errorf("未检测到可由软件包管理器卸载的 Docker 或 Docker 官方仓库配置")
	}

	confirmed, err := uninstaller.confirm(plan)
	if err != nil {
		return false, fmt.Errorf("Docker 卸载在确认阶段失败: %w", err)
	}
	if !confirmed {
		log.Info("已取消 Docker 卸载，未修改系统")
		return false, nil
	}

	if err := uninstaller.removeForwardService(); err != nil {
		return false, fmt.Errorf("Docker 卸载在清理 Docker 放行标记服务阶段失败: %w", err)
	}

	if len(plan.packages) > 0 || (plan.removeData && uninstaller.commandExists("docker")) {
		log.Info("[Docker 卸载/停止服务] systemctl disable --now docker.service docker.socket")
		if err := uninstaller.run("systemctl", "disable", "--now", "docker.service", "docker.socket"); err != nil {
			return false, fmt.Errorf("Docker 卸载在停止服务阶段失败: %w", err)
		}

	}

	if len(plan.packages) > 0 {
		log.Info("[Docker 卸载/软件包删除] ", strings.Join(plan.packages, ", "))
		args := []string{"remove", "-y", "--setopt=clean_requirements_on_remove=False"}
		if plan.distribution.Family == "apt" {
			args = []string{"purge", "-y", "-o", "APT::Get::AutomaticRemove=false"}
		}
		args = append(args, plan.packages...)
		if err := uninstaller.run(plan.manager, args...); err != nil {
			return false, fmt.Errorf("Docker 卸载在软件包删除阶段失败: %w", err)
		}
	}

	for _, path := range plan.repoFiles {
		log.Info("[Docker 卸载/仓库清理] 删除 ", path)
		if err := uninstaller.removeFile(path); err != nil {
			return false, fmt.Errorf("Docker 卸载在仓库清理阶段失败: %w", err)
		}
	}
	if plan.removeData {
		for _, path := range plan.dataPaths {
			log.Info("[Docker 卸载/数据清理] 递归删除 ", path)
			if err := uninstaller.removeTree(path); err != nil {
				return false, fmt.Errorf("Docker 卸载在数据清理阶段失败: %w", err)
			}
		}
		log.Info("[Docker 卸载/systemd 刷新] systemctl daemon-reload")
		if err := uninstaller.run("systemctl", "daemon-reload"); err != nil {
			return false, fmt.Errorf("Docker 卸载在 systemd 刷新阶段失败: %w", err)
		}
		if err := uninstaller.run("systemctl", "reset-failed"); err != nil {
			return false, fmt.Errorf("Docker 卸载在 systemd 状态清理阶段失败: %w", err)
		}
	}
	if plan.removeGroup {
		// Package removal may have already deleted the group.
		exists, err := uninstaller.groupExists()
		if err != nil {
			return false, fmt.Errorf("Docker 卸载在用户组清理阶段失败: %w", err)
		}
		if exists {
			log.Info("[Docker 卸载/用户组清理] groupdel docker")
			if err := uninstaller.run("groupdel", "docker"); err != nil {
				return false, fmt.Errorf("Docker 卸载在用户组清理阶段失败: %w；docker 组未删除，请检查是否有用户将其作为主组", err)
			}
		}
	}

	if uninstaller.commandExists("docker") {
		version, versionErr := uninstaller.output("docker", "--version")
		if versionErr == nil {
			log.Warn("仍检测到不受上述软件包管理器管理的 Docker 命令：", strings.TrimSpace(version))
		}
	} else {
		log.Info("[Docker 卸载/结果验证] 已不再检测到 docker 命令")
	}
	if plan.removeData {
		ui.PrintSuccessCard("Docker 完全卸载完成",
			ui.CardField{Label: "软件包与仓库", Value: ui.Badge("已清理", true)},
			ui.CardField{Label: "Docker 数据", Value: "/var/lib/docker 已清理或不存在"},
			ui.CardField{Label: "共享运行时", Value: "保留 containerd 软件包及 /var/lib/containerd"},
			ui.CardField{Label: "自定义配置", Value: ui.Badge("已清理", true)},
			ui.CardField{Label: "docker 用户组", Value: "已清理或不存在（用户账号保留）"},
		)
	} else {
		ui.PrintSuccessCard("Docker 运行时卸载完成",
			ui.CardField{Label: "镜像、容器和卷", Value: ui.Badge("已保留", true)},
			ui.CardField{Label: "自定义配置", Value: ui.Badge("已保留", true)},
			ui.CardField{Label: "docker 用户组", Value: "保留组及成员关系"},
		)
	}
	return true, nil
}

func (uninstaller *dockerUninstaller) plan() (dockerUninstallPlan, error) {
	detector := &dockerInstaller{osReleasePath: uninstaller.osReleasePath, readFile: uninstaller.readFile}
	distribution, err := detector.detectDistribution()
	if err != nil {
		return dockerUninstallPlan{}, fmt.Errorf("Docker 卸载在发行版识别阶段失败: %w", err)
	}
	managerDetector := &dockerInstaller{commandExists: uninstaller.commandExists}
	manager, err := managerDetector.packageManager(distribution)
	if err != nil {
		return dockerUninstallPlan{}, fmt.Errorf("Docker 卸载在包管理器识别阶段失败: %w", err)
	}

	packages, err := uninstaller.installedPackages(distribution)
	if err != nil {
		return dockerUninstallPlan{}, fmt.Errorf("Docker 卸载在软件包检测阶段失败: %w", err)
	}
	var removeGroup bool
	if uninstaller.removeData {
		removeGroup, err = uninstaller.groupExists()
		if err != nil {
			return dockerUninstallPlan{}, fmt.Errorf("Docker 卸载在用户组检测阶段失败: %w", err)
		}
		if removeGroup && !uninstaller.commandExists("groupdel") {
			return dockerUninstallPlan{}, fmt.Errorf("未找到 groupdel，无法完全卸载 docker 用户组，请先安装系统用户组管理工具")
		}
	}
	return dockerUninstallPlan{
		distribution: distribution,
		manager:      manager,
		packages:     packages,
		repoFiles:    uninstaller.existingRepositoryFiles(distribution),
		removeData:   uninstaller.removeData,
		dataPaths:    uninstaller.existingDataPaths(),
		removeGroup:  removeGroup,
	}, nil
}

func dockerGroupExists() (bool, error) {
	_, err := user.LookupGroup("docker")
	if err == nil {
		return true, nil
	}
	var unknown user.UnknownGroupError
	if errors.As(err, &unknown) {
		return false, nil
	}
	return false, fmt.Errorf("查询 docker 用户组失败: %w", err)
}

func (uninstaller *dockerUninstaller) installedPackages(distribution dockerDistribution) ([]string, error) {
	candidates := dockerRPMUninstallPackages
	queryName := "rpm"
	queryArgs := func(name string) []string { return []string{"-q", "--qf", "%{NAME}", name} }
	if distribution.Family == "apt" {
		candidates = dockerDebUninstallPackages
		queryName = "dpkg-query"
		queryArgs = func(name string) []string { return []string{"-W", "-f=${binary:Package}", name} }
	}
	if !uninstaller.commandExists(queryName) {
		return nil, fmt.Errorf("未找到 %s", queryName)
	}

	installed := make([]string, 0, len(candidates))
	for _, name := range candidates {
		output, err := uninstaller.output(queryName, queryArgs(name)...)
		if err == nil && strings.TrimSpace(output) != "" {
			installed = append(installed, strings.TrimSpace(output))
		}
	}
	sort.Strings(installed)
	return installed, nil
}

func (uninstaller *dockerUninstaller) existingRepositoryFiles(distribution dockerDistribution) []string {
	paths := []string{
		"/etc/yum.repos.d/docker-ce.repo",
		"/etc/pki/rpm-gpg/docker-ce.asc",
	}
	if distribution.Family == "apt" {
		paths = []string{
			"/etc/apt/sources.list.d/docker.sources",
			"/etc/apt/sources.list.d/docker.list",
			"/etc/apt/keyrings/docker.asc",
			"/etc/apt/keyrings/docker.gpg",
		}
	}
	existing := make([]string, 0, len(paths))
	for _, path := range paths {
		if uninstaller.fileExists(path) {
			existing = append(existing, path)
		}
	}
	return existing
}

func (uninstaller *dockerUninstaller) existingDataPaths() []string {
	if !uninstaller.removeData {
		return nil
	}
	paths := []string{
		"/var/lib/docker",
		"/etc/docker",
		"/etc/systemd/system/docker.service.d",
		"/etc/systemd/system/docker.service",
		"/etc/systemd/system/docker.socket",
	}
	existing := make([]string, 0, len(paths))
	for _, path := range paths {
		if uninstaller.pathExists(path) {
			existing = append(existing, path)
		}
	}
	return existing
}
