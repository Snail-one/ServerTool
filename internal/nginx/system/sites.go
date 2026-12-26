package system

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"snail_tool/internal/log"
	"snail_tool/internal/nginx/common"
	nginxcontainer "snail_tool/internal/nginx/container"
	"snail_tool/internal/ui"
)

func (c console) configure(old file, s site) error {
	return c.configureMode(old, s, "")
}

func siteSettingLabel(mode string) string {
	switch mode {
	case "name":
		return "修改规则名称"
	case "kind":
		return "修改协议"
	case "domain":
		return "修改域名"
	case "port":
		return "修改监听端口"
	case "target":
		return "修改代理目标"
	case "static":
		return "修改类型与网站目录"
	case "https":
		return "HTTPS 设置"
	case "advanced":
		return "高级参数"
	case "timeout":
		return "修改会话超时"
	}
	return "站点设置"
}

func (c console) configureMode(old file, s site, mode string) error {
	title := "站点配置"
	if !old.Exists {
		switch s.Kind {
		case "proxy":
			title = "添加反向代理"
		case "static":
			title = "添加静态网站"
		case "tcp", "udp":
			title = "stream 转发"
		}
	}
	if mode != "" {
		title = siteSettingLabel(mode)
	}
	group := "http"
	if s.stream() {
		group = "stream"
	}
	c.page(title)
	card := []ui.CardField{
		{Label: "配置类型", Value: title},
		{Label: "托管目录", Value: c.dir(group)},
		{Label: "主配置", Value: c.main},
	}
	if s.Kind == "proxy" {
		mode := "公共配置"
		if s.Independent {
			mode = "独立配置"
		}
		card = append(card, ui.CardField{Label: "配置方式", Value: mode})
	}
	if old.Exists {
		card = append(card, ui.CardField{Label: "配置文件", Value: old.Path})
	}
	ui.PrintInfoCard(title, card...)
	fmt.Println()
	if !old.Exists {
		s.Port = 80
		s.TLS = 443
		s.Host = true
		s.Timeout = 60
		s.Size = 100
		s.Buffer = true
		if s.Kind == "proxy" {
			s.Size, s.Timeout, s.Socket, s.Buffer = 1024, 300, true, false
			if s.Independent {
				d := common.NewInlineProxy()
				s.Size, s.Timeout, s.Socket, s.Host, s.Buffer = d.SizeMB, d.Timeout, d.Socket, d.Host, d.Buffer
			}
		}
	}
	want := func(name string) bool { return mode == "" || mode == name }
	useHTTPS := true
	if old.Exists && mode != "" {
		useHTTPS = s.Cert != ""
	}
	useAdvanced := mode == "advanced"
	selectedPort := 0
	if old.Exists && (mode == "" || mode == "port") {
		if parsed, err := common.InspectSource(old.Text, old.Path, group); err == nil && parsed != nil {
			seen := map[int]bool{}
			var ports []int
			for _, server := range parsed.Servers {
				for _, listen := range server.Listens {
					if listen.Port == 0 || seen[listen.Port] {
						continue
					}
					if !s.stream() && listen.SSL {
						continue
					}
					seen[listen.Port] = true
					ports = append(ports, listen.Port)
				}
			}
			sort.Ints(ports)
			if len(ports) > 1 {
				labels := make([]string, len(ports))
				for i, p := range ports {
					labels[i] = strconv.Itoa(p)
				}
				idx, err := common.PickPage(c.v, labels, func() {
					ui.MenuSection("选择要修改的监听项")
				})
				if err != nil {
					return err
				}
				selectedPort = ports[idx]
				s.Port = selectedPort
			} else if len(ports) == 1 {
				selectedPort = ports[0]
			}
		}
	}

	askStep := func(fn func(f *common.Form) error) error {
		f := common.Form{V: c.v}
		if err := fn(&f); err != nil {
			return err
		}
		if f.Err != nil {
			return f.Err
		}
		return nil
	}

	var steps []ui.PromptStep
	if s.stream() {
		if want("name") {
			steps = append(steps, ui.PromptStep{Run: func() error {
				return askStep(func(f *common.Form) error {
					s.Name = f.Ask("规则名称", s.Name)
					return nil
				})
			}})
		}
		if want("kind") {
			steps = append(steps, ui.PromptStep{Run: func() error {
				return askStep(func(f *common.Form) error {
					s.Kind = f.Ask("协议 tcp / udp", s.Kind)
					if !s.stream() {
						f.Err = fmt.Errorf("协议无效")
					}
					return nil
				})
			}})
		}
		if want("port") {
			steps = append(steps, ui.PromptStep{Run: func() error {
				return askStep(func(f *common.Form) error {
					s.Port = f.ListenPort("监听端口", s.Port)
					return nil
				})
			}})
		}
		if want("target") {
			steps = append(steps, ui.PromptStep{Run: func() error {
				return askStep(func(f *common.Form) error {
					s.Target = f.Ask("目标 host:port", s.Target)
					return nil
				})
			}})
		}
		if want("timeout") {
			steps = append(steps, ui.PromptStep{Run: func() error {
				return askStep(func(f *common.Form) error {
					s.Timeout = f.Number("会话超时（秒）", s.Timeout)
					return nil
				})
			}})
		}
	} else {
		if want("domain") {
			steps = append(steps, ui.PromptStep{Run: func() error {
				common.DomainHintCard()
				fmt.Println()
				return askStep(func(f *common.Form) error {
					previous := s.Name
					value := strings.ToLower(f.Ask("域名", s.Name))
					if f.Err != nil {
						return nil
					}
					if !domain(strings.TrimPrefix(value, "*.")) {
						f.Err = fmt.Errorf("域名无效")
						return nil
					}
					if !old.Exists {
						name := strings.ReplaceAll(value, "*.", "wildcard-")
						for _, path := range []string{filepath.Join(c.dir("http"), name+".conf"), filepath.Join(c.dir("http"), name+".conf.off")} {
							existing, err := read(path)
							if err != nil {
								f.Err = err
								return nil
							}
							if existing.Exists {
								f.Err = fmt.Errorf("站点配置已存在：%s", path)
								return nil
							}
						}
					}
					s.Name = value
					if !old.Exists && !s.stream() && s.Name != previous {
						s.Cert, s.Key = "", ""
						if d, _, ok, err := c.matchCertificate(s.Name); err == nil && ok {
							s.Cert, s.Key = d.Cert, d.Key
							useHTTPS = true
						}
					}
					return nil
				})
			}})
		}
		if s.Kind == "proxy" {
			if want("target") {
				steps = append(steps, ui.PromptStep{Run: func() error {
					fmt.Println()
					for {
						common.ProxyTargetHintCard(true, false)
						fmt.Println()
						f := common.Form{V: c.v}
						value := f.Ask("代理目标（端口 / URL / 多目标用 | 分隔 / 输入 d 选择容器）", s.Target)
						if f.Err != nil {
							return f.Err
						}
						if value != "d" {
							s.Target = value
							return nil
						}
						path := append([]string{"系统 Nginx"}, c.path...)
						path = append(path, title)
						target, err := nginxcontainer.Published(c.v, path...)
						if err != nil {
							if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
								c.page(title)
								continue
							}
							return err
						}
						s.Target = target
						return nil
					}
				}},
					ui.PromptStep{Run: func() error {
						return askStep(func(f *common.Form) error {
							s.Socket = f.Yes("启用 WebSocket", s.Socket)
							return nil
						})
					}},
				)
			}
		} else if want("static") {
			steps = append(steps,
				ui.PromptStep{Run: func() error {
					return askStep(func(f *common.Form) error {
						s.Kind = f.Ask("类型 static 普通 / spa 单页 / index 公开目录", s.Kind)
						if f.Err != nil {
							return nil
						}
						if s.Kind != "static" && s.Kind != "spa" && s.Kind != "index" {
							f.Err = fmt.Errorf("静态类型无效")
						}
						return nil
					})
				}},
				ui.PromptStep{Run: func() error {
					return askStep(func(f *common.Form) error {
						if s.Target == "" {
							s.Target = "/var/www/" + s.Name
						}
						s.Target = f.Ask("网站目录（需已存在）", s.Target)
						if f.Err != nil {
							return nil
						}
						if info, e := os.Stat(s.Target); e != nil || !info.IsDir() {
							f.Err = fmt.Errorf("网站目录不存在")
						}
						return nil
					})
				}},
				ui.PromptStep{Enabled: func() bool { return s.Kind == "index" }, Run: func() error {
					return common.Confirm(c.v, "将公开目录中的文件列表，继续？")
				}},
			)
		}
		if want("port") {
			steps = append(steps, ui.PromptStep{Run: func() error {
				return askStep(func(f *common.Form) error {
					s.Port = f.ListenPort("HTTP 端口", s.Port)
					return nil
				})
			}})
		}
		if want("https") {
			steps = append(steps,
				ui.PromptStep{Run: func() error {
					return askStep(func(f *common.Form) error {
						useHTTPS = f.Yes("使用已有 HTTPS 证书（按域名匹配统一证书库）", useHTTPS)
						return nil
					})
				}},
				ui.PromptStep{Enabled: func() bool { return useHTTPS }, Run: func() error {
					if old.Exists && s.Cert != "" && s.Key != "" {
						fmt.Println()
						ui.PrintInfoCard("使用现有 HTTPS 证书",
							ui.CardField{Label: "证书链", Value: s.Cert},
							ui.CardField{Label: "私钥", Value: s.Key},
						)
						fmt.Println()
						return nil
					}
					d, matched, ok, err := c.matchCertificate(s.Name)
					if err != nil {
						return err
					}
					if ok {
						s.Cert, s.Key = d.Cert, d.Key
						fmt.Println()
						ui.PrintInfoCard("已匹配 HTTPS 证书",
							ui.CardField{Label: "匹配域名", Value: matched},
							ui.CardField{Label: "证书链", Value: s.Cert},
							ui.CardField{Label: "私钥", Value: s.Key},
						)
						fmt.Println()
						return nil
					}
					f := common.Form{V: c.v}
					certPath := f.Ask("证书链绝对路径（未匹配到域名证书，可手动指定）", s.Cert)
					if f.Err != nil {
						return f.Err
					}
					if !pathOK(certPath) || filepath.Dir(certPath) == "/" {
						return fmt.Errorf("证书链路径无效")
					}
					keyPath := f.Ask("私钥绝对路径", s.Key)
					if f.Err != nil {
						return f.Err
					}
					if !pathOK(keyPath) || filepath.Dir(keyPath) == "/" {
						return fmt.Errorf("私钥路径无效")
					}
					s.Cert, s.Key = certPath, keyPath
					fmt.Println()
					ui.PrintInfoCard("使用手动 HTTPS 证书",
						ui.CardField{Label: "证书链", Value: s.Cert},
						ui.CardField{Label: "私钥", Value: s.Key},
					)
					fmt.Println()
					return nil
				}},
				ui.PromptStep{Enabled: func() bool { return useHTTPS }, Run: func() error {
					return askStep(func(f *common.Form) error {
						s.TLS = f.ListenPort("HTTPS 端口", s.TLS)
						return nil
					})
				}},
				ui.PromptStep{Enabled: func() bool { return useHTTPS }, Run: func() error {
					return askStep(func(f *common.Form) error {
						s.Redirect = f.Yes("强制跳转 HTTPS", !old.Exists || s.Redirect)
						if useHTTPS && (s.Cert == "" || s.Key == "") {
							f.Err = fmt.Errorf("请填写证书和私钥路径")
						}
						return nil
					})
				}},
			)
		}
		if mode == "" {
			steps = append(steps, ui.PromptStep{Run: func() error {
				return askStep(func(f *common.Form) error {
					useAdvanced = f.Yes("编辑高级参数", false)
					return nil
				})
			}})
		}
		if want("advanced") {
			steps = append(steps,
				ui.PromptStep{Enabled: func() bool { return useAdvanced }, Run: func() error {
					return askStep(func(f *common.Form) error {
						if s.Kind == "proxy" && !s.Independent {
							s.Size, s.Local.Size = common.OverrideNumber(f, "请求体上限 MB，=0 不限", s.Size, 1024, 0, 1000000, s.Local.Size)
						} else {
							label := "请求体上限 MB"
							if s.Kind == "proxy" {
								label = "请求体上限 MB，=0 不限"
								s.Local.Size = false
							}
							s.Size = f.Number(label, s.Size)
						}
						return nil
					})
				}},
				ui.PromptStep{Enabled: func() bool { return useAdvanced }, Run: func() error {
					return askStep(func(f *common.Form) error {
						s.Rate = f.Number("限流 次/秒（- 关闭）", s.Rate)
						return nil
					})
				}},
				ui.PromptStep{Enabled: func() bool { return useAdvanced }, Run: func() error {
					return askStep(func(f *common.Form) error {
						s.Allow = f.Ask("允许的 IP / CIDR（逗号分隔，其他来源拒绝）", s.Allow)
						return nil
					})
				}},
				ui.PromptStep{Enabled: func() bool { return useAdvanced }, Run: func() error {
					return askStep(func(f *common.Form) error {
						s.Auth = f.Ask("Basic Auth 的 htpasswd 文件路径", s.Auth)
						return nil
					})
				}},
				ui.PromptStep{Enabled: func() bool { return useAdvanced && s.Kind == "proxy" }, Run: func() error {
					return askStep(func(f *common.Form) error {
						if s.Independent {
							s.Local.Timeout = false
							s.Timeout = f.Number("代理读写超时（秒）", s.Timeout)
							if f.Err == nil && (s.Timeout < 1 || s.Timeout > 86400) {
								f.Err = fmt.Errorf("代理读写超时无效，请输入 1-86400")
							}
							return nil
						}
						s.Timeout, s.Local.Timeout = common.OverrideNumber(f, "代理读写超时（秒）", s.Timeout, 300, 1, 86400, s.Local.Timeout)
						return nil
					})
				}},
				ui.PromptStep{Enabled: func() bool { return useAdvanced && s.Kind == "proxy" }, Run: func() error {
					return askStep(func(f *common.Form) error {
						s.Host = f.Yes("保留请求 Host", s.Host)
						return nil
					})
				}},
				ui.PromptStep{Enabled: func() bool { return useAdvanced && s.Kind == "proxy" }, Run: func() error {
					return askStep(func(f *common.Form) error {
						if s.Independent {
							s.Local.Buffer = false
							s.Buffer = f.Yes("响应缓冲", s.Buffer)
							return nil
						}
						s.Buffer, s.Local.Buffer = common.OverrideBuffer(f, s.Buffer, s.Local.Buffer)
						return nil
					})
				}},
				ui.PromptStep{Enabled: func() bool { return useAdvanced && s.Kind == "proxy" }, Run: func() error {
					return askStep(func(f *common.Form) error {
						s.Headers = f.Ask("自定义请求头（X-Name=value，逗号分隔）", s.Headers)
						return nil
					})
				}},
				ui.PromptStep{Enabled: func() bool { return useAdvanced && s.Kind == "proxy" }, Run: func() error {
					return askStep(func(f *common.Form) error {
						s.Routes = f.Ask("额外路径（/api/=8080,/img/=9000，保留原 URI）", s.Routes)
						return nil
					})
				}},
				ui.PromptStep{Enabled: func() bool { return useAdvanced && s.Kind == "proxy" }, Run: func() error {
					return askStep(func(f *common.Form) error {
						s.Cache = f.Number("公开响应缓存分钟数（- 关闭，仅适合公开内容）", s.Cache)
						return nil
					})
				}},
			)
		}
	}
	if err := common.RunSteps(steps...); err != nil {
		return err
	}
	if !useHTTPS {
		s.Cert = ""
		s.Key = ""
		s.Redirect = false
	}
	if old.Exists {
		parsed, err := common.InspectSource(old.Text, old.Path, group)
		if err != nil {
			return err
		}
		previous := siteFromParsed(parsed)
		if selectedPort != 0 {
			previous.Port = selectedPort
		}
		nextText, err := applySiteChanges(old.Text, previous, s)
		if err != nil {
			return err
		}
		if nextText == old.Text {
			return c.save(nil)
		}
		batch, err := c.withUpgradeMap([]change{old.set(nextText)}, nextText)
		if err != nil {
			return err
		}
		return c.save(batch)
	}
	text, e := s.render()
	if e != nil {
		return e
	}
	batch, e := c.newConfig(group, strings.ReplaceAll(s.Name, "*.", "wildcard-"), text)
	if e != nil {
		return e
	}
	return c.save(batch)
}

