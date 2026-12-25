package container

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

const containerSiteMarker = "# ServerTool container nginx v1 "

var (
	containerCompose443         = regexp.MustCompile(`(?m)^\s*-\s*["']?[0-9]+:443["']?\s*$`)
	containerComposeHostNetwork = regexp.MustCompile(`(?m)^\s*network_mode:\s*["']?host["']?\s*$`)
)

type containerSite struct {
	Domain      string           `json:"domain"`
	Target      string           `json:"target"`
	CertDomain  string           `json:"cert_domain,omitempty"`
	Local       common.Overrides `json:",omitzero"`
	SizeMB      int              `json:",omitempty"`
	Timeout     int              `json:",omitempty"`
	Buffer      bool             `json:",omitempty"`
	Independent bool             `json:"independent,omitempty"`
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
	name := strings.ToLower(strings.TrimSpace(s.Domain))
	if !common.Domain(strings.TrimPrefix(name, "*.")) {
		return "", fmt.Errorf("域名无效")
	}
	certName := strings.ToLower(strings.TrimSpace(s.certificateName()))
	if !common.Domain(strings.TrimPrefix(certName, "*.")) {
		return "", fmt.Errorf("证书域名无效")
	}
	certPath := ssl.ContainerCertPath(certName)
	keyPath := ssl.ContainerKeyPath(certName)
	meta, _ := json.Marshal(s)
	if s.Target != "" {
		target, err := common.Normalize(s.Target)
		if err != nil {
			return "", err
		}
		proxy := common.Proxy{Dir: common.ContainerDir, Layout: layout, Name: name, Cert: certPath, Key: keyPath, Webroot: "/var/lib/nginx/snail-acme",
			Port: 80, TLS: 443, SizeMB: 1024, Timeout: 300, Redirect: true, Socket: true, Host: true}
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
		fmt.Fprintln(&b, containerSiteMarker+string(meta))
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
	return fmt.Sprintf(`%s%s
server {
    listen 80;
    server_name %s;

    location ^~ /.well-known/acme-challenge/ {
        root /var/lib/nginx/snail-acme;
        allow all;
    }

    location / {
        return 301 https://$host$request_uri;
    }
}

server {
    listen 443 ssl;
    server_name %s;
    ssl_certificate %s;
    ssl_certificate_key %s;

%s
}
`, containerSiteMarker, meta, name, name, certPath, keyPath, body), nil
}

func decodeContainerSite(text string) (containerSite, bool) {
	line, _, _ := strings.Cut(text, "\n")
	if !strings.HasPrefix(line, containerSiteMarker) {
		return containerSite{}, false
	}
	var s containerSite
	if json.Unmarshal([]byte(strings.TrimPrefix(line, containerSiteMarker)), &s) != nil {
		return containerSite{}, false
	}
	out, err := s.render()
	if err == nil && out != text && s.Target != "" {
		layout := common.Inline
		if common.UsesSplitFiles(text) {
			layout = common.SplitLayout
		}
		out, err = s.renderFor(layout)
	}
	return s, err == nil && out == text
}

func ensureContainerCompose443() error {
	data, exists, err := storage.ReadRegularFile(filepath.Join(containerDataRoot, "docker-compose.yml"))
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("未找到 %s", filepath.Join(containerDataRoot, "docker-compose.yml"))
	}
	if containerComposeHostNetwork.Match(data) {
		return nil
	}
	if !containerCompose443.Match(data) {
		return fmt.Errorf("docker-compose.yml 未映射容器 443 端口，请先在 ports 中添加 443 映射或使用 host 网络模式并重新启动容器")
	}
	return nil
}

