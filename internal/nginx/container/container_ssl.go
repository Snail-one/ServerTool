package container

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/config"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

type containerSite struct {
	Port, TLS, PublicTLS int
	PortSummary          string
	NoRedirect           bool
	Domain               string
	Target               string
	CertDomain           string
	Local                common.Overrides
	SizeMB               int
	Timeout              int
	Buffer               bool
	Independent          bool
	Static               bool
	DisableSocket        bool
	NoHTTPS              bool
}

func (s containerSite) certificateName() string {
	if s.CertDomain != "" {
		return s.CertDomain
	}
	return s.Domain
}

func containerConfPath(domainName string) string {
	return filepath.Join(containerDataRoot, "conf.d", "snail-"+ssl.SafeName(domainName)+".conf")
}

func (s containerSite) layout() common.Layout {
	if s.Independent {
		return common.Inline
	}
	return common.Shared
}

func (s containerSite) render() (string, error) {
	return s.renderFor(s.layout())
}

func (s containerSite) renderFor(layout common.Layout) (string, error) {
	if s.Port == 0 {
		s.Port = 80
	}
	if s.TLS == 0 {
		s.TLS = 443
	}
	if s.PublicTLS == 0 {
		s.PublicTLS = s.TLS
	}
	if !common.Port(s.Port) || (!s.NoHTTPS && (!common.Port(s.TLS) || s.Port == s.TLS || !common.Port(s.PublicTLS))) {
		return "", fmt.Errorf("监听端口无效或 HTTP、HTTPS 端口相同")
	}

	name := strings.ToLower(strings.TrimSpace(s.Domain))
	if !common.Domain(strings.TrimPrefix(name, "*.")) {
		return "", fmt.Errorf("域名无效")
	}
	certPath, keyPath := "", ""
	if !s.NoHTTPS {
		certName := strings.ToLower(strings.TrimSpace(s.certificateName()))
		if !common.Domain(strings.TrimPrefix(certName, "*.")) {
			return "", fmt.Errorf("证书域名无效")
		}
		certPath = ssl.ContainerCertPath(certName)
		keyPath = ssl.ContainerKeyPath(certName)
	}
	if s.Target != "" {
		target, err := common.Normalize(s.Target)
		if err != nil {
			return "", err
		}
		proxy := common.Proxy{Dir: common.ContainerDir, Layout: layout, Name: name, Cert: certPath, Key: keyPath,
			Port: s.Port, TLS: s.TLS, PublicTLS: s.PublicTLS, SizeMB: 1024, Timeout: 300, Redirect: !s.NoHTTPS && !s.NoRedirect, Socket: !s.DisableSocket, Host: true}
		if layout == common.Inline {
			d := common.NewInlineProxy()
			proxy.SizeMB, proxy.Timeout, proxy.Socket, proxy.Host, proxy.Buffer = d.SizeMB, d.Timeout, d.Socket, d.Host, d.Buffer
		}
		proxy.Local = s.Local
		if s.Local.Size {
			proxy.SizeMB = s.SizeMB
		}
		if s.Local.Timeout {
			proxy.Timeout = s.Timeout
		}
		if s.Local.Buffer {
			proxy.Buffer = s.Buffer
		}
		var b strings.Builder
		if err := proxy.StartServer(&b); err != nil {
			return "", err
		}
		if err := proxy.StartLocation(&b, "/", target); err != nil {
			return "", err
		}
		b.WriteString("    }\n}\n")
		return b.String(), nil
	}
	body := `    root /usr/share/nginx/html;
    index index.html;

    location / {
        try_files $uri $uri/ =404;
    }`
	head := common.StaticServer(name, s.Port, s.TLS, s.PublicTLS, certPath, keyPath, !s.NoRedirect, true)
	return head + "\n" + body + "\n}\n", nil
}

// decodeContainerSite inspects a native container site file and converts it to
// the form model. No metadata is stored in or required from the file.
func decodeContainerSite(text string) (containerSite, bool) {
	parsed, err := common.InspectSource(text, "site.conf", "http")
	if err != nil || parsed == nil {
		return containerSite{}, false
	}
	switch parsed.Kind {
	case "proxy", "static", "spa", "index":
	default:
		return containerSite{}, false
	}
	s := containerSite{
		PortSummary:   parsed.PortSummary(),
		Domain:        parsed.Name,
		Port:          parsed.Port,
		TLS:           parsed.TLSPort,
		NoRedirect:    parsed.Cert != "" && !parsed.Redirect,
		Target:        common.ShortTarget(parsed.Target),
		Independent:   parsed.Target != "" && parsed.Source == common.SourceIndependent,
		DisableSocket: parsed.Kind == "proxy" && parsed.Target != "" && !parsed.Socket,
		NoHTTPS:       parsed.Cert == "",
	}
	certDomain := parsed.Cert
	const certPrefix = "/etc/nginx/certs/"
	if strings.HasPrefix(certDomain, certPrefix) {
		rest := strings.TrimPrefix(certDomain, certPrefix)
		if idx := strings.IndexByte(rest, '/'); idx > 0 {
			base := strings.ReplaceAll(rest[:idx], "_wildcard.", "*.")
			if base != s.Domain {
				s.CertDomain = base
			}
		}
	}
	if parsed.Overrides.SizeSet {
		s.Local.Size = true
		s.SizeMB = parsed.SizeMB
	}
	if parsed.Overrides.TimeoutSet {
		s.Local.Timeout = true
		s.Timeout = parsed.Timeout
	}
	if parsed.Overrides.BufferSet {
		s.Local.Buffer = true
		s.Buffer = parsed.Buffer
	}
	if s.Target != "" && s.Independent {
		if !s.Local.Size {
			s.SizeMB = 1024
			s.Local.Size = true
		}
		if !s.Local.Timeout {
			s.Timeout = 300
			s.Local.Timeout = true
		}
		if !s.Local.Buffer {
			s.Local.Buffer = true
		}
	}
	return s, true
}

