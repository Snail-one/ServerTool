package container

import (
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/ui"
)

// An internal listen 80 alone does not establish a public HTTP endpoint.
func (target nginxContainer) http01Ports() ([]int, error) {
	mount, err := output(target.engine, "inspect", "--format", `{{range .Mounts}}{{if eq .Destination "/var/lib/nginx/snail-acme"}}{{println .Source}}{{end}}{{end}}`, target.id)
	if err != nil {
		return nil, err
	}
	if mount != ssl.AcmeWebroot {
		return nil, fmt.Errorf("未挂载 HTTP-01 验证目录 %s", ssl.AcmeWebroot)
	}
	network, err := output(target.engine, "inspect", "--format", `{{.HostConfig.NetworkMode}} {{json .NetworkSettings.Ports}}`, target.id)
	if err != nil {
		return nil, err
	}
	mode, data, _ := strings.Cut(network, " ")
	if mode == "host" {
		return []int{80}, nil
	}
	var ports map[string][]struct{ HostIP, HostPort string }
	if err = json.Unmarshal([]byte(data), &ports); err != nil {
		return nil, err
	}
	var result []int
	for k, bindings := range ports {
		port, proto, _ := strings.Cut(k, "/")
		n, err := strconv.Atoi(port)
		if proto != "tcp" || err != nil || !common.Port(n) {
			continue
		}
		for _, b := range bindings {
			if b.HostPort == "80" && !net.ParseIP(b.HostIP).IsLoopback() {
				result = append(result, n)
				break
			}
		}
	}
	return result, nil
}

func HTTP01Targets(v *ui.UI, domain string, remove bool) ([]common.HTTP01Target, error) {
	var targets []common.HTTP01Target
	for _, target := range nginxContainers() {
		if target.checkMount() != nil {
			continue
		}
		ports, err := target.http01Ports()
		if err != nil {
			fmt.Println("跳过", target.name, err)
			continue
		}
		if len(ports) == 0 {
			continue
		}
		list, err := containerSiteConfigs()
		if err != nil {
			return nil, err
		}
		var files []common.Edit
		for _, path := range list.paths {
			f, err := common.LoadEdit(path, "")
			if err != nil {
				return nil, err
			}
			files = append(files, f)
		}
		c := console{v: v}
		for _, port := range ports {
			in := common.HTTP01Instance{Label: fmt.Sprintf("%s / %s (80 → %d)", engineTitle(target.engine), target.name, port), Dir: sharedDir(), IncludeDir: common.ContainerDir, Root: common.ContainerWebroot, HostRoot: ssl.AcmeWebroot, Port: port,
				Save: func(edits []common.Edit) error { return c.confirmConfigs(target, containerChanges(edits)) }}
			targets = append(targets, in.Targets(files, domain, remove)...)
		}
	}
	return targets, nil
}
