package common

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"snail_tool/internal/nginx/config"
)

// InspectFile reads and inspects a native nginx site file.
func InspectFile(path, group string) (*Site, error) {
	cfg, err := config.ParseFile(path)
	if err != nil {
		return nil, err
	}
	if group == "" {
		group = inferGroup(path)
	}
	site, err := inspectConfig(cfg, path, group)
	if err != nil {
		return nil, err
	}
	return site, nil
}

// InspectSource inspects native nginx configuration text without reading any
// metadata. path is used for enabled state, default name and source detection.
func InspectSource(source, path, group string) (*Site, error) {
	cfg, err := config.Parse(source)
	if err != nil {
		return nil, err
	}
	if group == "" {
		group = inferGroup(path)
	}
	return inspectConfig(cfg, path, group)
}

func inferGroup(path string) string {
	clean := filepath.ToSlash(path)
	if strings.Contains(clean, "/stream/") || strings.HasPrefix(clean, "stream/") {
		return "stream"
	}
	return "http"
}

func inspectConfig(cfg *config.Config, path, group string) (*Site, error) {
	site := &Site{
		Path:    path,
		Group:   group,
		Enabled: !strings.HasSuffix(path, ".off"),
		Config:  cfg,
		Buffer:  true,
	}
	servers := cfg.Servers()
	if len(servers) == 0 {
		// Allow inspecting a server-body fragment for source detection. It is
		// not a complete site file, but callers like SiteSource use fragments.
		if site.Group == "stream" {
			return nil, fmt.Errorf("未找到 server 块")
		}
		if len(cfg.Directives) == 0 {
			return nil, fmt.Errorf("配置为空")
		}
		// Treat top-level directives as a synthetic server body.
		collectIncludes(cfg.Directives, &site.Includes)
		for _, inc := range site.Includes {
			if !isKnownCommonInclude(inc) && !isACMEPath(inc) {
				site.CustomIncludes = append(site.CustomIncludes, inc)
			}
		}
		site.Source, site.SourceDetail = classifySource(site, cfg.Directives, nil)
		if len(site.CustomIncludes) > 0 {
			site.Source = SourceCustom
			site.SourceDetail = "引用了自定义公共配置"
		}
		site.Kind = "unknown"
		return site, nil
	}

	for _, serverDir := range servers {
		info := parseServer(serverDir, group)
		site.Servers = append(site.Servers, info)
	}
	// A stream configuration may be inspected without a path hint. Stream
	// server blocks have a direct proxy_pass and no server_name/location.
	if group == "http" && looksLikeStream(site.Servers) {
		site.Group = "stream"
		group = "stream"
	}
	// Assign stable pointers into the final slice.
	for i := range site.Servers {
		site.Servers[i].Directive = servers[i]
	}

	mainIdx := chooseMainServer(site.Servers)
	site.MainServer = &site.Servers[mainIdx]
	main := site.MainServer
	site.Name = firstServerName(main.Names)
	if site.Name == "" {
		site.Name = fileBaseName(path)
	}
	site.Cert, site.Key = main.Cert, main.Key
	if site.Cert == "" {
		for i := range site.Servers {
			if site.Servers[i].Cert != "" {
				site.Cert, site.Key = site.Servers[i].Cert, site.Servers[i].Key
				break
			}
		}
	}
	for i := range site.Servers {
		s := &site.Servers[i]
		if s.Cert == "" {
			s.Cert, s.Key = site.Cert, site.Key
		}
		for j := range s.Locations {
			loc := &s.Locations[j]
			if loc.Return != nil && isHTTPSRedirect(loc.Return) {
				loc.IsRedirect = true
				s.Redirect = true
			}
		}
		for _, ret := range s.Directive.ChildrenNamed("return") {
			if isHTTPSRedirect(ret) {
				s.Redirect = true
			}
		}
		if s.Redirect {
			site.Redirect = true
		}
	}

	// Pick listen ports across all server blocks. Prefer the main server but
	// fall back to any server (redirect HTTP server / HTTPS server).
	site.Port, site.TLSPort = choosePorts(site.Servers, mainIdx)
	if site.Port == 0 {
		site.Port = firstListenPort(main.Listens, false)
	}
	if site.TLSPort == 0 {
		site.TLSPort = firstListenPort(main.Listens, true)
	}

	site.Kind = detectKind(group, site.Servers, main)
	applyMainLocation(site, main)
	site.Upstreams = parseUpstreams(cfg)
	if ref := upstreamReference(site.Target, site.Upstreams); ref != "" {
		site.UpstreamRef = ref
	}
	if site.Rate == 0 {
		site.Rate = topLevelRate(cfg)
	}
	collectIncludesForSite(site)
	// Classification inspects includes in every server block but only treats
	// overrides in the main server/location as independent settings.
	var allChildren []*config.Directive
	for i := range site.Servers {
		allChildren = append(allChildren, site.Servers[i].Directive.Children...)
	}
	site.Source, site.SourceDetail = classifySource(site, allChildren, main.Directive)
	// Include directives may also live in locations; consider all explicit
	// includes in the server when deciding whether inheritance is reliable.
	allServerIncludes := []string{}
	for _, inc := range main.Includes {
		allServerIncludes = append(allServerIncludes, inc)
	}
	site.Includes = allServerIncludes
	if len(site.CustomIncludes) > 0 {
		site.Source = SourceCustom
		site.SourceDetail = "引用了自定义公共配置"
	}
	return site, nil
}

