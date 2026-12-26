package common

import (
	"strconv"
	"strings"
	"text/template"

	"snail_tool/internal/nginx/templates"
)

// '+' sorts before all generated domain filenames in the nginx include glob.
const UpgradeFilename = "+websocket.conf"

// Match only the previous standalone map, even if the embedded defaults change.
const UpgradeMap = `# WebSocket 连接升级，所有反向代理共用
map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}
`

// Old layouts are rendered only for exact matching before migration.
type Layout int

const (
	Shared Layout = iota
	Inline
	SplitLayout
)

func (layout Layout) template() *template.Template {
	if layout == SplitLayout {
		return templates.Split
	}
	return templates.Proxy
}

type Proxy struct {
	Layout                                Layout
	Dir                                   string
	Local                                 Overrides
	Name, Cert, Key                       string
	Port, TLS, PublicTLS, SizeMB, Timeout int
	Redirect, Socket, Host, Buffer        bool
}

func NeedsUpgradeMap(config string) bool {
	return strings.Contains(config, "proxy_set_header Connection $connection_upgrade;")
}

const SystemDir = "snailtool/common"
const ContainerDir = "/etc/nginx/conf.d/common"

func (p Proxy) RedirectHost() string {
	host := "$server_name"
	if strings.HasPrefix(p.Name, "*.") {
		host = "$host"
	}
	port := p.PublicTLS
	if port == 0 {
		port = p.TLS
	}
	return host + HTTPSPortSuffix(port)
}

func (p Proxy) StartServer(b *strings.Builder) error {
	if p.Layout == Inline {
		p.StartInlineServer(b)
		return nil
	}
	return p.Layout.template().ExecuteTemplate(b, "server", p)
}

func (p Proxy) StartLocation(b *strings.Builder, path, target string) error {
	if p.Layout == Inline {
		p.StartInlineLocation(b, path, target)
		return nil
	}
	data := struct {
		Proxy
		Path, Target, BodyLimit string
		ReadTimeout             int
	}{Proxy: p, Path: path, Target: target}
	if p.Local.Size || p.SizeMB != 1024 {
		data.BodyLimit = strconv.Itoa(p.SizeMB)
		if p.SizeMB > 0 {
			data.BodyLimit += "m"
		}
	}
	if p.Local.Timeout || p.Timeout != 300 {
		data.ReadTimeout = p.Timeout
	}
	return p.Layout.template().ExecuteTemplate(b, "location", data)
}
