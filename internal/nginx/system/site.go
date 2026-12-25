package system

import (
	"crypto/sha256"
	"fmt"
	"net"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/config"
	"snail_tool/internal/nginx/ssl"
)

// site is the form model used when creating new sites and when presenting the
// editable fields of an existing site. It is never serialized into a config
// file: existing files are always re-parsed from their native directives.
type site struct {
	Name, Kind, Target, Cert, Key         string
	Port, TLS, Timeout, Size, Rate, Cache int
	Redirect, Socket, Buffer, Host        bool
	Independent                           bool
	Routes, Headers, Allow, Auth          string
	Local                                 common.Overrides
}

var headerRE = regexp.MustCompile(`^[A-Za-z0-9-]+=[a-zA-Z0-9_./:@+ -]+$`)

func (s site) stream() bool { return s.Kind == "tcp" || s.Kind == "udp" }
func (s site) layout() common.Layout {
	if s.Independent {
		return common.Inline
	}
	return common.Shared
}
func (s site) render() (string, error) {
	return s.renderFor(s.layout())
}

func (s site) renderFor(layout common.Layout) (string, error) {
	if !domain(strings.TrimPrefix(s.Name, "*.")) || !port(s.Port) || s.Timeout < 1 || s.Timeout > 86400 || s.Size < 0 || s.Rate < 0 || s.Cache < 0 {
		return "", fmt.Errorf("名称、监听端口或高级参数无效")
	}
	var b, pre strings.Builder
	if s.stream() {
		h, p, e := net.SplitHostPort(s.Target)
		n, _ := strconv.Atoi(p)
		if e != nil || (!domain(h) && net.ParseIP(h) == nil) || !port(n) || net.JoinHostPort(h, strconv.Itoa(n)) != s.Target {
			return "", fmt.Errorf("请输入目标 host:port")
		}
		udp := ""
		if s.Kind == "udp" {
			udp = " udp"
		}
		fmt.Fprintf(&pre, "server {\n    listen %d%s;\n    proxy_pass %s;\n    proxy_timeout %ds;\n}\n", s.Port, udp, s.Target, s.Timeout)
		return pre.String(), nil
	}
	id := fmt.Sprintf("snail_%x", sha256.Sum256([]byte(s.Name)))[:20]
	if s.Rate > 0 {
		fmt.Fprintf(&pre, "limit_req_zone $binary_remote_addr zone=%s_rate:10m rate=%dr/s;\n", id, s.Rate)
	}
	if s.Cache > 0 {
		fmt.Fprintf(&pre, "proxy_cache_path /var/cache/%s keys_zone=%s:10m max_size=512m inactive=1h;\n", id, id)
	}
	if s.Cert != "" {
		if !pathOK(s.Cert) || !pathOK(s.Key) || !port(s.TLS) || s.TLS == s.Port {
			return "", fmt.Errorf("证书、私钥路径或 HTTPS 端口无效")
		}
	}
	proxy := common.Proxy{Dir: common.SystemDir, Layout: layout, Local: s.Local, Name: s.Name, Cert: s.Cert, Key: s.Key, Webroot: ssl.AcmeWebroot,
		Port: s.Port, TLS: s.TLS, SizeMB: s.Size, Timeout: s.Timeout,
		Redirect: s.Redirect, Socket: s.Socket, Host: s.Host, Buffer: s.Buffer}
	if s.Kind == "proxy" {
		if err := proxy.StartServer(&b); err != nil {
			return "", err
		}
	} else {
		http := fmt.Sprintf("    listen %d;\n    server_name %s;\n    location ^~ /.well-known/acme-challenge/ { root %s; auth_basic off; allow all; }\n", s.Port, s.Name, ssl.AcmeWebroot)
		fmt.Fprintln(&b, "server {")
		fmt.Fprint(&b, http)
		if s.Cert != "" {
			if s.Redirect {
				suffix := ""
				if s.TLS != 443 {
					suffix = fmt.Sprintf(":%d", s.TLS)
				}
				fmt.Fprintf(&b, "    location / { return 301 https://$host%s$request_uri; }\n}\nserver {\n    server_name %s;\n", suffix, s.Name)
			}
			fmt.Fprintf(&b, "    listen %d ssl;\n    ssl_certificate %s;\n    ssl_certificate_key %s;\n", s.TLS, s.Cert, s.Key)
		}
	}
	fmt.Fprintf(&b, "    access_log /var/log/nginx/snail-%s.log;\n", strings.ReplaceAll(s.Name, "*.", "wildcard-"))
	if s.Kind != "proxy" {
		fmt.Fprintf(&b, "    client_max_body_size %dm;\n", s.Size)
	}
	if s.Rate > 0 {
		fmt.Fprintf(&b, "    limit_req zone=%s_rate burst=10 nodelay;\n", id)
	}
	if s.Auth != "" {
		if !pathOK(s.Auth) {
			return "", fmt.Errorf("认证文件路径无效")
		}
		fmt.Fprintf(&b, "    auth_basic \"Restricted\";\n    auth_basic_user_file %s;\n", s.Auth)
	}
	for _, a := range split(s.Allow) {
		_, e := netip.ParsePrefix(a)
		if e != nil && net.ParseIP(a) == nil {
			return "", fmt.Errorf("IP 或网段无效：%q", a)
		}
		fmt.Fprintf(&b, "    allow %s;\n", a)
	}
	if s.Allow != "" {
		fmt.Fprintln(&b, "    deny all;")
	}
	switch s.Kind {
	case "static", "spa", "index":
		if !pathOK(s.Target) {
			return "", fmt.Errorf("网站目录必须为规范绝对路径")
		}
		fmt.Fprintf(&b, "    root %s;\n    index index.html;\n", s.Target)
		if s.Kind == "index" {
			fmt.Fprintln(&b, "    autoindex on;")
		} else {
			fallback := "=404"
			if s.Kind == "spa" {
				fallback = "/index.html"
			}
			fmt.Fprintf(&b, "    location / { try_files $uri $uri/ %s; }\n", fallback)
		}
	case "proxy":
		if layout == common.Shared {
			if err := s.writeHeaders(&b, "    "); err != nil {
				return "", err
			}
		}
		for i, r := range append([]string{"/=" + s.Target}, split(s.Routes)...) {
			path, target, ok := strings.Cut(r, "=")
			if !ok || i > 0 && (!pathRE.MatchString(path) || strings.Contains(path, "..")) {
				return "", fmt.Errorf("路径规则无效：%q", r)
			}
			upstream, e := normalize(target)
			if strings.Contains(target, "|") {
				pool := fmt.Sprintf("%s_%d", id, i)
				fmt.Fprintf(&pre, "upstream %s {\n", pool)
				for _, addr := range strings.Split(target, "|") {
					u, err := normalize(addr)
					if err != nil || !strings.HasPrefix(u, "http://") {
						return "", fmt.Errorf("负载均衡请使用 HTTP 目标")
					}
					fmt.Fprintf(&pre, "    server %s;\n", strings.TrimPrefix(u, "http://"))
				}
				fmt.Fprintln(&pre, "}")
				upstream = "http://" + pool
			} else if e != nil {
				return "", e
			}
			if err := proxy.StartLocation(&b, path, upstream); err != nil {
				return "", err
			}
			if strings.HasPrefix(upstream, "https://") {
				bundle := "/etc/ssl/certs/ca-certificates.crt"
				for _, p := range []string{bundle, "/etc/pki/tls/certs/ca-bundle.crt", "/etc/ssl/cert.pem", "/etc/ssl/ca-bundle.pem"} {
					if stat, err := os.Stat(p); err == nil && stat.Mode().IsRegular() {
						bundle = p
						break
					}
				}
				fmt.Fprintf(&b, "        proxy_ssl_server_name on;\n        proxy_ssl_verify on;\n        proxy_ssl_verify_depth 4;\n        proxy_ssl_trusted_certificate %s;\n", bundle)
			}
			if layout != common.Shared {
				if err := s.writeHeaders(&b, "        "); err != nil {
					return "", err
				}
			}
			if s.Cache > 0 {
				if !s.Buffer || s.Socket || s.Auth != "" {
					return "", fmt.Errorf("缓存需要开启缓冲、关闭 WebSocket 和 Basic Auth")
				}
				fmt.Fprintf(&b, "        proxy_cache %s;\n        proxy_cache_key \"$scheme|$host|$proxy_host|$request_uri\";\n        proxy_cache_bypass $http_authorization $http_cookie;\n        proxy_no_cache $http_authorization $http_cookie;\n        proxy_cache_valid 200 %dm;\n", id, s.Cache)
			}
			fmt.Fprintln(&b, "    }")
		}
	default:
		return "", fmt.Errorf("未知站点类型")
	}
	return pre.String() + b.String() + "}\n", nil
}

