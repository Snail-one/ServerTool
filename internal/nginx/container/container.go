package container

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	composeupdate "snail_tool/internal/container/compose/update"
	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

var containerDataRoot = filepath.Join(storage.DataDir, "nginx")

var containerImageName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/:@-]*$`)
var containerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func domain(s string) bool { return common.Domain(s) }

const (
	legacyWelcomeConfig = `server {
    listen 80;
    server_name _;
    root /usr/share/nginx/html;
    index index.html;

    location / {
        try_files $uri $uri/ =404;
    }
}
`
	containerDefaultIndex = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <title>Nginx</title>
</head>
<body>
  <h1>Nginx is running</h1>
  <p>Managed by ServerTool</p>
</body>
</html>
`
)

type nginxContainer struct {
	engine  string
	id      string
	name    string
	image   string
	command string
	state   string
}

func engineTitle(engine string) string {
	switch engine {
	case "docker":
		return "Docker"
	case "podman":
		return "Podman"
	default:
		return engine
	}
}

func listContainers(all bool) []nginxContainer {
	var containers []nginxContainer
	for _, engine := range []string{"docker", "podman"} {
		if !system.CommandExists(engine) {
			continue
		}
		args := []string{"ps"}
		if all {
			args = append(args, "-a")
		}
		args = append(args, "--format", "{{.ID}}|{{.Names}}|{{.Image}}|{{.Command}}|{{.State}}")
		out, err := output(engine, args...)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(out, "\n") {
			parts := strings.Split(line, "|")
			if len(parts) < 3 || !domain(parts[0]) {
				continue
			}
			command, state := "", ""
			if len(parts) > 3 {
				command = parts[3]
			}
			if len(parts) > 4 {
				state = strings.TrimSpace(parts[4])
			}
			containers = append(containers, nginxContainer{
				engine:  engine,
				id:      parts[0],
				name:    parts[1],
				image:   parts[2],
				command: command,
				state:   state,
			})
		}
	}
	return containers
}

func runningContainers() []nginxContainer { return listContainers(false) }

func nginxContainers() []nginxContainer {
	var containers []nginxContainer
	for _, container := range runningContainers() {
		if isNginxContainer(container) {
			containers = append(containers, container)
		}
	}
	return containers
}

func allNginxContainers() []nginxContainer {
	var containers []nginxContainer
	for _, container := range listContainers(true) {
		if isNginxContainer(container) {
			containers = append(containers, container)
		}
	}
	return containers
}

func isNginxContainer(container nginxContainer) bool {
	return strings.Contains(strings.ToLower(container.name+" "+container.image+" "+container.command), "nginx")
}

func containerField(containers []nginxContainer) ui.CardField {
	field := ui.CardField{Label: "容器 Nginx", Value: fmt.Sprintf("运行中 %d 个", len(containers))}
	if len(containers) == 1 {
		c := containers[0]
		field.Value = "运行中"
		field.Detail = fmt.Sprintf("%s · %s · %s", engineTitle(c.engine), c.name, c.image)
		return field
	}
	names := make([]string, 0, len(containers))
	for _, c := range containers {
		names = append(names, engineTitle(c.engine)+" "+c.name)
	}
	field.Detail = strings.Join(names, "、")
	return field
}

func containerNginxVersion(c nginxContainer) (string, string) {
	out, err := output(c.engine, "exec", c.id, "nginx", "-v")
	if err != nil {
		return "检测失败", out
	}
	version := strings.TrimSpace(strings.TrimPrefix(out, "nginx version:"))
	if version == "" {
		return "未知", ""
	}
	return version, ""
}

func containerPortMappingItems(raw string) ([]string, string) {
	type mappingKey struct {
		host, inner int
		proto       string
	}
	seen := map[mappingKey]bool{}
	var items, specific []string
	var wildcard bool
	for _, line := range strings.Split(raw, "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		containerPart, hostPart, ok := strings.Cut(line, " -> ")
		if !ok {
			items = append(items, line)
			continue
		}
		portProto := strings.SplitN(containerPart, "/", 2)
		if len(portProto) != 2 {
			items = append(items, line)
			continue
		}
		inner, err := strconv.Atoi(portProto[0])
		if err != nil {
			items = append(items, line)
			continue
		}
		hostIP, hostPortText, err := net.SplitHostPort(hostPart)
		if err != nil {
			items = append(items, line)
			continue
		}
		host, err := strconv.Atoi(hostPortText)
		if err != nil {
			items = append(items, line)
			continue
		}
		isWildcard := hostIP == "" || hostIP == "0.0.0.0" || hostIP == "::"
		if isWildcard {
			wildcard = true
		} else if !slices.Contains(specific, hostIP) {
			specific = append(specific, hostIP)
		}
		proto := strings.TrimSpace(portProto[1])
		key := mappingKey{host: host, inner: inner, proto: proto}
		if seen[key] {
			continue
		}
		seen[key] = true
		addr := strconv.Itoa(host)
		if !isWildcard {
			addr = net.JoinHostPort(hostIP, addr)
		}
		items = append(items, fmt.Sprintf("宿主机 %s → 容器 %d/%s", addr, inner, proto))
	}
	slices.Sort(specific)
	scope := ""
	switch {
	case wildcard && len(specific) > 0:
		scope = "所有接口及 " + strings.Join(specific, "、")
	case wildcard:
		scope = "所有接口"
	case len(specific) > 0:
		scope = strings.Join(specific, "、")
	}
	return items, scope
}

