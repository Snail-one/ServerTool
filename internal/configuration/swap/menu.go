package swap

import (
	"fmt"
	"math"
	"strconv"

	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

const (
	swapPath  = "/swapfile"
	fstabPath = "/etc/fstab"
	mib       = 1024 * 1024
)

func StatusBadge() string {
	active, err := activeSwaps()
	if err != nil {
		return ui.SoftwareBadge("检测失败", false)
	}
	if len(active) != 0 {
		return ui.SoftwareBadge("已启用", true)
	}
	return ui.SoftwareBadge("未启用", false)
}

func Run(view *ui.UI) error {
	for {
		ui.ClearScreen()
		ui.MenuTitle("配置管理", "Swap 管理")
		active, err := activeSwaps()
		if err != nil {
			ui.PrintWarningCard("Swap 信息", ui.CardField{Label: "当前状态", Value: "检测失败", Detail: err.Error()})
		} else {
			printSwapInfo(active)
		}
		fmt.Println()
		ui.MenuOptionHint("1", "创建 Swap", swapPath)
		ui.MenuOptionHint("2", "删除 Swap", swapPath)
		ui.MenuOptionHint("3", "调整 Swap 大小", swapPath)
		ui.MenuExit("0/q", "返回")

		choice, err := view.Ask("请选择：")
		if err != nil {
			return err
		}
		if ui.IsReturnChoice(choice) {
			return ui.ErrReturnToMenu
		}
		switch choice {
		case "1":
			ui.RunAction(view, "创建 Swap 失败，已返回 Swap 管理", func() error { return promptCreate(view) })
		case "2":
			ui.RunAction(view, "删除 Swap 失败，已返回 Swap 管理", func() error { return promptDelete(view) })
		case "3":
			ui.RunAction(view, "调整 Swap 大小失败，已返回 Swap 管理", func() error { return promptResize(view) })
		default:
			ui.InvalidChoice()
			view.Pause()
		}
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
	size, err := askSwapSize(view, "请输入 Swap 容量（MiB，默认 1024，0/q 返回）：", 1024)
	if err != nil {
		return err
	}
	prompt := fmt.Sprintf("创建 %d MiB 的 %s，立即启用并写入 %s？(y/N)：", size/mib, swapPath, fstabPath)
	if err := confirmSwapChange(view, prompt); err != nil {
		return err
	}
	ui.PrintField("正在创建", fmt.Sprintf("%s（%d MiB）", swapPath, size/mib))
	if err := create(swapPath, fstabPath, size, system.Output); err != nil {
		return err
	}
	ui.PrintSuccessCard("Swap 已启用",
		ui.CardField{Label: "文件", Value: swapPath},
		ui.CardField{Label: "开机自动启用", Value: fstabPath},
	)
	return nil
}

func askSwapSize(view *ui.UI, prompt string, defaultMiB int64) (int64, error) {
	for {
		raw, err := view.Ask(prompt)
		if err != nil {
			return 0, err
		}
		if ui.IsReturnChoice(raw) {
			return 0, ui.ErrReturnToMenu
		}
		if raw == "" && defaultMiB > 0 {
			return defaultMiB * mib, nil
		}
		size, err := strconv.ParseInt(raw, 10, 64)
		if err == nil && size > 0 && size <= math.MaxInt64/mib {
			return size * mib, nil
		}
		fmt.Println(ui.WarningText("请输入有效的正整数容量（MiB）"))
	}
}

func confirmSwapChange(view *ui.UI, prompt string) error {
	confirmed, err := view.Confirm(prompt)
	if err != nil {
		return err
	}
	if !confirmed {
		return ui.ErrReturnToMenu
	}
	return nil
}

func showSwapTarget(title string) (swapTarget, error) {
	if !system.IsRoot() {
		return swapTarget{}, fmt.Errorf("请使用 sudo 或 root 管理 Swap 文件")
	}
	entries, err := activeSwaps()
	if err != nil {
		return swapTarget{}, err
	}
	target, err := inspectSwap(swapPath, entries, system.Output)
	if err != nil {
		return swapTarget{}, err
	}
	ui.ClearScreen()
	ui.MenuTitle("配置管理", "Swap 管理", title)
	fields := []ui.CardField{
		{Label: "文件", Value: target.path},
		{Label: "文件大小", Value: formatSwapSize(uint64(target.info.Size()) / 1024)},
	}
	if target.snapshot != nil {
		fields = append(fields, ui.CardField{Label: "当前状态", Value: "已启用"}, ui.CardField{
			Label: "已用容量", Value: formatSwapSize(target.snapshot.usedKiB),
		})
	} else {
		fields = append(fields, ui.CardField{Label: "当前状态", Value: "未启用"})
	}
	ui.PrintInfoCard("操作目标", fields...)
	return target, nil
}

func promptDelete(view *ui.UI) error {
	target, err := showSwapTarget("删除 Swap")
	if err != nil {
		return err
	}
	if err := confirmSwapChange(view, "确认停用并删除 /swapfile，同时移除 /etc/fstab 中对应条目？(y/N)："); err != nil {
		return err
	}
	if err := deleteSwap(target, fstabPath, commandRunner(system.Output), activeSwaps); err != nil {
		return err
	}
	ui.PrintSuccessCard("Swap 文件已删除", ui.CardField{Label: "文件", Value: target.path})
	return nil
}

func promptResize(view *ui.UI) error {
	target, err := showSwapTarget("调整 Swap 大小")
	if err != nil {
		return err
	}
	size, err := askSwapSize(view, "请输入新的 Swap 容量（MiB，0/q 返回）：", 0)
	if err != nil {
		return err
	}
	if size == target.info.Size() {
		ui.PrintField("文件大小", "与当前容量相同")
		return nil
	}
	if err := confirmSwapChange(view, fmt.Sprintf("确认将 /swapfile 调整为 %d MiB？(y/N)：", size/mib)); err != nil {
		return err
	}
	ui.PrintField("正在调整", fmt.Sprintf("%s（%d MiB）", target.path, size/mib))
	if err := resizeSwap(target, size, commandRunner(system.Output), activeSwaps); err != nil {
		return err
	}
	ui.PrintSuccessCard("Swap 文件已调整", ui.CardField{Label: "文件大小", Value: fmt.Sprintf("%d MiB", size/mib)})
	return nil
}
