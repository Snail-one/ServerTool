package common

import (
	"fmt"
	"net"
	"path/filepath"
	"strings"

	"snail_tool/internal/nginx/config"
)

const (
	ACMEFile         = "acme.conf"
	ChallengePath    = "/.well-known/acme-challenge/"
	ContainerWebroot = "/var/lib/nginx/snail-acme"
)

func isACMEPath(path string) bool {
	return path == SystemDir+"/"+ACMEFile || path == ContainerDir+"/"+ACMEFile || path == "/etc/nginx/"+SystemDir+"/"+ACMEFile
}

func IsACMEInclude(d *config.Directive) bool {
	return d.Name == "include" && len(d.Args) == 1 && isACMEPath(d.Arg(0))
}

func isChallengeLocation(d *config.Directive) bool {
	return d.Name == "location" && (d.Arg(0) == ChallengePath || d.Arg(0) == "^~" && d.Arg(1) == ChallengePath)
}

// HTTP01Target holds an uncommitted change for a single active virtual host.
// The caller chooses one target before invoking Save.
type HTTP01Target struct {
	Label, Webroot string
	Edits          []Edit
	Save           func([]Edit) error
}

type HTTP01Instance struct {
	Label, Dir, IncludeDir, Root, HostRoot, LegacyRoot string
	Port                                               int
	Save                                               func([]Edit) error
}

func HTTP01Snippet(root string) string {
	return "location ^~ " + ChallengePath + " {\n    root " + root + ";\n    auth_basic off;\n    allow all;\n}\n"
}

// Match only explicit domain names on a non-TLS listener. Never install a
// handler on an unrelated default server or a disabled virtual host.
func (in HTTP01Instance) Target(f Edit, domain string, remove bool) (*HTTP01Target, error) {
	if !f.Exists || !strings.HasSuffix(f.Path, ".conf") {
		return nil, nil
	}
	cfg, err := config.Parse(f.Before)
	if err != nil {
		return nil, err
	}
	var server *config.Directive
	for _, s := range cfg.Servers() {
		matches, listens := false, false
		for _, sn := range s.ChildrenNamed("server_name") {
			for _, name := range sn.ArgsValues() {
				if strings.EqualFold(name, domain) {
					matches = true
				}
			}
		}
		for _, d := range s.ChildrenNamed("listen") {
			l := parseListen(d)
			if !l.SSL && !l.UDP && l.Port == in.Port && !net.ParseIP(strings.Trim(l.Addr, "[]")).IsLoopback() {
				listens = true
			}
		}
		if !matches || !listens {
			continue
		}
		if server != nil {
			return nil, fmt.Errorf("存在多个匹配的 HTTP server，请核对 %s", f.Path)
		}
		server = s
	}
	if server == nil {
		return nil, nil
	}
	target := &HTTP01Target{Label: in.Label + " · " + filepath.Base(f.Path), Webroot: in.HostRoot, Save: in.Save}
	include := in.IncludeDir + "/" + ACMEFile
	var handler *config.Directive
	for _, d := range server.Children {
		if IsACMEInclude(d) || isChallengeLocation(d) {
			if handler != nil {
				return nil, fmt.Errorf("重复的 HTTP-01 验证入口")
			}
			handler = d
		}
	}
	if remove {
		if handler == nil || !IsACMEInclude(handler) || handler.Arg(0) != include {
			return nil, nil
		}
		// Other names on this server may depend on the same validation endpoint.
		names := server.ChildrenNamed("server_name")
		if len(names) != 1 || len(names[0].Args) != 1 {
			return nil, nil
		}
		f.After, err = cfg.ApplyEdits([]config.Edit{config.RemoveDirective(f.Before, handler)})
		if err != nil {
			return nil, err
		}
		target.Edits = []Edit{f}
		return target, nil
	}
	if server.FirstChild("return") != nil || server.FirstChild("rewrite") != nil {
		return nil, fmt.Errorf("server 层的跳转会优先于 HTTP-01 验证，请将跳转移至 location /")
	}
	if handler != nil {
		if isChallengeLocation(handler) {
			root := handler.FirstChild("root").Arg(0)
			if in.LegacyRoot != "" && root == in.LegacyRoot {
				// Keep acme.sh's existing renewal path for an already configured site.
				target.Webroot = root
				return target, nil
			}
			if root != in.Root {
				return nil, fmt.Errorf("已有 HTTP-01 验证目录与当前实例不符，请核对 %s", f.Path)
			}
			return target, nil
		}
		if handler.Arg(0) != include && !(in.IncludeDir == SystemDir && handler.Arg(0) == "/etc/nginx/"+include) {
			return nil, fmt.Errorf("现有 HTTP-01 引用与实例不符")
		}
	}
	if !PathOK(in.Root) {
		return nil, fmt.Errorf("HTTP-01 验证目录无效")
	}
	part, err := LoadEdit(filepath.Join(in.Dir, ACMEFile), HTTP01Snippet(in.Root))
	if err != nil {
		return nil, err
	}
	if !part.Exists {
		target.Edits = append(target.Edits, part)
	} else if part.Before != part.After {
		return nil, fmt.Errorf("已有自定义验证配置，未覆盖 %s", part.Path)
	}
	if handler == nil {
		edit, err := config.InsertDirective(f.Before, server, "include", include)
		if err != nil {
			return nil, err
		}
		f.After, err = cfg.ApplyEdits([]config.Edit{edit})
		if err != nil {
			return nil, err
		}
		target.Edits = append(target.Edits, f)
	}
	return target, nil
}

func (in HTTP01Instance) Targets(files []Edit, domain string, remove bool) []HTTP01Target {
	var targets []HTTP01Target
	for _, f := range files {
		target, err := in.Target(f, domain, remove)
		if err != nil {
			fmt.Println("跳过", in.Label, f.Path, err)
			continue
		}
		if target != nil {
			targets = append(targets, *target)
		}
	}
	return targets
}
