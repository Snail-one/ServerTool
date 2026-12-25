package nginx

import (
	"fmt"
	"net"
	"strings"

	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

type nginxContainer struct {
	engine string
	id     string
	name   string
	image  string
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

func nginxContainers() []nginxContainer {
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
			if !strings.Contains(strings.ToLower(strings.Join(parts, " ")), "nginx") {
				continue
			}
			containers = append(containers, nginxContainer{
				engine: engine,
				id:     parts[0],
				name:   parts[1],
				image:  parts[2],
			})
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
func (c console) container() error {
	engine, id, e := c.runtime()
	if e != nil {
		return e
	}
	i, e := c.pick([]string{"查看完整配置", "测试配置", "测试并重载", "查看容器日志", "查看配置挂载路径"})
	if e != nil {
		return e
	}
	switch i {
	case 0:
		return system.Run(engine, "exec", id, "nginx", "-T")
	case 1:
		return system.Run(engine, "exec", id, "nginx", "-t")
	case 2:
		if e = system.Run(engine, "exec", id, "nginx", "-t"); e != nil {
			return e
		}
		if e = c.confirm("重载容器 " + id + " 中的 Nginx？"); e != nil {
			return e
		}
		return system.Run(engine, "exec", id, "nginx", "-s", "reload")
	case 3:
		return system.Run(engine, "logs", "--tail", "100", id)
	case 4:
		return system.Run(engine, "inspect", "--format", "{{range .Mounts}}{{println .Source \"->\" .Destination}}{{end}}", id)
	}
	return nil
}