func (c console) selectFiles(files []file) ([]file, error) {
	val, e := c.v.Ask("请输入文件序号（逗号分隔）：")
	if e != nil {
		return nil, e
	}
	if ui.IsReturnChoice(val) {
		return nil, ui.ErrReturnToMenu
	}
	var picked []file
	for _, part := range split(val) {
		n, e := strconv.Atoi(strings.TrimSpace(part))
		if e != nil || n < 1 || n > len(files) {
			return nil, fmt.Errorf("序号无效")
		}
		picked = append(picked, files[n-1])
	}
	if len(picked) == 0 {
		return nil, ui.ErrReturnToMenu
	}
	return picked, nil
}
func toggle(files []file) ([]change, error) {
	var batch []change
	for _, f := range files {
		dst := strings.TrimSuffix(f.Path, ".off")
		if dst == f.Path {
			dst += ".off"
		}
		other, e := read(dst)
		if e != nil {
			return nil, e
		}
		if other.Exists {
			return nil, fmt.Errorf("目标已存在：%s", dst)
		}
		next := f
		next.Path = dst
		batch = append(batch, f.remove(), change{other, next})
	}
	return batch, nil
}
func (c console) sites() error {
	invalid := false
	for !c.v.InputEnded() {
		c.page("站点与转发")
		files, e := c.list()
		if e != nil {
			return e
		}
		main, e := read(c.main)
		if e != nil {
			return e
		}
		fallback := c.inspectFallback(files, main.Text)
		list := c.siteList(c.siteFiles(files), main.Text)
		fields := append(list.summary, fallback.field(), ui.CardField{Label: "配置目录", Value: c.dir("")})
		ui.PrintInfoCard("站点与转发概览", fields...)
		fmt.Println()
		if len(list.rows) == 0 {
			fmt.Println("  暂无站点或 stream 转发")
		} else {
			common.PrintSites(list.rows)
		}
		fmt.Println()
		ui.MenuSection("站点操作")
		ui.MenuShortcutHint("a", "添加配置", "反向代理、静态网站、stream 转发与默认兜底")
		if fallback.disabled {
			ui.MenuShortcutHint("e", "启用默认兜底配置", "将停用的默认兜底恢复为启用")
		}
		ui.MenuShortcutHint("t", "批量切换启停", "反转启用 / 停用状态")
		ui.MenuShortcutHint("r", common.RegenerateLabel, "使用最新内置反代模板")
		ui.MenuShortcutHint("i", "已有配置 / 导入", "导入已有站点配置")
		ui.MenuExit("0/q", "返回")
		if invalid {
			ui.InvalidChoice()
			invalid = false
		}
		choice, err := c.v.AskRequired("请选择：")
		if err != nil {
			return err
		}
		if ui.IsReturnChoice(choice) {
			return ui.ErrReturnToMenu
		}
		choice = strings.ToLower(strings.TrimSpace(choice))
		if index, convErr := strconv.Atoi(choice); convErr == nil && index >= 1 && index <= len(list.files) {
			ui.RunAction(c.v, "站点操作失败", func() error {
				return c.child("站点与转发").siteDetail(list.files[index-1])
			})
			continue
		}
		switch choice {
		case "e":
			if !fallback.disabled {
				invalid = true
				continue
			}
			ui.RunAction(c.v, "启用默认兜底配置失败", func() error {
				return c.child("站点与转发").enableFallback()
			})
		case "a":
			kind, err := c.child("站点与转发").pickAddConfig(fallback)
			if err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
					continue
				}
				return err
			}
			switch kind {
			case "proxy", "proxy-independent":
				independent := kind == "proxy-independent"
				ui.RunAction(c.v, "添加反向代理失败", func() error {
					return c.child("站点与转发").configure(file{}, site{Kind: "proxy", Independent: independent})
				})
			case "static":
				ui.RunAction(c.v, "添加静态网站失败", func() error {
					return c.child("站点与转发").configure(file{}, site{Kind: "static"})
				})
			case "stream":
				if !streamModuleCheck() {
					log.Warn("未检测到 Nginx stream 模块，请先安装 libnginx-mod-stream / nginx-mod-stream")
					c.v.Pause()
					continue
				}
				ui.RunAction(c.v, "添加 stream 转发失败", func() error {
					return c.child("站点与转发").configure(file{}, site{Kind: "tcp"})
				})
			case "fallback":
				label, _, ok := fallback.action()
				if !ok {
					invalid = true
					continue
				}
				ui.RunAction(c.v, label+"失败", func() error {
					return c.child("站点与转发").handleFallback()
				})
			}
		case "r":
			ui.RunAction(c.v, common.RegenerateLabel+"失败", func() error {
				c.page("站点与转发", common.RegenerateLabel)
				ids, err := common.RegenerateSelection(c.v, list.rows)
				if err != nil {
					return err
				}
				var picked []file
				for _, i := range ids {
					picked = append(picked, list.files[i])
				}
				return c.regenerate(picked)
			})
		case "t":
			ui.RunAction(c.v, "批量切换启停失败", func() error {
				return c.child("站点与转发").batchToggle(list)
			})
		case "i":
			ui.RunAction(c.v, "导入已有配置失败", func() error {
				return c.child("站点与转发").existing()
			})
		default:
			invalid = true
		}
	}
	return ui.ErrReturnToMenu
}