func parseUpstreams(cfg *config.Config) map[string][]string {
	var out map[string][]string
	for _, up := range cfg.TopLevel("upstream") {
		if len(up.Args) == 0 {
			continue
		}
		name := up.Args[0].Value
		var servers []string
		for _, srv := range up.ChildrenNamed("server") {
			if len(srv.Args) > 0 {
				servers = append(servers, srv.Args[0].Value)
			}
		}
		if out == nil {
			out = map[string][]string{}
		}
		out[name] = servers
	}
	return out
}

func upstreamReference(target string, upstreams map[string][]string) string {
	if len(upstreams) == 0 || target == "" {
		return ""
	}
	name := target
	for _, prefix := range []string{"http://", "https://"} {
		if strings.HasPrefix(name, prefix) {
			name = strings.TrimPrefix(name, prefix)
			break
		}
	}
	if idx := strings.IndexByte(name, '/'); idx >= 0 {
		name = name[:idx]
	}
	if _, ok := upstreams[name]; ok {
		return name
	}
	return ""
}

func topLevelRate(cfg *config.Config) int {
	for _, d := range cfg.TopLevel("limit_req_zone") {
		for _, arg := range d.Args {
			if strings.HasPrefix(arg.Value, "rate=") {
				value := strings.TrimSuffix(strings.TrimPrefix(arg.Value, "rate="), "r/s")
				if n, err := strconv.Atoi(value); err == nil {
					return n
				}
			}
		}
	}
	return 0
}

func collectIncludesForSite(site *Site) {
	if site.MainServer == nil {
		return
	}
	var all []string
	for _, s := range site.Servers {
		for _, inc := range s.Includes {
			all = append(all, inc)
		}
	}
	site.Includes = all
	for _, inc := range all {
		if !isKnownCommonInclude(inc) && !isACMEPath(inc) {
			site.CustomIncludes = append(site.CustomIncludes, inc)
		}
	}
}

func collectIncludes(dirs []*config.Directive, out *[]string) {
	for _, d := range dirs {
		if d.Name == "include" && len(d.Args) > 0 {
			*out = append(*out, d.Args[0].Value)
		}
		if d.Block {
			collectIncludes(d.Children, out)
		}
	}
}

func looksLikeStream(servers []ServerInfo) bool {
	if len(servers) == 0 {
		return false
	}
	for _, s := range servers {
		if len(s.Names) > 0 || len(s.Locations) > 0 || s.ProxyPass == nil {
			return false
		}
		for _, l := range s.Listens {
			if l.UDP {
				return true
			}
		}
	}
	return true
}

