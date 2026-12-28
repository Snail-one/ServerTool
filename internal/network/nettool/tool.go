package nettool

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"snail_tool/internal/input"
	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/system/packagemanager"
	"snail_tool/internal/ui"
)

var (
	commandExists = system.CommandExists
	programOutput = system.Output
	packageRun    = system.Run
	captureRun    = system.Run
	isRoot        = system.IsRoot
	interfaces    = networkInterfaces
	capturesDir   = filepath.Join(storage.DataDir, "captures")
)

type CaptureOptions struct {
	Interface string
	Filter    string
	Count     int
	Output    string
}

type Tool struct {
	Label             string
	Binary            string
	Description       string
	PermissionHint    string
	DefaultPackage    string
	PackagesByManager map[string][]string
	VersionArgs       []string
	FilterHint        string
	OutputExt         string
	AllowAny          bool
	ValidateFilter    func(string) error
	BuildCaptureArgs  func(CaptureOptions) ([]string, error)
}

func (tool Tool) packagesFor(managerName string) []string {
	if names := tool.PackagesByManager[managerName]; len(names) > 0 {
		return append([]string{}, names...)
	}
	if tool.DefaultPackage != "" {
		return []string{tool.DefaultPackage}
	}
	return nil
}

func (tool Tool) permissionHint() string {
	if strings.TrimSpace(tool.PermissionHint) != "" {
		return tool.PermissionHint
	}
	return "抓包需要 root 权限"
}

func (tool Tool) captureHint() string {
	if strings.TrimSpace(tool.FilterHint) != "" {
		return "选择接口、过滤表达式、" + tool.FilterHint
	}
	return "选择接口和过滤表达式"
}

type Status struct {
	Installed  bool
	Path       string
	Version    string
	Manager    string
	Packages   []string
	ManagerErr error
}

func inspect(tool Tool) Status {
	status := Status{Installed: commandExists(tool.Binary)}
	if status.Installed {
		status.Path = binaryPath(tool.Binary)
		if output, err := programOutput(tool.Binary, tool.VersionArgs...); err == nil {
			status.Version = firstLine(output)
		}
		if status.Version == "" {
			status.Version = "读取失败"
		}
	}
	if manager, err := packagemanager.Detect(commandExists); err == nil {
		status.Manager = manager.Name
		status.Packages = tool.packagesFor(manager.Name)
	} else {
		status.ManagerErr = err
		status.Packages = tool.packagesFor("")
	}
	return status
}

func binaryPath(binary string) string {
	if path, err := exec.LookPath(binary); err == nil {
		return path
	}
	return binary
}

func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

func Badge(tool Tool) string {
	return ui.InstallationBadge(commandExists(tool.Binary))
}

func Run(view *ui.UI, tool Tool) error {
	status := inspect(tool)
	invalid := false
	for !view.InputEnded() {
		draw(tool, status)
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
		switch strings.ToLower(strings.TrimSpace(choice)) {
		case "1":
			if status.Installed {
				ui.RunAction(view, tool.Label+" 抓包失败，已返回 "+tool.Label, func() error {
					return capture(view, tool)
				})
			} else {
				ui.RunAction(view, "安装 "+tool.Label+" 失败，已返回 "+tool.Label, func() error {
					return install(view, tool)
				})
			}
			status = inspect(tool)
		case "r":
			status = inspect(tool)
		default:
			invalid = true
		}
	}
	return ui.ErrReturnToMenu
}