func (c console) pickAddContainerConfig(fallback configChange) (string, error) {
	items := []string{"反向代理", "静态网站"}
	hints := []string{"输入域名和代理目标", "填写域名并选择证书，目标留空使用静态首页"}
	kinds := []string{"proxy", "static"}
	if label, hint, ok := fallback.fallbackAction(); ok {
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
	independent, err := c.pickContainerSiteLayout()
	if err != nil {
		return "", err
	}
	if independent {
		return "proxy-independent", nil
	}
	return "proxy", nil
}

func containerToggleChanges(paths []string) ([]configChange, error) {
	var changes []configChange
	for _, path := range paths {
		data, exists, err := storage.ReadRegularFile(path)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, fmt.Errorf("配置文件不存在：%s", path)
		}
		dst := strings.TrimSuffix(path, ".off")
		if dst == path {
			dst += ".off"
		}
		if _, err := os.Lstat(dst); err == nil {
			return nil, fmt.Errorf("目标已存在：%s", dst)
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		changes = append(changes,
			configChange{path: path, before: string(data), exists: true, after: "", remove: true},
			configChange{path: dst, before: "", exists: false, after: string(data)},
		)
	}
	return changes, nil
}

func (c console) selectContainerSiteFiles(paths []string) ([]string, error) {
	val, err := c.v.Ask("请输入文件序号（逗号分隔）：")
	if err != nil {
		return nil, err
	}
	if ui.IsReturnChoice(val) {
		return nil, ui.ErrReturnToMenu
	}
	var picked []string
	for _, part := range strings.Split(strings.ReplaceAll(val, "，", ","), ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 || n > len(paths) {
			return nil, fmt.Errorf("序号无效")
		}
		picked = append(picked, paths[n-1])
	}
	if len(picked) == 0 {
		return nil, ui.ErrReturnToMenu
	}
	return picked, nil
}

func (c console) batchToggleContainer(container nginxContainer, list containerList) error {
	if len(list.paths) == 0 {
		return fmt.Errorf("暂无可操作的站点文件")
	}
	c.page("批量切换启停")
	common.PrintSites(list.rows)
	ui.MenuExit("0/q", "返回")
	picked, err := c.selectContainerSiteFiles(list.paths)
	if err != nil {
		return err
	}
	changes, err := containerToggleChanges(picked)
	if err != nil {
		return err
	}
	return c.confirmConfigs(container, changes)
}

func (c console) containerSites(container nginxContainer) error {
	invalid := false
	for !c.v.InputEnded() {
		c.page("站点管理")
		list, err := containerSiteConfigs()
		if err != nil {
			return err
		}
		fallback, err := containerFallback()
		if err != nil {
			return err
		}
		fields := []ui.CardField{
			fallback.fallbackField(),
			{Label: common.HTTPGroup, Value: fmt.Sprintf("%d 个", list.managed)},
		}
		if other := len(list.rows) - list.managed; other > 0 {
			fields = append(fields, ui.CardField{Label: common.OtherGroup, Value: fmt.Sprintf("%d 个", other)})
		}
		fields = append(fields,
			ui.CardField{Label: "配置目录", Value: filepath.Join(containerDataRoot, "conf.d")},
			ui.CardField{Label: "证书库", Value: ssl.Root},
			ui.CardField{Label: "网站目录", Value: filepath.Join(containerDataRoot, "html")},
		)
		ui.PrintInfoCard("站点概览", fields...)
		fmt.Println()
		if len(list.rows) == 0 {
			fmt.Println("  暂无 HTTP / HTTPS 站点")
		} else {
			common.PrintSites(list.rows)
		}
		fmt.Println()
		ui.MenuSection("站点操作")
		ui.MenuShortcutHint("a", "添加配置", "反向代理、静态网站与默认兜底")
		ui.MenuShortcutHint("t", "批量切换启停", "反转启用 / 停用状态")
		ui.MenuShortcutHint("r", common.RegenerateLabel, "使用最新内置反代模板")
		ui.MenuExit("0/q", "返回")
		if invalid {
			ui.InvalidChoice()
			invalid = false
		}
		choice, err := c.v.AskRequired("请选择：")
		if err != nil {
			return err
		}
		fmt.Println()
		if ui.IsReturnChoice(choice) {
			return ui.ErrReturnToMenu
		}
		choice = strings.ToLower(strings.TrimSpace(choice))
		if index, convErr := strconv.Atoi(choice); convErr == nil && index >= 1 && index <= len(list.paths) {
			ui.RunAction(c.v, "容器站点操作失败", func() error {
				return c.child("站点管理").containerSiteDetail(container, list.paths[index-1])
			})
			continue
		}
		switch choice {
		case "a":
			kind, err := c.child("站点管理").pickAddContainerConfig(fallback)
			if err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
					continue
				}
				return err
			}
			switch kind {
			case "proxy", "proxy-independent":
				independent := kind == "proxy-independent"
				ui.RunAction(c.v, "配置容器站点失败", func() error {
					return c.child("站点管理").configureContainerHTTPSFor(container, containerSite{Independent: independent})
				})
			case "static":
				ui.RunAction(c.v, "配置容器站点失败", func() error {
					return c.child("站点管理").configureContainerHTTPSFor(container, containerSite{Static: true})
				})
			case "fallback":
				label, _, ok := fallback.fallbackAction()
				if !ok {
					invalid = true
					continue
				}
				ui.RunAction(c.v, label+"失败", func() error {
					return c.child("站点管理").createContainerFallback(container)
				})
			}
		case "t":
			ui.RunAction(c.v, "批量切换启停失败", func() error {
				return c.child("站点管理").batchToggleContainer(container, list)
			})
		case "r":
			ui.RunAction(c.v, common.RegenerateLabel+"失败", func() error {
				c.page("站点管理", common.RegenerateLabel)
				ids, err := common.RegenerateSelection(c.v, list.rows)
				if err != nil {
					return err
				}
				var files []common.Edit
				for _, i := range ids {
					f, err := common.LoadEdit(list.paths[i], "")
					if err != nil {
						return err
					}
					files = append(files, f)
				}
				return c.regenerate(container, files)
			})
		default:
			invalid = true
		}
	}
	return ui.ErrReturnToMenu
}