func parseServer(d *config.Directive, group string) ServerInfo {
	info := ServerInfo{Directive: d}
	for _, sn := range d.ChildrenNamed("server_name") {
		for _, arg := range sn.Args {
			info.Names = append(info.Names, arg.Value)
		}
	}
	for _, listen := range d.ChildrenNamed("listen") {
		info.Listens = append(info.Listens, parseListen(listen))
	}
	for _, cert := range d.ChildrenNamed("ssl_certificate") {
		if info.Cert == "" && len(cert.Args) > 0 {
			info.Cert = cert.Args[0].Value
		}
	}
	for _, key := range d.ChildrenNamed("ssl_certificate_key") {
		if info.Key == "" && len(key.Args) > 0 {
			info.Key = key.Args[0].Value
		}
	}
	collectIncludes(d.Children, &info.Includes)
	for _, locDir := range d.ChildrenNamed("location") {
		loc := parseLocation(locDir)
		info.Locations = append(info.Locations, loc)
		if loc.ProxyPass != nil && info.ProxyPass == nil {
			info.ProxyPass = loc.ProxyPass
			info.Target = loc.Target
			info.Dynamic = loc.Dynamic
		}
	}
	if pp := d.FirstChild("proxy_pass"); pp != nil {
		info.ProxyPass = pp
		info.Target = pp.Arg(0)
		info.Dynamic = strings.Contains(info.Target, "$")
	}
	info.Overrides = parseOverrides(d.Children)
	info.Headers = parseHeaders(d.Children)
	info.Allow, info.Auth = parseAccess(d.Children)
	info.Rate, info.Cache = parseRateCache(d.Children, group)
	info.Socket, info.Host = parseHeaderFlags(info.Headers)
	return info
}

func parseLocation(d *config.Directive) Location {
	loc := Location{Directive: d}
	if len(d.Args) > 0 {
		loc.Path = d.Args[0].Value
	}
	if len(d.Args) > 1 {
		loc.Modifier = d.Args[0].Value
		loc.Path = d.Args[1].Value
	}
	if pp := d.FirstChild("proxy_pass"); pp != nil {
		loc.ProxyPass = pp
		loc.Target = pp.Arg(0)
		loc.Dynamic = strings.Contains(loc.Target, "$")
	}
	loc.Overrides = parseOverrides(d.Children)
	loc.Headers = parseHeaders(d.Children)
	loc.Allow, loc.Auth = parseAccess(d.Children)
	loc.Rate, loc.Cache = parseRateCache(d.Children, "http")
	if ret := d.FirstChild("return"); ret != nil {
		loc.Return = ret
		loc.ReturnValue = strings.Join(ret.ArgsValues(), " ")
		loc.IsRedirect = isHTTPSRedirect(ret)
	}
	return loc
}

func parseListen(d *config.Directive) Listen {
	l := Listen{Directive: d}
	args := d.ArgsValues()
	if len(args) == 0 {
		return l
	}
	addrPort := args[0]
	switch {
	case strings.HasPrefix(addrPort, "unix:"):
		l.Addr = addrPort
	default:
		if strings.HasPrefix(addrPort, "[") {
			if idx := strings.LastIndex(addrPort, "]:"); idx >= 0 {
				l.Addr = addrPort[:idx+1]
				l.Port, _ = strconv.Atoi(addrPort[idx+2:])
			}
		} else if strings.Count(addrPort, ":") == 1 {
			host, port, _ := strings.Cut(addrPort, ":")
			l.Addr = host
			l.Port, _ = strconv.Atoi(port)
		} else if p, err := strconv.Atoi(addrPort); err == nil {
			l.Port = p
		} else if idx := strings.LastIndex(addrPort, ":"); idx >= 0 {
			l.Addr = addrPort[:idx]
			l.Port, _ = strconv.Atoi(addrPort[idx+1:])
		}
	}
	l.Flags = append([]string(nil), args[1:]...)
	for _, flag := range l.Flags {
		switch flag {
		case "ssl":
			l.SSL = true
		case "udp":
			l.UDP = true
		case "default_server", "default":
			l.DefaultServer = true
		}
	}
	return l
}

