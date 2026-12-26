package common

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"snail_tool/internal/nginx/config"
	"snail_tool/internal/nginx/templates"
)

// ApplyEdits is a convenience wrapper around config.ApplyEdits.
func ApplyEdits(source string, edits []config.Edit) (string, error) {
	return config.ApplyEdits(source, edits)
}

// ListenPorts returns the distinct non-zero listen ports in a configuration.
func ListenPorts(cfg *config.Config) []int {
	seen := map[int]bool{}
	var ports []int
	for _, d := range cfg.DirectivesNamed("listen") {
		l := parseListen(d)
		if l.Port != 0 && !seen[l.Port] {
			seen[l.Port] = true
			ports = append(ports, l.Port)
		}
	}
	sort.Ints(ports)
	return ports
}

// SetListenPort updates every listen directive using oldPort (typically both
// IPv4 and IPv6 entries), preserving addresses, flags and formatting.
func SetListenPort(source string, cfg *config.Config, oldPort, newPort int) (string, error) {
	if newPort < 1 || newPort > 65535 {
		return "", fmt.Errorf("监听端口无效")
	}
	var edits []config.Edit
	for _, d := range cfg.DirectivesNamed("listen") {
		l := parseListen(d)
		if l.Port != oldPort || len(d.Args) == 0 {
			continue
		}
		tok := d.Args[0]
		replacement := replaceListenPort(source[tok.Start:tok.End], oldPort, newPort)
		if replacement == "" {
			continue
		}
		edits = append(edits, config.Edit{Start: tok.Start, End: tok.End, Text: replacement})
	}
	if len(edits) == 0 {
		return "", fmt.Errorf("未找到监听端口 %d", oldPort)
	}
	return config.ApplyEdits(source, edits)
}

// SetListenDirectivePort changes the port of one specific listen directive.
func SetListenDirectivePort(source string, d *config.Directive, newPort int) (string, error) {
	if d == nil || d.Name != "listen" || len(d.Args) == 0 {
		return "", fmt.Errorf("不是 listen 指令")
	}
	if newPort < 1 || newPort > 65535 {
		return "", fmt.Errorf("监听端口无效")
	}
	l := parseListen(d)
	if l.Port == 0 {
		return "", fmt.Errorf("该 listen 指令没有可替换的端口")
	}
	tok := d.Args[0]
	replacement := replaceListenPort(source[tok.Start:tok.End], l.Port, newPort)
	if replacement == "" {
		return "", fmt.Errorf("无法替换 listen 端口")
	}
	return config.ApplyEdits(source, []config.Edit{{Start: tok.Start, End: tok.End, Text: replacement}})
}

func replaceListenPort(raw string, oldPort, newPort int) string {
	oldStr := strconv.Itoa(oldPort)
	newStr := strconv.Itoa(newPort)
	// Replace only the trailing :port or bare port so IPv6 brackets and
	// addresses remain intact. Quoted listen values keep their quotes.
	if strings.HasSuffix(raw, ":"+oldStr) {
		return strings.TrimSuffix(raw, ":"+oldStr) + ":" + newStr
	}
	if raw == oldStr {
		return newStr
	}
	if strings.HasSuffix(raw, ":"+oldStr+`"`) || strings.HasSuffix(raw, ":"+oldStr+"'") {
		quote := raw[len(raw)-1:]
		return strings.TrimSuffix(raw, ":"+oldStr+quote) + ":" + newStr + quote
	}
	if raw == `"`+oldStr+`"` || raw == "'"+oldStr+"'" {
		return raw[:1] + newStr + raw[len(raw)-1:]
	}
	return ""
}

// SetProxyTarget replaces the proxy_pass argument of a location or server.
func SetProxyTarget(source string, location *config.Directive, newTarget string) (string, error) {
	var d *config.Directive
	if location != nil && location.Name == "location" {
		d = location.FirstChild("proxy_pass")
	} else if location != nil && location.Name == "proxy_pass" {
		d = location
	}
	if d == nil || len(d.Args) == 0 {
		return "", fmt.Errorf("找不到 proxy_pass 指令")
	}
	old := d.Args[0].Value
	if strings.Contains(old, "$") {
		return "", fmt.Errorf("代理目标为动态变量表达式，禁止自动覆盖：%s", old)
	}
	edit, err := config.ReplaceArgument(source, d, 0, newTarget)
	if err != nil {
		return "", err
	}
	return config.ApplyEdits(source, []config.Edit{edit})
}

