package common

import (
	"fmt"
	"strings"
)

// '+' sorts before all generated domain filenames in the nginx include glob.
const UpgradeFilename = "+websocket.conf"
const UpgradeMap = `# WebSocket 连接升级，所有反向代理共用
map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}
`

type Proxy struct {
	Name, Cert, Key, Webroot       string
	Port, TLS, SizeMB, Timeout     int
	Redirect, Socket, Host, Buffer bool
}

// StartServer leaves the business server open for per-site access rules and routes.
func (p Proxy) StartServer(b *strings.Builder) {
	fmt.Fprintf(b, `server {
    listen %d;
    listen [::]:%d;
    server_name %s;

    # 保留 HTTP-01 证书验证
    location ^~ /.well-known/acme-challenge/ {
        root %s;
        auth_basic off;
        allow all;
    }
`, p.Port, p.Port, p.Name, p.Webroot)
	if p.Cert != "" {
		if p.Redirect {
			host := "$server_name"
			if strings.HasPrefix(p.Name, "*.") {
				host = "$host"
			}
			if p.TLS != 443 {
				host += fmt.Sprintf(":%d", p.TLS)
			}
			fmt.Fprintf(b, `
    location / {
        return 308 https://%s$request_uri;
    }
}

# HTTPS 反向代理
server {
    server_name %s;
`, host, p.Name)
		}
		fmt.Fprintf(b, `    listen %d ssl;
    listen [::]:%d ssl;
    http2 on;

    ssl_certificate %s;
    ssl_certificate_key %s;

    # TLS 安全配置
    ssl_protocols TLSv1.2 TLSv1.3;
    ssl_session_cache shared:SSL:10m;
    ssl_session_timeout 1d;
    ssl_session_tickets off;
    ssl_ciphers HIGH:!aNULL:!MD5:!3DES;
    ssl_prefer_server_ciphers off;

    # 安全响应头
    add_header Strict-Transport-Security "max-age=31536000" always;
`, p.TLS, p.TLS, p.Cert, p.Key)
	}
	b.WriteString(`    server_tokens off;
    add_header X-Content-Type-Options "nosniff" always;
    add_header Referrer-Policy "strict-origin-when-cross-origin" always;
    add_header Permissions-Policy "geolocation=(), microphone=(), camera=(), payment=(), usb=(), bluetooth=(), serial=()" always;
    add_header X-Permitted-Cross-Domain-Policies "none" always;
    add_header X-XSS-Protection "0" always;
    add_header X-Frame-Options "SAMEORIGIN" always;
`)
	if p.Cert != "" {
		b.WriteString(`    # 更严格的 CSP 可按应用需求替换下面的通用策略
    # add_header Content-Security-Policy "default-src 'self' https: data: blob:; script-src 'self' 'unsafe-inline' 'unsafe-eval' https:; style-src 'self' 'unsafe-inline' https:; img-src 'self' data: blob: https:; font-src 'self' data: https:; connect-src 'self' https: wss:; frame-ancestors 'self'; object-src 'none'; base-uri 'self'; upgrade-insecure-requests" always;
    add_header Content-Security-Policy "frame-ancestors 'self'; object-src 'none'; base-uri 'self'; upgrade-insecure-requests" always;
`)
	}
	b.WriteString(`    add_header Cross-Origin-Opener-Policy "same-origin" always;
    add_header Cross-Origin-Resource-Policy "same-site" always;
    # add_header Cross-Origin-Embedder-Policy "require-corp" always;

    # 客户端连接与上传限制
`)
	size := fmt.Sprintf("%dm", p.SizeMB)
	if p.SizeMB == 1024 {
		size = "1G"
	} else if p.SizeMB == 0 {
		size = "0"
	}
	fmt.Fprintf(b, `    client_max_body_size %s;
    client_header_timeout 60s;
    client_body_timeout 300s;
    send_timeout 300s;
    keepalive_timeout 65s;
`, size)
}

// StartLocation leaves room for per-route TLS verification, headers and caching.
func (p Proxy) StartLocation(b *strings.Builder, path, target string) {
	fmt.Fprintf(b, `
    location %s {
        proxy_pass %s;
        proxy_http_version 1.1;
        proxy_redirect off;

        # 转发客户端信息
`, path, target)
	if p.Host {
		b.WriteString("        proxy_set_header Host $host;\n")
	}
	b.WriteString(`        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-Host $host;
        proxy_set_header X-Forwarded-Port $server_port;
`)
	if p.Socket {
		b.WriteString(`
        # WebSocket 连接升级
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
`)
	}
	fmt.Fprintf(b, `
        # 后端连接与读写超时
        proxy_connect_timeout 10s;
        proxy_send_timeout %ds;
        proxy_read_timeout %ds;

        # 流式上传、下载与 SSE
        proxy_request_buffering off;
`, p.Timeout, p.Timeout)
	if !p.Buffer {
		b.WriteString("        proxy_buffering off;\n")
	}
	b.WriteString(`        proxy_buffer_size 64k;
        proxy_buffers 8 16k;
        proxy_busy_buffers_size 64k;
`)
}

func NeedsUpgradeMap(config string) bool {
	return strings.Contains(config, "proxy_set_header Connection $connection_upgrade;")
}
