package system

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/config"
	platform "snail_tool/internal/system"
	"snail_tool/internal/system/packagemanager"
	"snail_tool/internal/ui"
)

func Installed() bool { return platform.CommandExists("nginx") }

func Active() bool { return active() }

func systemModeBadge(installed bool) string {
	if !installed {
		return ui.InstallationBadge(false)
	}
	if active() {
		return ui.Badge("运行中", true)
	}
	return ui.Badge("已安装", false)
}

func Summary() (ui.CardField, string, bool) {
	installed := Installed()
	field := ui.CardField{Label: "系统 Nginx", Value: "未安装", Detail: "可安装后管理服务、站点与证书"}
	if installed {
		field.Value = "已安装"
		if active() {
			field.Value = "运行中"
		}
		version, _ := output("nginx", "-v")
		field.Detail = strings.TrimSpace(strings.TrimPrefix(version, "nginx version:"))
		if field.Detail == "" {
			field.Detail = "版本未知"
		}
	}
	return field, systemModeBadge(installed), installed
}

func StatusField() ui.CardField {
	field, _, _ := Summary()
	return field
}

func ModeBadge() string {
	_, badge, _ := Summary()
	return badge
}

func (m manager) configStatus() ui.CardField {
	check := ui.CardField{Label: "配置检查", Value: "正常"}
	if _, err := output("nginx", "-t", "-c", m.main); err != nil {
		check.Value = "检查失败"
		check.Detail = "请在系统 Nginx 的「检查配置」中查看详情"
	}
	return check
}

func formatSystemListeners(listens []common.Listen) ([]string, string) {
	type listenKey struct {
		port  int
		proto string
	}
	var order []listenKey
	seen := map[listenKey]bool{}
	wildcard := map[listenKey]bool{}
	specific := map[listenKey][]string{}
	var wildcardUsed bool
	var specificScope []string
	for _, listen := range listens {
		if listen.Port == 0 {
			continue
		}
		proto := "tcp"
		if listen.UDP {
			proto = "udp"
		}
		key := listenKey{port: listen.Port, proto: proto}
		if !seen[key] {
			seen[key] = true
			order = append(order, key)
		}
		addr := strings.Trim(strings.TrimSpace(listen.Addr), "[]")
		switch addr {
		case "", "0.0.0.0", "::", "*":
			wildcard[key] = true
			wildcardUsed = true
		default:
			if !slices.Contains(specific[key], addr) {
				specific[key] = append(specific[key], addr)
			}
			if !slices.Contains(specificScope, addr) {
				specificScope = append(specificScope, addr)
			}
		}
	}
	slices.SortFunc(order, func(a, b listenKey) int {
		if a.port != b.port {
			return a.port - b.port
		}
		return strings.Compare(a.proto, b.proto)
	})
	var items []string
	for _, key := range order {
		if wildcard[key] {
			items = append(items, fmt.Sprintf("%d/%s", key.port, key.proto))
		}
		addrs := specific[key]
		slices.Sort(addrs)
		for _, addr := range addrs {
			items = append(items, fmt.Sprintf("%s/%s", net.JoinHostPort(addr, strconv.Itoa(key.port)), key.proto))
		}
	}
	slices.Sort(specificScope)
	scope := ""
	switch {
	case wildcardUsed && len(specificScope) > 0:
		scope = "所有接口及 " + strings.Join(specificScope, "、")
	case wildcardUsed:
		scope = "所有接口"
	case len(specificScope) > 0:
		scope = strings.Join(specificScope, "、")
	}
	return items, scope
}

var nginxListenLine = regexp.MustCompile(`(?m)^[ \t]*listen[ \t]+([^;\r\n]+);`)

func parseNginxListeners(dump string) ([]common.Listen, error) {
	cfg, parseErr := config.Parse(dump)
	if parseErr == nil {
		if listens := common.Listeners(cfg); len(listens) > 0 {
			return listens, nil
		}
	}
	matches := nginxListenLine.FindAllStringSubmatch(dump, -1)
	var listens []common.Listen
	for _, match := range matches {
		snippet, err := config.Parse("server { listen " + match[1] + "; }")
		if err != nil {
			continue
		}
		listens = append(listens, common.Listeners(snippet)...)
	}
	if len(listens) == 0 && parseErr != nil {
		return nil, parseErr
	}
	return listens, nil
}