// decode inspects native nginx configuration and converts it to the form
// model. No metadata is stored in or required from the file.
func decode(data string) (site, bool) {
	parsed, err := common.InspectSource(data, "site.conf", "http")
	if err != nil || parsed == nil {
		return site{}, false
	}
	switch parsed.Kind {
	case "proxy", "static", "spa", "index", "tcp", "udp":
	default:
		return site{}, false
	}
	return siteFromParsed(parsed), true
}

func siteFromParsed(parsed *common.Site) site {
	s := site{
		Name:        parsed.Name,
		Kind:        parsed.Kind,
		Target:      common.ShortTarget(parsed.Target),
		Cert:        parsed.Cert,
		Key:         parsed.Key,
		Port:        parsed.Port,
		TLS:         parsed.TLSPort,
		Redirect:    parsed.Redirect,
		Socket:      parsed.Socket,
		Host:        parsed.Host,
		Independent: parsed.Source == common.SourceIndependent,
		Rate:        parsed.Rate,
		Cache:       parsed.Cache,
		Auth:        parsed.Auth,
		Allow:       strings.Join(parsed.Allow, ","),
		Size:        1024,
		Timeout:     300,
		Buffer:      true,
	}
	if parsed.Stream() {
		s.Buffer = false
	}
	if parsed.Overrides.SizeSet {
		s.Size = parsed.SizeMB
		s.Local.Size = true
	}
	if parsed.Overrides.TimeoutSet {
		s.Timeout = parsed.Timeout
		if s.Timeout == 0 {
			s.Timeout = 300
		}
		s.Local.Timeout = true
	}
	if parsed.Overrides.BufferSet {
		s.Buffer = parsed.Buffer
		s.Local.Buffer = true
	} else if !s.Independent && parsed.Kind == "proxy" {
		// common/proxy.conf sets proxy_buffering off.
		s.Buffer = false
	}
	if s.Independent {
		if !parsed.Overrides.BufferSet && parsed.Kind == "proxy" {
			s.Buffer = true
		}
		if s.Size == 0 && !parsed.Overrides.SizeSet {
			s.Size = 1024
		}
		if s.Timeout == 0 {
			s.Timeout = 300
		}
	}
	if s.TLS == 0 && s.Cert != "" {
		s.TLS = 443
	}
	if s.TLS == 0 && !s.stream() {
		s.TLS = 443
	}
	if s.Port == 0 {
		s.Port = 80
	}
	if parsed.Name == "" {
		s.Name = ""
	}
	// Custom headers exclude the standard proxy headers emitted by templates.
	standard := map[string]bool{
		"host": true, "upgrade": true, "connection": true,
		"x-real-ip": true, "x-forwarded-for": true, "x-forwarded-proto": true,
		"x-forwarded-host": true, "x-forwarded-port": true,
	}
	var headers []string
	for _, h := range parsed.Headers {
		if standard[strings.ToLower(h.Name)] {
			continue
		}
		headers = append(headers, h.Name+"="+h.Value)
	}
	s.Headers = strings.Join(headers, ",")
	var routes []string
	for _, r := range parsed.Routes {
		routes = append(routes, r.Path+"="+r.Target)
	}
	s.Routes = strings.Join(routes, ",")
	return s
}

