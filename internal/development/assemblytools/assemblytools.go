package assemblytools

import (
	"fmt"
	"strconv"
	"strings"

	"snail_tool/internal/system"
	"snail_tool/internal/system/packagemanager"
	"snail_tool/internal/ui"
)

var (
	commandExists = system.CommandExists
	commandRun    = system.Run
	commandOutput = packagemanager.QueryOutput
	isRoot        = system.IsRoot
)

type toolSpec struct {
	id, label, description, commands string
}

var hostTools = []toolSpec{
	{id: "nasm", label: "NASM", description: "x86/x86-64 汇编器（Intel 语法）", commands: "nasm"},
	{id: "binutils", label: "GNU Binutils", description: "GAS 汇编器、链接器、反汇编及 ELF 分析工具", commands: "as / ld / objdump / readelf / nm / objcopy"},
	{id: "gdb", label: "GDB", description: "单步调试、寄存器及内存查看", commands: "gdb"},
}

var crossTools = []toolSpec{
	{id: "cross-arm", label: "ARM", description: "arm-linux-gnueabihf 交叉汇编工具链", commands: "arm-linux-gnueabihf-as / ld / objdump"},
	{id: "cross-aarch64", label: "AArch64", description: "aarch64-linux-gnu 交叉汇编工具链", commands: "aarch64-linux-gnu-as / ld / objdump"},
	{id: "cross-riscv64", label: "RISC-V", description: "riscv64-linux-gnu 交叉汇编工具链", commands: "riscv64-linux-gnu-as / ld / objdump"},
}

var qemuTool = toolSpec{id: "qemu", label: "QEMU 用户态模拟", description: "跨架构 Linux 程序运行（可选）", commands: "qemu-<架构>"}

type Inventory struct {
	manager   packagemanager.Manager
	installed map[string]bool
	err       error
}

func NewInventory() *Inventory {
	manager, err := packagemanager.Detect(commandExists)
	inventory := &Inventory{manager: manager, err: err}
	if err == nil {
		_ = inventory.Refresh()
	}
	return inventory
}

func (inventory *Inventory) Refresh() error {
	if inventory.manager.Name == "" {
		return inventory.err
	}
	installed, err := packagemanager.Installed(inventory.manager, commandOutput)
	if err != nil {
		inventory.installed = nil
		inventory.err = err
		return err
	}
	inventory.installed = installed
	inventory.err = nil
	return nil
}

func packagesFor(id, manager string) []string {
	switch id {
	case "nasm":
		return []string{"nasm"}
	case "binutils":
		return []string{"binutils"}
	case "gdb":
		return []string{"gdb"}
	case "qemu":
		switch manager {
		case "zypper":
			return []string{"qemu-linux-user"}
		case "apk":
			return []string{"qemu"}
		default:
			return []string{"qemu-user"}
		}
	case "cross-arm":
		switch manager {
		case "dnf", "yum":
			return []string{"binutils-arm-linux-gnu"}
		case "pacman":
			return []string{"arm-linux-gnueabihf-binutils"}
		case "zypper":
			return []string{"cross-arm-binutils"}
		default:
			return []string{"binutils-arm-linux-gnueabihf"}
		}
	case "cross-aarch64":
		switch manager {
		case "pacman":
			return []string{"aarch64-linux-gnu-binutils"}
		case "zypper":
			return []string{"cross-aarch64-binutils"}
		default:
			return []string{"binutils-aarch64-linux-gnu"}
		}
	case "cross-riscv64":
		switch manager {
		case "pacman":
			return []string{"riscv64-linux-gnu-binutils"}
		case "zypper":
			return []string{"cross-riscv64-binutils"}
		default:
			return []string{"binutils-riscv64-linux-gnu"}
		}
	default:
		return nil
	}
}

func (inventory *Inventory) installedAll(packages []string) bool {
	if inventory.err != nil || len(packages) == 0 {
		return false
	}
	for _, name := range packages {
		if !inventory.installed[name] {
			return false
		}
	}
	return true
}