func systemListenFields(m manager) []ui.CardField {
	dump, err := nginxDump(m)
	if err != nil {
		return []ui.CardField{{Label: "监听端口", Value: "检测失败", Detail: "请在系统 Nginx 的「检查配置」中查看详情"}}
	}
	listens, err := parseNginxListeners(dump)
	if err != nil {
		return []ui.CardField{{Label: "监听端口", Value: "检测失败", Detail: "无法解析 nginx -T 输出"}}
	}
	items, scope := formatSystemListeners(listens)
	if len(items) == 0 {
		return []ui.CardField{{Label: "监听端口", Value: "未检测到"}}
	}
	fields := []ui.CardField{{Label: "监听端口", Value: fmt.Sprintf("%d 项", len(items))}}
	for index, item := range items {
		branch := "├─ "
		if index == len(items)-1 {
			branch = "└─ "
		}
		fields = append(fields, ui.CardField{Value: branch + item})
	}
	if scope != "" {
		fields = append(fields, ui.CardField{Label: "监听地址", Value: scope})
	}
	return fields
}

func systemFields(m manager, installed bool) []ui.CardField {
	if !installed {
		return []ui.CardField{
			{Label: "状态", Value: "未安装", Detail: "安装后可管理服务、站点、证书和转发"},
			{Label: "主配置", Value: m.main},
		}
	}
	version, _ := output("nginx", "-v")
	version = strings.TrimSpace(strings.TrimPrefix(version, "nginx version:"))
	if version == "" {
		version = "未知"
	}
	state := "已停止"
	if active() {
		state = "运行中"
	}
	enabled, _ := output("systemctl", "is-enabled", "nginx")
	autostart := "未知"
	switch enabled {
	case "enabled":
		autostart = "已开启"
	case "disabled":
		autostart = "已关闭"
	}
	fields := []ui.CardField{
		{Label: "运行状态", Value: state},
		{Label: "版本", Value: version},
		{Label: "开机自启", Value: autostart},
		m.configStatus(),
		{Label: "主配置", Value: m.main},
	}
	fields = append(fields, systemListenFields(m)...)
	files, err := m.list()
	if err != nil {
		fields = append(fields, ui.CardField{Label: "托管文件", Value: "检测失败", Detail: err.Error()})
		return fields
	}
	main, _ := read(m.main)
	on := 0
	for _, f := range files {
		if !strings.HasSuffix(f.Path, ".off") && strings.Contains(main.Text, m.block(filepath.Base(filepath.Dir(f.Path)))) {
			on++
		}
	}
	fields = append(fields, ui.CardField{Label: "托管文件", Value: fmt.Sprintf("%d 启用", on)})
	return fields
}

func systemMenuGroups(installed bool) []menuGroup {
	if !installed {
		return []menuGroup{{items: []string{"安装"}, hints: []string{"安装 Nginx 与 stream 模块"}}}
	}
	return []menuGroup{
		{
			title: "站点与服务",
			items: []string{"站点与转发", "服务管理"},
			hints: []string{"管理 HTTP 站点和 stream 转发", "启动、停止、重载与开机自启"},
		},
		{
			title: "配置与维护",
			items: []string{"全局配置", "检查配置", "查看日志", "备份与恢复"},
			hints: []string{
				"常用参数、主配置和托管目录",
				"检查配置并重新加载 Nginx",
				"查看站点和 Nginx 服务日志",
				"备份与恢复主配置及托管文件",
			},
		},
	}
}

func (c console) chooseSystemMenu(installed bool) (int, error) {
	return c.chooseSystemMenuWithPage(installed, nil)
}

