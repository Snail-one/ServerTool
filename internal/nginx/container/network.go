package container

import (
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/config"
	"snail_tool/internal/storage"
)

type binding struct {
	ip          string
	host, inner int
}
type networkInfo struct {
	mode     string
	bindings []binding
}

func (target nginxContainer) network() (networkInfo, error) {
	raw, err := output(target.engine, "inspect", "--format", `{{.HostConfig.NetworkMode}} {{json .NetworkSettings.Ports}}`, target.id)
	if err != nil {
		return networkInfo{}, err
	}
	return parseNetwork(raw)
}

func parseNetwork(raw string) (networkInfo, error) {
	mode, data, _ := strings.Cut(raw, " ")
	n := networkInfo{mode: mode}
	if mode == "host" {
		return n, nil
	}
	var ports map[string][]struct{ HostIP, HostPort string }
	if mode == "" || json.Unmarshal([]byte(data), &ports) != nil {
		return n, fmt.Errorf("无法解析容器网络与端口映射")
	}
	for key, items := range ports {
		p, proto, _ := strings.Cut(key, "/")
		inner, _ := strconv.Atoi(p)
		if proto != "tcp" || !common.Port(inner) {
			continue
		}
		for _, v := range items {
			host, _ := strconv.Atoi(v.HostPort)
			if common.Port(host) {
				n.bindings = append(n.bindings, binding{v.HostIP, host, inner})
			}
		}
	}
	slices.SortFunc(n.bindings, func(a, b binding) int {
		if a.inner != b.inner {
			return a.inner - b.inner
		}
		if a.host != b.host {
			return a.host - b.host
		}
		return strings.Compare(a.ip, b.ip)
	})
	return n, nil
}

func (n networkInfo) published(inner int) []int {
	if n.mode == "host" {
		return []int{inner}
	}
	var ports []int
	for _, b := range n.bindings {
		if b.inner == inner && !slices.Contains(ports, b.host) {
			ports = append(ports, b.host)
		}
	}
	return ports
}

func (n networkInfo) redirectPort(f *common.Form, inner int) int {
	ports := n.published(inner)
	if len(ports) == 0 {
		return inner
	}
	if len(ports) == 1 {
		return ports[0]
	}
	p := f.ListenPort(fmt.Sprintf("HTTPS 跳转使用的宿主机端口 %v", ports), ports[0])
	if f.Err == nil && !slices.Contains(ports, p) {
		f.Err = fmt.Errorf("请选择已映射到 %d 的端口", inner)
	}
	return p
}

func (n networkInfo) modeLabel() string {
	if n.mode == "host" {
		return "Host 网络"
	}
	return "端口映射"
}

func (n networkInfo) modeDisplay() string {
	if n.mode == "host" {
		return "Host 网络"
	}
	if n.mode == "" {
		return "端口映射"
	}
	return "端口映射（" + n.mode + "）"
}

func (n networkInfo) mappingItems() []string {
	if n.mode == "host" {
		return nil
	}
	type mappingKey struct {
		host, inner int
	}
	var keys []mappingKey
	seen := map[mappingKey]bool{}
	allInterfaces := map[mappingKey]bool{}
	specific := map[mappingKey][]string{}
	for _, b := range n.bindings {
		key := mappingKey{host: b.host, inner: b.inner}
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
		switch b.ip {
		case "", "0.0.0.0", "::":
			allInterfaces[key] = true
		default:
			if !slices.Contains(specific[key], b.ip) {
				specific[key] = append(specific[key], b.ip)
			}
		}
	}
	var items []string
	for _, key := range keys {
		if allInterfaces[key] {
			items = append(items, fmt.Sprintf("%d → %d", key.host, key.inner))
			continue
		}
		ips := specific[key]
		slices.Sort(ips)
		for _, ip := range ips {
			items = append(items, fmt.Sprintf("%s → %d", net.JoinHostPort(ip, strconv.Itoa(key.host)), key.inner))
		}
	}
	return items
}