func appendContainerListFields(fields []ui.CardField, label, emptyValue string, lines []string) []ui.CardField {
	if len(lines) == 0 {
		return append(fields, ui.CardField{Label: label, Value: emptyValue})
	}
	fields = append(fields, ui.CardField{Label: label, Value: fmt.Sprintf("%d 项", len(lines))})
	for index, line := range lines {
		branch := "├─ "
		if index == len(lines)-1 {
			branch = "└─ "
		}
		fields = append(fields, ui.CardField{Value: branch + line})
	}
	return fields
}

func containerInfoFields(c nginxContainer) []ui.CardField {
	version, versionDetail := containerNginxVersion(c)
	fields := []ui.CardField{
		{Label: "运行时", Value: engineTitle(c.engine)},
		{Label: "容器", Value: c.name, Detail: c.id},
		{Label: "镜像", Value: c.image},
		{Label: "版本", Value: version, Detail: versionDetail},
		{Label: "状态", Value: "运行中"},
	}
	if n, err := c.network(); err == nil {
		fields = append(fields, ui.CardField{Label: "网络模式", Value: n.modeDisplay()})
	} else {
		fields = append(fields, ui.CardField{Label: "网络模式", Value: "检测失败", Detail: err.Error()})
	}
	ports, err := output(c.engine, "port", c.id)
	if err != nil {
		fields = append(fields, ui.CardField{Label: "端口映射", Value: "检测失败", Detail: err.Error()})
	} else {
		items, scope := containerPortMappingItems(ports)
		fields = appendContainerListFields(fields, "端口映射", "未映射", items)
		if len(items) > 0 && scope != "" {
			fields = append(fields, ui.CardField{Label: "监听地址", Value: scope})
		}
	}
	return fields
}

func (c console) pickContainer(v *ui.UI, containers []nginxContainer) (nginxContainer, error) {
	draw := func() {
		c.page("选择容器")
		ui.MenuSection("选择容器")
		for i, item := range containers {
			label := fmt.Sprintf("%s · %s · %s", engineTitle(item.engine), item.name, item.image)
			if item.state != "" && item.state != "running" {
				label += "（" + item.state + "）"
			}
			ui.MenuOption(strconv.Itoa(i+1), label)
		}
		ui.MenuExit("0/q", "返回")
	}
	index, err := c.chooseDrawing(len(containers), draw)
	if err != nil {
		return nginxContainer{}, err
	}
	return containers[index], nil
}

func availableEngines() []string {
	var engines []string
	for _, engine := range []string{"docker", "podman"} {
		if system.CommandExists(engine) {
			engines = append(engines, engine)
		}
	}
	return engines
}

func (c console) noNginxMenu(runningCount, engineCount int) (int, error) {
	field := ui.CardField{Label: "状态", Value: "未检测到运行中的 Nginx 容器"}
	switch {
	case engineCount == 0:
		field.Detail = "未安装 Docker 或 Podman，请先安装容器运行时"
	case runningCount == 0:
		field.Detail = "可安装 Nginx 容器（拉取镜像并启动）"
	default:
		field.Detail = "可安装新的 Nginx 容器，或从运行中的容器中选择"
	}
	draw := func() {
		c.page()
		ui.PrintInfoCard("容器 Nginx", field)
		fmt.Println()
		if engineCount == 0 {
			ui.MenuExit("0/q", "返回")
			return
		}
		ui.MenuSection("容器操作")
		ui.MenuOptionHint("1", "安装 Nginx 容器", "拉取镜像并创建 Nginx 容器")
		if runningCount > 0 {
			ui.MenuOptionHint("2", "从运行中的容器中选择", "选择已有容器作为 Nginx 管理对象")
		}
		ui.MenuExit("0/q", "返回")
	}
	if engineCount == 0 {
		invalid := false
		for {
			draw()
			if invalid {
				ui.InvalidChoice()
				invalid = false
			}
			choice, err := c.v.AskRequired("请选择：")
			if err != nil {
				return 0, err
			}
			if ui.IsReturnChoice(choice) {
				return 0, ui.ErrReturnToMenu
			}
			invalid = true
		}
	}
	total := 1
	if runningCount > 0 {
		total++
	}
	return c.chooseDrawing(total, draw)
}

func writeIfMissing(path, content string, mode os.FileMode) error {
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("路径不是普通文件：%s", path)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	return os.WriteFile(path, []byte(content), mode)
}

func containerComposeFile(name, image string, port, httpsPort int, hostNetwork bool) string {
	if hostNetwork {
		return composeWithNetwork(name, image, "    network_mode: host\n")
	}
	ports := []binding{{host: port, inner: 80}}
	if httpsPort > 0 {
		ports = append(ports, binding{host: httpsPort, inner: 443})
	}
	return renderMappings(name, image, ports)
}

func composeWithNetwork(name, image, network string) string {
	volumes := []string{
		"./conf.d:/etc/nginx/conf.d",
		"./html:/usr/share/nginx/html",
		ssl.Root + ":/etc/nginx/certs:ro",
		ssl.AcmeWebroot + ":/var/lib/nginx/snail-acme:ro",
	}
	return composeWithVolumes(name, image, network, volumes)
}