func (s site) writeHeaders(b *strings.Builder, indent string) error {
	for _, v := range split(s.Headers) {
		if !headerRE.MatchString(v) {
			return fmt.Errorf("请求头格式无效")
		}
		k, val, _ := strings.Cut(v, "=")
		fmt.Fprintf(b, "%sproxy_set_header %s \"%s\";\n", indent, k, val)
	}
	return nil
}

// applySiteChanges updates an existing native configuration in place by
// editing only the directives affected by the form changes. Comments,
// formatting and custom directives are preserved.
func applySiteChanges(source string, old site, next site) (string, error) {
	parsed, err := common.InspectSource(source, "site.conf", "http")
	if err != nil {
		return "", err
	}
	if old.Kind != next.Kind {
		return "", fmt.Errorf("已有站点不支持自动切换站点类型，请手动编辑配置")
	}
	out := source
	refresh := func() error {
		var e error
		parsed, e = common.InspectSource(out, "site.conf", "http")
		return e
	}
	// Domain / server_name.
	if old.Name != next.Name {
		// Update the primary server and any companion server blocks (for
		// example an HTTP -> HTTPS redirect server) carrying the old name.
		cfg, err := config.Parse(out)
		if err != nil {
			return "", err
		}
		var targets []*config.Directive
		for _, s := range cfg.Servers() {
			matches := len(cfg.Servers()) == 1
			for _, sn := range s.ChildrenNamed("server_name") {
				for _, arg := range sn.Args {
					if arg.Value == old.Name {
						matches = true
					}
				}
			}
			if matches {
				targets = append(targets, s)
			}
		}
		if len(targets) == 0 {
			return "", fmt.Errorf("找不到 server 块")
		}
		for range targets {
			cfg, err = config.Parse(out)
			if err != nil {
				return "", err
			}
			// Re-find a server still carrying the old name; fall back to the
			// first server block.
			var server *config.Directive
			for _, s := range cfg.Servers() {
				for _, sn := range s.ChildrenNamed("server_name") {
					for _, arg := range sn.Args {
						if arg.Value == old.Name {
							server = s
						}
					}
				}
			}
			if server == nil {
				if len(cfg.Servers()) > 0 {
					server = cfg.Servers()[0]
				} else {
					return "", fmt.Errorf("找不到 server 块")
				}
			}
			if out, err = common.SetServerName(out, server, next.Name); err != nil {
				return "", err
			}
		}
		if err = refresh(); err != nil {
			return "", err
		}
	}
	// Listen ports.
	if old.Port != next.Port {
		port := old.Port
		if port == 0 {
			port = parsed.Port
		}
		if port == 0 {
			return "", fmt.Errorf("找不到 HTTP 监听端口")
		}
		if out, err = common.SetListenPort(out, parsed.Config, port, next.Port); err != nil {
			return "", err
		}
		if err = refresh(); err != nil {
			return "", err
		}
	}
	if old.Cert != "" && next.Cert != "" && old.TLS != next.TLS {
		port := old.TLS
		if port == 0 {
			port = parsed.TLSPort
		}
		if port == 0 {
			return "", fmt.Errorf("找不到 HTTPS 监听端口")
		}
		if out, err = common.SetListenPort(out, parsed.Config, port, next.TLS); err != nil {
			return "", err
		}
		if err = refresh(); err != nil {
			return "", err
		}
		if next.Redirect {
			if out, err = updateRedirectPort(out, parsed, next.TLS); err != nil {
				return "", err
			}
			if err = refresh(); err != nil {
				return "", err
			}
		}
	}
	// Proxy target.
	if old.Target != next.Target && next.Kind == "proxy" {
		if parsed.UpstreamRef != "" {
			return "", fmt.Errorf("代理目标引用 upstream %s，请单独管理上游或手动编辑", parsed.UpstreamRef)
		}
		if parsed.Dynamic || strings.Contains(next.Target, "$") {
			return "", fmt.Errorf("代理目标为动态变量表达式，请手动编辑")
		}
		if strings.Contains(next.Target, "|") {
			return "", fmt.Errorf("多目标负载均衡请手动编辑")
		}
		target, err := normalize(next.Target)
		if err != nil {
			return "", err
		}
		if out, err = common.SetProxyTargetInSite(out, parsed, target); err != nil {
			return "", err
		}
		if err = refresh(); err != nil {
			return "", err
		}
	}
	// Certificate paths and HTTPS on/off.
	httpsToggled := false
	if old.Cert != next.Cert || old.Key != next.Key {
		switch {
		case old.Cert == "" && next.Cert != "":
			if !pathOK(next.Cert) || !pathOK(next.Key) {
				return "", fmt.Errorf("证书、私钥路径无效")
			}
			if next.TLS == 0 {
				next.TLS = 443
			}
			if next.TLS == next.Port {
				return "", fmt.Errorf("HTTPS 端口不能与 HTTP 端口相同")
			}
			if server := parsed.PrimaryServer(); server == nil {
				return "", fmt.Errorf("找不到 server 块")
			} else if out, err = common.EnableHTTPS(out, parsed.Config, server, next.TLS, next.Cert, next.Key, next.Name, ssl.AcmeWebroot, next.Redirect); err != nil {
				return "", err
			}
			httpsToggled = true
			if err = refresh(); err != nil {
				return "", err
			}
		case old.Cert != "" && next.Cert == "":
			if server := parsed.PrimaryServer(); server == nil {
				return "", fmt.Errorf("找不到 server 块")
			} else if out, err = common.DisableHTTPS(out, parsed.Config, server); err != nil {
				return "", err
			}
			httpsToggled = true
			if err = refresh(); err != nil {
				return "", err
			}
		default:
			if server := parsed.PrimaryServer(); server == nil || parsed.Cert == "" {
				return "", fmt.Errorf("已有站点未启用 HTTPS，请手动编辑配置")
			} else if out, err = common.SetCertificate(out, server, next.Cert, next.Key); err != nil {
				return "", err
			}
			if err = refresh(); err != nil {
				return "", err
			}
		}
	}
	// Advanced overrides. In shared mode empty Local means inherit.
	applyOverride := func(key, newVal string, changed bool) error {
		if !changed {
			return nil
		}
		if parsed.Source == common.SourceCustom || parsed.Source == common.SourceUnknown {
			return fmt.Errorf("站点引用了自定义公共配置，无法可靠判断继承关系，请手动编辑高级参数")
		}
		val := ""
		if next.Independent || (key == "size" && next.Local.Size) || (key == "timeout" && next.Local.Timeout) || (key == "buffer" && next.Local.Buffer) {
			val = newVal
		}
		out, err = common.SetOverride(out, parsed, key, val)
		if err != nil {
			return err
		}
		return refresh()
	}
	sizeVal := strconv.Itoa(next.Size) + "m"
	if next.Size == 0 {
		sizeVal = "0"
	}
	timeoutVal := strconv.Itoa(next.Timeout) + "s"
	bufferVal := "off"
	if next.Buffer {
		bufferVal = "on"
	}
	if old.Size != next.Size || old.Local.Size != next.Local.Size || old.Independent != next.Independent {
		if err = applyOverride("size", sizeVal, true); err != nil {
			return "", err
		}
	}
	if old.Timeout != next.Timeout || old.Local.Timeout != next.Local.Timeout || old.Independent != next.Independent {
		if err = applyOverride("timeout", timeoutVal, true); err != nil {
			return "", err
		}
	}
	if old.Buffer != next.Buffer || old.Local.Buffer != next.Local.Buffer || old.Independent != next.Independent {
		if err = applyOverride("buffer", bufferVal, true); err != nil {
			return "", err
		}
	}
	// Host / WebSocket headers are stored at server level in shared configs.
	applyHeader := func(name, oldVal, newVal string) error {
		if newVal == "" {
			out, err = common.SetHeader(out, parsed.PrimaryServer(), name, "")
		} else {
			out, err = common.SetHeader(out, parsed.PrimaryServer(), name, newVal)
		}
		if err != nil {
			return err
		}
		return refresh()
	}
	if old.Host != next.Host {
		val := ""
		if next.Host {
			val = "$host"
		}
		if err = applyHeader("Host", "", val); err != nil {
			return "", err
		}
	}
	if old.Socket != next.Socket {
		oldUp, oldConn := "", ""
		if old.Socket {
			oldUp, oldConn = "$http_upgrade", "$connection_upgrade"
		}
		newUp, newConn := "", ""
		if next.Socket {
			newUp, newConn = "$http_upgrade", "$connection_upgrade"
		}
		if err = applyHeader("Upgrade", oldUp, newUp); err != nil {
			return "", err
		}
		if err = applyHeader("Connection", oldConn, newConn); err != nil {
			return "", err
		}
	}
	if old.Headers != next.Headers {
		oldHeaders := parseHeaderSpecs(old.Headers)
		newHeaders := parseHeaderSpecs(next.Headers)
		for name, value := range newHeaders {
			if oldHeaders[name] == value {
				continue
			}
			if err = applyHeader(name, oldHeaders[name], value); err != nil {
				return "", err
			}
		}
		for name := range oldHeaders {
			if _, ok := newHeaders[name]; !ok {
				if err = applyHeader(name, oldHeaders[name], ""); err != nil {
					return "", err
				}
			}
		}
	}
	if old.Routes != next.Routes {
		if out, err = applyRouteChanges(out, parsed, old.Routes, next.Routes); err != nil {
			return "", err
		}
		if err = refresh(); err != nil {
			return "", err
		}
	}
	if old.Allow != next.Allow {
		if out, err = applyAllowChanges(out, parsed, next.Allow); err != nil {
			return "", err
		}
		if err = refresh(); err != nil {
			return "", err
		}
	}
	if old.Auth != next.Auth {
		if out, err = applyAuthChanges(out, parsed, next.Auth); err != nil {
			return "", err
		}
		if err = refresh(); err != nil {
			return "", err
		}
	}
	if old.Rate != next.Rate || old.Cache != next.Cache || (!httpsToggled && old.Redirect != next.Redirect) {
		return "", fmt.Errorf("该修改涉及结构变化，请使用手动编辑以保留现有配置")
	}
	return out, nil
}