func (c console) pickAddConfig(fallback fallbackState) (string, error) {
	items := []string{"反向代理", "静态网站", "stream 转发"}
	hints := []string{"输入域名和代理目标", "填写已有网站目录", "配置本机端口到目标 host:port（需要 stream 模块）"}
	kinds := []string{"proxy", "static", "stream"}
	if label, hint, ok := fallback.action(); ok {
		items = append(items, label)
		hints = append(hints, hint)
		kinds = append(kinds, "fallback")
	}
	index, err := c.pickGroupsPage([]menuGroup{{title: "选择添加类型", items: items, hints: hints}}, func() { c.page("添加配置") })
	if err != nil {
		return "", err
	}
	if kinds[index] != "proxy" {
		return kinds[index], nil
	}
	layouts := []menuGroup{{
		title: "选择配置方式",
		items: []string{"公共配置", "独立配置"},
		hints: []string{"引用公共 ssl.conf / proxy.conf，统一修改所有站点", "配置直接写入站点文件，不引用公共反代配置"},
	}}
	layout, err := c.pickGroupsPage(layouts, func() { c.page("反向代理配置方式") })
	if err != nil {
		return "", err
	}
	if layout == 0 {
		return "proxy", nil
	}
	return "proxy-independent", nil
}

func (c console) siteSettings(x file) error {
	for !c.v.InputEnded() {
		current, err := read(x.Path)
		if err != nil {
			return err
		}
		if !current.Exists {
			return ui.ErrReturnToMenu
		}
		s, ok := decode(current.Text)
		if !ok {
			return ui.ErrReturnToMenu
		}
		var modes, labels, hints []string
		add := func(mode, label, hint string) {
			modes = append(modes, mode)
			labels = append(labels, label)
			hints = append(hints, hint)
		}
		if s.stream() {
			add("name", "规则名称", "修改 stream 规则名称")
			add("kind", "协议", "修改协议 TCP / UDP")
			add("port", "监听端口", "修改监听端口")
			add("target", "目标", "修改目标 host:port")
			add("timeout", "会话超时", "修改会话超时")
		} else {
			add("domain", "域名", "修改站点域名")
			add("port", "监听端口", "修改 HTTP 监听端口")
			if s.Kind == "proxy" {
				add("target", "代理目标", "修改代理目标与 WebSocket")
			} else {
				add("static", "类型与网站目录", "修改静态类型和网站目录")
			}
			add("https", "HTTPS 设置", "启用或关闭 HTTPS、证书、HTTPS 端口与跳转")
			add("advanced", "高级参数", "请求体大小、限流、访问控制、超时、缓冲、请求头与路径")
		}
		draw := func() {
			c.page(filepath.Base(current.Path), "站点设置")
			ui.PrintInfoCard("站点设置",
				ui.CardField{Label: "站点", Value: s.Name},
				ui.CardField{Label: "类型", Value: siteKinds[s.Kind]},
				ui.CardField{Label: "配置文件", Value: current.Path},
			)
			fmt.Println()
			ui.MenuSection("站点设置")
			for i := range modes {
				ui.MenuOptionHint(strconv.Itoa(i+1), labels[i], hints[i])
			}
			ui.MenuExit("0/q", "返回")
		}
		index, err := c.chooseDrawing(len(modes), draw)
		if err != nil {
			return err
		}
		ui.RunAction(c.v, "修改站点设置失败", func() error {
			return c.configureMode(current, s, modes[index])
		})
	}
	return ui.ErrReturnToMenu
}