func composeWithVolumes(name, image, network string, volumes []string) string {
	var compose strings.Builder
	fmt.Fprintf(&compose, `services:
  nginx:
    image: %s
    container_name: %s
    restart: unless-stopped
%s    volumes:
`, image, name, network)
	for _, volume := range volumes {
		fmt.Fprintf(&compose, "      - %s\n", volume)
	}
	return compose.String()
}

func prepareContainerData(name, image string, port, httpsPort int, hostNetwork bool) (conf, html, certs, composeFile string, err error) {
	if err = storage.EnsurePrivateDir(containerDataRoot); err != nil {
		return "", "", "", "", err
	}
	conf = filepath.Join(containerDataRoot, "conf.d")
	html = filepath.Join(containerDataRoot, "html")
	certs = ssl.Root
	composeFile = filepath.Join(containerDataRoot, "docker-compose.yml")
	for _, dir := range []string{conf, html} {
		info, statErr := os.Lstat(dir)
		if os.IsNotExist(statErr) {
			if err = os.Mkdir(dir, 0755); err != nil {
				return "", "", "", "", err
			}
		} else if statErr != nil {
			return "", "", "", "", statErr
		} else if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return "", "", "", "", fmt.Errorf("容器数据路径不是普通目录：%s", dir)
		}
		if err = os.Chmod(dir, 0755); err != nil {
			return "", "", "", "", err
		}
	}
	if err = writeIfMissing(filepath.Join(conf, "default.conf"), common.FallbackConfig, 0644); err != nil {
		return "", "", "", "", err
	}
	if err = writeIfMissing(filepath.Join(html, "index.html"), containerDefaultIndex, 0644); err != nil {
		return "", "", "", "", err
	}
	if err = os.WriteFile(composeFile, []byte(containerComposeFile(name, image, port, httpsPort, hostNetwork)), 0644); err != nil {
		return "", "", "", "", err
	}
	return conf, html, certs, composeFile, nil
}

func (c console) installContainer() error {
	engines := availableEngines()
	if len(engines) == 0 {
		return fmt.Errorf("未安装 Docker 或 Podman，请先安装容器运行时")
	}
	engine := engines[0]
	if len(engines) > 1 {
		index, err := c.pickEnginePage(engines, func() { c.page("安装 Nginx 容器") })
		if err != nil {
			return err
		}
		engine = engines[index]
	}
	name, image := "nginx", "nginx:latest"
	hostNetwork := false
	port := 80
	httpsPort := 0
	httpsRaw := "443"
	composePath := filepath.Join(containerDataRoot, "docker-compose.yml")
	c.page("安装 Nginx 容器")
	steps := []ui.PromptStep{
		{Run: func() error {
			f := common.Form{V: c.v}
			name = strings.TrimSpace(f.Ask("容器名称", name))
			if f.Err != nil {
				return f.Err
			}
			if !containerName.MatchString(name) {
				return fmt.Errorf("容器名称无效")
			}
			names, err := output(engine, "ps", "-a", "--format", "{{.Names}}")
			if err == nil {
				for _, existing := range strings.Split(names, "\n") {
					if strings.TrimSpace(existing) == name {
						return fmt.Errorf("容器名称已存在：%s", name)
					}
				}
			}
			return nil
		}},
		{Run: func() error {
			f := common.Form{V: c.v}
			image = strings.TrimSpace(f.Ask("Nginx 镜像", image))
			if f.Err != nil {
				return f.Err
			}
			if !containerImageName.MatchString(image) {
				return fmt.Errorf("镜像名称无效")
			}
			return nil
		}},
		{Run: func() error {
			f := common.Form{V: c.v}
			hostNetwork = f.Yes("使用宿主网络模式（host network，不映射端口，站点可自定义监听端口）", hostNetwork)
			return f.Err
		}},
		{Enabled: func() bool { return !hostNetwork }, Run: func() error {
			f := common.Form{V: c.v}
			port = f.Number("宿主机 HTTP 端口", port)
			if f.Err != nil {
				return f.Err
			}
			if port < 1 || port > 65535 {
				return fmt.Errorf("端口无效")
			}
			return nil
		}},
		{Enabled: func() bool { return !hostNetwork }, Run: func() error {
			f := common.Form{V: c.v}
			httpsRaw = strings.TrimSpace(f.Ask("宿主机 HTTPS 端口（- 不映射）", httpsRaw))
			if f.Err != nil {
				return f.Err
			}
			httpsPort = 0
			if httpsRaw != "" {
				value, err := strconv.Atoi(httpsRaw)
				if err != nil || value < 1 || value > 65535 {
					return fmt.Errorf("HTTPS 端口无效")
				}
				if value == port {
					return fmt.Errorf("HTTP 和 HTTPS 不能映射到同一宿主机端口")
				}
				httpsPort = value
			}
			return nil
		}},
		{Run: func() error {
			portSummary := "宿主网络模式（直接监听宿主机端口）"
			if !hostNetwork {
				portSummary = fmt.Sprintf("HTTP %d → 80", port)
				if httpsPort > 0 {
					portSummary += fmt.Sprintf("，HTTPS %d → 443", httpsPort)
				} else {
					portSummary += "，未映射 HTTPS"
				}
			}
			return common.Confirm(c.v, fmt.Sprintf("写入 %s，拉取镜像 %s，并以容器 %s 启动（%s）？", composePath, image, name, portSummary))
		}},
	}
	if err := common.RunSteps(steps...); err != nil {
		return err
	}
	compose, err := composeupdate.Runtime(engine).DetectComposeCommand()
	if err != nil {
		return err
	}
	if _, _, _, _, err := prepareContainerData(name, image, port, httpsPort, hostNetwork); err != nil {
		return err
	}
	if err := composeupdate.RunCompose(compose, containerDataRoot, "pull"); err != nil {
		return err
	}
	if err := composeupdate.RunCompose(compose, containerDataRoot, "run", "--rm", "--no-deps", "nginx", "nginx", "-t"); err != nil {
		return fmt.Errorf("容器 Nginx 配置检查失败，未启动服务：%w", err)
	}
	if err := composeupdate.RunCompose(compose, containerDataRoot, "up", "-d"); err != nil {
		return err
	}
	fmt.Println("Nginx 容器已创建：" + name)
	fmt.Println("Compose 文件：" + composePath)
	fmt.Println("数据目录：" + containerDataRoot)
	return nil
}