func parseRouteSpecs(spec string) (map[string]string, []string, error) {
	out := map[string]string{}
	var order []string
	for _, item := range split(spec) {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		path, target, ok := strings.Cut(item, "=")
		if !ok || !pathRE.MatchString(path) || strings.Contains(path, "..") || target == "" {
			return nil, nil, fmt.Errorf("路径规则无效：%q", item)
		}
		if _, exists := out[path]; exists {
			return nil, nil, fmt.Errorf("路径规则重复：%s", path)
		}
		out[path] = target
		order = append(order, path)
	}
	return out, order, nil
}

func applyRouteChanges(source string, parsed *common.Site, oldSpec, newSpec string) (string, error) {
	oldRoutes, _, err := parseRouteSpecs(oldSpec)
	if err != nil {
		return "", err
	}
	newRoutes, newOrder, err := parseRouteSpecs(newSpec)
	if err != nil {
		return "", err
	}
	out := source
	// Remove routes that no longer exist.
	for path := range oldRoutes {
		if _, ok := newRoutes[path]; ok {
			continue
		}
		server := parsed.PrimaryServer()
		loc := config.FindLocation(server, path)
		if loc == nil {
			return "", fmt.Errorf("找不到路径 %s 的 location 块", path)
		}
		// Only remove a location that contains nothing but proxy_pass.
		if len(loc.Children) != 1 || loc.Children[0].Name != "proxy_pass" {
			return "", fmt.Errorf("路径 %s 包含自定义指令，请手动编辑", path)
		}
		edit := config.RemoveBlock(out, loc)
		if out, err = config.ApplyEdits(out, []config.Edit{edit}); err != nil {
			return "", err
		}
		if parsed, err = common.InspectSource(out, "site.conf", "http"); err != nil {
			return "", err
		}
	}
	// Add or update routes in order.
	for _, path := range newOrder {
		target := newRoutes[path]
		if strings.Contains(target, "$") || strings.Contains(target, "|") {
			return "", fmt.Errorf("路径 %s 的目标为动态表达式或多目标，请手动编辑", path)
		}
		normalized, err := normalize(target)
		if err != nil {
			return "", err
		}
		server := parsed.PrimaryServer()
		loc := config.FindLocation(server, path)
		if loc != nil {
			pp := loc.FirstChild("proxy_pass")
			if pp == nil {
				return "", fmt.Errorf("路径 %s 的 location 没有 proxy_pass", path)
			}
			if pp.Arg(0) == normalized {
				continue
			}
			if out, err = common.SetProxyTarget(out, pp, normalized); err != nil {
				return "", err
			}
		} else {
			edit, err := config.InsertBlock(out, server, "location", []string{path}, "proxy_pass "+normalized+";")
			if err != nil {
				return "", err
			}
			if out, err = config.ApplyEdits(out, []config.Edit{edit}); err != nil {
				return "", err
			}
		}
		if parsed, err = common.InspectSource(out, "site.conf", "http"); err != nil {
			return "", err
		}
	}
	return out, nil
}