// SetProxyTargetInSite updates the primary proxy_pass target of site.
func SetProxyTargetInSite(source string, site *Site, newTarget string) (string, error) {
	if site == nil {
		return "", fmt.Errorf("缺少站点信息")
	}
	if site.MainLocation != nil && site.MainLocation.ProxyPass != nil {
		return SetProxyTarget(source, site.MainLocation.ProxyPass, newTarget)
	}
	if site.MainServer != nil && site.MainServer.ProxyPass != nil {
		return SetProxyTarget(source, site.MainServer.ProxyPass, newTarget)
	}
	return "", fmt.Errorf("站点没有可修改的 proxy_pass 指令")
}

// SetDirectiveInBlock updates the first direct child named name in block, or
// inserts a new directive when none exists. Multiple direct matches are
// rejected to avoid silently changing only one duplicate.
func SetDirectiveInBlock(source string, block *config.Directive, name string, args ...string) (string, error) {
	if block == nil || !block.Block {
		return "", fmt.Errorf("目标不是配置块")
	}
	matches := block.ChildrenNamed(name)
	switch len(matches) {
	case 0:
		edit, err := config.InsertDirective(source, block, name, args...)
		if err != nil {
			return "", err
		}
		return config.ApplyEdits(source, []config.Edit{edit})
	case 1:
		edit, err := config.SetDirective(source, matches[0], name, args...)
		if err != nil {
			return "", err
		}
		return config.ApplyEdits(source, []config.Edit{edit})
	default:
		return "", fmt.Errorf("%s 在目标配置块中重复出现，请手动编辑", name)
	}
}

// RemoveDirectiveInBlock removes every direct child with one of the names.
func RemoveDirectiveInBlock(source string, block *config.Directive, names ...string) (string, error) {
	if block == nil {
		return source, nil
	}
	want := map[string]bool{}
	for _, name := range names {
		want[name] = true
	}
	var edits []config.Edit
	for _, child := range block.Children {
		if want[child.Name] {
			edits = append(edits, config.RemoveDirective(source, child))
		}
	}
	if len(edits) == 0 {
		return source, nil
	}
	return config.ApplyEdits(source, edits)
}

// SetServerName replaces the server_name directive on a server block.
func SetServerName(source string, server *config.Directive, names ...string) (string, error) {
	if server == nil {
		return "", fmt.Errorf("缺少 server 块")
	}
	return SetDirectiveInBlock(source, server, "server_name", names...)
}

// SetCertificate updates ssl_certificate and ssl_certificate_key.
func SetCertificate(source string, server *config.Directive, cert, key string) (string, error) {
	if server == nil {
		return "", fmt.Errorf("缺少 server 块")
	}
	next, err := SetDirectiveInBlock(source, server, "ssl_certificate", cert)
	if err != nil {
		return "", err
	}
	// Re-parse because byte offsets changed.
	cfg, err := config.Parse(next)
	if err != nil {
		return "", err
	}
	server = findEquivalentServer(cfg, server)
	if server == nil {
		return "", fmt.Errorf("修改后无法定位 server 块")
	}
	return SetDirectiveInBlock(next, server, "ssl_certificate_key", key)
}

// findEquivalentServer locates a server block in a re-parsed config by its
// approximate start line and name.
func findEquivalentServer(cfg *config.Config, old *config.Directive) *config.Directive {
	if cfg == nil || old == nil {
		return nil
	}
	servers := cfg.Servers()
	if len(servers) == 1 {
		return servers[0]
	}
	for _, s := range servers {
		if s.Line == old.Line {
			return s
		}
	}
	// Fallback to the closest server by original line.
	best := (*config.Directive)(nil)
	bestDist := int(^uint(0) >> 1)
	for _, s := range servers {
		dist := s.Line - old.Line
		if dist < 0 {
			dist = -dist
		}
		if dist < bestDist {
			bestDist = dist
			best = s
		}
	}
	// Prefer a server with the same server_name when line numbers shifted.
	if oldName := firstChildArg(old, "server_name"); oldName != "" {
		for _, s := range servers {
			if firstChildArg(s, "server_name") == oldName {
				return s
			}
		}
	}
	return best
}