func parseOverrides(dirs []*config.Directive) OverrideSettings {
	var o OverrideSettings
	for _, d := range dirs {
		switch d.Name {
		case "client_max_body_size":
			if !o.SizeSet && len(d.Args) > 0 {
				o.SizeText = d.Args[0].Value
				o.SizeSet = true
			}
		case "proxy_read_timeout", "proxy_send_timeout":
			if !o.TimeoutSet && len(d.Args) > 0 {
				o.TimeoutText = d.Args[0].Value
				o.TimeoutSet = true
			}
		case "proxy_buffering":
			if !o.BufferSet && len(d.Args) > 0 {
				o.BufferText = d.Args[0].Value
				o.BufferSet = true
			}
		}
	}
	return o
}

func parseHeaders(dirs []*config.Directive) []Header {
	var headers []Header
	for _, d := range dirs {
		if d.Name != "proxy_set_header" || len(d.Args) < 2 {
			continue
		}
		value := strings.Join(d.ArgsValues()[1:], " ")
		headers = append(headers, Header{Name: d.Args[0].Value, Value: value, Directive: d})
	}
	return headers
}

func parseAccess(dirs []*config.Directive) ([]string, string) {
	var allow []string
	auth := ""
	denyAll := false
	for _, d := range dirs {
		switch d.Name {
		case "allow":
			if len(d.Args) > 0 {
				allow = append(allow, d.Args[0].Value)
			}
		case "deny":
			if len(d.Args) > 0 && d.Args[0].Value == "all" {
				denyAll = true
			}
		case "auth_basic_user_file":
			if len(d.Args) > 0 && auth == "" {
				auth = d.Args[0].Value
			}
		}
	}
	if !denyAll {
		allow = nil
	}
	return allow, auth
}

func parseRateCache(dirs []*config.Directive, group string) (int, int) {
	rate, cache := 0, 0
	for _, d := range dirs {
		switch d.Name {
		case "limit_req_zone":
			for _, arg := range d.Args {
				if strings.HasPrefix(arg.Value, "rate=") {
					value := strings.TrimSuffix(strings.TrimPrefix(arg.Value, "rate="), "r/s")
					rate, _ = strconv.Atoi(value)
				}
			}
		case "proxy_cache_valid":
			if len(d.Args) > 0 {
				if minutes, ok := parseMinutes(d.Args[len(d.Args)-1].Value); ok {
					cache = minutes
				}
			}
		}
	}
	return rate, cache
}

func parseMinutes(value string) (int, bool) {
	if strings.HasSuffix(value, "m") {
		n, err := strconv.Atoi(strings.TrimSuffix(value, "m"))
		return n, err == nil
	}
	if strings.HasSuffix(value, "h") {
		n, err := strconv.Atoi(strings.TrimSuffix(value, "h"))
		return n * 60, err == nil
	}
	if strings.HasSuffix(value, "s") {
		n, err := strconv.Atoi(strings.TrimSuffix(value, "s"))
		if err == nil && n >= 60 {
			return n / 60, true
		}
	}
	return 0, false
}

func parseHeaderFlags(headers []Header) (socket, host bool) {
	for _, h := range headers {
		name := strings.ToLower(h.Name)
		if name == "connection" && strings.Contains(h.Value, "connection_upgrade") {
			socket = true
		}
		if name == "upgrade" && strings.Contains(h.Value, "http_upgrade") {
			socket = true
		}
		if name == "host" && h.Value == "$host" {
			host = true
		}
	}
	return socket, host
}

func isHTTPSRedirect(d *config.Directive) bool {
	if d == nil || d.Name != "return" {
		return false
	}
	args := d.ArgsValues()
	for _, arg := range args {
		if strings.HasPrefix(strings.ToLower(arg), "https://") {
			return true
		}
	}
	return false
}

func firstServerName(names []string) string {
	for _, name := range names {
		if name != "" && name != "_" {
			return name
		}
	}
	if len(names) > 0 {
		return names[0]
	}
	return ""
}

func fileBaseName(path string) string {
	base := filepath.Base(path)
	base = strings.TrimSuffix(base, ".off")
	base = strings.TrimSuffix(base, ".conf")
	return base
}