func (c console) regenerate(target nginxContainer, files []common.Edit) error {
	if err := target.checkMount(); err != nil {
		return err
	}
	edits := common.RegenerateEdits(files)
	if len(edits) == 0 {
		return nil
	}
	return c.confirmConfigs(target, containerChanges(edits))
}

func (c console) containerSiteDetail(container nginxContainer, confPath string) error {
	invalid := false
containerSiteDetailLoop:
	for !c.v.InputEnded() {
		data, exists, err := storage.ReadRegularFile(confPath)
		if err != nil {
			return err
		}
		if !exists {
			return ui.ErrReturnToMenu
		}
		text := string(data)
		site, ok := decodeContainerSite(text)
		disabled := strings.HasSuffix(confPath, ".off")
		c.page(filepath.Base(confPath))
		state := "启用"
		if disabled {
			state = "停用"
		}
		if ok {
			target := "静态首页"
			if site.Target != "" {
				target = "代理 " + common.ProxyTarget(site.Target)
			}
			kind := "静态网站"
			if site.Target != "" {
				kind = "反向代理"
			}
			fields := []ui.CardField{
				{Label: "名称", Value: site.Domain},
				{Label: "类型", Value: kind},
				common.SourceField(text),
				ui.CardField{Label: "状态", Value: state},
				{Label: "目标", Value: target},
			}
			if site.NoHTTPS {
				fields = append(fields,
					ui.CardField{Label: "HTTPS", Value: "未启用"},
				)
			} else {
				fields = append(fields,
					ui.CardField{Label: "HTTPS", Value: strconv.Itoa(site.TLS) + " · " + common.Expiry(ssl.CertPath(site.certificateName()))},
					ui.CardField{Label: "证书", Value: ssl.CertPath(site.certificateName())},
				)
			}
			fields = append(fields, container.portFields(site)...)
			fields = append(fields, ui.CardField{Label: "配置文件", Value: confPath})
			ui.PrintInfoCard("站点信息", fields...)
		} else {
			ui.PrintInfoCard("站点信息",
				ui.CardField{Label: "文件", Value: confPath},
				ui.CardField{Label: "状态", Value: state},
				ui.CardField{Label: "配置来源", Value: "待核对", Detail: "无法识别为托管站点，请核对原文件。"},
			)
		}
		fmt.Println()
		ui.MenuSection("查看与修改")
		ui.MenuOptionHint("1", "查看完整配置", "显示配置文件原文")
		if ok {
			ui.MenuOptionHint("2", "站点设置", "分项修改端口、域名、代理目标、HTTPS 与高级参数")
		}
		ui.MenuOptionHint("3", "手动编辑", "使用编辑器直接修改原文")
		fmt.Println()
		ui.MenuSection("启停与历史")
		ui.MenuOptionHint("4", "切换启停", "切换站点启用或停用")
		ui.MenuOptionHint("5", "查看历史并恢复", "查看并恢复该配置的历史备份")
		fmt.Println()
		ui.MenuSection("快捷操作")
		ui.MenuShortcutHint("d", "删除配置", "删除站点配置，保留网站文件和证书")
		if ok && site.Target != "" {
			layoutLabel := "改为独立配置"
			if site.Independent {
				layoutLabel = "改为共享配置"
			}
			ui.MenuShortcutHint("a", layoutLabel, "在公共配置和独立配置之间切换")
			if site.Independent {
				ui.MenuShortcutHint("r", common.RegenerateLabel, "使用最新内置反代模板")
			}
		}
		ui.MenuExit("0/q", "返回")
		if invalid {
			ui.InvalidChoice()
			invalid = false
		}
		var number int
		var shortcut string
		for {
			raw, err := c.v.AskRequired("请选择：")
			if err != nil {
				return err
			}
			if ui.IsReturnChoice(raw) {
				return ui.ErrReturnToMenu
			}
			choice := strings.ToLower(strings.TrimSpace(raw))
			switch choice {
			case "d", "a", "r":
				shortcut = choice
			default:
				n, convErr := strconv.Atoi(choice)
				if convErr != nil || n < 1 || n > 5 {
					invalid = true
					continue containerSiteDetailLoop
				}
				number = n
			}
			break
		}
		switch {
		case number == 1:
			c.page(filepath.Base(confPath), "查看完整配置")
			ui.PrintInfoCard("配置详情",
				ui.CardField{Label: "文件", Value: confPath},
				ui.CardField{Label: "内容", Value: "配置文件原文"},
			)
			fmt.Println()
			ui.MenuSection("配置内容")
			fmt.Print(text)
			c.v.PauseWithPrompt("按回车返回站点详情…")
		case number == 2:
			if !ok {
				invalid = true
				continue containerSiteDetailLoop
			}
			if disabled {
				ui.RunAction(c.v, "修改站点设置失败", func() error {
					return fmt.Errorf("站点已停用，请先切换为启用")
				})
				continue
			}
			ui.RunAction(c.v, "修改站点设置失败", func() error {
				return c.containerSiteSettings(container, confPath)
			})
			continue
		case number == 3:
			edited, err := common.EditDraft(confPath, text)
			if err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
					continue
				}
				return err
			}
			if edited != text {
				change := configChange{path: confPath, before: text, exists: true, after: edited}
				ui.RunAction(c.v, "编辑容器配置失败", func() error {
					return c.confirmConfigs(container, []configChange{change})
				})
			}
		case number == 4:
			changes, err := containerToggleChanges([]string{confPath})
			if err != nil {
				return err
			}
			ui.RunAction(c.v, "切换启停失败", func() error {
				return c.confirmConfigs(container, changes)
			})
			return ui.ErrReturnToMenu
		case number == 5:
			ui.RunAction(c.v, "恢复备份失败", func() error {
				return c.containerSiteBackups(container, confPath)
			})
		case shortcut == "d":
			if err := c.confirm("删除 " + outputName(ok, site, confPath) + " 的配置文件？证书仍保留在统一证书库中"); err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
					continue
				}
				return err
			}
			removed := false
			ui.RunAction(c.v, "删除容器 HTTPS 配置失败", func() error {
				if _, err := containerBackupStore().Snapshot(confPath); err != nil {
					return fmt.Errorf("备份容器配置失败：%w", err)
				}
				if err := storage.RemoveRegularFile(confPath); err != nil {
					return err
				}
				if err := system.Run(container.engine, "exec", container.id, "nginx", "-t"); err != nil {
					return err
				}
				if err := system.Run(container.engine, "exec", container.id, "nginx", "-s", "reload"); err != nil {
					return err
				}
				fmt.Println("已删除站点配置：" + outputName(ok, site, confPath))
				removed = true
				return nil
			})
			if removed {
				return ui.ErrReturnToMenu
			}
		case shortcut == "a":
			if !ok || site.Target == "" {
				invalid = true
				continue containerSiteDetailLoop
			}
			c.page(filepath.Base(confPath), "切换配置方式")
			ui.RunAction(c.v, "切换配置方式失败", func() error {
				return c.child(site.Domain).toggleContainerSiteLayout(container, site, confPath)
			})
		case shortcut == "r":
			if !ok || !site.Independent {
				invalid = true
				continue containerSiteDetailLoop
			}
			c.page(filepath.Base(confPath), common.RegenerateLabel)
			ui.RunAction(c.v, common.RegenerateLabel+"失败", func() error {
				return c.regenerate(container, []common.Edit{{Path: confPath, Before: text, Exists: true}})
			})
		}
	}
	return ui.ErrReturnToMenu
}

