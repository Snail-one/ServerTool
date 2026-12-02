package swap

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

const (
	swapPath  = "/swapfile"
	fstabPath = "/etc/fstab"
	mib       = 1024 * 1024
)

func Run(view *ui.UI) error {
	for {
		ui.ClearScreen()
		ui.MenuTitle("配置管理", "Swap 管理")
		active, err := os.ReadFile("/proc/swaps")
		if err != nil {
			return fmt.Errorf("读取当前 Swap 失败: %w", err)
		}
		if strings.Contains(strings.TrimSpace(string(active)), "\n") {
			fmt.Println(strings.TrimSpace(string(active)))
		} else {
			ui.PrintField("当前状态", "未启用 Swap")
		}
		fmt.Println()
		ui.MenuOptionHint("1", "创建 Swap", swapPath)
		ui.MenuExit("0/q", "返回")

		choice, err := view.Ask("请选择：")
		if err != nil {
			return err
		}
		if ui.IsReturnChoice(choice) {
			return ui.ErrReturnToMenu
		}
		if choice != "1" {
			ui.InvalidChoice()
			view.Pause()
			continue
		}
		ui.RunAction(view, "创建 Swap 失败，已返回 Swap 管理", func() error {
			return promptCreate(view)
		})
	}
}

func promptCreate(view *ui.UI) error {
	if !system.IsRoot() {
		return fmt.Errorf("请使用 sudo 或 root 创建 Swap")
	}
	if err := checkSwapPath(swapPath); err != nil {
		return err
	}
	ui.ClearScreen()
	ui.MenuTitle("配置管理", "Swap 管理", "创建 Swap")
	for {
		raw, err := view.Ask("请输入 Swap 容量（MiB，默认 1024，0/q 返回）：")
		if err != nil {
			return err
		}
		if ui.IsReturnChoice(raw) {
			return ui.ErrReturnToMenu
		}
		size := int64(1024)
		if raw != "" {
			size, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || size <= 0 || size > math.MaxInt64/mib {
				fmt.Println(ui.WarningText("请输入有效的正整数容量（MiB）"))
				continue
			}
		}
		confirmed, err := view.Confirm(fmt.Sprintf("创建 %d MiB 的 %s，立即启用并写入 %s？(y/N)：", size, swapPath, fstabPath))
		if err != nil {
			return err
		}
		if !confirmed {
			return ui.ErrReturnToMenu
		}
		ui.PrintField("正在创建", fmt.Sprintf("%s（%d MiB）", swapPath, size))
		if err := create(swapPath, fstabPath, size*mib, system.Output); err != nil {
			return err
		}
		ui.PrintSuccessCard("Swap 已启用",
			ui.CardField{Label: "文件", Value: swapPath},
			ui.CardField{Label: "开机自动启用", Value: fstabPath},
		)
		return nil
	}
}