func draw(tool Tool, status Status) {
	ui.StartPage("网络管理", tool.Label)
	state := "未安装"
	if status.Installed {
		state = "已安装"
	}
	fields := []ui.CardField{{Label: "状态", Value: state}}
	if status.Installed {
		fields = append(fields,
			ui.CardField{Label: "程序", Value: status.Path},
			ui.CardField{Label: "版本", Value: status.Version},
		)
	}
	packageValue := strings.Join(status.Packages, "、")
	if packageValue == "" {
		packageValue = "未识别"
	}
	packageDetail := status.Manager
	if packageDetail == "" && status.ManagerErr != nil {
		packageDetail = status.ManagerErr.Error()
	}
	fields = append(fields,
		ui.CardField{Label: "软件包", Value: packageValue, Detail: packageDetail},
		ui.CardField{Label: "权限", Value: tool.permissionHint()},
		ui.CardField{Label: "用途", Value: tool.Description},
	)
	ui.PrintInfoCard(tool.Label, fields...)
	fmt.Println()
	ui.MenuSection("工具操作")
	if status.Installed {
		ui.MenuOptionHint("1", "开始抓包", tool.captureHint())
	} else {
		ui.MenuOptionHint("1", "安装 "+tool.Label, "使用系统软件源安装 "+packageValue)
	}
	fmt.Println()
	ui.MenuSection("快捷操作")
	refreshHint := "重新检测 " + tool.Label + " 是否已安装"
	if status.Installed {
		refreshHint = "重新读取程序路径和版本"
	}
	ui.MenuShortcutHint("r", "刷新状态", refreshHint)
	ui.MenuExit("0/q", "返回网络管理")
}

func install(view *ui.UI, tool Tool) error {
	if !isRoot() {
		return fmt.Errorf("安装 %s 需要 root 权限，请使用 sudo 运行本工具", tool.Label)
	}
	manager, err := packagemanager.Detect(commandExists)
	if err != nil {
		return err
	}
	packages := tool.packagesFor(manager.Name)
	if len(packages) == 0 {
		return fmt.Errorf("没有为 %s 配置 %s 软件包", tool.Label, manager.Name)
	}
	confirmed, err := view.Confirm(fmt.Sprintf("使用 %s 安装 %s？(y/N)：", manager.Name, strings.Join(packages, "、")))
	if err != nil {
		return err
	}
	if !confirmed {
		fmt.Println("已取消安装")
		return ui.ErrReturnToMenu
	}
	if err := manager.Install(packageRun, packages); err != nil {
		return err
	}
	if !commandExists(tool.Binary) {
		return fmt.Errorf("安装完成后仍未找到 %s，请检查软件包和 PATH", tool.Binary)
	}
	ui.PrintSuccessCard(tool.Label+" 已安装",
		ui.CardField{Label: "包管理器", Value: manager.Name},
		ui.CardField{Label: "软件包", Value: strings.Join(packages, "、")},
		ui.CardField{Label: "程序", Value: binaryPath(tool.Binary)},
	)
	return nil
}