func (c console) chooseSystemMenuWithPage(installed bool, drawPage func()) (int, error) {
	groups := systemMenuGroups(installed)
	total := 0
	for _, group := range groups {
		total += len(group.items)
	}
	invalid := false
	for {
		if drawPage != nil {
			drawPage()
		}
		for index, group := range groups {
			if index > 0 {
				fmt.Println()
			}
			if group.title != "" {
				ui.MenuSection(group.title)
			}
			for itemIndex, item := range group.items {
				key := strconv.Itoa(sumGroupItems(groups, index) + itemIndex + 1)
				hint := ""
				if itemIndex < len(group.hints) {
					hint = group.hints[itemIndex]
				}
				if hint != "" {
					ui.MenuOptionHint(key, item, hint)
				} else {
					ui.MenuOption(key, item)
				}
			}
		}
		if installed {
			fmt.Println()
			ui.MenuSection("快捷操作")
			ui.MenuShortcutHint("u", "更新", "安装或更新系统 Nginx 与 stream 模块")
		}
		ui.MenuExit("0/q", "返回")
		if invalid {
			ui.InvalidChoice()
			invalid = false
		}
		raw, err := c.v.AskRequired("请选择：")
		if err != nil {
			return 0, err
		}
		if ui.IsReturnChoice(raw) {
			return 0, ui.ErrReturnToMenu
		}
		choice := strings.ToLower(strings.TrimSpace(raw))
		if installed && choice == "u" {
			return -1, nil
		}
		if number, err := strconv.Atoi(choice); err == nil && number >= 1 && number <= total {
			return number - 1, nil
		}
		invalid = true
	}
}

func sumGroupItems(groups []menuGroup, end int) int {
	total := 0
	for i := 0; i < end && i < len(groups); i++ {
		total += len(groups[i].items)
	}
	return total
}

func Run(v *ui.UI) error {
	m, err := detect()
	if err != nil {
		return err
	}
	return systemRun(v, m)
}

func systemRun(v *ui.UI, m manager) error {
	c := console{manager: m, v: v}
	for !v.InputEnded() {
		installed := platform.CommandExists("nginx")
		draw := func() {
			c.page()
			ui.PrintInfoCard("系统 Nginx", systemFields(m, installed)...)
			fmt.Println()
		}
		i, e := c.chooseSystemMenuWithPage(installed, draw)
		if e != nil {
			return e
		}
		ui.RunAction(v, "系统 Nginx 操作未完成", func() error {
			if !installed {
				return c.install()
			}
			if i == -1 {
				return c.install()
			}
			switch i {
			case 0:
				return c.sites()
			case 1:
				return c.service()
			case 2:
				return c.global()
			case 3:
				return c.checkConfig(m)
			case 4:
				return c.logs()
			case 5:
				return c.backups("")
			}
			return nil
		})
	}
	return ui.ErrReturnToMenu
}

func Uninstall(v *ui.UI) error {
	return console{v: v}.uninstallSystem()
}

func (c console) uninstallSystem() error {
	pm, err := packagemanager.Detect(platform.CommandExists)
	if err != nil {
		return err
	}
	var args []string
	switch pm.Name {
	case "apt-get", "apt":
		args = []string{"remove", "-y", "nginx"}
	case "dnf", "yum":
		args = []string{"remove", "-y", "nginx"}
	case "pacman":
		args = []string{"-R", "--noconfirm", "nginx"}
	case "zypper":
		args = []string{"--non-interactive", "remove", "nginx"}
	case "apk":
		args = []string{"del", "nginx"}
	default:
		return fmt.Errorf("不支持自动卸载 %s 上的 nginx", pm.Name)
	}
	c.page("卸载 系统 Nginx")
	ui.PrintInfoCard("卸载信息",
		ui.CardField{Label: "软件包", Value: "nginx"},
		ui.CardField{Label: "包管理器", Value: pm.Name},
		ui.CardField{Label: "服务状态", Value: stateText()},
		ui.CardField{Label: "保留内容", Value: "/etc/nginx 配置、统一证书库、acme.sh、stream 模块和容器数据"},
	)
	fmt.Println()
	if err := c.confirm("停止 nginx.service 并使用 " + pm.Name + " 卸载 nginx 软件包？站点配置、证书、acme.sh、stream 模块和容器数据不会自动删除"); err != nil {
		return err
	}
	if active() && platform.CommandExists("systemctl") {
		if err := platform.Run("systemctl", "stop", "nginx"); err != nil {
			return err
		}
	}
	if err := platform.Run(pm.Name, args...); err != nil {
		return fmt.Errorf("%s 卸载 nginx 失败：%w", pm.Name, err)
	}
	fmt.Println("系统 Nginx 已卸载；/etc/nginx/ 等配置、证书和依赖项请按需手动清理")
	return nil
}

