package container

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"snail_tool/internal/container/docker"
	"snail_tool/internal/container/podman"
	"snail_tool/internal/log"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

func Manage(view *ui.UI) error {
	detect := newManagementDetector()
	return manage(view, detect, func(view *ui.UI, selected Runtime) error {
		return runInstalled(view, selected, detect)
	}, installMissing)
}

// Refresh CLI availability on every menu visit. Keep the daemon result only
// while Docker remains installed during this visit to container management.
func newManagementDetector() func() []Runtime {
	var serviceDisplay string
	return func() []Runtime {
		installed := DetectAllWithProgress(nil)
		for i, item := range installed {
			if item.Name != "docker" || item.Display != "Docker" {
				continue
			}
			if serviceDisplay == "" {
				ui.NewDetectionProgress(os.Stdout).Step(fmt.Sprintf("Docker 服务（docker info，超时 %.0f 秒）", dockerInfoTimeout.Seconds()), func() {
					serviceDisplay = dockerServiceDisplay(dockerInfoTimeout)
				})
			}
			installed[i].Display = serviceDisplay
			return installed
		}
		serviceDisplay = ""
		return installed
	}
}

func manage(view *ui.UI, detect func() []Runtime, run func(*ui.UI, Runtime) error, install func(*ui.UI, string) error) error {
	noted := false
	for {
		installed := detect()
		if !noted && len(installed) > 0 {
			log.Info("已检测到容器运行时：", RuntimeSummary(installed))
			noted = true
		}
		name, err := chooseRuntime(view, installed)
		if err != nil {
			return err
		}
		if selected, ok := findRuntime(installed, name); ok {
			err = run(view, selected)
			if errors.Is(err, docker.ErrBackToRuntimes) || errors.Is(err, podman.ErrBackToRuntimes) {
				continue
			}
			return err
		}
		ui.RunAction(view, "容器运行时安装失败，已返回容器管理", func() error {
			return install(view, name)
		})
	}
}

func installMissing(view *ui.UI, name string) error {
	check := func() error { return ensureAbsent(system.CommandExists, system.Output) }
	if err := check(); err != nil {
		return err
	}
	switch name {
	case "docker":
		return docker.ChooseInstall(view, check)
	case "podman":
		return podman.Install(view, check)
	default:
		return nil
	}
}

func runInstalled(view *ui.UI, selected Runtime, detect func() []Runtime) error {
	current := func() (string, bool) {
		item, ok := findRuntime(detect(), selected.Name)
		return item.Display, ok
	}
	if selected.Name == "podman" {
		return podman.Run(view, current, true)
	}
	return docker.Run(view, current, true)
}

func chooseRuntime(view *ui.UI, installed []Runtime) (string, error) {
	for {
		ui.ClearScreen()
		ui.MenuTitle("容器管理")
		logSummary, proxySummary, clientProxySummary := "", "", ""
		if _, ok := findRuntime(installed, "docker"); ok {
			logSummary, proxySummary, clientProxySummary = docker.ConfigSummaries()
		}
		ui.PrintInfoCard("容器运行时状态", runtimeStatusFields(installed, logSummary, proxySummary, clientProxySummary)...)
		fmt.Println()
		ui.MenuSection("选择运行时")
		_, dockerInstalled := findRuntime(installed, "docker")
		_, podmanInstalled := findRuntime(installed, "podman")
		defaultName := ""
		if len(installed) == 1 {
			defaultName = installed[0].Name
		}
		showRuntimeOption("1", "Docker", dockerInstalled, len(installed) > 0, defaultName == "docker")
		showRuntimeOption("2", "Podman", podmanInstalled, len(installed) > 0, defaultName == "podman")
		ui.MenuExit("0/q", "返回")

		prompt := "请选择："
		if defaultName != "" {
			prompt = "请选择（直接回车选择 " + runtimeDisplayName(defaultName) + "）："
		}
		var choice string
		var err error
		if defaultName != "" {
			choice, err = view.Ask(prompt)
		} else {
			choice, err = view.AskRequired(prompt)
		}
		if err != nil {
			return "", err
		}
		fmt.Println()
		if ui.IsReturnChoice(choice) {
			return "", ui.ErrReturnToMenu
		}
		if strings.TrimSpace(choice) == "" && defaultName != "" {
			return defaultName, nil
		}
		if name, ok := runtimeByChoice(choice); ok {
			if _, present := findRuntime(installed, name); !present {
				if err := checkInstallAllowed(installed); err != nil {
					log.Info(err)
					view.Pause()
					continue
				}
			}
			return name, nil
		}
		ui.InvalidChoice()
		view.Pause()
	}
}

func runtimeDisplayName(name string) string {
	if name == "podman" {
		return "Podman"
	}
	return "Docker"
}

func showRuntimeOption(key, name string, installed, hasRuntime, preferred bool) {
	badge := ui.InstallationBadge(installed)
	switch {
	case !installed && hasRuntime:
		ui.MenuOptionStatusHint(key, name, badge, "安装前需先卸载当前运行时")
	case preferred:
		ui.MenuOptionStatusHint(key, name, badge, "默认，直接回车")
	case installed:
		ui.MenuOptionStatusHint(key, name, badge, "选择后进入管理")
	default:
		ui.MenuOptionStatusHint(key, name, badge, "选择后安装此运行时")
	}
}

func runtimeByChoice(choice string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(choice)) {
	case "1":
		return "docker", true
	case "2":
		return "podman", true
	default:
		return "", false
	}
}

func findRuntime(installed []Runtime, name string) (Runtime, bool) {
	for _, item := range installed {
		if item.Name == name {
			return item, true
		}
	}
	return Runtime{}, false
}

func runtimeStatusFields(installed []Runtime, logSummary, proxySummary, clientProxySummary string) []ui.CardField {
	fields := []ui.CardField{{
		Label: "当前运行时",
		Value: RuntimeSummary(installed),
	}}
	if _, ok := findRuntime(installed, "docker"); ok {
		return append(fields, docker.DetailFields(logSummary, proxySummary, clientProxySummary)...)
	}
	return fields
}

func RuntimeSummary(runtimes []Runtime) string {
	if len(runtimes) == 0 {
		return "未安装"
	}
	displays := make([]string, 0, len(runtimes))
	for _, item := range runtimes {
		displays = append(displays, item.Display)
	}
	return strings.Join(displays, "、")
}