func (c console) siteDetail(x file) error {
	invalid := false
siteDetailLoop:
	for !c.v.InputEnded() {
		c.page(filepath.Base(x.Path))
		s, ok := decode(x.Text)
		parsed, perr := common.InspectSource(x.Text, x.Path, "http")
		if ok && perr == nil {
			target := s.Target
			if s.Kind == "proxy" {
				target = common.ProxyTarget(target)
			}
			fields := []ui.CardField{
				{Label: "名称", Value: s.Name},
				{Label: "类型", Value: siteKinds[s.Kind]},
				common.SourceField(x.Text),
				{Label: "监听端口", Value: strconv.Itoa(s.Port)},
				{Label: "目标", Value: target},
			}
			if parsed.Dynamic {
				fields = append(fields, ui.CardField{Label: "目标类型", Value: "动态变量", Detail: "表达式：" + parsed.Target})
			}
			if parsed.UpstreamRef != "" {
				fields = append(fields, ui.CardField{Label: "上游引用", Value: parsed.UpstreamRef})
			}
			fields = append(fields, ui.CardField{Label: "配置文件", Value: x.Path})
			if s.Cert != "" {
				fields = append(fields,
					ui.CardField{Label: "HTTPS", Value: fmt.Sprintf("%d · %s", s.TLS, expiry(s.Cert))},
					ui.CardField{Label: "证书", Value: s.Cert},
				)
			}
			ui.PrintInfoCard("站点信息", fields...)
		} else {
			ui.PrintInfoCard("站点信息",
				ui.CardField{Label: "文件", Value: x.Path},
				ui.CardField{Label: "状态", Value: "原文配置，无法解析为表单站点"},
				ui.CardField{Label: "配置来源", Value: "待核对"},
			)
		}
		fmt.Println()
		layoutAction := -1
		layoutLabel := ""
		if ok && s.Kind == "proxy" && perr == nil && parsed.Source != common.SourceCustom && parsed.Source != common.SourceUnknown {
			layoutLabel = "改为独立配置"
			if s.Independent {
				layoutLabel = "改为共享配置"
			}
			layoutAction = 7
		}
		ui.MenuSection("查看与修改")
		ui.MenuOptionHint("1", "查看完整配置", "显示配置文件原文")
		ui.MenuOptionHint("2", "站点设置", "分项修改域名、端口、代理目标、HTTPS 与高级参数")
		ui.MenuOptionHint("3", "手动编辑", "使用编辑器直接修改原文")
		fmt.Println()
		ui.MenuSection("启停与历史")
		ui.MenuOptionHint("4", "切换启停", "切换站点启用或停用")
		ui.MenuOptionHint("5", "查看历史并恢复", "查看并恢复该配置的历史备份")
		fmt.Println()
		ui.MenuSection("快捷操作")
		ui.MenuShortcutHint("d", "删除配置", "删除站点配置，保留网站文件和证书")
		ui.MenuShortcutHint("v", "查看访问日志", "实时跟踪该站点访问日志")
		if layoutAction >= 0 {
			ui.MenuShortcutHint("a", layoutLabel, "在公共配置和独立配置之间切换")
			if s.Independent {
				ui.MenuShortcutHint("r", common.RegenerateLabel, "使用最新内置反代模板")
			}
		}
		ui.MenuExit("0/q", "返回")
		if invalid {
			ui.InvalidChoice()
			invalid = false
		}
		var action int
		for {
			choice, err := c.v.AskRequired("请选择：")
			if err != nil {
				return err
			}
			if ui.IsReturnChoice(choice) {
				return ui.ErrReturnToMenu
			}
			choice = strings.ToLower(strings.TrimSpace(choice))
			switch choice {
			case "r":
				if layoutAction < 0 || !s.Independent {
					invalid = true
					continue siteDetailLoop
				}
				action = 8
			case "d":
				action = 5
			case "v":
				action = 6
			case "a":
				if layoutAction < 0 {
					invalid = true
					continue siteDetailLoop
				}
				action = layoutAction
			default:
				number, convErr := strconv.Atoi(choice)
				if convErr != nil || number < 1 || number > 5 {
					invalid = true
					continue siteDetailLoop
				}
				action = number - 1
			}
			break
		}
		if action == 8 {
			c.page(filepath.Base(x.Path), common.RegenerateLabel)
			ui.RunAction(c.v, common.RegenerateLabel+"失败", func() error { return c.regenerate([]file{x}) })
			updated, err := read(x.Path)
			if err != nil {
				return err
			}
			if !updated.Exists {
				return ui.ErrReturnToMenu
			}
			x = updated
			continue
		}
		if layoutAction >= 0 && action == layoutAction {
			c.page(filepath.Base(x.Path), layoutLabel)
			ui.RunAction(c.v, "切换配置方式失败", func() error { return c.toggleSiteLayout(x, s) })
			if updated, err := read(x.Path); err == nil {
				x = updated
			}
			continue
		}
		switch action {
		case 0:
			c.page(filepath.Base(x.Path), "查看完整配置")
			ui.PrintInfoCard("配置详情",
				ui.CardField{Label: "文件", Value: x.Path},
				ui.CardField{Label: "内容", Value: "配置文件原文"},
			)
			fmt.Println()
			ui.MenuSection("配置内容")
			fmt.Print(x.Text)
			c.v.PauseWithPrompt("按回车返回站点详情…")
		case 1:
			if !ok {
				ui.RunAction(c.v, "修改站点失败", func() error {
					return fmt.Errorf("配置已手动修改或模板版本不同，请使用原文编辑")
				})
				continue
			}
			ui.RunAction(c.v, "修改站点设置失败", func() error { return c.siteSettings(x) })
			if updated, err := read(x.Path); err == nil {
				x = updated
			}
		case 2:
			ui.RunAction(c.v, "编辑站点失败", func() error { return c.edit([]file{x}) })
			if updated, err := read(x.Path); err == nil {
				x = updated
			}
		case 3:
			nextPath := x.Path
			ui.RunAction(c.v, "切换启停失败", func() error {
				batch, err := toggle([]file{x})
				if err != nil {
					return err
				}
				if len(batch) > 0 {
					nextPath = batch[len(batch)-1].After.Path
				}
				return c.save(batch)
			})
			if updated, err := read(nextPath); err == nil {
				x = updated
			}
		case 4:
			ui.RunAction(c.v, "恢复备份失败", func() error {
				return c.child(filepath.Base(x.Path)).backups(x.Path)
			})
		case 5:
			if err := c.confirm("删除 " + x.Path + "？"); err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
					continue
				}
				return err
			}
			removed := false
			ui.RunAction(c.v, "删除站点失败", func() error {
				if err := c.save([]change{x.remove()}); err != nil {
					return err
				}
				removed = true
				return nil
			})
			if removed {
				return ui.ErrReturnToMenu
			}
		case 6:
			c.page(filepath.Base(x.Path), "查看访问日志")
			if !ok || s.stream() {
				ui.RunAction(c.v, "查看日志失败", func() error {
					return fmt.Errorf("请在日志菜单选择实际日志文件")
				})
				continue
			}
			ui.RunAction(c.v, "查看日志失败", func() error {
				if err := siteLog(s.Name); err != nil {
					return err
				}
				c.v.PauseWithPrompt("按回车返回站点详情…")
				return ui.ErrReturnToMenu
			})
		}
	}
	return ui.ErrReturnToMenu
}