func (c console) containerSites(container nginxContainer) error {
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
			{Label: "HTTPS 站点", Value: fmt.Sprintf("%d 个", list.managed)},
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
			fmt.Println("  暂无 HTTPS 站点")
		} else {
			common.PrintSites(list.rows)
		}
		fmt.Println()
		ui.MenuSection("站点操作")
		if label, hint, ok := fallback.fallbackAction(); ok {
			ui.MenuShortcutHint("d", label, hint)
		}
		ui.MenuShortcutHint("a", "配置 HTTPS 站点", "从统一证书库选择证书")
		ui.MenuShortcutHint("c", "公共配置管理", "查看、编辑、恢复模板或接入已有反代")
		ui.MenuExit("0/q", "返回")
		choice, err := c.v.Ask("请选择：")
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
		case "c":
			ui.RunAction(c.v, "公共配置管理失败", func() error {
				return c.child("站点管理", "公共配置管理").sharedMenu(container)
			})
		case "d":
			label, _, ok := fallback.fallbackAction()
			if !ok {
				ui.InvalidChoice()
				c.v.Pause()
				continue
			}
			ui.RunAction(c.v, label+"失败", func() error {
				return c.child("站点管理").createContainerFallback(container)
			})
		case "a":
			independent, err := c.child("站点管理").pickContainerSiteLayout()
			if err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
					continue
				}
				return err
			}
			ui.RunAction(c.v, "配置容器 HTTPS 站点失败", func() error {
				return c.child("站点管理").configureContainerHTTPSFor(container, containerSite{Independent: independent})
			})
		default:
			ui.InvalidChoice()
			c.v.Pause()
		}
	}
	return ui.ErrReturnToMenu
}

func (c console) containerSiteDetail(container nginxContainer, confPath string) error {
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
		if !ok || !strings.HasPrefix(filepath.Base(confPath), "snail-") {
			c.page(filepath.Base(confPath))
			ui.PrintInfoCard("原文配置", ui.CardField{Label: "配置文件", Value: confPath}, ui.CardField{Label: "配置来源", Value: "待核对", Detail: "无法识别为托管站点，请核对原文件。"})
			return nil
		}
		c.page(site.Domain)
		target := "静态首页"
		if site.Target != "" {
			target = "代理 " + common.ProxyTarget(site.Target)
		}
		ui.PrintInfoCard("站点信息",
			ui.CardField{Label: "域名", Value: site.Domain},
			ui.CardField{Label: "目标", Value: target},
			common.SourceField(text),
			ui.CardField{Label: "证书", Value: ssl.CertPath(site.certificateName())},
			ui.CardField{Label: "证书状态", Value: common.Expiry(ssl.CertPath(site.certificateName()))},
			ui.CardField{Label: "配置文件", Value: confPath},
		)
		fmt.Println()
		ui.MenuSection("站点操作")
		ui.MenuOptionHint("1", "编辑 HTTPS 配置", "修改域名、代理目标和证书")
		ui.MenuOptionHint("2", "删除 HTTPS 配置", "移除站点的 HTTPS 配置")
		total := 2
		layoutLabel := ""
		if site.Target != "" {
			total++
			ui.MenuOptionHint("3", "站点独立参数", "上传限制、代理超时、响应缓冲")
			total++
			layoutLabel = "改为独立配置"
			if site.Independent {
				layoutLabel = "改为共享配置"
			}
			ui.MenuOptionHint(strconv.Itoa(total), layoutLabel, "在公共配置和独立配置之间切换")
		}
		ui.MenuExit("0/q", "返回")
		choice, err := c.choose(total)
		if err != nil {
			return err
		}
		switch choice {
		case 0, 2:
			ui.RunAction(c.v, "编辑容器 HTTPS 配置失败", func() error {
				if choice == 2 {
					return c.child(site.Domain).overrideProxy(container, site, confPath)
				}
				return c.child(site.Domain).configureContainerHTTPSFor(container, site)
			})
		case 3:
			c.page(site.Domain, layoutLabel)
			ui.RunAction(c.v, "切换配置方式失败", func() error {
				return c.child(site.Domain).toggleContainerSiteLayout(container, site, confPath)
			})
		case 1:
			if err := c.confirm("删除 " + site.Domain + " 的 HTTPS 配置文件？证书仍保留在统一证书库中"); err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
					continue
				}
				return err
			}
			removed := false
			ui.RunAction(c.v, "删除容器 HTTPS 配置失败", func() error {
				if err := storage.RemoveRegularFile(confPath); err != nil {
					return err
				}
				if err := system.Run(container.engine, "exec", container.id, "nginx", "-t"); err != nil {
					return err
				}
				if err := system.Run(container.engine, "exec", container.id, "nginx", "-s", "reload"); err != nil {
					return err
				}
				fmt.Println("已删除 HTTPS 站点配置：" + site.Domain)
				removed = true
				return nil
			})
			if removed {
				return ui.ErrReturnToMenu
			}
		}
	}
	return ui.ErrReturnToMenu
}