func capture(view *ui.UI, tool Tool) error {
	if !isRoot() {
		return fmt.Errorf("抓包需要 root 权限，请使用 sudo 运行本工具")
	}
	found, err := interfaces()
	if err != nil {
		return fmt.Errorf("读取网络接口失败：%w", err)
	}
	options := captureInterfaceOptions(tool, found)
	if len(options) == 0 {
		return fmt.Errorf("未找到可用的网络接口")
	}
	iface, err := askInterface(view, tool, options)
	if err != nil {
		return err
	}
	filter, err := askFilter(view, tool)
	if err != nil {
		return err
	}
	count, err := askCount(view)
	if err != nil {
		return err
	}
	output, err := askOutput(view, tool)
	if err != nil {
		return err
	}
	optionsValue := CaptureOptions{Interface: iface, Filter: filter, Count: count, Output: output}
	args, err := tool.BuildCaptureArgs(optionsValue)
	if err != nil {
		return err
	}

	preview := []ui.CardField{
		{Label: "命令", Value: commandPreview(tool.Binary, args)},
		{Label: "接口", Value: iface},
		{Label: "过滤表达式", Value: displayValue(filter, "无")},
		{Label: "抓包数量", Value: countLabel(count)},
		{Label: "输出文件", Value: displayValue(output, "不保存")},
	}
	ui.PrintInfoCard("抓包设置", preview...)
	fmt.Println()
	confirmed, err := view.Confirm("开始抓包？(y/N)：")
	if err != nil {
		return err
	}
	if !confirmed {
		return ui.ErrCancelAction
	}
	if output != "" {
		if err := storage.EnsurePrivateDir(capturesDir); err != nil {
			return err
		}
		if _, err := os.Lstat(output); err == nil {
			return fmt.Errorf("输出文件已存在：%s", output)
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	fmt.Println()
	if err := captureRun(tool.Binary, args...); err != nil {
		if system.IsInterrupted(err) {
			fmt.Println()
			fmt.Println("抓包已停止")
			if output != "" {
				ui.PrintInfoCard("抓包文件", ui.CardField{Label: "文件", Value: output})
			}
			return nil
		}
		return err
	}
	fmt.Println()
	if output != "" {
		ui.PrintSuccessCard(tool.Label+" 抓包已保存", ui.CardField{Label: "文件", Value: output})
	} else {
		fmt.Println(tool.Label + " 抓包已结束")
	}
	return nil
}

const interfacePageSize = 5

func askInterface(view *ui.UI, tool Tool, options []interfaceOption) (string, error) {
	defaultValue := options[0].Name
	pageCount := (len(options) + interfacePageSize - 1) / interfacePageSize
	page := 0
	invalid := false
	for {
		drawInterfacePage(tool, options, page, pageCount, invalid)
		invalid = false
		raw, err := view.Ask("请选择接口（序号或名称，默认 " + defaultValue + "，0/q 返回）：")
		if err != nil {
			return "", err
		}
		if ui.IsReturnChoice(raw) {
			return "", ui.ErrReturnToMenu
		}
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return defaultValue, nil
		}
		switch strings.ToLower(raw) {
		case "n":
			if page+1 < pageCount {
				page++
				continue
			}
			invalid = true
			continue
		case "p":
			if page > 0 {
				page--
				continue
			}
			invalid = true
			continue
		}
		start := page * interfacePageSize
		end := min(start+interfacePageSize, len(options))
		if number, err := strconv.Atoi(raw); err == nil {
			if number >= 1 && number <= end-start {
				return options[start+number-1].Name, nil
			}
		}
		for _, option := range options {
			if raw == option.Name {
				return option.Name, nil
			}
		}
		invalid = true
	}
}

func drawInterfacePage(tool Tool, options []interfaceOption, page, pageCount int, invalid bool) {
	ui.ClearScreen()
	ui.MenuTitle("网络管理", tool.Label, "开始抓包")
	title := fmt.Sprintf("可用接口（共 %d 个）", len(options))
	if pageCount > 1 {
		title = fmt.Sprintf("可用接口（第 %d/%d 页，共 %d 个）", page+1, pageCount, len(options))
	}
	ui.MenuSection(title)
	start := page * interfacePageSize
	end := min(start+interfacePageSize, len(options))
	for index := start; index < end; index++ {
		option := options[index]
		ui.MenuOptionHint(strconv.Itoa(index-start+1), option.Name, "")
		if option.Any {
			fmt.Println("      " + ui.MutedText("全部网络接口（默认）"))
		} else {
			printInterfaceAddress("IPv4", option.IPv4)
			printInterfaceAddress("IPv6", option.IPv6)
		}
		if index+1 < end {
			fmt.Println()
		}
	}
	if pageCount > 1 {
		fmt.Println()
		ui.MenuSection("快捷操作")
		if page+1 < pageCount {
			ui.MenuShortcutHint("n", "下一页", "查看下一页接口")
		}
		if page > 0 {
			ui.MenuShortcutHint("p", "上一页", "返回上一页接口")
		}
	}
	fmt.Println()
	if invalid {
		ui.InvalidChoice()
	}
}

func printInterfaceAddress(label string, addresses []string) {
	value := strings.Join(addresses, "、")
	if value == "" {
		value = ui.MutedText("无")
	}
	fmt.Println("      " + ui.MutedText(label+"：") + value)
}

func askFilter(view *ui.UI, tool Tool) (string, error) {
	hint := tool.FilterHint
	if hint == "" {
		hint = "例如 tcp port 80"
	}
	for {
		raw, err := view.Ask("过滤表达式（" + hint + "，留空不过滤，0/q 返回）：")
		if err != nil {
			return "", err
		}
		if ui.IsReturnChoice(raw) {
			return "", ui.ErrReturnToMenu
		}
		filter := strings.TrimSpace(raw)
		if tool.ValidateFilter != nil && filter != "" {
			if err := tool.ValidateFilter(filter); err != nil {
				fmt.Println(ui.WarningText(err.Error()))
				continue
			}
		}
		return filter, nil
	}
}

func askCount(view *ui.UI) (int, error) {
	for {
		raw, err := view.Ask("抓包数量（正整数，留空不限，0/q 返回）：")
		if err != nil {
			return 0, err
		}
		if ui.IsReturnChoice(raw) {
			return 0, ui.ErrReturnToMenu
		}
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return 0, nil
		}
		count, err := input.Number(raw, 1, 1000000)
		if err != nil {
			fmt.Println(ui.WarningText("抓包数量必须是 1-1000000 的正整数"))
			continue
		}
		return count, nil
	}
}