func firstChildArg(d *config.Directive, name string) string {
	if d == nil {
		return ""
	}
	for _, child := range d.ChildrenNamed(name) {
		if len(child.Args) > 0 {
			return child.Args[0].Value
		}
	}
	return ""
}

// SetOverride updates an explicit override in the site's primary location
// (or server when there is no location). key is one of "size", "timeout" or
// "buffer". An empty value removes the explicit directive(s), restoring
// inheritance from common configuration.
func SetOverride(source string, site *Site, key, value string) (string, error) {
	if site == nil {
		return "", fmt.Errorf("缺少站点信息")
	}
	block := site.PrimaryLocation()
	if block == nil {
		block = site.PrimaryServer()
	}
	if block == nil {
		return "", fmt.Errorf("无法定位配置块")
	}
	next := source
	switch key {
	case "size":
		if value == "" {
			return RemoveDirectiveInBlock(next, block, "client_max_body_size")
		}
		next, err := SetDirectiveInBlock(next, block, "client_max_body_size", value)
		return next, err
	case "timeout":
		if value == "" {
			return RemoveDirectiveInBlock(next, block, "proxy_read_timeout", "proxy_send_timeout")
		}
		next, err := SetDirectiveInBlock(next, block, "proxy_read_timeout", value)
		if err != nil {
			return "", err
		}
		cfg, err := config.Parse(next)
		if err != nil {
			return "", err
		}
		block = findBlockByPath(cfg, site, block)
		if block == nil {
			return "", fmt.Errorf("修改后无法定位配置块")
		}
		return SetDirectiveInBlock(next, block, "proxy_send_timeout", value)
	case "buffer":
		if value == "" {
			return RemoveDirectiveInBlock(next, block, "proxy_buffering")
		}
		return SetDirectiveInBlock(next, block, "proxy_buffering", value)
	default:
		return "", fmt.Errorf("未知高级参数：%s", key)
	}
}

// findBlockByPath re-locates the primary location or server after an edit.
func findBlockByPath(cfg *config.Config, site *Site, old *config.Directive) *config.Directive {
	if cfg == nil {
		return nil
	}
	if old != nil && old.Name == "server" {
		return findEquivalentServer(cfg, old)
	}
	servers := cfg.Servers()
	if site != nil && site.MainServer != nil && len(servers) > 0 {
		// Prefer the same server line if available.
		server := findEquivalentServer(cfg, site.MainServer.Directive)
		if server == nil {
			server = servers[0]
		}
		if site.MainLocation != nil {
			if loc := config.FindLocation(server, site.MainLocation.Path); loc != nil {
				return loc
			}
			if len(server.ChildrenNamed("location")) > 0 {
				return server.ChildrenNamed("location")[0]
			}
		}
		return server
	}
	if len(servers) > 0 {
		return servers[0]
	}
	return nil
}

// InlineCommonIncludes replaces known common include directives with the
// corresponding file contents from commonDir, making a shared site
// independent without touching any other directives.
func InlineCommonIncludes(source string, cfg *config.Config, commonDir string) (string, error) {
	var edits []config.Edit
	for _, d := range cfg.DirectivesNamed("include") {
		if len(d.Args) == 0 {
			continue
		}
		inc := d.Args[0].Value
		if !isKnownCommonInclude(inc) {
			continue
		}
		name := filepath.Base(inc)
		data, err := os.ReadFile(filepath.Join(commonDir, name))
		if err != nil {
			if os.IsNotExist(err) {
				data = []byte(templates.Default(name))
			} else {
				return "", fmt.Errorf("读取公共配置 %s 失败：%w", name, err)
			}
		}
		indent := ""
		ls := lineStartOf(source, d.Start)
		for i := ls; i < d.Start && (source[i] == ' ' || source[i] == '\t'); i++ {
			indent += string(source[i])
		}
		body := indentLines(strings.TrimRight(string(data), "\n"), indent)
		// Replace the complete line when the include is on its own line.
		start, end := d.Start, d.End
		lineEnd := end
		for lineEnd < len(source) && source[lineEnd] != '\n' {
			lineEnd++
		}
		if strings.TrimSpace(source[ls:d.Start]) == "" && strings.TrimSpace(source[d.End:lineEnd]) == "" {
			start = ls
			if lineEnd < len(source) {
				lineEnd++
			}
			end = lineEnd
			body += "\n"
		}
		edits = append(edits, config.Edit{Start: start, End: end, Text: body})
	}
	if len(edits) == 0 {
		return source, nil
	}
	return config.ApplyEdits(source, edits)
}