func (c console) toggleSiteLayout(x file, s site) error {
	parsed, err := common.InspectSource(x.Text, x.Path, "http")
	if err != nil {
		return err
	}
	var text string
	if parsed.Source == common.SourceCustom || parsed.Source == common.SourceUnknown {
		return fmt.Errorf("站点配置来源无法可靠识别，请手动编辑")
	}
	if parsed.Source == common.SourceIndependent {
		// Independent -> shared: remove directives identical to common files
		// and restore include directives.
		text, err = common.RemoveInlinedCommon(x.Text, parsed.PrimaryServer(), c.dir("common"), common.SystemDir)
	} else {
		// Shared/partial -> independent: inline the referenced common files.
		text, err = common.InlineCommonIncludes(x.Text, parsed.Config, c.dir("common"))
	}
	if err != nil {
		return err
	}
	if text == x.Text {
		return c.save(nil)
	}
	batch, err := c.withUpgradeMap([]change{x.set(text)}, text)
	if err != nil {
		return err
	}
	return c.save(batch)
}

func (c console) regenerate(files []file) error {
	var inputs []common.Edit
	for _, f := range files {
		inputs = append(inputs, common.Edit{Path: f.Path, Before: f.Text, Exists: f.Exists})
	}
	edits := common.RegenerateEdits(inputs)
	if len(edits) == 0 {
		return nil
	}
	batch, err := changesFor(edits)
	if err != nil {
		return err
	}
	return c.save(batch)
}