func (inventory *Inventory) toolInstalled(spec toolSpec) bool {
	return inventory.installedAll(packagesFor(spec.id, inventory.manager.Name))
}

func (inventory *Inventory) Badge(spec toolSpec) string {
	if inventory.err != nil {
		return ui.SoftwareBadge("检测失败", false)
	}
	return ui.InstallationBadge(inventory.toolInstalled(spec))
}

func (inventory *Inventory) CrossBadge() string {
	if inventory.err != nil {
		return ui.SoftwareBadge("检测失败", false)
	}
	installed := 0
	for _, spec := range crossTools {
		if inventory.toolInstalled(spec) {
			installed++
		}
	}
	switch installed {
	case 0:
		return ui.InstallationBadge(false)
	case len(crossTools):
		return ui.InstallationBadge(true)
	default:
		return ui.SoftwareBadge(fmt.Sprintf("已安装 %d/%d", installed, len(crossTools)), true)
	}
}

func (inventory *Inventory) SummaryBadge() string {
	if inventory.err != nil {
		return ui.SoftwareBadge("检测失败", false)
	}
	any, all := false, true
	for _, spec := range hostTools {
		if inventory.toolInstalled(spec) {
			any = true
		} else {
			all = false
		}
	}
	for _, spec := range crossTools {
		if inventory.toolInstalled(spec) {
			any = true
		} else {
			all = false
		}
	}
	if inventory.toolInstalled(qemuTool) {
		any = true
	} else {
		all = false
	}
	switch {
	case !any:
		return ui.InstallationBadge(false)
	case all:
		return ui.InstallationBadge(true)
	default:
		return ui.SoftwareBadge("部分安装", false)
	}
}

func Run(view *ui.UI) error {
	return RunInventory(view, NewInventory())
}

func RunInventory(view *ui.UI, inventory *Inventory) error {
	invalid := false
	for !view.InputEnded() {
		drawMain(inventory)
		if invalid {
			ui.InvalidChoice()
			invalid = false
		}
		choice, err := view.AskRequired("请选择：")
		if err != nil {
			return err
		}
		if ui.IsReturnChoice(choice) {
			return ui.ErrReturnToMenu
		}
		switch strings.TrimSpace(choice) {
		case "1":
			runToolAction(view, inventory, hostTools[0])
		case "2":
			runToolAction(view, inventory, hostTools[1])
		case "3":
			runToolAction(view, inventory, hostTools[2])
		case "4":
			ui.RunAction(view, "交叉汇编工具链操作失败，已返回汇编开发工具", func() error {
				return runCrossMenu(view, inventory)
			})
		case "5":
			runToolAction(view, inventory, qemuTool)
		default:
			invalid = true
		}
	}
	return ui.ErrReturnToMenu
}

func drawMain(inventory *Inventory) {
	ui.StartPage("开发环境", "汇编开发工具")
	manager := inventory.manager.Name
	if manager == "" {
		manager = "未识别"
	}
	ui.PrintInfoCard("汇编环境",
		ui.CardField{Label: "包管理器", Value: manager},
		ui.CardField{Label: "说明", Value: "仅安装系统汇编、链接、调试和模拟工具；不写入配置文件"},
	)
	fmt.Println()
	ui.MenuSection("工具列表")
	ui.MenuOptionStatusHint("1", "NASM", inventory.Badge(hostTools[0]), "x86/x86-64 汇编器（Intel 语法）")
	ui.MenuOptionStatusHint("2", "GNU Binutils", inventory.Badge(hostTools[1]), "GAS 汇编器、链接器、反汇编及 ELF 分析工具")
	ui.MenuOptionStatusHint("3", "GDB", inventory.Badge(hostTools[2]), "单步调试、寄存器及内存查看")
	ui.MenuOptionStatusHint("4", "交叉汇编工具链", inventory.CrossBadge(), "ARM / AArch64 / RISC-V（可选）")
	ui.MenuOptionStatusHint("5", qemuTool.label, inventory.Badge(qemuTool), qemuTool.description)
	ui.MenuExit("0/q", "返回开发环境")
}

