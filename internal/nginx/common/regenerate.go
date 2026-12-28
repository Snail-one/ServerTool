package common

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"snail_tool/internal/nginx/config"
	"snail_tool/internal/ui"
)

const RegenerateLabel = "重新生成独立配置"

// Only settings owned by the independent template may be discarded. In
// particular, never discard an access rule or an unfamiliar request header.
func templateSetting(d *config.Directive) bool {
	switch d.Name {
	case "add_header":
		switch strings.ToLower(d.Arg(0)) {
		case "strict-transport-security", "x-content-type-options", "referrer-policy", "permissions-policy",
			"x-permitted-cross-domain-policies", "x-xss-protection", "x-frame-options", "content-security-policy",
			"cross-origin-opener-policy", "cross-origin-resource-policy":
			return true
		}
	case "proxy_set_header":
		switch strings.ToLower(d.Arg(0)) {
		case "host", "x-real-ip", "x-forwarded-for", "x-forwarded-proto", "x-forwarded-host", "x-forwarded-port", "upgrade", "connection":
			return true
		}
	case "set":
		return d.Arg(0) == "$snail_hsts" || d.Arg(0) == "$snail_csp"
	case "if":
		// A shared site converted to independent has this HTTPS-only header block.
		if strings.Join(d.ArgsValues(), " ") != "($https = on)" || len(d.Children) != 2 {
			return false
		}
		for _, child := range d.Children {
			if child.Name != "set" || !templateSetting(child) {
				return false
			}
		}
		return true
	case "http2", "ssl_protocols", "ssl_session_cache", "ssl_session_timeout", "ssl_session_tickets",
		"ssl_ciphers", "ssl_prefer_server_ciphers", "server_tokens", "client_max_body_size",
		"client_header_timeout", "client_body_timeout", "send_timeout", "keepalive_timeout",
		"proxy_http_version", "proxy_redirect", "proxy_connect_timeout", "proxy_send_timeout",
		"proxy_read_timeout", "proxy_request_buffering", "proxy_buffering", "proxy_buffer_size",
		"proxy_buffers", "proxy_busy_buffers_size":
		return true
	}
	return false
}

// RegenerateProxy renders the entire independent template. Preserve the original
// listener bindings, certificates, ACME location, redirect, and upstream blocks
// verbatim. No files (including shared snippets) are read or written here.
func RegenerateProxy(source string) (string, error) {
	site, err := InspectSource(source, "site.conf", "http")
	if err != nil {
		return "", err
	}
	if site.Kind != "proxy" || site.Source != SourceIndependent {
		return "", fmt.Errorf("仅支持独立反向代理")
	}
	server, loc := site.PrimaryServer(), site.PrimaryLocation()
	if server == nil || loc == nil || loc.Arg(0) != "/" || len(loc.Args) != 1 || len(loc.ChildrenNamed("proxy_pass")) != 1 || site.IsDynamic() {
		return "", fmt.Errorf("无法可靠识别主代理路径或目标")
	}
	if server.FirstChild("server_name") == nil || server.FirstChild("listen") == nil {
		return "", fmt.Errorf("缺少明确的域名或监听配置")
	}
	pass := loc.FirstChild("proxy_pass")
	if len(pass.Args) != 1 || pass.Block {
		return "", fmt.Errorf("代理目标格式异常")
	}
	// Keep the original token (including quotes, URL path or an upstream name).
	target := source[pass.Args[0].Start:pass.Args[0].End]
	var prefix, bindings, logs, extra strings.Builder
	raw := func(d *config.Directive) string { return source[d.Start:d.End] }
	for _, d := range site.Config.Directives {
		if d == server {
			continue
		}
		if d.Name == "server" && isRedirectOnlyServer(d) && len(site.Servers) == 2 {
			prefix.WriteString(raw(d) + "\n\n# HTTPS 反向代理\n")
			continue
		}
		if d.Name == "upstream" && d.Block {
			prefix.WriteString(raw(d) + "\n")
			continue
		}
		return "", fmt.Errorf("第 %d 行含额外的 %s", d.Line, d.Name)
	}
	for _, d := range server.Children {
		if d == loc || templateSetting(d) {
			continue
		}
		switch d.Name {
		case "include":
			if !IsACMEInclude(d) {
				return "", fmt.Errorf("未识别的 include")
			}
		case "access_log":
			logs.WriteString("    " + raw(d) + "\n")
			continue
		case "ssl_certificate":
			if d == server.FirstChild("ssl_certificate") {
				bindings.WriteString("    http2 on;\n\n")
			}
		case "server_name", "listen", "ssl_certificate_key":
		case "location":
			if d.Arg(0) != "^~" || d.Arg(1) != "/.well-known/acme-challenge/" {
				return "", fmt.Errorf("第 %d 行含自定义 location", d.Line)
			}
			bindings.WriteString("\n    # 保留 HTTP-01 证书验证\n")
		default:
			return "", fmt.Errorf("第 %d 行含自定义指令 %s", d.Line, d.Name)
		}
		bindings.WriteString("    " + raw(d) + "\n")
	}
	for _, d := range loc.Children {
		if d.Name == "proxy_pass" || templateSetting(d) {
			continue
		}
		switch d.Name {
		case "proxy_ssl_server_name", "proxy_ssl_verify", "proxy_ssl_verify_depth", "proxy_ssl_trusted_certificate":
			extra.WriteString("        " + raw(d) + "\n")
		default:
			return "", fmt.Errorf("第 %d 行含自定义指令 %s", d.Line, d.Name)
		}
	}
	p := NewInlineProxy()
	var b strings.Builder
	b.WriteString(prefix.String())
	b.WriteString("server {\n")
	b.WriteString(bindings.String())
	p.writeInlineSettings(&b, server.FirstChild("ssl_certificate") != nil)
	b.WriteString(logs.String())
	p.StartInlineLocation(&b, "/", target)
	b.WriteString(extra.String())
	b.WriteString("    }\n}\n")
	text := b.String()
	next, err := InspectSource(text, "site.conf", "http")
	if err != nil {
		return "", err
	}
	if next.Name != site.Name || next.Target != site.Target || next.Cert != site.Cert || next.Key != site.Key || next.Port != site.Port || next.TLSPort != site.TLSPort || next.Redirect != site.Redirect {
		return "", fmt.Errorf("重新生成后站点信息不一致")
	}
	return text, nil
}