func (c console) batchToggle(list siteList) error {
	if len(list.files) == 0 {
		return fmt.Errorf("暂无可操作的站点文件")
	}
	c.page("批量切换启停")
	common.PrintSites(list.rows)
	ui.MenuExit("0/q", "返回")
	picked, err := c.selectFiles(list.files)
	if err != nil {
		return err
	}
	batch, err := toggle(picked)
	if err != nil {
		return err
	}
	return c.save(batch)
}

func (c console) existing() error {
	for !c.v.InputEnded() {
		page := c.child("已有配置 / 导入")
		paths := map[string]bool{}
		for _, pattern := range []string{"conf.d/*.conf", "sites-enabled/*", "sites-available/*", "http.d/*.conf"} {
			found, _ := filepath.Glob(filepath.Join(c.root(), pattern))
			for _, path := range found {
				real, e := filepath.EvalSymlinks(path)
				if e == nil && c.valid(real) {
					paths[real] = true
				}
			}
		}
		if dump, e := output("nginx", "-T", "-c", c.main); e == nil {
			for _, line := range strings.Split(dump, "\n") {
				if p, ok := strings.CutPrefix(line, "# configuration file "); ok {
					real, e := filepath.EvalSymlinks(strings.TrimSuffix(p, ":"))
					if e == nil && c.valid(real) && strings.HasSuffix(real, ".conf") {
						paths[real] = true
					}
				}
			}
		}
		var labels []string
		for p := range paths {
			labels = append(labels, p)
		}
		sort.Strings(labels)
		discoveredCount := len(labels)
		labels = append(labels, "手动输入配置目录内路径")
		var groups []menuGroup
		if len(labels) > 1 {
			discovered := labels[:len(labels)-1]
			hints := make([]string, len(discovered))
			for index := range hints {
				hints[index] = "查看或导入此配置"
			}
			groups = append(groups, menuGroup{title: "已发现配置", items: discovered, hints: hints})
		}
		groups = append(groups, menuGroup{title: "手动输入", items: labels[len(labels)-1:], hints: []string{"填写 Nginx 配置目录内的绝对路径"}})
		drawHeader := func() {
			page.page()
			ui.PrintInfoCard("已有配置",
				ui.CardField{Label: "配置来源目录", Value: c.root()},
				ui.CardField{Label: "已发现配置", Value: fmt.Sprintf("%d 个", discoveredCount)},
				ui.CardField{Label: "主配置", Value: c.main},
			)
			fmt.Println()
		}
		i, e := page.pickGroupsPage(groups, drawHeader)
		if e != nil {
			return e
		}
		p := labels[i]
		if i == len(labels)-1 {
			p, e = c.v.Ask("绝对路径：")
			if e != nil {
				return e
			}
			if ui.IsReturnChoice(p) {
				continue
			}
			if !c.valid(p) {
				ui.RunAction(c.v, "读取配置失败", func() error {
					return fmt.Errorf("路径超出管理范围")
				})
				continue
			}
		}
		x, e := read(p)
		if e != nil {
			ui.RunAction(c.v, "读取配置失败", func() error { return e })
			continue
		}
		if !x.Exists {
			ui.RunAction(c.v, "读取配置失败", func() error { return fmt.Errorf("文件不存在") })
			continue
		}
		detail := page.child(filepath.Base(p))
		detailGroups := []menuGroup{
			{
				title: "查看与编辑",
				items: []string{"查看", "编辑原文件", "历史恢复"},
				hints: []string{"显示该配置原文", "直接编辑外部配置文件", "查看并恢复该文件的历史备份"},
			},
			{
				title: "导入",
				items: []string{"导入独立 HTTP 站点（原文件保留占位注释）"},
				hints: []string{"迁移到托管目录，原文件改为占位注释"},
			},
		}
		for !c.v.InputEnded() {
			x, e = read(p)
			if e != nil {
				return e
			}
			detailDraw := func() {
				detail.page()
				ui.PrintInfoCard("配置详情",
					ui.CardField{Label: "文件", Value: p},
					ui.CardField{Label: "状态", Value: "已有外部配置文件"},
				)
				fmt.Println()
			}
			a, e := detail.pickGroupsPage(detailGroups, detailDraw)
			if e != nil {
				break
			}
			switch a {
			case 0:
				fmt.Print(x.Text)
				c.v.PauseWithPrompt("按回车返回配置详情…")
			case 1:
				ui.RunAction(c.v, "编辑配置失败", func() error { return detail.edit([]file{x}) })
			case 2:
				ui.RunAction(c.v, "恢复备份失败", func() error {
					return detail.child(filepath.Base(p)).backups(p)
				})
			case 3:
				ui.RunAction(c.v, "导入配置失败", func() error {
					if p == c.main || strings.HasPrefix(p, c.dir("")+"/") || !strings.Contains(x.Text, "server") {
						return fmt.Errorf("请选择独立的外部站点配置")
					}
					name := "import-" + filepath.Base(p)
					batch, e := c.newConfig("http", name, x.Text)
					if e != nil {
						return e
					}
					return c.save(append(batch, x.set("# Moved to "+filepath.Join(c.dir("http"), name+".conf")+" by ServerTool\n")))
				})
			}
		}
	}
	return ui.ErrReturnToMenu
}