func (n networkInfo) listenAddresses() string {
	if n.mode == "host" {
		return ""
	}
	var wildcard bool
	var specific []string
	for _, b := range n.bindings {
		switch b.ip {
		case "", "0.0.0.0", "::":
			wildcard = true
		default:
			if !slices.Contains(specific, b.ip) {
				specific = append(specific, b.ip)
			}
		}
	}
	slices.Sort(specific)
	switch {
	case wildcard && len(specific) > 0:
		return "所有接口及 " + strings.Join(specific, "、")
	case wildcard:
		return "所有接口"
	case len(specific) > 0:
		return strings.Join(specific, "、")
	default:
		return ""
	}
}

func (n networkInfo) describe() string {
	if n.mode == "host" {
		return "Host 网络（直接监听宿主机）"
	}
	items := n.mappingItems()
	if len(items) == 0 {
		return "端口映射（" + n.mode + "，暂无 TCP 映射）"
	}
	return "端口映射（" + n.mode + "） " + strings.Join(items, "、")
}

func (n networkInfo) configureTLS(f *common.Form, s *containerSite) error {
	if s.TLS == 0 {
		s.TLS = 443
	}
	s.TLS = n.askPort(f, true, s.TLS, s.Port)
	if f.Err != nil {
		return f.Err
	}
	s.NoRedirect = !f.Yes("强制跳转 HTTPS", !s.NoRedirect)
	if f.Err == nil && !s.NoRedirect {
		s.PublicTLS = n.redirectPort(f, s.TLS)
	}
	return f.Err
}

func (n networkInfo) askPort(f *common.Form, tls bool, def, other int) int {
	label := "HTTP"
	if tls {
		label = "HTTPS"
	}
	fmt.Println("网络模式", n.describe())
	var options []int
	for _, b := range n.bindings {
		if b.inner != other && !slices.Contains(options, b.inner) {
			options = append(options, b.inner)
		}
	}
	var p int
	if len(options) == 0 || n.mode == "host" {
		p = f.ListenPort(label+" 监听端口", def)
	} else {
		for i, inner := range options {
			fmt.Printf("  #%d   容器 %d ← 宿主机 %v\n", i+1, inner, n.published(inner))
		}
		raw := f.Ask(label+" 监听端口（输入 #序号 或端口号）", strconv.Itoa(def))
		if f.Err != nil {
			return 0
		}
		if strings.HasPrefix(raw, "#") {
			idx, _ := strconv.Atoi(raw[1:])
			if idx > 0 && idx <= len(options) {
				p = options[idx-1]
			}
		} else {
			p, _ = strconv.Atoi(raw)
		}
		if !common.Port(p) {
			f.Err = fmt.Errorf("请输入有效映射序号或 1-65535 的端口号")
		}
	}
	if f.Err != nil {
		return 0
	}
	if p == other {
		f.Err = fmt.Errorf("HTTP 和 HTTPS 端口不能相同")
		return 0
	}
	if len(n.published(p)) == 0 {
		fmt.Printf("提示：容器端口 %d 未映射，不能通过宿主机端口直接访问。可在服务管理中添加映射。\n", p)
	}
	f.Err = n.checkPort(p, tls)
	return p
}

// Existing virtual hosts with the same protocol share the listener.
func (n networkInfo) checkPort(port int, tls bool) error {
	files, err := filepath.Glob(filepath.Join(containerDataRoot, "conf.d", "*.conf"))
	if err != nil {
		return err
	}
	shared := false
	for _, path := range files {
		data, exists, err := storage.ReadRegularFile(path)
		if err != nil {
			return err
		}
		if !exists {
			continue
		}
		cfg, err := config.Parse(string(data))
		if err != nil {
			return err
		}
		for _, l := range common.Listeners(cfg) {
			if l.Port != port || l.UDP {
				continue
			}
			if l.SSL != tls {
				return fmt.Errorf("端口 %d 已被 %s 用于另一协议", port, filepath.Base(path))
			}
			shared = true
		}
	}
	if !shared && n.mode == "host" {
		return checkHostPort(port)
	}
	return nil
}

func checkHostPort(port int) error {
	ln, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		return fmt.Errorf("宿主机端口 %d 已占用或无法绑定：%w", port, err)
	}
	return ln.Close()
}