func containerMenuGroups() []menuGroup {
	return []menuGroup{
		{
			title: "站点与服务",
			items: []string{"站点管理", "服务管理"},
			hints: []string{"管理容器内 HTTP / HTTPS 站点与证书", "查看状态与配置、重载、重启与切换容器"},
		},
		{
			title: "配置与维护",
			items: []string{"全局配置", "检查配置", "查看日志", "备份与恢复"},
			hints: []string{
				"查看完整配置、公共配置管理",
				"执行 nginx -t 并重载容器内 Nginx",
				"查看容器最近 100 行日志",
				"备份或恢复容器配置文件",
			},
		},
	}
}

func (c console) chooseContainerMenu() (int, bool, error) {
	return c.chooseContainerMenuWithPage(nil)
}

func (c console) chooseContainerMenuWithPage(drawPage func()) (int, bool, error) {
	groups := containerMenuGroups()
	total := 0
	for _, group := range groups {
		total += len(group.items)
	}
	invalid := false
	for {
		if drawPage != nil {
			drawPage()
		}
		itemNumber := 0
		for index, group := range groups {
			if index > 0 {
				fmt.Println()
			}
			if group.title != "" {
				ui.MenuSection(group.title)
			}
			for itemIndex, item := range group.items {
				itemNumber++
				key := strconv.Itoa(itemNumber)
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
		fmt.Println()
		ui.MenuSection("快捷操作")
		ui.MenuShortcutHint("u", "更新", "拉取最新镜像并更新当前 Nginx 容器")
		ui.MenuExit("0/q", "返回")
		if invalid {
			ui.InvalidChoice()
			invalid = false
		}
		raw, err := c.v.AskRequired("请选择：")
		if err != nil {
			return 0, false, err
		}
		if ui.IsReturnChoice(raw) {
			return 0, false, ui.ErrReturnToMenu
		}
		choice := strings.ToLower(strings.TrimSpace(raw))
		if choice == "u" {
			return 0, true, nil
		}
		if number, err := strconv.Atoi(choice); err == nil && number >= 1 && number <= total {
			return number - 1, false, nil
		}
		invalid = true
	}
}

func (c console) containerAction(index int, container nginxContainer) error {
	switch index {
	case 0:
		return c.containerSites(container)
	case 1:
		return c.containerServices(container, nil)
	case 2:
		return c.containerGlobal(container)
	case 3:
		return c.containerCheck(container)
	case 4:
		return c.containerLogs(container)
	case 5:
		return c.containerBackups(container)
	}
	return nil
}

func (c console) containerServices(container nginxContainer, onSelect func(nginxContainer)) error {
	for !c.v.InputEnded() {
		draw := func() {
			c.page("服务管理")
			ui.PrintInfoCard("容器服务", containerInfoFields(container)...)
			fmt.Println()
			ui.MenuSection("查看信息")
			ui.MenuOptionHint("1", "查看容器状态", "查看容器运行时状态")
			ui.MenuOptionHint("2", "查看容器配置", "查看镜像、启动命令、网络、端口和 Compose 内容")
			fmt.Println()
			ui.MenuSection("容器控制")
			ui.MenuOptionHint("3", "重载容器", "校验配置后重载容器内 Nginx")
			ui.MenuOptionHint("4", "重启容器", "重启当前 Nginx 容器")
			ui.MenuOptionHint("5", "切换容器", "选择其他运行中的 Nginx 容器")
			fmt.Println()
			ui.MenuSection("端口映射")
			ui.MenuOptionHint("6", "端口映射管理", "添加、修改或删除 TCP 映射，确认后重建容器")
			fmt.Println()
			ui.MenuSection("配置维护")
			ui.MenuOptionHint("7", "重置配置", "重置容器 Compose 配置为标准模板并重建容器")
			ui.MenuExit("0/q", "返回")
		}
		choice, err := c.chooseDrawing(7, draw)
		if err != nil {
			return err
		}
		switch choice {
		case 0:
			ui.RunAction(c.v, "查看容器状态失败", func() error {
				if err := c.containerStatus(container); err != nil {
					return err
				}
				c.v.PauseWithPrompt("按回车返回服务管理…")
				return ui.ErrReturnToMenu
			})
		case 1:
			ui.RunAction(c.v, "查看容器配置失败", func() error {
				if err := c.containerConfig(container); err != nil {
					return err
				}
				c.v.PauseWithPrompt("按回车返回服务管理…")
				return ui.ErrReturnToMenu
			})
		case 2:
			ui.RunAction(c.v, "重载容器失败", func() error {
				if err := system.Run(container.engine, "exec", container.id, "nginx", "-t"); err != nil {
					return err
				}
				if err := c.confirm("配置检查通过，是否重载容器 " + container.name + " 中的 Nginx？"); err != nil {
					return err
				}
				if err := system.Run(container.engine, "exec", container.id, "nginx", "-s", "reload"); err != nil {
					return err
				}
				fmt.Println("已重载容器 " + container.name + " 中的 Nginx")
				return nil
			})
		case 3:
			ui.RunAction(c.v, "重启容器失败", func() error {
				if err := c.confirm("重启容器 " + container.name + "？可能短暂中断容器内 Nginx 服务"); err != nil {
					return err
				}
				if err := system.Run(container.engine, "restart", container.id); err != nil {
					return err
				}
				fmt.Println("容器已重启")
				return nil
			})
		case 4:
			candidates := otherNginxContainers(container)
			if len(candidates) == 0 {
				ui.RunAction(c.v, "切换容器失败", func() error {
					return fmt.Errorf("没有其他运行中的 Nginx 容器可切换")
				})
				continue
			}
			picked, err := c.pickContainer(c.v, candidates)
			if err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
					continue
				}
				return err
			}
			container = picked
			if onSelect != nil {
				onSelect(picked)
			}
		case 5:
			ui.RunAction(c.v, "修改映射失败", func() error {
				return c.manageMappings(container, func(next nginxContainer) {
					container = next
					if onSelect != nil {
						onSelect(next)
					}
				})
			})
		case 6:
			ui.RunAction(c.v, "重置配置失败", func() error {
				return c.resetConfig(container, func(next nginxContainer) {
					container = next
					if onSelect != nil {
						onSelect(next)
					}
				})
			})
		}
	}
	return ui.ErrReturnToMenu
}