func applyAllowChanges(source string, parsed *common.Site, spec string) (string, error) {
	server := parsed.PrimaryServer()
	if server == nil {
		return "", fmt.Errorf("找不到 server 块")
	}
	out, err := common.RemoveDirectiveInBlock(source, server, "allow", "deny")
	if err != nil {
		return "", err
	}
	if parsed, err = common.InspectSource(out, "site.conf", "http"); err != nil {
		return "", err
	}
	server = parsed.PrimaryServer()
	var argsList [][]string
	for _, a := range split(spec) {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if _, err := netip.ParsePrefix(a); err != nil {
			if net.ParseIP(a) == nil {
				return "", fmt.Errorf("IP 或网段无效：%q", a)
			}
		}
		argsList = append(argsList, []string{"allow", a})
	}
	if len(argsList) > 0 {
		argsList = append(argsList, []string{"deny", "all"})
	}
	for _, args := range argsList {
		edit, err := config.InsertDirective(out, server, args[0], args[1:]...)
		if err != nil {
			return "", err
		}
		if out, err = config.ApplyEdits(out, []config.Edit{edit}); err != nil {
			return "", err
		}
		if parsed, err = common.InspectSource(out, "site.conf", "http"); err != nil {
			return "", err
		}
		server = parsed.PrimaryServer()
	}
	return out, nil
}

