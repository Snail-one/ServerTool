package container

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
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
	Domain string `json:"domain"`
	Target string `json:"target"`
}

func containerConfPath(domainName string) string {
	return filepath.Join(containerDataRoot, "conf.d", "snail-"+ssl.SafeName(domainName)+".conf")
}

func (s containerSite) render() (string, error) {
	name := strings.ToLower(strings.TrimSpace(s.Domain))
	if !common.Domain(strings.TrimPrefix(name, "*.")) {
		return "", fmt.Errorf("域名无效")
	}
	certPath := ssl.ContainerCertPath(name)
	keyPath := ssl.ContainerKeyPath(name)
	meta, _ := json.Marshal(s)
	var body string
	if s.Target == "" {
		body = `    root /usr/share/nginx/html;
    index index.html;

    location / {
        try_files $uri $uri/ =404;
    }`
	} else {
		target, err := common.Normalize(s.Target)
		if err != nil {
			return "", err
		}
		body = fmt.Sprintf(`    location / {
        proxy_pass %s;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }`, target)
	}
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
	return s, err == nil && out == text
}

func containerSiteConfigs() ([]containerSite, []string, error) {
	paths, err := filepath.Glob(filepath.Join(containerDataRoot, "conf.d", "snail-*.conf"))
	if err != nil {
		return nil, nil, err
	}
	sort.Strings(paths)
	var sites []containerSite
	var sitePaths []string
	for _, path := range paths {
		data, exists, err := storage.ReadRegularFile(path)
		if err != nil {
			return nil, nil, err
		}
		if !exists {
			continue
		}
		if site, ok := decodeContainerSite(string(data)); ok {
			sites = append(sites, site)
			sitePaths = append(sitePaths, path)
		}
	}
	return sites, sitePaths, nil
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
		sites, paths, err := containerSiteConfigs()
		if err != nil {
			return err
		}
		ui.PrintInfoCard("站点概览",
			ui.CardField{Label: "HTTPS 站点", Value: fmt.Sprintf("%d 个", len(sites))},
			ui.CardField{Label: "配置目录", Value: filepath.Join(containerDataRoot, "conf.d")},
			ui.CardField{Label: "证书库", Value: ssl.Root},
			ui.CardField{Label: "网站目录", Value: filepath.Join(containerDataRoot, "html")},
		)
		fmt.Println()
		ui.MenuSection("站点列表")
		if len(sites) == 0 {
			fmt.Println("  暂无 HTTPS 站点")
		} else {
			for index, site := range sites {
				target := "静态首页"
				if site.Target != "" {
					target = "代理 " + site.Target
				}
				label := fmt.Sprintf("%s  %s  %s", site.Domain, target, common.Expiry(ssl.CertPath(site.Domain)))
				ui.MenuOption(strconv.Itoa(index+1), label)
			}
		}
		fmt.Println()
		ui.MenuSection("站点操作")
		ui.MenuShortcutHint("a", "配置 HTTPS 站点", "从统一证书库选择证书")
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
		if index, convErr := strconv.Atoi(choice); convErr == nil && index >= 1 && index <= len(sites) {
			ui.RunAction(c.v, "容器站点操作失败", func() error {
				return c.child("站点管理").containerSiteDetail(container, sites[index-1], paths[index-1])
			})
			continue
		}
		switch choice {
		case "a":
			ui.RunAction(c.v, "配置容器 HTTPS 站点失败", func() error {
				return c.child("站点管理").configureContainerHTTPS(container)
			})
		default:
			ui.InvalidChoice()
			c.v.Pause()
		}
	}
	return ui.ErrReturnToMenu
}

