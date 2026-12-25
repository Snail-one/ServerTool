package system

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
)

const marker = "# ServerTool nginx v1 "

type site struct {
	Name, Kind, Target, Cert, Key         string
	Port, TLS, Timeout, Size, Rate, Cache int
	Redirect, Socket, Buffer, Host        bool
	Independent                           bool `json:",omitempty"`
	Routes, Headers, Allow, Auth          string
	Local                                 common.Overrides `json:",omitzero"`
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
	meta, _ := json.Marshal(s)
	var b, pre strings.Builder
	fmt.Fprintln(&pre, marker+string(meta))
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

// Only offer form edits when the entire file still matches our template.
func decode(data string) (site, bool) {
	var s site
	head, _, _ := strings.Cut(data, "\n")
	if !strings.HasPrefix(head, marker) || json.Unmarshal([]byte(strings.TrimPrefix(head, marker)), &s) != nil {
		return site{}, false
	}
	out, e := s.render()
	if e == nil && out != data && s.Kind == "proxy" {
		layout := common.Inline
		if common.UsesSplitFiles(data) {
			layout = common.SplitLayout
		}
		out, e = s.renderFor(layout)
	}
	return s, e == nil && out == data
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