func lineStartOf(source string, pos int) int {
	i := pos
	for i > 0 && source[i-1] != '\n' {
		i--
	}
	return i
}

func indentLines(text, indent string) string {
	if indent == "" {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = indent + line
		}
	}
	return strings.Join(lines, "\n")
}

// directiveKey returns a semantic comparison key so equivalent spellings such
// as 1G and 1024m or 300s and 5m are treated as the same inherited value.
func directiveKey(d *config.Directive, _ string) string {
	args := d.ArgsValues()
	if len(args) > 0 {
		switch d.Name {
		case "client_max_body_size":
			args[0] = strconv.Itoa(SizeToMB(args[0]))
		case "proxy_connect_timeout", "proxy_read_timeout", "proxy_send_timeout",
			"client_body_timeout", "client_header_timeout", "send_timeout", "keepalive_timeout", "proxy_timeout":
			args[0] = strconv.Itoa(DurationSeconds(args[0]))
		case "proxy_buffering":
			args[0] = strings.ToLower(args[0])
		}
	}
	return d.Name + "\x00" + strings.Join(args, "\x00")
}

// RemoveInlinedCommon removes directives in server (including nested
// locations) that are semantically identical to directives in the given
// common files, then ensures include directives are present.
func RemoveInlinedCommon(source string, server *config.Directive, commonDir, includePrefix string) (string, error) {
	if server == nil {
		return "", fmt.Errorf("缺少 server 块")
	}
	commonKeys := map[string]bool{}
	for _, name := range []string{"ssl.conf", "proxy.conf"} {
		data, err := os.ReadFile(filepath.Join(commonDir, name))
		if err != nil {
			if os.IsNotExist(err) {
				data = []byte(templates.Default(name))
			} else {
				return "", err
			}
		}
		cfg, err := config.Parse(string(data))
		if err != nil {
			return "", fmt.Errorf("解析公共配置 %s 失败：%w", name, err)
		}
		for _, d := range cfg.Directives {
			d.Walk(func(child *config.Directive) bool {
				commonKeys[directiveKey(child, string(data))] = true
				return true
			})
		}
	}
	var edits []config.Edit
	var collect func(dirs []*config.Directive)
	collect = func(dirs []*config.Directive) {
		for _, child := range dirs {
			if commonKeys[directiveKey(child, source)] {
				edits = append(edits, config.RemoveDirective(source, child))
				continue
			}
			if child.Block {
				collect(child.Children)
			}
		}
	}
	collect(server.Children)
	next := source
	if len(edits) > 0 {
		var err error
		next, err = config.ApplyEdits(source, edits)
		if err != nil {
			return "", err
		}
	}
	cfg, err := config.Parse(next)
	if err != nil {
		return "", err
	}
	server = findEquivalentServer(cfg, server)
	if server == nil {
		return "", fmt.Errorf("修改后无法定位 server 块")
	}
	// Insert includes as last children; order is not significant for these
	// server-level directives.
	for _, name := range []string{"ssl.conf", "proxy.conf"} {
		inc := includePrefix + "/" + name
		found := false
		for _, d := range server.ChildrenNamed("include") {
			if d.Arg(0) == inc {
				found = true
				break
			}
		}
		if found {
			continue
		}
		edit, err := config.InsertDirective(next, server, "include", inc)
		if err != nil {
			return "", err
		}
		next, err = config.ApplyEdits(next, []config.Edit{edit})
		if err != nil {
			return "", err
		}
		cfg, err = config.Parse(next)
		if err != nil {
			return "", err
		}
		server = findEquivalentServer(cfg, server)
	}
	return next, nil
}

// EnableHTTPS converts an existing HTTP server to serve HTTPS. When redirect
// is true, the HTTP listens are moved into a small redirect server block and
// the original server keeps all of its custom content for HTTPS.
func EnableHTTPS(source string, cfg *config.Config, server *config.Directive, tlsPort int, cert, key, name string, redirect bool) (string, error) {
	return configureHTTPS(source, cfg, server, tlsPort, cert, key, name, redirect, false)
}