// RegenerateSelection numbers only independent proxies. Duplicate selections
// result in one write and all files are still checked by the transaction.
func RegenerateSelection(v *ui.UI, rows []SiteRow) ([]int, error) {
	var shown []SiteRow
	var indices []int
	for i, row := range rows {
		if row.Source == SourceIndependent && row.Kind == "反向代理" {
			shown = append(shown, row)
			indices = append(indices, i)
		}
	}
	if len(indices) == 0 {
		return nil, fmt.Errorf("暂无独立反向代理站点")
	}
	PrintSites(shown)
	fmt.Println()
	ui.MenuSection("快捷操作")
	ui.MenuShortcutHint("a", "全部选择", "跳过含自定义指令或无法识别的站点")
	ui.MenuExit("0/q", "返回")
	raw, err := v.AskRequired("请选择站点（例如 1,3-5）：")
	if err != nil {
		return nil, err
	}
	raw = strings.TrimSpace(raw)
	if ui.IsReturnChoice(raw) {
		return nil, ui.ErrReturnToMenu
	}
	if strings.EqualFold(raw, "a") {
		return indices, nil
	}
	var selected []int
	seen := map[int]bool{}
	for _, part := range strings.Split(strings.ReplaceAll(raw, "，", ","), ",") {
		lo, hi, ranged := strings.Cut(part, "-")
		if !ranged {
			hi = lo
		}
		a, e1 := strconv.Atoi(strings.TrimSpace(lo))
		b, e2 := strconv.Atoi(strings.TrimSpace(hi))
		if e1 != nil || e2 != nil || a < 1 || b < a || b > len(indices) {
			return nil, fmt.Errorf("无效的站点序号：%s", part)
		}
		for i := a; i <= b; i++ {
			if !seen[i] {
				selected = append(selected, indices[i-1])
				seen[i] = true
			}
		}
	}
	return selected, nil
}

func RegenerateEdits(files []Edit) []Edit {
	fmt.Println("使用最新独立反代模板重置上传限制、超时、缓冲、WebSocket 和安全设置。原有注释及格式可能变化，公共配置保持不变。")
	var edits []Edit
	for _, f := range files {
		name := filepath.Base(f.Path)
		next, err := RegenerateProxy(f.Before)
		if err != nil {
			fmt.Println("跳过", name, err)
			continue
		}
		if next == f.Before {
			fmt.Println("配置无变化", name)
			continue
		}
		f.After = next
		edits = append(edits, f)
	}
	return edits
}
