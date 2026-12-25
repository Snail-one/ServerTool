package nginx

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/system/packagemanager"
	"snail_tool/internal/ui"
)

type console struct {
	manager
	v *ui.UI
}
type form struct {
	v   *ui.UI
	err error
}

func (f *form) ask(label, def string) string {
	if f.err != nil {
		return def
	}
	if def != "" {
		label += " [" + def + "]"
	}
	s, e := f.v.Ask(label + "：")
	if e != nil {
		f.err = e
		return def
	}
	if ui.IsReturnChoice(s) {
		f.err = ui.ErrReturnToMenu
		return def
	}
	if s == "-" {
		return ""
	}
	if s == "" {
		return def
	}
	return s
}
func (f *form) number(label string, def int) int {
	raw := f.ask(label, strconv.Itoa(def))
	if f.err != nil {
		return def
	}
	if raw == "" {
		return 0
	}
	n, e := strconv.Atoi(raw)
	if e != nil || n < 0 || n > 1000000 {
		f.err = fmt.Errorf("%s 数值无效", label)
	}
	return n
}
func (f *form) yes(label string, def bool) bool {
	d := "n"
	if def {
		d = "y"
	}
	switch strings.ToLower(f.ask(label+" (y/n)", d)) {
	case "y", "yes":
		return true
	case "n", "no":
		return false
	}
	f.err = fmt.Errorf("请输入 y 或 n")
	return false
}
func (c console) confirm(label string) error {
	yes, e := c.v.Confirm(label + " (y/N)：")
	if e != nil {
		return e
	}
	if !yes {
		return ui.ErrReturnToMenu
	}
	return nil
}
func (c console) pick(items []string) (int, error) {
	if len(items) == 0 {
		return 0, fmt.Errorf("暂无可选项目")
	}
	for i, name := range items {
		ui.MenuOption(strconv.Itoa(i+1), name)
	}
	ui.MenuExit("0/q", "返回")
	return c.choose(len(items))
}

type menuGroup struct {
	title string
	items []string
}

func (c console) pickGroups(groups []menuGroup) (int, error) {
	var items []string
	for i, group := range groups {
		if i > 0 {
			fmt.Println()
		}
		if group.title != "" {
			ui.MenuSection(group.title)
		}
		for _, name := range group.items {
			items = append(items, name)
			ui.MenuOption(strconv.Itoa(len(items)), name)
		}
	}
	if len(items) == 0 {
		return 0, fmt.Errorf("暂无可选项目")
	}
	ui.MenuExit("0/q", "返回")
	return c.choose(len(items))
}