func otherNginxContainers(current nginxContainer) []nginxContainer {
	var others []nginxContainer
	for _, candidate := range nginxContainers() {
		if candidate.engine == current.engine && candidate.id == current.id {
			continue
		}
		others = append(others, candidate)
	}
	return others
}

func (c console) containerStatus(container nginxContainer) error {
	c.page("服务管理", "查看容器状态")
	ui.PrintInfoCard("容器状态", containerInfoFields(container)...)
	fmt.Println()
	ui.MenuSection("运行时状态")
	return system.Run(container.engine, "ps", "--filter", "id="+container.id)
}

func (c console) containerConfig(container nginxContainer) error {
	c.page("服务管理", "查看容器配置")
	fields := containerInfoFields(container)
	if cmd := strings.TrimSpace(container.command); cmd != "" {
		fields = append(fields, ui.CardField{Label: "启动命令", Value: cmd})
	}
	if out, err := output(container.engine, "inspect", "--format", "{{.HostConfig.RestartPolicy.Name}}|{{.HostConfig.NetworkMode}}", container.id); err == nil {
		parts := strings.SplitN(strings.TrimSpace(out), "|", 2)
		if len(parts) == 2 {
			restart := parts[0]
			if restart == "" {
				restart = "no"
			}
			fields = append(fields,
				ui.CardField{Label: "重启策略", Value: restart},
				ui.CardField{Label: "网络模式", Value: parts[1]},
			)
		}
	}
	composePath := filepath.Join(containerDataRoot, "docker-compose.yml")
	composeData, composeExists, err := storage.ReadRegularFile(composePath)
	if err != nil {
		return err
	}
	if composeExists {
		fields = append(fields, ui.CardField{Label: "Compose 文件", Value: composePath})
	}
	ui.PrintInfoCard("容器配置", fields...)
	if composeExists {
		fmt.Println()
		ui.MenuSection("docker-compose.yml")
		fmt.Print(string(composeData))
		if len(composeData) > 0 && !strings.HasSuffix(string(composeData), "\n") {
			fmt.Println()
		}
	} else {
		fmt.Println()
		fmt.Println("未找到 Compose 文件：" + composePath)
	}
	return nil
}

func containerComposeHasName(content, name string) bool {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "container_name:") {
			continue
		}
		value := strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "container_name:")), `"'`)
		if value == name {
			return true
		}
	}
	return false
}

func (c console) updateContainer(container nginxContainer) error {
	composePath := filepath.Join(containerDataRoot, "docker-compose.yml")
	data, exists, err := storage.ReadRegularFile(composePath)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("未找到 Compose 文件：%s", composePath)
	}
	if !containerComposeHasName(string(data), container.name) {
		return fmt.Errorf("当前容器未在 Compose 文件中配置：%s", composePath)
	}
	c.page("更新容器")
	ui.PrintInfoCard("更新容器",
		ui.CardField{Label: "运行时", Value: engineTitle(container.engine)},
		ui.CardField{Label: "容器", Value: container.name, Detail: container.id},
		ui.CardField{Label: "当前镜像", Value: container.image},
		ui.CardField{Label: "Compose 文件", Value: composePath},
		ui.CardField{Label: "更新方式", Value: "拉取最新镜像并重建容器"},
	)
	fmt.Println()
	if err := c.confirm("拉取最新镜像并更新容器 " + container.name + "？可能重启服务"); err != nil {
		return err
	}
	compose, err := composeupdate.Runtime(container.engine).DetectComposeCommand()
	if err != nil {
		return err
	}
	if err := composeupdate.RunCompose(compose, containerDataRoot, "pull"); err != nil {
		return err
	}
	if err := composeupdate.RunCompose(compose, containerDataRoot, "up", "-d"); err != nil {
		return err
	}
	fmt.Println("容器已更新：" + container.name)
	return nil
}