func runCrossMenu(view *ui.UI, inventory *Inventory) error {
	invalid := false
	for !view.InputEnded() {
		ui.StartPage("开发环境", "汇编开发工具", "交叉汇编工具链")
		manager := inventory.manager.Name
		if manager == "" {
			manager = "未识别"
		}
		ui.PrintInfoCard("交叉汇编工具链",
			ui.CardField{Label: "包管理器", Value: manager},
			ui.CardField{Label: "说明", Value: "按目标架构安装交叉 binutils（as / ld / objdump 等）"},
		)
		fmt.Println()
		ui.MenuSection("目标架构")
		for index, spec := range crossTools {
			ui.MenuOptionStatusHint(strconv.Itoa(index+1), spec.label, inventory.Badge(spec), spec.description)
		}
		ui.MenuExit("0/q", "返回汇编开发工具")
		if invalid {
			ui.InvalidChoice()
			invalid = false
		}
		choice, err := view.AskRequired("请选择：")
		if err != nil {
			return err
		}
		if ui.IsReturnChoice(choice) {
			return ui.ErrReturnToMenu
		}
		index, err := strconv.Atoi(strings.TrimSpace(choice))
		if err != nil || index < 1 || index > len(crossTools) {
			invalid = true
			continue
		}
		runToolAction(view, inventory, crossTools[index-1])
	}
	return ui.ErrReturnToMenu
}

func runToolAction(view *ui.UI, inventory *Inventory, spec toolSpec) {
	ui.RunAction(view, spec.label+" 操作失败，已返回汇编开发工具", func() error {
		return runTool(view, inventory, spec)
	})
}

func runTool(view *ui.UI, inventory *Inventory, spec toolSpec) error {
	ui.StartPage("开发环境", "汇编开发工具", spec.label)
	if inventory.err != nil {
		ui.PrintInfoCard(spec.label,
			ui.CardField{Label: "状态", Value: "检测失败", Detail: inventory.err.Error()},
		)
		return inventory.err
	}
	packages := packagesFor(spec.id, inventory.manager.Name)
	installed := inventory.toolInstalled(spec)
	status := "未安装"
	if installed {
		status = "已安装"
	}
	ui.PrintInfoCard(spec.label,
		ui.CardField{Label: "状态", Value: status},
		ui.CardField{Label: "说明", Value: spec.description},
		ui.CardField{Label: "命令", Value: spec.commands},
		ui.CardField{Label: "软件包", Value: strings.Join(packages, "、"), Detail: inventory.manager.Name},
	)
	fmt.Println()
	if installed {
		fmt.Println(spec.label + " 已安装，无需操作")
		return nil
	}
	if !isRoot() {
		return fmt.Errorf("安装 %s 需要 root 权限，请使用 sudo 运行本工具", spec.label)
	}
	confirmed, err := view.Confirm(fmt.Sprintf("使用 %s 安装 %s？(y/N)：", inventory.manager.Name, strings.Join(packages, "、")))
	if err != nil {
		return err
	}
	if !confirmed {
		fmt.Println("已取消安装")
		return ui.ErrReturnToMenu
	}
	if err := inventory.manager.Install(commandRun, packages); err != nil {
		return err
	}
	if err := inventory.Refresh(); err != nil {
		return fmt.Errorf("安装完成，但检测失败: %w", err)
	}
	if !inventory.toolInstalled(spec) {
		return fmt.Errorf("安装完成后仍未检测到 %s（%s）", spec.label, strings.Join(packages, "、"))
	}
	ui.PrintSuccessCard(spec.label+" 安装完成",
		ui.CardField{Label: "包管理器", Value: inventory.manager.Name},
		ui.CardField{Label: "软件包", Value: strings.Join(packages, "、")},
		ui.CardField{Label: "命令", Value: spec.commands},
	)
	return nil
}
