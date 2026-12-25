package nginx

import (
	"fmt"
	"net"
	"strings"

	"snail_tool/internal/system"
)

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