func (c console) containerGlobal(container nginxContainer) error {
	for !c.v.InputEnded() {
		version, _ := containerNginxVersion(container)
		draw := func() {
			c.page("全局配置")
			ui.PrintInfoCard("容器配置",
				ui.CardField{Label: "容器", Value: container.name, Detail: container.id},
				ui.CardField{Label: "版本", Value: version},
				ui.CardField{Label: "主配置", Value: "/etc/nginx/nginx.conf", Detail: "位于容器内，由镜像维护"},
				ui.CardField{Label: "全局配置文件", Value: containerGlobalSettingPath()},
				ui.CardField{Label: "配置目录", Value: filepath.Join(containerDataRoot, "conf.d")},
				ui.CardField{Label: "公共配置目录", Value: sharedDir()},
			)
			fmt.Println()
			ui.MenuSection("基础设置")
			ui.MenuOptionHint("1", "性能与连接", "需要挂载主配置，当前无法配置 worker 参数")
			ui.MenuOptionHint("2", "HTTP 设置", "请求体大小、长连接、压缩与传输")
			ui.MenuOptionHint("3", "安全设置", "版本信息与请求超时")
			fmt.Println()
			ui.MenuSection("配置文件")
			ui.MenuOptionHint("4", "查看主配置", "查看容器内 /etc/nginx/nginx.conf")
			ui.MenuOptionHint("5", "查看完整配置", "执行 nginx -T 查看容器内完整配置")
			ui.MenuOptionHint("6", "编辑主配置", "需要挂载主配置，当前无法持久化编辑")
			fmt.Println()
			ui.MenuSection("托管管理")
			ui.MenuOptionHint("7", "托管目录管理", "查看容器配置目录与接入说明")
			ui.MenuOptionHint("8", "公共配置管理", "查看、编辑、恢复模板或接入已有反代")
			ui.MenuExit("0/q", "返回")
		}
		choice, err := c.chooseDrawing(8, draw)
		if err != nil {
			return err
		}
		switch choice {
		case 0:
			ui.RunAction(c.v, "性能与连接设置不可用", func() error {
				return c.containerGlobalLimited("性能与连接",
					"容器主配置位于镜像内，未挂载 /etc/nginx/nginx.conf",
					"worker_processes、worker_connections、worker_rlimit_nofile、multi_accept 需要写入主配置和 events 块，无法通过 conf.d 设置",
					"HTTP 设置与安全设置仍可在基础设置中配置")
			})
		case 1:
			ui.RunAction(c.v, "修改 HTTP 设置失败", func() error {
				return c.containerSettingsMenu(container, "基础设置 · HTTP 设置", containerHTTPSettings)
			})
		case 2:
			ui.RunAction(c.v, "修改安全设置失败", func() error {
				return c.containerSettingsMenu(container, "基础设置 · 安全设置", containerSecuritySettings)
			})
		case 3:
			ui.RunAction(c.v, "查看主配置失败", func() error {
				if err := c.containerMainConfig(container); err != nil {
					return err
				}
				c.v.PauseWithPrompt("按回车返回全局配置…")
				return ui.ErrReturnToMenu
			})
		case 4:
			ui.RunAction(c.v, "查看完整配置失败", func() error {
				if err := c.containerFullConfig(container); err != nil {
					return err
				}
				c.v.PauseWithPrompt("按回车返回全局配置…")
				return ui.ErrReturnToMenu
			})
		case 5:
			ui.RunAction(c.v, "编辑主配置不可用", func() error {
				return c.containerGlobalLimited("编辑主配置",
					"容器主配置位于镜像内，未挂载 /etc/nginx/nginx.conf",
					"直接修改容器内主配置会在容器重建或更新镜像后丢失",
					"可在 conf.d 中通过站点配置、公共配置和 HTTP / 安全设置完成常用调整")
			})
		case 6:
			ui.RunAction(c.v, "查看托管目录失败", func() error { return c.containerManagedDirectories(container) })
		case 7:
			ui.RunAction(c.v, "公共配置管理失败", func() error {
				return c.child("全局配置", "公共配置管理").sharedMenu(container)
			})
		}
	}
	return ui.ErrReturnToMenu
}

func (c console) containerGlobalLimited(label, reason, detail, alternative string) error {
	c.page("全局配置", label)
	ui.PrintInfoCard(label,
		ui.CardField{Label: "限制", Value: reason},
		ui.CardField{Label: "说明", Value: detail},
		ui.CardField{Label: "替代方式", Value: alternative},
	)
	fmt.Println()
	return nil
}

func (c console) containerManagedDirectories(container nginxContainer) error {
	c.page("全局配置", "托管目录管理")
	ui.PrintInfoCard("托管目录",
		ui.CardField{Label: "容器", Value: container.name, Detail: container.id},
		ui.CardField{Label: "配置目录", Value: filepath.Join(containerDataRoot, "conf.d")},
		ui.CardField{Label: "容器内路径", Value: "/etc/nginx/conf.d"},
		ui.CardField{Label: "公共配置目录", Value: sharedDir()},
		ui.CardField{Label: "接入方式", Value: "主配置 include /etc/nginx/conf.d/*.conf"},
		ui.CardField{Label: "说明", Value: "容器 conf.d 已通过挂载接入，无需额外操作"},
	)
	fmt.Println()
	return nil
}