func chooseMainServer(servers []ServerInfo) int {
	best := 0
	bestScore := -1000
	for i := range servers {
		s := &servers[i]
		score := 0
		if s.Cert != "" || hasSSLListen(s.Listens) {
			score += 3
		}
		if s.ProxyPass != nil || len(s.Locations) > 0 {
			score += 2
		}
		hasRedirect := false
		for _, loc := range s.Locations {
			if loc.IsRedirect {
				hasRedirect = true
			}
		}
		if hasRedirect && s.ProxyPass == nil && len(s.Locations) == 1 {
			score -= 2
		}
		if s.Redirect && s.ProxyPass == nil {
			score -= 1
		}
		if score > bestScore {
			bestScore = score
			best = i
		}
	}
	return best
}

func hasSSLListen(listens []Listen) bool {
	for _, l := range listens {
		if l.SSL {
			return true
		}
	}
	return false
}

func choosePorts(servers []ServerInfo, mainIdx int) (httpPort, tlsPort int) {
	order := make([]int, 0, len(servers))
	order = append(order, mainIdx)
	for i := range servers {
		if i != mainIdx {
			order = append(order, i)
		}
	}
	for _, idx := range order {
		for _, l := range servers[idx].Listens {
			if l.Port == 0 {
				continue
			}
			if l.SSL {
				if tlsPort == 0 {
					tlsPort = l.Port
				}
			} else if httpPort == 0 {
				httpPort = l.Port
			}
		}
	}
	return
}

func firstListenPort(listens []Listen, ssl bool) int {
	for _, l := range listens {
		if l.Port != 0 && l.SSL == ssl {
			return l.Port
		}
	}
	return 0
}

func detectKind(group string, servers []ServerInfo, main *ServerInfo) string {
	if group == "stream" {
		for _, l := range main.Listens {
			if l.UDP {
				return "udp"
			}
		}
		for _, s := range servers {
			for _, l := range s.Listens {
				if l.UDP {
					return "udp"
				}
			}
		}
		return "tcp"
	}
	hasProxy := false
	hasAutoindex := false
	hasSPA := false
	hasRoot := false
	for _, s := range servers {
		if s.ProxyPass != nil {
			hasProxy = true
		}
		var walk func(dirs []*config.Directive)
		walk = func(dirs []*config.Directive) {
			for _, d := range dirs {
				switch d.Name {
				case "proxy_pass":
					hasProxy = true
				case "autoindex":
					if d.Arg(0) == "on" {
						hasAutoindex = true
					}
				case "try_files":
					for _, arg := range d.ArgsValues() {
						if strings.Contains(arg, "index.html") {
							hasSPA = true
						}
					}
				case "root":
					hasRoot = true
				}
				if d.Block {
					walk(d.Children)
				}
			}
		}
		walk(s.Directive.Children)
	}
	switch {
	case hasProxy:
		return "proxy"
	case hasAutoindex:
		return "index"
	case hasSPA:
		return "spa"
	case hasRoot:
		return "static"
	default:
		return "unknown"
	}
}