func (c console) install() error {
	pm, e := packagemanager.Detect(platform.CommandExists)
	if e != nil {
		return e
	}
	stream := "nginx-mod-stream"
	switch pm.Name {
	case "apt", "apt-get":
		stream = "libnginx-mod-stream"
	case "pacman":
		stream = "nginx"
	}
	packages := []string{"nginx", stream}
	labels := []string{"Nginx", "stream 模块（按发行版提供）"}
	for !c.v.InputEnded() {
		installed, detectErr := packagemanager.Installed(pm, packagemanager.QueryOutput)
		groups := []menuGroup{
			{
				title: "安装项目",
				items: labels,
				hints: []string{"Nginx 主程序软件包", "提供 TCP / UDP stream 支持"},
			},
		}
		draw := func() {
			c.page("安装 / 更新")
			if detectErr != nil {
				ui.PrintWarningCard("安装状态检测失败", ui.CardField{Label: "原因", Value: detectErr.Error()})
			} else {
				var fields []ui.CardField
				for index, label := range labels {
					status := "未安装"
					if installed[packages[index]] {
						status = "已安装"
					}
					fields = append(fields, ui.CardField{Label: label, Value: status, Detail: "软件包 " + packages[index]})
				}
				ui.PrintInfoCard("安装状态", fields...)
			}
			fmt.Println()
		}
		i, e := c.pickGroupsPage(groups, draw)
		if e != nil {
			return e
		}
		ui.RunAction(c.v, "安装 / 更新失败，已返回安装菜单", func() error {
			if e := c.confirm("使用 " + pm.Name + " 安装或更新 " + packages[i] + "，可能启动或重启服务？"); e != nil {
				return e
			}
			return pm.Install(platform.Run, []string{packages[i]})
		})
	}
	return ui.ErrReturnToMenu
}

func serviceMenuGroups() []menuGroup {
	return []menuGroup{
		{
			title: "服务控制",
			items: []string{"查看状态", "启动", "停止", "重启", "重载"},
			hints: []string{
				"查看 systemctl 服务状态",
				"启动 nginx.service",
				"停止 nginx.service",
				"重启 nginx.service",
				"重新加载 Nginx 配置",
			},
		},
		{
			title: "开机自启",
			items: []string{"开启自启", "关闭自启"},
			hints: []string{"设置开机自动启动", "取消开机自动启动"},
		},
	}
}

func (c console) service() error {
	verbs := []string{"status", "start", "stop", "restart", "reload", "enable", "disable"}
	for !c.v.InputEnded() {
		nginxExists := platform.CommandExists("nginx")
		statusFields := []ui.CardField{
			{Label: "运行状态", Value: stateText()},
			{Label: "开机自启", Value: autostartText()},
			{Label: "版本", Value: versionText()},
			{Label: "主配置", Value: c.main},
		}
		draw := func() {
			c.page("服务管理")
			if nginxExists {
				ui.PrintInfoCard("服务状态", statusFields...)
			} else {
				ui.PrintInfoCard("服务状态",
					ui.CardField{Label: "状态", Value: "未安装"},
					ui.CardField{Label: "主配置", Value: c.main},
				)
			}
			fmt.Println()
		}
		i, e := c.pickGroupsPage(serviceMenuGroups(), draw)
		if e != nil {
			return e
		}
		if i == 0 {
			if err := c.serviceStatus(); err != nil {
				ui.RunAction(c.v, "查看服务状态失败，已返回服务管理", func() error { return err })
				continue
			}
			c.v.PauseWithPrompt("按回车返回服务管理…")
			continue
		}
		ui.RunAction(c.v, "服务操作失败，已返回服务管理", func() error {
			if e := c.confirm("执行 systemctl " + verbs[i] + " nginx？"); e != nil {
				return e
			}
			if i == 1 || i == 3 || i == 4 {
				if e := c.check(); e != nil {
					return e
				}
			}
			if i == 4 {
				return reload()
			}
			return platform.Run("systemctl", "--no-pager", verbs[i], "nginx")
		})
	}
	return ui.ErrReturnToMenu
}

