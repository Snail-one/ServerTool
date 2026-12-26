package common

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"snail_tool/internal/nginx/config"
)

func (f *Form) ListenPort(label string, def int) int {
	n := f.Number(label, def)
	if f.Err == nil && !Port(n) {
		f.Err = fmt.Errorf("%s无效，请输入 1-65535", label)
	}
	return n
}

func HTTPSPortSuffix(n int) string {
	if n == 443 {
		return ""
	}
	return ":" + strconv.Itoa(n)
}

// Only rewrite same-site redirects. Leave custom paths and other domains alone.
var sameSiteURL = regexp.MustCompile(`^https://(\$host|\$server_name)(:[0-9]+)?\$request_uri$`)

func UpdateRedirectPort(source string, site *Site, port int) (string, error) {
	if !Port(port) {
		return "", fmt.Errorf("HTTPS 跳转端口无效")
	}
	var edits []config.Edit
	for _, s := range site.Servers {
		if hasSSLListen(s.Listens) {
			continue
		}
		returns := s.Directive.ChildrenNamed("return")
		for _, loc := range s.Directive.ChildrenNamed("location") {
			if loc.Arg(0) == "/" {
				returns = append(returns, loc.ChildrenNamed("return")...)
			}
		}
		for _, d := range returns {
			if !isHTTPSRedirect(d) {
				continue
			}
			for _, tok := range d.Args {
				m := sameSiteURL.FindStringSubmatch(tok.Value)
				if m == nil {
					continue
				}
				url := "https://" + m[1] + HTTPSPortSuffix(port) + "$request_uri"
				raw := source[tok.Start:tok.End]
				if !strings.Contains(raw, tok.Value) {
					return "", fmt.Errorf("跳转地址含转义字符，请手动修改")
				}
				edits = append(edits, config.Edit{Start: tok.Start, End: tok.End, Text: strings.Replace(raw, tok.Value, url, 1)})
			}
		}
	}
	if len(edits) == 0 && site.Redirect {
		return "", fmt.Errorf("无法识别自定义 HTTPS 跳转，请手动核对")
	}
	return config.ApplyEdits(source, edits)
}

// RemoveRedirect moves HTTP listeners and the validation entry back without
// rebuilding the TLS server or changing its listen options.
func RemoveRedirect(source string, site *Site) (string, error) {
	main := site.PrimaryServer()
	if len(site.Servers) != 2 || main == nil {
		return "", fmt.Errorf("无法唯一定位跳转配置")
	}
	for _, s := range site.Servers {
		if s.Directive == main || !isRedirectOnlyServer(s.Directive) || hasSSLListen(s.Listens) {
			continue
		}
		var lines []string
		for _, d := range s.Directive.Children {
			switch {
			case d.Name == "listen", IsACMEInclude(d), isChallengeLocation(d):
				lines = append(lines, source[d.Start:d.End])
			case d.Name == "server_name" && strings.Join(d.ArgsValues(), " ") == strings.Join(site.MainServer.Names, " "):
			case d.Name == "location" && d.Arg(0) == "/" && len(d.Children) == 1 && d.Children[0].Name == "return" && sameSiteURL.MatchString(d.Children[0].Arg(1)):
			case d.Name == "return" && sameSiteURL.MatchString(d.Arg(1)):
			default:
				return "", fmt.Errorf("跳转块含自定义设置，请手动核对")
			}
		}
		insert, err := config.InsertDirectiveText(source, main, lines...)
		if err != nil {
			return "", err
		}
		return config.ApplyEdits(source, []config.Edit{config.RemoveBlock(source, s.Directive), insert})
	}
	return "", fmt.Errorf("未找到独立 HTTP 跳转块")
}

func Listeners(cfg *config.Config) []Listen {
	var result []Listen
	for _, d := range cfg.DirectivesNamed("listen") {
		if l := parseListen(d); l.Port != 0 {
			result = append(result, l)
		}
	}
	return result
}

// PortSummary lists HTTP first, then HTTPS, without duplicate IPv6 entries.
func (site *Site) PortSummary() string {
	var groups []string
	for _, tls := range []bool{false, true} {
		var ports []string
		for _, s := range site.Servers {
			for _, l := range s.Listens {
				p := strconv.Itoa(l.Port)
				if l.SSL == tls && l.Port != 0 && !slices.Contains(ports, p) {
					ports = append(ports, p)
				}
			}
		}
		if len(ports) > 0 {
			groups = append(groups, strings.Join(ports, ", "))
		}
	}
	if len(groups) == 0 {
		return "未显式指定"
	}
	return strings.Join(groups, " / ")
}

// StaticServer opens the content block, optionally preceded by an HTTP redirect.
func StaticServer(name string, port, tls, publicTLS int, cert, key string, redirect, ipv6 bool) string {
	var b strings.Builder
	listen := func(p int, flags string) {
		fmt.Fprintf(&b, "    listen %d%s;\n", p, flags)
		if ipv6 {
			fmt.Fprintf(&b, "    listen [::]:%d%s;\n", p, flags)
		}
	}
	b.WriteString("server {\n")
	listen(port, "")
	fmt.Fprintf(&b, "    server_name %s;\n", name)
	if cert != "" {
		if redirect {
			fmt.Fprintf(&b, "    location / { return 301 https://$host%s$request_uri; }\n}\nserver {\n    server_name %s;\n", HTTPSPortSuffix(publicTLS), name)
		}
		listen(tls, " ssl")
		fmt.Fprintf(&b, "    ssl_certificate %s;\n    ssl_certificate_key %s;\n", cert, key)
	}
	return b.String()
}
