package nginx

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

type nginxContainer struct {
	engine  string
	id      string
	name    string
	image   string
	command string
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

func runningContainers() []nginxContainer {
	var containers []nginxContainer
	for _, engine := range []string{"docker", "podman"} {
		if !system.CommandExists(engine) {
			continue
		}
		out, err := output(engine, "ps", "--format", "{{.ID}}|{{.Names}}|{{.Image}}|{{.Command}}")
		if err != nil {
			continue
		}
		for _, line := range strings.Split(out, "\n") {
			parts := strings.Split(line, "|")
			if len(parts) < 3 || !domain(parts[0]) {
				continue
			}
			command := ""
			if len(parts) > 3 {
				command = parts[3]
			}
			containers = append(containers, nginxContainer{
				engine:  engine,
				id:      parts[0],
				name:    parts[1],
				image:   parts[2],
				command: command,
			})
		}
	}
	return containers
}

func nginxContainers() []nginxContainer {
	var containers []nginxContainer
	for _, container := range runningContainers() {
		if strings.Contains(strings.ToLower(container.name+" "+container.image+" "+container.command), "nginx") {
			containers = append(containers, container)
		}
	}
	return containers
}

func containerField(containers []nginxContainer) ui.CardField {
	field := ui.CardField{Label: "容器内 Nginx", Value: fmt.Sprintf("运行中 %d 个", len(containers))}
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

func containerInfoFields(c nginxContainer) []ui.CardField {
	fields := []ui.CardField{
		{Label: "运行时", Value: engineTitle(c.engine)},
		{Label: "容器", Value: c.name, Detail: c.id},
		{Label: "镜像", Value: c.image},
		{Label: "状态", Value: "运行中"},
	}
	ports, err := output(c.engine, "port", c.id)
	if err != nil {
		fields = append(fields, ui.CardField{Label: "端口映射", Value: "检测失败", Detail: err.Error()})
	} else if strings.TrimSpace(ports) == "" {
		fields = append(fields, ui.CardField{Label: "端口映射", Value: "未映射"})
	} else {
		fields = append(fields, ui.CardField{Label: "端口映射", Value: strings.Join(strings.Split(ports, "\n"), "、")})
	}
	mounts, err := output(c.engine, "inspect", "--format", "{{range .Mounts}}{{println .Source \"->\" .Destination}}{{end}}", c.id)
	if err != nil {
		fields = append(fields, ui.CardField{Label: "挂载路径", Value: "检测失败", Detail: err.Error()})
	} else {
		var lines []string
		for _, line := range strings.Split(mounts, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				lines = append(lines, line)
			}
		}
		if len(lines) == 0 {
			fields = append(fields, ui.CardField{Label: "挂载路径", Value: "未挂载"})
		} else {
			fields = append(fields, ui.CardField{Label: "挂载路径", Value: strings.Join(lines, "、")})
		}
	}
	return fields
}

func (c console) pickContainer(v *ui.UI, containers []nginxContainer) (nginxContainer, error) {
	ui.StartPage("Nginx", "容器内 Nginx")
	ui.MenuSection("选择容器")
	for i, item := range containers {
		ui.MenuOption(strconv.Itoa(i+1), fmt.Sprintf("%s · %s · %s", engineTitle(item.engine), item.name, item.image))
	}
	ui.MenuExit("0/q", "返回")
	index, err := c.choose(len(containers))
	if err != nil {
		return nginxContainer{}, err
	}
	return containers[index], nil
}

func showNoContainers(v *ui.UI) error {
	ui.StartPage("Nginx", "容器内 Nginx")
	field := ui.CardField{Label: "状态", Value: "未检测到运行中的容器"}
	if !system.CommandExists("docker") && !system.CommandExists("podman") {
		field.Detail = "未安装 Docker 或 Podman，请先安装并启动 Nginx 容器"
	} else {
		field.Detail = "请先启动 Nginx 容器，再返回重试"
	}
	ui.PrintInfoCard("容器内 Nginx", field)
	ui.MenuExit("0/q", "返回")
	for {
		choice, err := v.Ask("请选择：")
		if err != nil {
			return err
		}
		if ui.IsReturnChoice(choice) {
			return ui.ErrReturnToMenu
		}
		ui.InvalidChoice()
	}
}

func containerMenuGroups() []menuGroup {
	return []menuGroup{
		{title: "配置与检查", items: []string{"查看完整配置", "测试配置", "测试并重载"}},
		{title: "日志与信息", items: []string{"查看容器日志", "查看配置挂载路径"}},
		{title: "容器操作", items: []string{"重启容器", "切换容器"}},
	}
}

func (c console) containerAction(index int, container nginxContainer) error {
	switch index {
	case 0:
		return system.Run(container.engine, "exec", container.id, "nginx", "-T")
	case 1:
		return system.Run(container.engine, "exec", container.id, "nginx", "-t")
	case 2:
		if err := system.Run(container.engine, "exec", container.id, "nginx", "-t"); err != nil {
			return err
		}
		if err := c.confirm("重载容器 " + container.name + " 中的 Nginx？"); err != nil {
			return err
		}
		return system.Run(container.engine, "exec", container.id, "nginx", "-s", "reload")
	case 3:
		return system.Run(container.engine, "logs", "--tail", "100", container.id)
	case 4:
		return system.Run(container.engine, "inspect", "--format", "{{range .Mounts}}{{println .Source \"->\" .Destination}}{{end}}", container.id)
	case 5:
		if err := c.confirm("重启容器 " + container.name + "？可能短暂中断容器内 Nginx 服务"); err != nil {
			return err
		}
		if err := system.Run(container.engine, "restart", container.id); err != nil {
			return err
		}
		fmt.Println("容器已重启")
		return nil
	}
	return nil
}

func containerRun(v *ui.UI) error {
	c := console{v: v}
	forceAll := false
	for !v.InputEnded() {
		all := runningContainers()
		if len(all) == 0 {
			return showNoContainers(v)
		}
		candidates := nginxContainers()
		if forceAll || len(candidates) == 0 {
			candidates = all
		}
		var selected nginxContainer
		if !forceAll && len(candidates) == 1 {
			selected = candidates[0]
		} else {
			picked, err := c.pickContainer(v, candidates)
			if err != nil {
				return err
			}
			selected = picked
		}
		forceAll = false
		for !v.InputEnded() {
			ui.StartPage("Nginx", "容器内 Nginx")
			ui.PrintInfoCard("容器内 Nginx", containerInfoFields(selected)...)
			fmt.Println()
			action, err := c.pickGroups(containerMenuGroups())
			if err != nil {
				return err
			}
			if action == 6 {
				forceAll = true
				break
			}
			ui.RunAction(v, "容器内 Nginx 操作未完成", func() error {
				return c.containerAction(action, selected)
			})
		}
	}
	return ui.ErrReturnToMenu
}

func (c console) runtime() (string, string, error) {
	engines := []string{"docker", "podman"}
	i, e := c.pick(engines)
	if e != nil {
		return "", "", e
	}
	engine := engines[i]
	out, e := output(engine, "ps", "--format", "{{.ID}} {{.Names}} {{.Image}}")
	if e != nil {
		return "", "", e
	}
	if out == "" {
		return "", "", fmt.Errorf("没有运行中的容器")
	}
	rows := strings.Split(out, "\n")
	j, e := c.pick(rows)
	if e != nil {
		return "", "", e
	}
	parts := strings.Fields(rows[j])
	if len(parts) < 2 || !domain(parts[0]) {
		return "", "", fmt.Errorf("容器 ID 无效")
	}
	return engine, parts[0], nil
}
func (c console) published() (string, error) {
	engine, id, e := c.runtime()
	if e != nil {
		return "", e
	}
	out, e := output(engine, "port", id)
	if e != nil {
		return "", e
	}
	var labels, targets []string
	for _, row := range strings.Split(out, "\n") {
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
	i, e := c.pick(labels)
	if e != nil {
		return "", e
	}
	return targets[i], nil
}