func (c console) serviceStatus() error {
	c.page("服务管理", "查看状态")
	ui.PrintInfoCard("服务状态",
		ui.CardField{Label: "运行状态", Value: stateText()},
		ui.CardField{Label: "开机自启", Value: autostartText()},
		ui.CardField{Label: "版本", Value: versionText()},
		ui.CardField{Label: "服务单元", Value: "nginx.service"},
		ui.CardField{Label: "主配置", Value: c.main},
	)
	fmt.Println()
	ui.MenuSection("systemctl status nginx")
	err := platform.Run("systemctl", "--no-pager", "status", "nginx")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 3 {
		return nil
	}
	return err
}

func (c console) checkConfig(m manager) error {
	c.page("检查配置")
	ui.PrintInfoCard("配置检查",
		ui.CardField{Label: "主配置", Value: m.main},
		ui.CardField{Label: "运行状态", Value: stateText()},
		ui.CardField{Label: "开机自启", Value: autostartText()},
	)
	fmt.Println()
	if e := m.check(); e != nil {
		return e
	}
	if e := c.confirm("重新加载 nginx.service？"); e != nil {
		return e
	}
	return reload()
}

func (c console) save(batch []change) error {
	if len(batch) == 0 {
		fmt.Println("配置无变化")
		return nil
	}
	usesFallback := false
	for _, x := range batch {
		if x.After.Path == c.fallbackPath() && x.After.Exists && x.After.Text == fallbackConfig {
			usesFallback = true
			break
		}
	}
	var disable []defaultConfigOp
	if usesFallback {
		ops, err := c.defaultConfigDisableOps()
		if err != nil {
			return err
		}
		disable = ops
	}
	for _, x := range batch {
		if x.After.Path == c.fallbackPath() && !x.Before.Exists && x.After.Text == fallbackConfig {
			fmt.Println("将创建默认兜底配置，监听 IPv4 / IPv6 的 80 和 443 端口。")
		}
		action := "修改配置"
		if !x.After.Exists {
			action = "删除配置"
		} else if !x.Before.Exists {
			action = "新增配置"
		}
		fmt.Println()
		field := ui.CardField{Label: "文件", Value: x.Before.Path}
		switch action {
		case "新增配置":
			ui.PrintSuccessCard(action, field)
		case "删除配置":
			ui.PrintDangerCard(action, field)
		default:
			ui.PrintUpdateCard(action, field)
		}
		fmt.Println()
		if !x.After.Exists {
			continue
		}
		if !x.Before.Exists {
			fmt.Print(x.After.Text)
			continue
		}
		cmd := exec.Command("diff", "-u", "--", x.Before.Path, "-")
		cmd.Stdin = strings.NewReader(x.After.Text)
		out, err := cmd.Output()
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			fmt.Print(string(out))
		} else if err != nil {
			fmt.Printf("原配置\n%s\n新配置\n%s\n", x.Before.Text, x.After.Text)
		}
	}
	if len(disable) > 0 {
		fields := make([]ui.CardField, 0, len(disable))
		for _, op := range disable {
			fields = append(fields, ui.CardField{Label: "停用配置", Value: op.Path, Detail: op.detail()})
		}
		fmt.Println()
		ui.PrintInfoCard("检测到默认监听冲突", fields...)
		fmt.Println()
	}
	prompt := "备份、保存并检查配置，运行中的 nginx.service 将重载，确认？"
	if len(disable) > 0 {
		prompt = "停用以上默认配置，并备份、保存新配置、检查重载 nginx.service，确认？"
	}
	if err := c.confirm(prompt); err != nil {
		return err
	}
	// After confirmation let the transaction finish, including any rollback.
	stop := c.v.WatchInterrupt()
	err := c.applyWithDisabled(batch, disable)
	stop()
	if err != nil {
		if c.v.InputEnded() {
			// RunAction suppresses ordinary errors while unwinding the menus.
			fmt.Fprintln(os.Stderr, err)
		}
		return err
	}
	for _, op := range disable {
		fmt.Println(op.doneMessage())
	}
	fmt.Println("已保存配置")
	return nil
}

func (c console) edit(files []file) error {
	var batch []change
	for _, f := range files {
		text, err := common.EditDraft(f.Path, f.Text)
		if err != nil {
			return err
		}
		if text != f.Text {
			batch = append(batch, f.set(text))
		}
	}
	return c.save(batch)
}