func askOutput(view *ui.UI, tool Tool) (string, error) {
	for {
		raw, err := view.Ask("输出文件（保存到 " + capturesDir + "，留空不保存，0/q 返回）：")
		if err != nil {
			return "", err
		}
		if ui.IsReturnChoice(raw) {
			return "", ui.ErrReturnToMenu
		}
		name := strings.TrimSpace(raw)
		if name == "" {
			return "", nil
		}
		if name == "." || name == ".." || filepath.Base(name) != name || strings.ContainsAny(name, `/\`) {
			fmt.Println(ui.WarningText("只能填写文件名，不能包含目录或路径分隔符"))
			continue
		}
		if tool.OutputExt != "" && filepath.Ext(name) == "" {
			name += tool.OutputExt
		}
		path := filepath.Join(capturesDir, name)
		if _, err := os.Lstat(path); err == nil {
			fmt.Println(ui.WarningText("文件已存在：" + path))
			continue
		} else if !os.IsNotExist(err) {
			return "", err
		}
		return path, nil
	}
}

func displayValue(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func countLabel(count int) string {
	if count <= 0 {
		return "不限"
	}
	return strconv.Itoa(count)
}

func commandPreview(binary string, args []string) string {
	parts := []string{binary}
	for _, arg := range args {
		if arg == "" || strings.ContainsAny(arg, " \t\"'\\") {
			parts = append(parts, strconv.Quote(arg))
		} else {
			parts = append(parts, arg)
		}
	}
	return strings.Join(parts, " ")
}

type networkInterface struct {
	Name string
	IPv4 []string
	IPv6 []string
}

type interfaceOption struct {
	Name string
	Any  bool
	IPv4 []string
	IPv6 []string
}

func captureInterfaceOptions(tool Tool, found []networkInterface) []interfaceOption {
	ordered := append([]networkInterface(nil), found...)
	sort.SliceStable(ordered, func(i, j int) bool {
		iDocker := isDockerInterface(ordered[i].Name)
		jDocker := isDockerInterface(ordered[j].Name)
		if iDocker != jDocker {
			return !iDocker
		}
		return ordered[i].Name < ordered[j].Name
	})
	options := make([]interfaceOption, 0, len(ordered)+1)
	if tool.AllowAny {
		options = append(options, interfaceOption{Name: "any", Any: true})
	}
	for _, iface := range ordered {
		if iface.Name == "" {
			continue
		}
		options = append(options, interfaceOption{Name: iface.Name, IPv4: iface.IPv4, IPv6: iface.IPv6})
	}
	return options
}

func isDockerInterface(name string) bool {
	return strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "br-") || strings.HasPrefix(name, "veth")
}

func networkInterfaces() ([]networkInterface, error) {
	list, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	result := make([]networkInterface, 0, len(list))
	for _, iface := range list {
		if iface.Name == "" {
			continue
		}
		info := networkInterface{Name: iface.Name}
		if addresses, err := iface.Addrs(); err == nil {
			for _, address := range addresses {
				text := strings.TrimSpace(address.String())
				if text == "" {
					continue
				}
				if strings.Contains(text, ":") {
					info.IPv6 = append(info.IPv6, text)
				} else {
					info.IPv4 = append(info.IPv4, text)
				}
			}
		}
		sort.Strings(info.IPv4)
		sort.Strings(info.IPv6)
		result = append(result, info)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result, nil
}