func (c console) containerMainConfig(container nginxContainer) error {
	c.page("全局配置", "查看主配置")
	ui.PrintInfoCard("主配置",
		ui.CardField{Label: "容器", Value: container.name, Detail: container.id},
		ui.CardField{Label: "容器内文件", Value: "/etc/nginx/nginx.conf"},
	)
	fmt.Println()
	ui.MenuSection("配置内容")
	out, err := output(container.engine, "exec", container.id, "cat", "/etc/nginx/nginx.conf")
	if err != nil {
		return err
	}
	fmt.Println(out)
	return nil
}

func (c console) containerFullConfig(container nginxContainer) error {
	c.page("全局配置", "查看完整配置")
	ui.PrintInfoCard("完整配置",
		ui.CardField{Label: "容器", Value: container.name, Detail: container.id},
		ui.CardField{Label: "命令", Value: "nginx -T"},
	)
	fmt.Println()
	ui.MenuSection("nginx -T 输出")
	return system.Run(container.engine, "exec", container.id, "nginx", "-T")
}

func (c console) containerCheck(container nginxContainer) error {
	c.page("检查配置")
	ui.PrintInfoCard("配置检查",
		ui.CardField{Label: "容器", Value: container.name, Detail: container.id},
		ui.CardField{Label: "运行时", Value: engineTitle(container.engine)},
	)
	fmt.Println()
	if err := system.Run(container.engine, "exec", container.id, "nginx", "-t"); err != nil {
		return err
	}
	if err := c.confirm("重载容器 " + container.name + " 中的 Nginx？"); err != nil {
		return err
	}
	return system.Run(container.engine, "exec", container.id, "nginx", "-s", "reload")
}

func (c console) containerLogs(container nginxContainer) error {
	c.page("查看日志")
	ui.PrintInfoCard("容器日志",
		ui.CardField{Label: "容器", Value: container.name, Detail: container.id},
		ui.CardField{Label: "读取行数", Value: "最近 100 行"},
		ui.CardField{Label: "命令", Value: container.engine + " logs --tail 100"},
	)
	fmt.Println()
	ui.MenuSection("日志内容")
	if err := system.Run(container.engine, "logs", "--tail", "100", container.id); err != nil {
		return err
	}
	c.v.PauseWithPrompt("按回车返回容器 Nginx…")
	return ui.ErrReturnToMenu
}