// EnableRedirect splits HTTP off an existing TLS server without regenerating
// its certificate, listen flags or HTTP/2 settings.
func EnableRedirect(source string, site *Site, publicPort int) (string, error) {
	if len(site.Servers) != 1 || site.TLSPort == 0 || site.Redirect {
		return "", fmt.Errorf("请核对现有 HTTPS 监听和跳转配置")
	}
	return configureHTTPS(source, site.Config, site.PrimaryServer(), publicPort, site.Cert, site.Key, site.Name, true, true)
}

func configureHTTPS(source string, cfg *config.Config, server *config.Directive, tlsPort int, cert, key, name string, redirect, redirectOnly bool) (string, error) {
	if server == nil {
		return "", fmt.Errorf("缺少 server 块")
	}
	if tlsPort < 1 || tlsPort > 65535 {
		return "", fmt.Errorf("HTTPS 端口无效")
	}
	if cert == "" || key == "" {
		return "", fmt.Errorf("证书和私钥路径不能为空")
	}
	if name == "" {
		for _, sn := range server.ChildrenNamed("server_name") {
			if len(sn.Args) > 0 {
				name = sn.Args[0].Value
				break
			}
		}
	}
	var httpListens []*config.Directive
	for _, d := range server.ChildrenNamed("listen") {
		l := parseListen(d)
		if l.Port != 0 && !l.SSL {
			httpListens = append(httpListens, d)
		}
	}
	if redirect && len(httpListens) == 0 {
		return "", fmt.Errorf("找不到可迁移的 HTTP 监听")
	}
	out := source
	if redirect {
		// Build the HTTP redirect server using the original HTTP listen lines
		// and all server_name values.
		var names []string
		for _, sn := range server.ChildrenNamed("server_name") {
			names = append(names, sn.ArgsValues()...)
		}
		if len(names) == 0 && name != "" {
			names = []string{name}
		}
		var b strings.Builder
		b.WriteString("server {\n")
		for _, d := range httpListens {
			b.WriteString("    ")
			b.WriteString(strings.TrimSpace(out[d.Start:d.End]))
			b.WriteString("\n")
		}
		b.WriteString("    server_name " + strings.Join(names, " ") + ";\n\n")
		var edits []config.Edit
		for _, d := range server.Children {
			if IsACMEInclude(d) || isChallengeLocation(d) {
				b.WriteString("    " + out[d.Start:d.End] + "\n\n")
				edits = append(edits, config.RemoveDirective(out, d))
			}
		}
		host := "$server_name"
		for _, n := range names {
			if strings.HasPrefix(n, "*.") {
				host = "$host"
				break
			}
		}
		portSuffix := HTTPSPortSuffix(tlsPort)
		b.WriteString("    location / {\n        return 308 https://" + host + portSuffix + "$request_uri;\n    }\n}\n")
		for _, d := range httpListens {
			edits = append(edits, config.RemoveDirective(out, d))
		}
		var err error
		if out, err = config.ApplyEdits(out, edits); err != nil {
			return "", err
		}
		cfg, err = config.Parse(out)
		if err != nil {
			return "", err
		}
		server = findEquivalentServer(cfg, server)
		if server == nil {
			return "", fmt.Errorf("修改后无法定位 server 块")
		}
		if redirectOnly {
			return config.ApplyEdits(out, []config.Edit{{Start: server.Start, End: server.Start, Text: b.String() + "\n"}})
		}
		return enableHTTPSAddDirectives(out, cfg, server, tlsPort, cert, key, b.String())
	}
	return enableHTTPSAddDirectives(out, cfg, server, tlsPort, cert, key, "")
}

