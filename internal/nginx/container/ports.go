package container

import (
	"fmt"
	"slices"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/config"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/ui"
)

func (t nginxContainer) portFields(s containerSite) []ui.CardField {
	mode := "检测失败"
	if n, err := t.network(); err == nil {
		mode = n.modeDisplay()
	}
	fields := []ui.CardField{{Label: "网络模式", Value: mode}, {Label: "监听端口", Value: s.PortSummary}}
	if !s.NoHTTPS {
		v := "开启"
		if s.NoRedirect {
			v = "关闭"
		}
		fields = append(fields, ui.CardField{Label: "强制 HTTPS", Value: v})
	}
	return fields
}

func inspectSite(text string) (*common.Site, error) {
	site, err := common.InspectSource(text, "site.conf", "http")
	if err != nil {
		return nil, err
	}
	if site == nil || site.PrimaryServer() == nil {
		return nil, fmt.Errorf("无法识别站点")
	}
	for _, s := range site.Servers {
		if !slices.Equal(s.Names, site.MainServer.Names) || (s.Directive != site.PrimaryServer() && !s.Redirect) {
			return nil, fmt.Errorf("含多个独立 server，请手动编辑")
		}
	}
	return site, nil
}

func syncRedirect(text string, port int) (string, error) {
	site, err := inspectSite(text)
	if err != nil {
		return "", err
	}
	return common.UpdateRedirectPort(text, site, port)
}

func changeIdentity(text string, old, next containerSite) (string, error) {
	site, err := inspectSite(text)
	if err != nil {
		return "", err
	}
	if old.Domain != next.Domain {
		var edits []config.Edit
		for _, s := range site.Servers {
			for _, d := range s.Directive.ChildrenNamed("server_name") {
				for _, tok := range d.Args {
					if tok.Value == old.Domain {
						edits = append(edits, config.Edit{Start: tok.Start, End: tok.End, Text: next.Domain})
					}
				}
			}
		}
		if len(edits) == 0 {
			return "", fmt.Errorf("找不到原域名")
		}
		text, err = config.ApplyEdits(text, edits)
		if err != nil {
			return "", err
		}
		site, err = inspectSite(text)
		if err != nil {
			return "", err
		}
	}
	cert, key := ssl.ContainerCertPath(next.certificateName()), ssl.ContainerKeyPath(next.certificateName())
	switch {
	case old.NoHTTPS && !next.NoHTTPS:
		text, err = common.EnableHTTPS(text, site.Config, site.PrimaryServer(), next.TLS, cert, key, next.Domain, !next.NoRedirect)
		if err == nil && !next.NoRedirect && next.PublicTLS != 0 {
			return syncRedirect(text, next.PublicTLS)
		}
	case !old.NoHTTPS && next.NoHTTPS:
		if site.Redirect {
			text, err = common.RemoveRedirect(text, site)
			if err != nil {
				return "", err
			}
			site, err = inspectSite(text)
			if err != nil {
				return "", err
			}
		}
		return common.DisableHTTPS(text, site.Config, site.PrimaryServer())
	case !next.NoHTTPS && old.certificateName() != next.certificateName():
		return common.SetCertificate(text, site.PrimaryServer(), cert, key)
	}
	return text, err
}

func (c console) editPorts(t nginxContainer, path, text, mode string) error {
	site, err := inspectSite(text)
	if err != nil {
		return err
	}
	n, err := t.network()
	if err != nil {
		return err
	}
	f := common.Form{V: c.v}
	var after string
	if mode == "redirect" {
		if site.Redirect {
			after, err = common.RemoveRedirect(text, site)
		} else {
			after, err = common.EnableRedirect(text, site, n.redirectPort(&f, site.TLSPort))
		}
	} else {
		tls := mode == "tlsPort"
		var ports []int
		for _, l := range common.Listeners(site.Config) {
			if l.SSL == tls && !slices.Contains(ports, l.Port) {
				ports = append(ports, l.Port)
			}
		}
		if len(ports) == 0 {
			return fmt.Errorf("找不到显式监听端口")
		}
		old := ports[0]
		if len(ports) > 1 {
			old = f.ListenPort(fmt.Sprintf("要修改的原端口 %v", ports), old)
			if f.Err != nil {
				return f.Err
			}
			if !slices.Contains(ports, old) {
				return fmt.Errorf("未监听该端口")
			}
		}
		other := site.TLSPort
		if tls {
			other = site.Port
		}
		p := n.askPort(&f, tls, old, other)
		if f.Err != nil {
			return f.Err
		}
		if old != p && slices.Contains(ports, p) {
			return fmt.Errorf("本站点已监听端口 %d", p)
		}
		after, err = common.SetListenPort(text, site.Config, old, p)
		if err == nil && tls && site.Redirect {
			if len(ports) == 1 || f.Yes("同时将 HTTPS 跳转指向此端口", false) {
				after, err = syncRedirect(after, n.redirectPort(&f, p))
			}
		}
	}
	if f.Err != nil {
		return f.Err
	}
	if err != nil {
		return err
	}
	if after == text {
		return nil
	}
	return c.confirmConfigs(t, []configChange{{path: path, before: text, exists: true, after: after}})
}