func (c console) uninstallContainer(container nginxContainer) error {
	if err := c.confirm("停止并删除容器 " + container.name + "？"); err != nil {
		return err
	}
	removeData := false
	if _, err := os.Stat(containerDataRoot); err == nil {
		confirmed, err := c.v.Confirm("同时删除数据目录 " + containerDataRoot + "（配置、网站文件和证书）？(y/N)：")
		if err != nil {
			return err
		}
		removeData = confirmed
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := system.Run(container.engine, "rm", "-f", container.id); err != nil {
		return err
	}
	fmt.Println("容器已删除：" + container.name)
	if removeData {
		if err := storage.CheckRemovalTree(containerDataRoot); err != nil {
			return err
		}
		if err := os.RemoveAll(containerDataRoot); err != nil {
			return err
		}
		fmt.Println("数据目录已删除：" + containerDataRoot)
	} else {
		fmt.Println("已保留数据目录：" + containerDataRoot)
	}
	return nil
}

func containerModeBadge(containers []nginxContainer) string {
	if len(containers) == 0 {
		return ui.SoftwareBadge("未运行", false)
	}
	return ui.SoftwareBadge(fmt.Sprintf("运行中 %d", len(containers)), true)
}

func Summary() (ui.CardField, string, bool) {
	containers := nginxContainers()
	field := ui.CardField{Label: "容器 Nginx", Value: "未运行", Detail: "未检测到运行中的 Nginx 容器"}
	if len(containers) > 0 {
		field = containerField(containers)
		field.Label = "容器 Nginx"
	}
	return field, containerModeBadge(containers), len(containers) > 0
}

func Any() bool {
	return len(nginxContainers()) > 0
}

func AnyUninstallable() bool {
	return len(allNginxContainers()) > 0
}

func Run(v *ui.UI) error {
	return containerRun(v)
}

func Published(view *ui.UI, path ...string) (string, error) {
	c := console{v: view}
	if len(path) > 0 {
		c.absolute = true
		c.path = append([]string{"Nginx"}, path...)
	}
	return c.published()
}

func Uninstall(v *ui.UI) error {
	containers := allNginxContainers()
	if len(containers) == 0 {
		return fmt.Errorf("未检测到可卸载的容器 Nginx")
	}
	c := console{v: v, absolute: true, path: []string{"Nginx", "卸载 Nginx"}}
	if len(containers) == 1 {
		return c.uninstallContainer(containers[0])
	}
	picked, err := c.pickContainer(v, containers)
	if err != nil {
		return err
	}
	return c.uninstallContainer(picked)
}

func containerRun(v *ui.UI) error {
	c := console{v: v}
	forceSelection := false
	for !v.InputEnded() {
		all := runningContainers()
		if len(all) == 0 {
			action, err := c.noNginxMenu(0, len(availableEngines()))
			if err != nil {
				return err
			}
			if action == 0 {
				ui.RunAction(v, "安装 Nginx 容器失败", c.installContainer)
			}
			continue
		}
		detected := nginxContainers()
		candidates := detected
		if len(candidates) == 0 {
			candidates = all
		}
		var selected nginxContainer
		fromSelection := forceSelection
		if !forceSelection && len(detected) == 1 {
			selected = detected[0]
		} else {
			picked, err := c.pickContainer(v, candidates)
			if err != nil {
				return ui.ErrReturnToMenu
			}
			selected = picked
			forceSelection = true
			fromSelection = true
		}
		for !v.InputEnded() {
			draw := func() {
				c.page()
				ui.PrintInfoCard("容器 Nginx", containerInfoFields(selected)...)
				fmt.Println()
			}
			action, update, err := c.chooseContainerMenuWithPage(draw)
			if err != nil {
				if fromSelection {
					break
				}
				return ui.ErrReturnToMenu
			}
			if update {
				ui.RunAction(v, "更新容器失败", func() error { return c.updateContainer(selected) })
				continue
			}
			if action == 1 {
				ui.RunAction(v, "容器内 Nginx 操作未完成", func() error {
					return c.containerServices(selected, func(next nginxContainer) {
						selected = next
						forceSelection = true
						fromSelection = true
					})
				})
				continue
			}
			ui.RunAction(v, "容器内 Nginx 操作未完成", func() error {
				return c.containerAction(action, selected)
			})
		}
	}
	return ui.ErrReturnToMenu
}

func (c console) engineChoices() []string {
	var engines []string
	for _, engine := range []string{"docker", "podman"} {
		if system.CommandExists(engine) {
			engines = append(engines, engine)
		}
	}
	return engines
}

func (c console) pickEngine(engines []string) (int, error) {
	return c.pickEnginePage(engines, nil)
}

func (c console) pickEnginePage(engines []string, drawPage func()) (int, error) {
	hints := make([]string, len(engines))
	for i, engine := range engines {
		hints[i] = "使用 " + engineTitle(engine)
	}
	return c.pickGroupsPage([]menuGroup{{title: "选择运行时", items: engines, hints: hints}}, drawPage)
}

func (c console) published() (string, error) {
	engines := c.engineChoices()
	if len(engines) == 0 {
		return "", fmt.Errorf("未安装 Docker 或 Podman")
	}
	for !c.v.InputEnded() {
		engine := "docker"
		if len(engines) > 1 {
			index, err := c.pickEnginePage(engines, func() { c.child("选择容器").page() })
			if err != nil {
				return "", err
			}
			engine = engines[index]
		} else {
			engine = engines[0]
		}
		out, err := output(engine, "ps", "--format", "{{.ID}} {{.Names}} {{.Image}}")
		if err != nil {
			return "", err
		}
		if out == "" {
			return "", fmt.Errorf("没有运行中的容器")
		}
		rows := strings.Split(out, "\n")
		containerStep := c.child("选择容器", engineTitle(engine))
		for !c.v.InputEnded() {
			hints := make([]string, len(rows))
			for i := range hints {
				hints[i] = "选择此容器"
			}
			j, err := containerStep.pickGroupsPage([]menuGroup{{title: "选择容器", items: rows, hints: hints}}, func() { containerStep.page() })
			if err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
					if len(engines) > 1 {
						break
					}
					return "", err
				}
				return "", err
			}
			parts := strings.Fields(rows[j])
			if len(parts) < 2 || !domain(parts[0]) {
				return "", fmt.Errorf("容器 ID 无效")
			}
			id := parts[0]
			portOut, err := output(engine, "port", id)
			if err != nil {
				return "", err
			}
			var labels, targets []string
			for _, row := range strings.Split(portOut, "\n") {
				_, addr, ok := strings.Cut(row, "/tcp -> ")
				if !ok {
					continue
				}
				host, p, e := net.SplitHostPort(addr)
				if e != nil {
					continue
				}
				switch host {
				case "0.0.0.0", "":
					host = "127.0.0.1"
				case "::":
					host = "::1"
				}
				labels = append(labels, row)
				targets = append(targets, net.JoinHostPort(host, p))
			}
			if len(labels) == 0 {
				ui.RunAction(c.v, "选择容器端口失败", func() error {
					return fmt.Errorf("容器 %s 没有可用的 TCP 端口映射", rows[j])
				})
				continue
			}
			portHints := make([]string, len(labels))
			for i := range portHints {
				portHints[i] = "使用此端口映射"
			}
			portStep := c.child("选择容器", engineTitle(engine), parts[0], "选择容器端口")
			for !c.v.InputEnded() {
				index, err := portStep.pickGroupsPage([]menuGroup{{title: "选择容器端口", items: labels, hints: portHints}}, func() { portStep.page() })
				if err != nil {
					if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
						break
					}
					return "", err
				}
				return targets[index], nil
			}
		}
	}
	return "", ui.ErrReturnToMenu
}

func (c console) runtime() (string, string, error) {
	engines := c.engineChoices()
	if len(engines) == 0 {
		return "", "", fmt.Errorf("未安装 Docker 或 Podman")
	}
	i, e := c.pickEnginePage(engines, func() { c.child("选择容器").page() })
	if e != nil {
		return "", "", e
	}
	return engines[i], "", nil
}
