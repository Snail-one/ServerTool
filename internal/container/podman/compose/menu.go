package compose

import (
	"fmt"
	"strings"

	"snail_tool/internal/container/compose/update"
	"snail_tool/internal/ui"
)

func Run(view *ui.UI) error {
	command := "podman compose"
	for {
		ui.StartPage("容器管理", "Podman", "Compose")
		ui.MenuSection("项目管理")
		ui.MenuOptionHint("1", "管理运行中项目", command+" ls")
		ui.MenuOptionHint("2", "更新运行中应用", command+" pull && "+command+" up -d --no-build --remove-orphans")
		ui.MenuOptionHint("3", "重建运行中项目", command+" down && "+command+" up -d")
		ui.MenuExit("0/q", "返回")

		choice, err := view.AskRequired("请选择：")
		if err != nil {
			return err
		}
		fmt.Println()

		if ui.IsReturnChoice(choice) {
			return ui.ErrReturnToMenu
		}
		switch strings.ToLower(choice) {
		case "1":
			ui.RunAction(view, "Compose 项目管理失败，已返回 Compose", func() error {
				return manageRunning(view)
			})
		case "2":
			ui.RunAction(view, "Compose 应用更新失败，已返回 Compose", func() error {
				return update.Podman.Run(view)
			})
		case "3":
			ui.RunAction(view, "Compose 项目重建失败，已返回 Compose", func() error {
				return update.Podman.RebuildRunningComposeProjects(view)
			})
		default:
			ui.InvalidChoice()
			view.Pause()
		}
	}
}