func (c console) containerSiteDetail(container nginxContainer, site containerSite, confPath string) error {
	for !c.v.InputEnded() {
		c.page(site.Domain)
		target := "静态首页"
		if site.Target != "" {
			target = "代理 " + site.Target
		}
		ui.PrintInfoCard("站点信息",
			ui.CardField{Label: "域名", Value: site.Domain},
			ui.CardField{Label: "目标", Value: target},
			ui.CardField{Label: "证书", Value: ssl.CertPath(site.Domain)},
			ui.CardField{Label: "证书状态", Value: common.Expiry(ssl.CertPath(site.Domain))},
			ui.CardField{Label: "配置文件", Value: confPath},
		)
		fmt.Println()
		ui.MenuOption("1", "编辑 HTTPS 配置")
		ui.MenuOption("2", "删除 HTTPS 配置")
		ui.MenuExit("0/q", "返回")
		choice, err := c.choose(2)
		if err != nil {
			return err
		}
		switch choice {
		case 0:
			ui.RunAction(c.v, "编辑容器 HTTPS 配置失败", func() error {
				return c.child(site.Domain).configureContainerHTTPSFor(container, site.Domain, site.Target)
			})
			if sites, _, err := containerSiteConfigs(); err == nil {
				for _, updated := range sites {
					if updated.Domain == site.Domain {
						site = updated
						break
					}
				}
			}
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
	return c.configureContainerHTTPSFor(container, "", "")
}

func (c console) configureContainerHTTPSFor(container nginxContainer, presetDomain, defaultTarget string) error {
	if err := ensureContainerCompose443(); err != nil {
		return err
	}
	name := presetDomain
	target := defaultTarget
	domainStep := ui.PromptStep{Enabled: func() bool { return presetDomain == "" }, Run: func() error {
		c.page("配置 HTTPS 站点")
		f := common.Form{V: c.v}
		name = strings.ToLower(strings.TrimSpace(f.Ask("域名", name)))
		if f.Err != nil {
			return f.Err
		}
		if !common.Domain(strings.TrimPrefix(name, "*.")) {
			f.Err = fmt.Errorf("域名无效")
			return f.Err
		}
		if !ssl.Has(name) {
			f.Err = fmt.Errorf("统一证书库中不存在 %s 的证书，请先在 Nginx → SSL 证书管理申请或导入", name)
			return f.Err
		}
		return nil
	}}
	targetStep := ui.PromptStep{Run: func() error {
		c.page("配置 HTTPS 站点")
		f := common.Form{V: c.v}
		target = strings.TrimSpace(f.Ask("反向代理目标（端口 / URL / 输入 d 选择容器 / 留空使用静态首页）", target))
		if f.Err != nil {
			return f.Err
		}
		if target == "d" {
			value, err := c.published()
			if err != nil {
				return err
			}
			target = value
		}
		if target != "" {
			if _, err := common.Normalize(target); err != nil {
				f.Err = err
				return err
			}
		}
		return nil
	}}
	if err := ui.RunPromptSteps(domainStep, targetStep); err != nil {
		return err
	}
	// 确保使用最终选择的证书域名；presetDomain 已在前一步校验。
	if presetDomain == "" && !ssl.Has(name) {
		return fmt.Errorf("统一证书库中不存在 %s 的证书，请先在 Nginx → SSL 证书管理申请或导入", name)
	}
	site := containerSite{Domain: name, Target: target}
	text, err := site.render()
	if err != nil {
		return err
	}
	confPath := containerConfPath(name)
	targetLabel := "静态首页"
	if target != "" {
		targetLabel = "代理 " + target
	}
	fmt.Printf("域名：%s\n目标：%s\n配置：%s\n证书：%s\n私钥：%s\n", name, targetLabel, confPath, ssl.CertPath(name), ssl.KeyPath(name))
	if err := common.Confirm(c.v, "写入以上 HTTPS 配置并重载容器内 Nginx？"); err != nil {
		return err
	}
	prevConf, confExists, err := storage.ReadRegularFile(confPath)
	if err != nil {
		return err
	}
	if err := storage.AtomicWriteFile(confPath, []byte(text), storage.AtomicWriteOptions{Mode: 0644, ForceMode: true}); err != nil {
		return err
	}
	if err := system.Run(container.engine, "exec", container.id, "nginx", "-t"); err != nil {
		if confExists {
			_ = storage.AtomicWriteFile(confPath, prevConf, storage.AtomicWriteOptions{Mode: 0644, ForceMode: true})
		} else {
			_ = storage.RemoveRegularFile(confPath)
		}
		return fmt.Errorf("容器内 Nginx 配置检查失败，已恢复原配置：%w", err)
	}
	if err := system.Run(container.engine, "exec", container.id, "nginx", "-s", "reload"); err != nil {
		return err
	}
	fmt.Println("HTTPS 站点已配置：" + name)
	return nil
}

func ApplyCertificate(view *ui.UI, domainName string, path ...string) error {
	domainName = strings.ToLower(strings.TrimSpace(domainName))
	if !ssl.Has(domainName) {
		return fmt.Errorf("统一证书库中不存在 %s 的证书", domainName)
	}
	c := console{v: view}
	if len(path) > 0 {
		c.absolute = true
		c.path = append([]string{"Nginx"}, path...)
	}
	containers := nginxContainers()
	if len(containers) == 0 {
		c.page()
		ui.PrintInfoCard("可应用站点",
			ui.CardField{Label: "状态", Value: "未检测到运行中的容器 Nginx", Detail: "请先启动容器或在容器站点管理中配置"},
		)
		c.v.PauseWithPrompt("按回车返回 SSL 证书管理…")
		return ui.ErrCancelAction
	}
	selected := containers[0]
	if len(containers) > 1 {
		picked, err := c.pickContainer(view, containers)
		if err != nil {
			return err
		}
		selected = picked
	}
	return c.configureContainerHTTPSFor(selected, domainName, "")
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
		if site, ok := decodeContainerSite(text); ok && site.Domain == domainName {
			refs = append(refs, path)
		}
	}
	return refs, nil
}