func applyAuthChanges(source string, parsed *common.Site, auth string) (string, error) {
	server := parsed.PrimaryServer()
	if server == nil {
		return "", fmt.Errorf("找不到 server 块")
	}
	if auth == "" {
		return common.RemoveDirectiveInBlock(source, server, "auth_basic", "auth_basic_user_file")
	}
	if !pathOK(auth) {
		return "", fmt.Errorf("认证文件路径无效")
	}
	out, err := common.SetDirectiveInBlock(source, server, "auth_basic", "Restricted")
	if err != nil {
		return "", err
	}
	if parsed, err = common.InspectSource(out, "site.conf", "http"); err != nil {
		return "", err
	}
	return common.SetDirectiveInBlock(out, parsed.PrimaryServer(), "auth_basic_user_file", auth)
}

func parseHeaderSpecs(spec string) map[string]string {
	out := map[string]string{}
	for _, item := range split(spec) {
		k, v, ok := strings.Cut(strings.TrimSpace(item), "=")
		if ok && k != "" {
			out[k] = v
		}
	}
	return out
}

// updateRedirectPort keeps HTTP -> HTTPS redirect URLs in sync when the HTTPS
// listen port changes on an existing site.
func updateRedirectPort(source string, parsed *common.Site, tlsPort int) (string, error) {
	if parsed == nil || parsed.Config == nil {
		return source, nil
	}
	var edits []config.Edit
	for _, d := range parsed.Config.DirectivesNamed("return") {
		args := d.ArgsValues()
		if len(args) == 0 {
			continue
		}
		urlIndex := -1
		for i, arg := range args {
			if strings.HasPrefix(strings.ToLower(arg), "https://") {
				urlIndex = i
				break
			}
		}
		if urlIndex < 0 {
			continue
		}
		rawURL := args[urlIndex]
		rest := rawURL[len("https://"):]
		hostVar := "$server_name"
		if strings.HasPrefix(rest, "$host") {
			hostVar = "$host"
			rest = strings.TrimPrefix(rest, "$host")
			if strings.HasPrefix(rest, ":") {
				if idx := strings.IndexAny(rest, "$/"); idx >= 0 {
					rest = rest[idx:]
				} else {
					rest = ""
				}
			}
		} else if strings.HasPrefix(rest, "$server_name") {
			rest = strings.TrimPrefix(rest, "$server_name")
			if strings.HasPrefix(rest, ":") {
				if idx := strings.IndexAny(rest, "$/"); idx >= 0 {
					rest = rest[idx:]
				} else {
					rest = ""
				}
			}
		} else {
			continue
		}
		newURL := "https://" + hostVar
		if tlsPort != 443 && tlsPort != 0 {
			newURL += ":" + strconv.Itoa(tlsPort)
		}
		newURL += rest
		newArgs := append([]string{}, args...)
		newArgs[urlIndex] = newURL
		edit, err := config.SetDirective(source, d, "return", newArgs...)
		if err != nil {
			return "", err
		}
		edits = append(edits, edit)
	}
	if len(edits) == 0 {
		return source, nil
	}
	return config.ApplyEdits(source, edits)
}