func enableHTTPSAddDirectives(out string, cfg *config.Config, server *config.Directive, tlsPort int, cert, key, redirectBlock string) (string, error) {
	refresh := func() error {
		var err error
		cfg, err = config.Parse(out)
		if err != nil {
			return err
		}
		server = findEquivalentServer(cfg, server)
		if server == nil {
			return fmt.Errorf("修改后无法定位 server 块")
		}
		return nil
	}
	insert := func(name string, args ...string) error {
		edit, err := config.InsertDirective(out, server, name, args...)
		if err != nil {
			return err
		}
		if out, err = config.ApplyEdits(out, []config.Edit{edit}); err != nil {
			return err
		}
		return refresh()
	}
	hasSSLPort := func(port int) bool {
		for _, d := range server.ChildrenNamed("listen") {
			l := parseListen(d)
			if l.SSL && l.Port == port {
				return true
			}
		}
		return false
	}
	if !hasSSLPort(tlsPort) {
		if err := insert("listen", strconv.Itoa(tlsPort), "ssl"); err != nil {
			return "", err
		}
		if err := insert("listen", "[::]:"+strconv.Itoa(tlsPort), "ssl"); err != nil {
			return "", err
		}
	}
	if server.FirstChild("http2") == nil {
		if err := insert("http2", "on"); err != nil {
			return "", err
		}
	}
	next, err := SetDirectiveInBlock(out, server, "ssl_certificate", cert)
	if err != nil {
		return "", err
	}
	out = next
	if err := refresh(); err != nil {
		return "", err
	}
	next, err = SetDirectiveInBlock(out, server, "ssl_certificate_key", key)
	if err != nil {
		return "", err
	}
	out = next
	if err := refresh(); err != nil {
		return "", err
	}
	if redirectBlock != "" {
		lineStart := lineStartOf(out, server.Start)
		edit := config.Edit{Start: lineStart, End: lineStart, Text: redirectBlock + "\n"}
		out, err = config.ApplyEdits(out, []config.Edit{edit})
		if err != nil {
			return "", err
		}
	}
	return out, nil
}

// DisableHTTPS removes HTTPS listens, certificates and redirect server blocks
// from a site, restoring a single HTTP server that keeps all custom content.
func DisableHTTPS(source string, cfg *config.Config, server *config.Directive) (string, error) {
	if server == nil {
		return "", fmt.Errorf("缺少 server 块")
	}
	// Find a redirect-only HTTP server, if present.
	var redirectServer *config.Directive
	var httpListens []*config.Directive
	for _, s := range cfg.Servers() {
		if s == server {
			continue
		}
		if isRedirectOnlyServer(s) {
			redirectServer = s
			for _, d := range s.ChildrenNamed("listen") {
				if l := parseListen(d); l.Port != 0 && !l.SSL {
					httpListens = append(httpListens, d)
				}
			}
			break
		}
	}
	out := source
	refresh := func() error {
		var err error
		cfg, err = config.Parse(out)
		if err != nil {
			return err
		}
		server = findEquivalentServer(cfg, server)
		if server == nil {
			return fmt.Errorf("修改后无法定位 server 块")
		}
		return nil
	}
	// Ensure the content server has non-SSL listens.
	hasHTTP := false
	for _, d := range server.ChildrenNamed("listen") {
		if l := parseListen(d); l.Port != 0 && !l.SSL {
			hasHTTP = true
			break
		}
	}
	if !hasHTTP {
		if len(httpListens) > 0 {
			for _, d := range httpListens {
				edit, err := config.InsertDirective(out, server, "listen", d.ArgsValues()...)
				if err != nil {
					return "", err
				}
				if out, err = config.ApplyEdits(out, []config.Edit{edit}); err != nil {
					return "", err
				}
				if err = refresh(); err != nil {
					return "", err
				}
			}
		} else {
			for _, args := range [][]string{{"80"}, {"[::]:80"}} {
				edit, err := config.InsertDirective(out, server, "listen", args...)
				if err != nil {
					return "", err
				}
				if out, err = config.ApplyEdits(out, []config.Edit{edit}); err != nil {
					return "", err
				}
				if err = refresh(); err != nil {
					return "", err
				}
			}
		}
	}
	// Remove SSL listens from the content server.
	var edits []config.Edit
	for _, d := range server.ChildrenNamed("listen") {
		if l := parseListen(d); l.SSL {
			edits = append(edits, config.RemoveDirective(out, d))
		}
	}
	if len(edits) > 0 {
		var err error
		if out, err = config.ApplyEdits(out, edits); err != nil {
			return "", err
		}
		if err = refresh(); err != nil {
			return "", err
		}
	}
	out, err := RemoveDirectiveInBlock(out, server, "ssl_certificate", "ssl_certificate_key", "http2")
	if err != nil {
		return "", err
	}
	if err := refresh(); err != nil {
		return "", err
	}
	if redirectServer != nil {
		// Reparse and locate the redirect server again after prior edits.
		var found *config.Directive
		for _, s := range cfg.Servers() {
			if s != server && isRedirectOnlyServer(s) {
				found = s
				break
			}
		}
		if found == nil {
			return "", fmt.Errorf("找不到要移除的 HTTP 跳转配置块")
		}
		// Move the HTTP-01 handler back in the same edit as the redirect removal.
		edits := []config.Edit{config.RemoveBlock(out, found)}
		var handlers []string
		for _, d := range found.Children {
			if IsACMEInclude(d) || isChallengeLocation(d) {
				handlers = append(handlers, out[d.Start:d.End])
			}
		}
		if len(handlers) > 0 {
			for _, d := range server.Children {
				if IsACMEInclude(d) || isChallengeLocation(d) {
					return "", fmt.Errorf("多个 HTTP-01 验证入口，请手动核对")
				}
			}
			insert, e := config.InsertDirectiveText(out, server, handlers...)
			if e != nil {
				return "", e
			}
			edits = append(edits, insert)
		}
		out, err = config.ApplyEdits(out, edits)
		if err != nil {
			return "", err
		}
	}
	return out, nil
}