func (c console) containerSiteSettings(container nginxContainer, confPath string) error {
	for !c.v.InputEnded() {
		data, exists, err := storage.ReadRegularFile(confPath)
		if err != nil {
			return err
		}
		if !exists {
			return ui.ErrReturnToMenu
		}
		text := string(data)
		site, ok := decodeContainerSite(text)
		if !ok {
			return ui.ErrReturnToMenu
		}
		target := "静态首页"
		if site.Target != "" {
			target = "代理 " + common.ProxyTarget(site.Target)
		}
		fields := []ui.CardField{
			{Label: "域名", Value: site.Domain},
			{Label: "目标", Value: target},
		}
		if site.NoHTTPS {
			fields = append(fields, ui.CardField{Label: "HTTPS", Value: "未启用"})
		} else {
			fields = append(fields, ui.CardField{Label: "证书", Value: ssl.CertPath(site.certificateName())})
		}
		fields = append(fields, container.portFields(site)...)
		fields = append(fields, ui.CardField{Label: "配置文件", Value: confPath})
		var modes, labels, hints []string
		add := func(mode, label, hint string) {
			modes = append(modes, mode)
			labels = append(labels, label)
			hints = append(hints, hint)
		}
		if site.Port > 0 {
			add("httpPort", "HTTP 监听端口", "修改 HTTP 监听端口")
		}
		if site.TLS > 0 {
			add("tlsPort", "HTTPS 监听端口", "修改 HTTPS 监听和跳转端口")
			if site.Port > 0 {
				add("redirect", "强制 HTTPS", "切换 HTTP 跳转")
			}
		}
		add("domain", "域名", "修改站点域名")
		if site.Target != "" {
			add("target", "代理目标", "修改反向代理目标与 WebSocket")
		}
		httpsHint := "启用或关闭 HTTPS，选择统一证书库中的证书"
		add("https", "HTTPS 设置", httpsHint)
		if site.Target != "" {
			add("advanced", "高级参数", "请求体上限、代理超时、响应缓冲")
		}
		draw := func() {
			c.page(filepath.Base(confPath), "站点设置")
			ui.PrintInfoCard("站点设置", fields...)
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
		switch modes[index] {
		case "httpPort", "tlsPort", "redirect":
			ui.RunAction(c.v, "修改端口或跳转失败", func() error { return c.editPorts(container, confPath, text, modes[index]) })
		case "domain":
			changed := false
			ui.RunAction(c.v, "修改域名失败", func() error {
				var err error
				changed, err = c.editContainerSiteDomain(container, confPath, site, text)
				return err
			})
			if changed {
				return ui.ErrReturnToMenu
			}
		case "target":
			ui.RunAction(c.v, "修改代理目标失败", func() error {
				return c.configureSite(container, site, confPath)
			})
		case "https":
			ui.RunAction(c.v, "修改 HTTPS 设置失败", func() error {
				_, err := c.editContainerSiteCertificate(container, confPath, site, text)
				return err
			})
		case "advanced":
			ui.RunAction(c.v, "设置站点独立参数失败", func() error {
				return c.child(site.Domain).overrideProxy(container, site, confPath)
			})
		}
	}
	return ui.ErrReturnToMenu
}

func containerSiteCertName(domainName, preferred string) (string, error) {
	candidates := []string{}
	seen := map[string]bool{}
	add := func(name string) {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		candidates = append(candidates, name)
	}
	add(preferred)
	add(domainName)
	if !strings.HasPrefix(domainName, "*.") {
		if index := strings.IndexByte(domainName, '.'); index > 0 {
			add("*." + domainName[index+1:])
		}
	}
	for _, name := range candidates {
		if !ssl.Has(name) {
			continue
		}
		cert, _, err := storage.ReadRegularFile(ssl.CertPath(name))
		if err != nil {
			return "", err
		}
		key, _, err := storage.ReadRegularFile(ssl.KeyPath(name))
		if err != nil {
			return "", err
		}
		if common.ValidateCertData(domainName, cert, key) == nil {
			if name == domainName {
				return "", nil
			}
			return name, nil
		}
	}
	return "", fmt.Errorf("请先在统一证书库中申请或导入可用于 %s 的证书", domainName)
}

func (c console) editContainerSiteDomain(container nginxContainer, confPath string, site containerSite, text string) (bool, error) {
	c.page(filepath.Base(confPath), "站点设置", "修改域名")
	f := common.Form{V: c.v}
	value := strings.ToLower(strings.TrimSpace(f.Ask("域名", site.Domain)))
	if f.Err != nil {
		return false, f.Err
	}
	if !common.Domain(strings.TrimPrefix(value, "*.")) {
		return false, fmt.Errorf("域名无效")
	}
	if value == site.Domain {
		return false, nil
	}
	next := site
	next.Domain = value
	if !site.NoHTTPS {
		certName, err := containerSiteCertName(value, site.certificateName())
		if err != nil {
			return false, err
		}
		if certName == value {
			next.CertDomain = ""
		} else {
			next.CertDomain = certName
		}
	}
	newPath := containerConfPath(value)
	if newPath != confPath {
		for _, path := range []string{newPath, newPath + ".off"} {
			if _, err := os.Lstat(path); err == nil {
				return false, fmt.Errorf("目标站点配置已存在：%s", path)
			} else if !os.IsNotExist(err) {
				return false, err
			}
		}
	}
	nextText, err := changeIdentity(text, site, next)
	if err != nil {
		return false, err
	}
	if newPath == confPath {
		change := configChange{path: confPath, before: text, exists: true, after: nextText}
		if err := c.confirmConfigs(container, []configChange{change}); err != nil {
			return false, err
		}
		return true, nil
	}
	changes := []configChange{
		{path: confPath, before: text, exists: true, after: "", remove: true},
		{path: newPath, before: "", exists: false, after: nextText},
	}
	if err := c.confirmConfigs(container, changes); err != nil {
		return false, err
	}
	return true, nil
}

func containerCoveringCertificates(domainName string) ([]ssl.Certificate, error) {
	certs, err := ssl.List()
	if err != nil {
		return nil, err
	}
	var matches []ssl.Certificate
	for _, cert := range certs {
		certData, exists, err := storage.ReadRegularFile(cert.Cert)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
		keyData, exists, err := storage.ReadRegularFile(cert.Key)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
		if common.ValidateCertData(domainName, certData, keyData) == nil {
			matches = append(matches, cert)
		}
	}
	return matches, nil
}

func (c console) pickContainerCertificate(domainName, current string) (string, error) {
	certs, err := containerCoveringCertificates(domainName)
	if err != nil {
		return "", err
	}
	if len(certs) == 0 {
		return "", fmt.Errorf("统一证书库中没有可覆盖 %s 的证书，请先在 SSL 证书管理中申请或导入", domainName)
	}
	if len(certs) == 1 {
		return certs[0].Domain, nil
	}
	labels := make([]string, len(certs))
	for index, cert := range certs {
		label := cert.Domain + "  " + common.Expiry(cert.Cert)
		if cert.Domain == current {
			label += "  （当前）"
		}
		labels[index] = label
	}
	draw := func() {
		c.page("选择证书")
		ui.PrintInfoCard("选择证书",
			ui.CardField{Label: "站点域名", Value: domainName},
			ui.CardField{Label: "可用证书", Value: fmt.Sprintf("%d 张", len(certs))},
		)
		fmt.Println()
	}
	index, err := common.PickPage(c.v, labels, draw)
	if err != nil {
		return "", err
	}
	return certs[index].Domain, nil
}

func (c console) editContainerSiteCertificate(container nginxContainer, confPath string, site containerSite, text string) (bool, error) {
	current := site.certificateName()
	c.page(filepath.Base(confPath), "站点设置", "HTTPS 设置")
	fields := []ui.CardField{
		{Label: "域名", Value: site.Domain},
		{Label: "当前状态", Value: "已启用 HTTPS"},
		{Label: "当前证书域名", Value: current},
		{Label: "证书", Value: ssl.CertPath(current)},
		{Label: "有效期", Value: common.Expiry(ssl.CertPath(current))},
	}
	if site.NoHTTPS {
		fields = []ui.CardField{
			{Label: "域名", Value: site.Domain},
			{Label: "当前状态", Value: "未启用 HTTPS"},
		}
	}
	ui.PrintInfoCard("HTTPS 设置", fields...)
	fmt.Println()
	f := common.Form{V: c.v}
	useHTTPS := f.Yes("使用 HTTPS 证书（按域名匹配统一证书库）", !site.NoHTTPS)
	if f.Err != nil {
		return false, f.Err
	}
	next := site
	if !useHTTPS {
		if site.NoHTTPS {
			return false, nil
		}
		next.NoHTTPS = true
		next.CertDomain = ""
	} else {
		if site.NoHTTPS {
			n, e := container.network()
			if e != nil {
				return false, e
			}
			if err := n.configureTLS(&f, &next); err != nil {
				return false, err
			}
		}
		certName, err := c.pickContainerCertificate(site.Domain, current)
		if err != nil {
			return false, err
		}
		next.NoHTTPS = false
		if certName == site.Domain {
			next.CertDomain = ""
		} else {
			next.CertDomain = certName
		}
		if !site.NoHTTPS && next.CertDomain == site.CertDomain {
			return false, nil
		}
	}
	nextText, err := changeIdentity(text, site, next)
	if err != nil {
		return false, err
	}
	change := configChange{path: confPath, before: text, exists: true, after: nextText}
	if err := c.confirmConfigs(container, []configChange{change}); err != nil {
		return false, err
	}
	return true, nil
}

func outputName(ok bool, site containerSite, confPath string) string {
	if ok {
		return site.Domain
	}
	return filepath.Base(confPath)
}

func (c console) configureContainerHTTPS(container nginxContainer) error {
	return c.configureContainerHTTPSFor(container, containerSite{})
}

func (c console) toggleContainerSiteLayout(container nginxContainer, site containerSite, confPath string) error {
	data, exists, err := storage.ReadRegularFile(confPath)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("配置文件不存在：%s", confPath)
	}
	text := string(data)
	parsed, err := common.InspectSource(text, confPath, "http")
	if err != nil {
		return err
	}
	if parsed.Source == common.SourceCustom || parsed.Source == common.SourceUnknown {
		return fmt.Errorf("站点配置来源无法可靠识别，请手动编辑")
	}
	var next string
	if parsed.Source == common.SourceIndependent {
		next, err = common.RemoveInlinedCommon(text, parsed.PrimaryServer(), sharedDir(), common.ContainerDir)
	} else {
		next, err = common.InlineCommonIncludes(text, parsed.Config, sharedDir())
	}
	if err != nil {
		return err
	}
	if next == text {
		return nil
	}
	change, err := readChange(confPath, next)
	if err != nil {
		return err
	}
	return c.saveContainerConfigs(container, &change)
}