func (c console) configureContainerHTTPS(container nginxContainer) error {
	return c.configureContainerHTTPSFor(container, containerSite{})
}

func (c console) toggleContainerSiteLayout(container nginxContainer, site containerSite, confPath string) error {
	size, timeout, buffer := 1024, 300, false
	if site.Local.Size {
		size = site.SizeMB
	}
	if site.Local.Timeout {
		timeout = site.Timeout
	}
	if site.Local.Buffer {
		buffer = site.Buffer
	}
	next := site
	next.Independent = !site.Independent
	if next.Independent {
		next.SizeMB, next.Timeout, next.Buffer = size, timeout, buffer
		next.Local = common.Overrides{Size: true, Timeout: true, Buffer: true}
	} else {
		next.SizeMB, next.Timeout, next.Buffer = 0, 0, false
		next.Local = common.Overrides{}
		if size != 1024 {
			next.SizeMB, next.Local.Size = size, true
		}
		if timeout != 300 {
			next.Timeout, next.Local.Timeout = timeout, true
		}
		if buffer {
			next.Buffer, next.Local.Buffer = true, true
		}
	}
	text, err := next.render()
	if err != nil {
		return err
	}
	change, err := readChange(confPath, text)
	if err != nil {
		return err
	}
	return c.saveContainerConfigs(container, &change)
}

func (c console) pickContainerSiteLayout() (bool, error) {
	c.page("配置 HTTPS 站点")
	index, err := c.pickGroups([]menuGroup{{
		title: "选择配置方式",
		items: []string{"公共配置", "独立配置"},
		hints: []string{"引用公共 ssl.conf / proxy.conf，统一修改所有站点", "配置直接写入站点文件，不引用公共反代配置；留空目标仍为静态首页"},
	}})
	if err != nil {
		return false, err
	}
	return index == 1, nil
}

func (c console) configureContainerHTTPSFor(container nginxContainer, preset containerSite) error {
	if err := ensureContainerCompose443(); err != nil {
		return err
	}
	name, target, certName := preset.Domain, preset.Target, preset.CertDomain
	domainStep := ui.PromptStep{Enabled: func() bool { return preset.Domain == "" }, Run: func() error {
		c.page("配置 HTTPS 站点")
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
	certificateStep := ui.PromptStep{Enabled: func() bool { return preset.Domain == "" && !ssl.Has(name) }, Run: func() error {
		f := common.Form{V: c.v}
		certName = strings.ToLower(f.Ask("证书库中覆盖 "+name+" 的证书域名（如 example.com 或 *.example.com）", ""))
		if f.Err != nil {
			return f.Err
		}
		if !common.Domain(strings.TrimPrefix(certName, "*.")) || !ssl.Has(certName) {
			return fmt.Errorf("请先在统一证书库中申请或导入对应证书")
		}
		return nil
	}}
	targetStep := ui.PromptStep{Run: func() error {
		for {
			c.page("配置 HTTPS 站点")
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
			}
			return nil
		}
	}}
	if err := ui.RunPromptSteps(domainStep, certificateStep, targetStep); err != nil {
		return err
	}
	site := preset
	site.Domain, site.Target = name, target
	if target == "" {
		site.Independent = false
	}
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
	text, err := site.render()
	if err != nil {
		return err
	}
	confPath := containerConfPath(name)
	targetLabel := "静态首页"
	if target != "" {
		targetLabel = "代理 " + target
	}
	fmt.Printf("域名：%s\n目标：%s\n配置：%s\n证书：%s\n私钥：%s\n", name, targetLabel, confPath, ssl.CertPath(site.certificateName()), ssl.KeyPath(site.certificateName()))
	change, err := readChange(confPath, text)
	if err != nil {
		return err
	}
	return c.saveContainerConfigs(container, &change)
}

func CertificateReferences(domainName string) ([]string, error) {
	paths, err := filepath.Glob(filepath.Join(containerDataRoot, "conf.d", "snail-*.conf"))
	if err != nil {
		return nil, err
	}
	var refs []string
	certPath := ssl.ContainerCertPath(domainName)
	for _, path := range paths {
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
		if site, ok := decodeContainerSite(text); ok && site.certificateName() == domainName {
			refs = append(refs, path)
		}
	}
	return refs, nil
}