func isRedirectOnlyServer(s *config.Directive) bool {
	if s == nil || s.Name != "server" {
		return false
	}
	hasRedirect := false
	for _, child := range s.Children {
		switch child.Name {
		case "listen", "server_name", "server_tokens", "access_log":
			continue
		case "location":
			if len(child.Children) == 0 {
				return false
			}
			// ACME location is allowed.
			if child.Arg(0) == "^~" && child.Arg(1) == "/.well-known/acme-challenge/" {
				continue
			}
			if ret := child.FirstChild("return"); ret != nil && isHTTPSRedirect(ret) {
				hasRedirect = true
				continue
			}
			return false
		case "return":
			if isHTTPSRedirect(child) {
				hasRedirect = true
				continue
			}
			return false
		case "include":
			if !IsACMEInclude(child) {
				return false
			}
			continue
		default:
			return false
		}
	}
	return hasRedirect
}

// RemoveSplitIncludes removes legacy include directives for security.conf,
// client.conf and headers.conf after their contents have been merged into
// ssl.conf and proxy.conf.
func RemoveSplitIncludes(source string, cfg *config.Config) (string, error) {
	var edits []config.Edit
	for _, d := range cfg.DirectivesNamed("include") {
		if len(d.Args) == 0 {
			continue
		}
		inc := d.Args[0].Value
		base := filepath.Base(inc)
		if base != "security.conf" && base != "client.conf" && base != "headers.conf" {
			continue
		}
		if !strings.Contains(strings.ReplaceAll(inc, "\\", "/"), "/common/") {
			continue
		}
		edits = append(edits, config.RemoveDirective(source, d))
	}
	if len(edits) == 0 {
		return source, nil
	}
	return config.ApplyEdits(source, edits)
}

// SetHeader updates or removes a proxy_set_header directive in block.
func SetHeader(source string, block *config.Directive, name, value string) (string, error) {
	if block == nil {
		return "", fmt.Errorf("缺少配置块")
	}
	var existing *config.Directive
	for _, d := range block.ChildrenNamed("proxy_set_header") {
		if len(d.Args) > 0 && strings.EqualFold(d.Args[0].Value, name) {
			existing = d
			break
		}
	}
	if value == "" {
		if existing == nil {
			return source, nil
		}
		edit := config.RemoveDirective(source, existing)
		return config.ApplyEdits(source, []config.Edit{edit})
	}
	if existing != nil {
		args := []string{name}
		args = append(args, strings.Fields(value)...)
		// Values with spaces should stay quoted as one argument.
		if strings.ContainsAny(value, " \t") {
			args = []string{name, value}
		}
		edit, err := config.SetDirective(source, existing, "proxy_set_header", args...)
		if err != nil {
			return "", err
		}
		return config.ApplyEdits(source, []config.Edit{edit})
	}
	args := []string{name}
	if strings.ContainsAny(value, " \t") {
		args = append(args, value)
	} else {
		args = append(args, value)
	}
	edit, err := config.InsertDirective(source, block, "proxy_set_header", args...)
	if err != nil {
		return "", err
	}
	return config.ApplyEdits(source, []config.Edit{edit})
}