func (c console) pickContainerSiteLayout() (bool, error) {
	groups := []menuGroup{{
		title: "选择配置方式",
		items: []string{"公共配置", "独立配置"},
		hints: []string{"引用公共 ssl.conf / proxy.conf，统一修改所有站点", "配置直接写入站点文件，不引用公共反代配置；留空目标仍为静态首页"},
	}}
	index, err := c.pickGroupsPage(groups, func() { c.page("反向代理配置方式") })
	if err != nil {
		return false, err
	}
	return index == 1, nil
}

func (c console) configureContainerHTTPSFor(container nginxContainer, preset containerSite) error {
	return c.configureSite(container, preset, "")
}

func (c console) configureSite(container nginxContainer, preset containerSite, confPath string) error {
	name, target, certName := preset.Domain, preset.Target, preset.CertDomain
	useHTTPS := !preset.NoHTTPS
	domainStep := ui.PromptStep{Enabled: func() bool { return preset.Domain == "" }, Run: func() error {
		c.page("配置站点")
		common.DomainHintCard()
		fmt.Println()
		f := common.Form{V: c.v}
		name = strings.ToLower(strings.TrimSpace(f.Ask("域名", name)))
		if f.Err != nil {
			return f.Err
		}
		if !common.Domain(strings.TrimPrefix(name, "*.")) {
			f.Err = fmt.Errorf("域名无效")
			return f.Err
		}
		certName = name
		return nil
	}}
	socketEnabled := !preset.DisableSocket
	targetStep := ui.PromptStep{Enabled: func() bool { return !preset.Static }, Run: func() error {
		for {
			c.page("配置站点")
			common.ProxyTargetHintCard(false, true)
			fmt.Println()
			f := common.Form{V: c.v}
			value := strings.TrimSpace(f.Ask("反向代理目标（端口 / URL / 输入 d 选择容器 / 留空使用静态首页）", target))
			if f.Err != nil {
				return f.Err
			}
			if value == "d" {
				selected, err := c.published()
				if err != nil {
					if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
						continue
					}
					return err
				}
				target = selected
			} else {
				target = value
			}
			if target != "" {
				if _, err := common.Normalize(target); err != nil {
					return err
				}
				sf := common.Form{V: c.v}
				socketEnabled = sf.Yes("启用 WebSocket", socketEnabled)
				if sf.Err != nil {
					return sf.Err
				}
			}
			return nil
		}
	}}
	httpsStep := ui.PromptStep{Enabled: func() bool { return preset.Domain == "" }, Run: func() error {
		f := common.Form{V: c.v}
		useHTTPS = f.Yes("使用 HTTPS 证书（按域名匹配统一证书库）", useHTTPS)
		if f.Err != nil {
			return f.Err
		}
		if !useHTTPS {
			certName = ""
		}
		return nil
	}}
	certificateStep := ui.PromptStep{Enabled: func() bool { return preset.Domain == "" && useHTTPS && !ssl.Has(name) }, Run: func() error {
		selected, err := c.pickContainerCertificate(name, "")
		if err != nil {
			return err
		}
		certName = selected
		return nil
	}}
	var network networkInfo
	httpStep := ui.PromptStep{Enabled: func() bool { return preset.Domain == "" }, Run: func() error {
		var err error
		network, err = container.network()
		if err != nil {
			return err
		}
		f := common.Form{V: c.v}
		if preset.Port == 0 {
			preset.Port = 80
		}
		preset.Port = network.askPort(&f, false, preset.Port, 0)
		return f.Err
	}}
	tlsStep := ui.PromptStep{Enabled: func() bool { return preset.Domain == "" && useHTTPS }, Run: func() error {
		f := common.Form{V: c.v}
		return network.configureTLS(&f, &preset)
	}}
	if err := ui.RunPromptSteps(domainStep, httpStep, targetStep, httpsStep, tlsStep, certificateStep); err != nil {
		return err
	}
	site := preset
	site.Domain, site.Target = name, target
	if preset.Domain == "" {
		site.NoHTTPS = !useHTTPS
	}
	if site.NoHTTPS {
		site.CertDomain = ""
	}
	if target == "" {
		site.Independent = false
	} else {
		site.DisableSocket = !socketEnabled
	}
	if !site.NoHTTPS {
		if certName != "" && certName != name {
			site.CertDomain = certName
			cert, _, err := storage.ReadRegularFile(ssl.CertPath(certName))
			if err != nil {
				return err
			}
			key, _, err := storage.ReadRegularFile(ssl.KeyPath(certName))
			if err != nil {
				return err
			}
			if err := common.ValidateCertData(name, cert, key); err != nil {
				return fmt.Errorf("证书无法用于 %s：%w", name, err)
			}
		}
	}
	if confPath == "" {
		confPath = containerConfPath(name)
	}
	targetLabel := "静态首页"
	if target != "" {
		targetLabel = "代理 " + target
	}
	if site.NoHTTPS {
		fmt.Printf("域名：%s\n目标：%s\n配置：%s\nHTTPS：未启用\n", name, targetLabel, confPath)
	} else {
		fmt.Printf("域名：%s\n目标：%s\n配置：%s\n证书：%s\n私钥：%s\n", name, targetLabel, confPath, ssl.CertPath(site.certificateName()), ssl.KeyPath(site.certificateName()))
	}
	// Existing site: apply a targeted edit instead of re-rendering the file,
	// preserving comments, custom locations and unrelated directives.
	if data, exists, err := storage.ReadRegularFile(confPath); err != nil {
		return err
	} else if exists {
		if preset.Domain == "" {
			return fmt.Errorf("站点已存在，请使用站点设置修改")
		}
		text := string(data)
		parsed, err := common.InspectSource(text, confPath, "http")
		if err != nil {
			return err
		}
		next := text
		if common.ShortTarget(parsed.Target) != target {
			if parsed.Target == "" || target == "" {
				return fmt.Errorf("已有站点不支持自动切换静态首页与反向代理，请手动编辑")
			}
			if parsed.Dynamic {
				return fmt.Errorf("代理目标为动态变量表达式，请手动编辑")
			}
			normalized, err := common.Normalize(target)
			if err != nil {
				return err
			}
			next, err = common.SetProxyTargetInSite(next, parsed, normalized)
			if err != nil {
				return err
			}
		}
		if next == text {
			return nil
		}
		change := configChange{path: confPath, before: text, after: next, exists: true}
		return c.saveContainerConfigs(container, &change)
	}
	if preset.Domain != "" {
		return fmt.Errorf("站点配置已移除，请重新选择")
	}
	text, err := site.render()
	if err != nil {
		return err
	}
	change := configChange{path: confPath, after: text}
	return c.saveContainerConfigs(container, &change)
}