func (c console) choose(total int) (int, error) {
	for {
		s, e := c.v.Ask("请选择：")
		if e != nil {
			return 0, e
		}
		if ui.IsReturnChoice(s) {
			return 0, ui.ErrReturnToMenu
		}
		n, e := strconv.Atoi(s)
		if e == nil && n > 0 && n <= total {
			return n - 1, nil
		}
		ui.InvalidChoice()
	}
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
	check := ui.CardField{Label: "配置检查", Value: "正常"}
	if _, err := output("nginx", "-t", "-c", m.main); err != nil {
		check.Value = "检查失败"
		check.Detail = "选择 8 检查配置查看详情"
	}
	fields := []ui.CardField{
		{Label: "运行状态", Value: state},
		{Label: "版本", Value: version},
		{Label: "开机自启", Value: autostart},
		check,
		{Label: "主配置", Value: m.main},
	}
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

func modeFields(installed bool, containers []nginxContainer) []ui.CardField {
	system := ui.CardField{Label: "System Nginx", Value: "未安装", Detail: "可安装后管理服务、站点与证书"}
	if installed {
		system.Value = "已安装"
		if active() {
			system.Value = "运行中"
		}
		version, _ := output("nginx", "-v")
		system.Detail = strings.TrimSpace(strings.TrimPrefix(version, "nginx version:"))
		if system.Detail == "" {
			system.Detail = "版本未知"
		}
	}
	container := ui.CardField{Label: "Container Nginx", Value: "未运行", Detail: "未检测到运行中的 Nginx 容器"}
	if len(containers) > 0 {
		container = containerField(containers)
		container.Label = "Container Nginx"
	}
	return []ui.CardField{system, container}
}

func systemModeBadge(installed bool) string {
	if !installed {
		return ui.InstallationBadge(false)
	}
	if active() {
		return ui.Badge("运行中", true)
	}
	return ui.Badge("已安装", false)
}

func containerModeBadge(containers []nginxContainer) string {
	if len(containers) == 0 {
		return ui.SoftwareBadge("未运行", false)
	}
	return ui.SoftwareBadge(fmt.Sprintf("运行中 %d", len(containers)), true)
}

func systemMenuGroups(installed bool) []menuGroup {
	if !installed {
		return []menuGroup{{items: []string{"安装"}}}
	}
	return []menuGroup{
		{title: "安装与服务", items: []string{"更新", "服务管理"}},
		{title: "站点与证书", items: []string{"站点管理", "添加反向代理", "添加静态网站", "SSL 证书管理"}},
		{title: "配置与维护", items: []string{"全局配置", "检查配置", "查看日志", "备份与恢复"}},
		{title: "网络转发", items: []string{"TCP / UDP 转发"}},
		{title: "卸载", items: []string{"卸载 System Nginx"}},
	}
}

func (c console) pickMode(installed bool, containers []nginxContainer) (int, error) {
	ui.MenuSection("Management")
	ui.MenuOptionStatus("1", "System Nginx", systemModeBadge(installed))
	ui.MenuOptionStatus("2", "Container Nginx", containerModeBadge(containers))
	total := 2
	if installed || len(containers) > 0 {
		total = 3
		ui.MenuOption("3", "卸载 Nginx")
	}
	ui.MenuExit("0/q", "返回")
	return c.choose(total)
}

func (c console) uninstallFromManagement(v *ui.UI) error {
	installed := system.CommandExists("nginx")
	containers := nginxContainers()
	switch {
	case !installed && len(containers) == 0:
		return fmt.Errorf("未检测到可卸载的 System Nginx 或 Container Nginx")
	case installed && len(containers) == 0:
		return c.uninstallSystem()
	case !installed:
		return c.uninstallContainers(v, containers)
	}
	ui.StartPage("Nginx", "卸载 Nginx")
	ui.MenuSection("选择卸载对象")
	ui.MenuOption("1", "System Nginx")
	ui.MenuOption("2", "Container Nginx")
	ui.MenuExit("0/q", "返回")
	choice, err := c.choose(2)
	if err != nil {
		return err
	}
	if choice == 0 {
		return c.uninstallSystem()
	}
	return c.uninstallContainers(v, containers)
}

func (c console) uninstallContainers(v *ui.UI, containers []nginxContainer) error {
	if len(containers) == 1 {
		return c.uninstallContainer(containers[0])
	}
	container, err := c.pickContainer(v, containers)
	if err != nil {
		return err
	}
	return c.uninstallContainer(container)
}

func Run(v *ui.UI) error {
	for !v.InputEnded() {
		ui.StartPage("Nginx")
		installed := system.CommandExists("nginx")
		containers := nginxContainers()
		ui.PrintInfoCard("Nginx Status", modeFields(installed, containers)...)
		fmt.Println()
		c := console{v: v}
		choice, err := c.pickMode(installed, containers)
		if err != nil {
			return err
		}
		switch choice {
		case 0:
			ui.RunAction(v, "系统 Nginx 操作未完成", func() error {
				m, err := detect()
				if err != nil {
					return err
				}
				return systemRun(v, m)
			})
		case 1:
			ui.RunAction(v, "容器内 Nginx 操作未完成", func() error {
				return containerRun(v)
			})
		case 2:
			ui.RunAction(v, "卸载 Nginx 失败", func() error {
				return c.uninstallFromManagement(v)
			})
		}
	}
	return ui.ErrReturnToMenu
}

func systemRun(v *ui.UI, m manager) error {
	c := console{m, v}
	for !v.InputEnded() {
		ui.StartPage("Nginx", "System Nginx")
		installed := system.CommandExists("nginx")
		ui.PrintInfoCard("System Nginx", systemFields(m, installed)...)
		fmt.Println()
		i, e := c.pickGroups(systemMenuGroups(installed))
		if e != nil {
			return e
		}
		ui.RunAction(v, "系统 Nginx 操作未完成", func() error {
			if !installed {
				return c.install()
			}
			switch i {
			case 0:
				return c.install()
			case 1:
				return c.service()
			case 2:
				return c.sites()
			case 3:
				return c.configure(file{}, site{Kind: "proxy"})
			case 4:
				return c.configure(file{}, site{Kind: "static"})
			case 5:
				return c.certificates()
			case 6:
				return c.global()
			case 7:
				if e := m.check(); e != nil {
					return e
				}
				if e := c.confirm("重新加载 nginx.service？"); e != nil {
					return e
				}
				return reload()
			case 8:
				return c.logs()
			case 9:
				return c.backups("")
			case 10:
				return c.configure(file{}, site{Kind: "tcp"})
			case 11:
				return c.uninstallSystem()
			}
			return nil
		})
	}
	return ui.ErrReturnToMenu
}

func (c console) uninstallSystem() error {
	pm, err := packagemanager.Detect(system.CommandExists)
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
	if err := c.confirm("停止 nginx.service 并使用 " + pm.Name + " 卸载 nginx 软件包？站点配置、证书、acme.sh、stream 模块和容器数据不会自动删除"); err != nil {
		return err
	}
	if active() && system.CommandExists("systemctl") {
		if err := system.Run("systemctl", "stop", "nginx"); err != nil {
			return err
		}
	}
	if err := system.Run(pm.Name, args...); err != nil {
		return fmt.Errorf("%s 卸载 nginx 失败：%w", pm.Name, err)
	}
	fmt.Println("System Nginx 已卸载；/etc/nginx/ 等配置、证书和依赖项请按需手动清理")
	return nil
}
func (c console) install() error {
	pm, e := packagemanager.Detect(system.CommandExists)
	if e != nil {
		return e
	}
	stream, cron := "nginx-mod-stream", "cronie"
	switch pm.Name {
	case "apt", "apt-get":
		stream = "libnginx-mod-stream"
		cron = "cron"
	case "pacman":
		stream = "nginx"
	}
	packages := []string{"nginx", "acme.sh", cron, stream}
	ui.StartPage("Nginx", "System Nginx", "安装 / 更新")
	i, e := c.pick([]string{"Nginx", "acme.sh（含 Cloudflare DNS）", "cron 自动续签依赖", "stream 模块（按发行版提供）"})
	if e != nil {
		return e
	}
	if e = c.confirm("使用 " + pm.Name + " 安装或更新 " + packages[i] + "，可能启动或重启服务？"); e != nil {
		return e
	}
	return pm.Install(system.Run, []string{packages[i]})
}
func (c console) service() error {
	verbs := []string{"status", "start", "stop", "restart", "reload", "enable", "disable"}
	ui.StartPage("Nginx", "System Nginx", "服务管理")
	i, e := c.pick([]string{"查看状态", "启动", "停止", "重启", "重载", "开启自启", "关闭自启"})
	if e != nil {
		return e
	}
	if i > 0 {
		if e = c.confirm("执行 systemctl " + verbs[i] + " nginx？"); e != nil {
			return e
		}
	}
	if i == 1 || i == 3 || i == 4 {
		if e = c.check(); e != nil {
			return e
		}
	}
	if i == 4 {
		return reload()
	}
	return system.Run("systemctl", "--no-pager", verbs[i], "nginx")
}
func (c console) save(batch []change) error {
	if len(batch) == 0 {
		fmt.Println("配置无变化")
		return nil
	}
	for _, x := range batch {
		fmt.Println("\n配置变更", x.Before.Path)
		if !x.After.Exists {
			fmt.Println("删除文件")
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
	if err := c.confirm("备份、保存并检查配置，运行中的 nginx.service 将重载，确认？"); err != nil {
		return err
	}
	if err := c.apply(batch); err != nil {
		return err
	}
	fmt.Println("已保存配置")
	return nil
}
func (c console) backups(filter string) error {
	if filter == "" {
		ui.StartPage("Nginx", "System Nginx", "备份与恢复")
	} else {
		ui.StartPage("Nginx", "System Nginx", "备份与恢复", filepath.Base(filter))
	}
	list, e := c.history()
	if e != nil {
		return e
	}
	var labels, paths []string
	if filter == "" {
		labels = append(labels, "立即备份主配置与全部托管文件")
	}
	for _, entry := range list {
		if filter != "" {
			saved, err := loadBatch(entry.Path)
			if err != nil {
				return err
			}
			found := false
			for _, x := range saved {
				if strings.TrimSuffix(x.Before.Path, ".off") == strings.TrimSuffix(filter, ".off") {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		labels = append(labels, entry.ModTime().Format("2006-01-02 15:04:05")+"  "+strings.TrimPrefix(entry.Path, filepath.Join(c.store.Root, "backups/nginx")))
		paths = append(paths, entry.Path)
	}
	i, e := c.pick(labels)
	if e != nil {
		return e
	}
	if filter == "" {
		if i == 0 {
			main, e := read(c.main)
			if e != nil {
				return e
			}
			if !main.Exists {
				return fmt.Errorf("未找到主配置")
			}
			files, e := c.list()
			if e != nil {
				return e
			}
			var batch []change
			for _, f := range append([]file{main}, files...) {
				batch = append(batch, change{f, f})
			}
			if e = c.backup(batch); e != nil {
				return e
			}
			fmt.Println("备份已保存")
			return nil
		}
		i--
	}
	batch, e := c.restore(paths[i])
	if e != nil {
		return e
	}
	return c.save(batch)
}
func (c console) edit(files []file) error {
	var editor string
	for _, name := range []string{"vim", "vi", "nano"} {
		if system.CommandExists(name) {
			editor = name
			break
		}
	}
	if editor == "" {
		return fmt.Errorf("请安装 vim、vi 或 nano")
	}
	var batch []change
	for _, f := range files {
		draft, e := os.CreateTemp("", "snail-nginx-*.conf")
		if e != nil {
			return e
		}
		path := draft.Name()
		defer os.Remove(path)
		_, e = draft.WriteString(f.Text)
		closeErr := draft.Close()
		if e != nil || closeErr != nil {
			return errors.Join(e, closeErr)
		}
		fmt.Println("编辑草稿", f.Path)
		if e = system.Run(editor, path); e != nil {
			return e
		}
		data, ok, e := storage.ReadRegularFile(path)
		if e != nil {
			return e
		}
		if !ok {
			return ui.ErrReturnToMenu
		}
		if string(data) != f.Text {
			batch = append(batch, f.set(string(data)))
		}
	}
	return c.save(batch)
}