func applyMainLocation(site *Site, main *ServerInfo) {
	if main == nil {
		return
	}
	// Prefer location "/" with a proxy_pass, otherwise the first proxy
	// location, otherwise location "/", otherwise the first location.
	var chosen *Location
	for i := range main.Locations {
		loc := &main.Locations[i]
		if loc.Path == "/" && loc.ProxyPass != nil {
			chosen = loc
			break
		}
	}
	if chosen == nil {
		for i := range main.Locations {
			if main.Locations[i].ProxyPass != nil {
				chosen = &main.Locations[i]
				break
			}
		}
	}
	if chosen == nil {
		for i := range main.Locations {
			if main.Locations[i].Path == "/" {
				chosen = &main.Locations[i]
				break
			}
		}
	}
	if chosen == nil && len(main.Locations) > 0 {
		chosen = &main.Locations[0]
	}
	site.MainLocation = chosen
	if chosen != nil {
		site.Target = chosen.Target
		site.Dynamic = chosen.Dynamic
		site.Overrides = chosen.Overrides
		site.Headers = chosen.Headers
		site.Allow = chosen.Allow
		site.Auth = chosen.Auth
		site.Rate = chosen.Rate
		site.Cache = chosen.Cache
		if chosen.Overrides.SizeSet {
			site.SizeText = chosen.Overrides.SizeText
			site.SizeMB = SizeToMB(chosen.Overrides.SizeText)
		}
		if chosen.Overrides.TimeoutSet {
			site.TimeoutText = chosen.Overrides.TimeoutText
			site.Timeout = DurationSeconds(chosen.Overrides.TimeoutText)
		}
		if chosen.Overrides.BufferSet {
			site.BufferText = chosen.Overrides.BufferText
			site.Buffer = chosen.Overrides.BufferText != "off"
		}
	}
	if main.ProxyPass != nil && site.Target == "" {
		site.Target = main.Target
		site.Dynamic = main.Dynamic
	}
	if !site.Overrides.SizeSet && main.Overrides.SizeSet {
		site.Overrides.SizeSet = true
		site.Overrides.SizeText = main.Overrides.SizeText
		site.SizeText = main.Overrides.SizeText
		site.SizeMB = SizeToMB(main.Overrides.SizeText)
	}
	if !site.Overrides.TimeoutSet && main.Overrides.TimeoutSet {
		site.Overrides.TimeoutSet = true
		site.Overrides.TimeoutText = main.Overrides.TimeoutText
		site.TimeoutText = main.Overrides.TimeoutText
		site.Timeout = DurationSeconds(main.Overrides.TimeoutText)
	}
	if !site.Overrides.BufferSet && main.Overrides.BufferSet {
		site.Overrides.BufferSet = true
		site.Overrides.BufferText = main.Overrides.BufferText
		site.BufferText = main.Overrides.BufferText
		site.Buffer = main.Overrides.BufferText != "off"
	}
	if len(site.Headers) == 0 {
		site.Headers = main.Headers
	}
	if len(site.Allow) == 0 {
		site.Allow = main.Allow
	}
	if site.Auth == "" {
		site.Auth = main.Auth
	}
	if site.Rate == 0 {
		site.Rate = main.Rate
	}
	if site.Cache == 0 {
		site.Cache = main.Cache
	}
	site.Socket = main.Socket || site.Socket
	site.Host = main.Host || site.Host
	for _, loc := range main.Locations {
		if loc.Path == "/" {
			continue
		}
		if loc.ProxyPass != nil {
			site.Routes = append(site.Routes, Route{Path: loc.Path, Target: loc.Target, Dynamic: loc.Dynamic, Directive: loc.Directive})
		}
	}
}

// SizeToMB parses nginx size syntax into megabytes. "0" means unlimited.
func SizeToMB(value string) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	lower := strings.ToLower(value)
	multiplier := 1
	switch {
	case strings.HasSuffix(lower, "g"):
		multiplier = 1024
		lower = strings.TrimSuffix(lower, "g")
	case strings.HasSuffix(lower, "m"):
		multiplier = 1
		lower = strings.TrimSuffix(lower, "m")
	case strings.HasSuffix(lower, "k"):
		multiplier = 0
		lower = strings.TrimSuffix(lower, "k")
	}
	n, err := strconv.Atoi(lower)
	if err != nil {
		return 0
	}
	if multiplier == 0 {
		return n / 1024
	}
	return n * multiplier
}

// DurationSeconds parses nginx timeout syntax into seconds.
func DurationSeconds(value string) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	mult := 1
	switch {
	case strings.HasSuffix(value, "ms"):
		return 0
	case strings.HasSuffix(value, "s"):
		value = strings.TrimSuffix(value, "s")
	case strings.HasSuffix(value, "m"):
		mult = 60
		value = strings.TrimSuffix(value, "m")
	case strings.HasSuffix(value, "h"):
		mult = 3600
		value = strings.TrimSuffix(value, "h")
	case strings.HasSuffix(value, "d"):
		mult = 86400
		value = strings.TrimSuffix(value, "d")
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return n * mult
}