func CertificateReferences(domainName string) ([]string, error) {
	dir := filepath.Join(containerDataRoot, "conf.d")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var refs []string
	certPath := ssl.ContainerCertPath(domainName)
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasSuffix(name, ".conf") || strings.HasPrefix(name, ".") || name == common.UpgradeFilename || name == "default.conf" {
			continue
		}
		path := filepath.Join(dir, name)
		data, exists, err := storage.ReadRegularFile(path)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
		text := string(data)
		if strings.Contains(text, certPath) {
			refs = append(refs, path)
			continue
		}
		if site, ok := decodeContainerSite(text); ok && !site.NoHTTPS && site.certificateName() == domainName {
			refs = append(refs, path)
		}
	}
	return refs, nil
}

// CertificateConsumers limits automatic reloads to running instances sharing
// both the active configuration and the managed certificate store.
func CertificateConsumers(name string) (map[string][]string, error) {
	targetsRunning := nginxContainers()
	if len(targetsRunning) == 0 {
		return nil, nil
	}
	refs, err := CertificateReferences(name)
	if err != nil {
		return nil, err
	}
	used := false
	for _, path := range refs {
		data, _, e := storage.ReadRegularFile(path)
		if e != nil {
			return nil, e
		}
		cfg, e := config.Parse(string(data))
		if e != nil {
			return nil, e
		}
		for _, d := range cfg.FindDirectives("ssl_certificate") {
			if d.Arg(0) == ssl.ContainerCertPath(name) {
				used = true
			}
		}
	}
	if !used {
		return nil, nil
	}
	targets := map[string][]string{}
	for _, c := range targetsRunning {
		if c.checkMount() != nil {
			continue
		}
		mount, e := output(c.engine, "inspect", "--format", `{{range .Mounts}}{{if eq .Destination "/etc/nginx/certs"}}{{println .Source}}{{end}}{{end}}`, c.id)
		if e != nil {
			return nil, e
		}
		if mount == ssl.Root {
			targets[c.engine] = append(targets[c.engine], c.name)
		}
	}
	return targets, nil
}
