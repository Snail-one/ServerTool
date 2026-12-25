package nginx

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

const containerSiteMarker = "# ServerTool container nginx v1 "

var containerCompose443 = regexp.MustCompile(`(?m)^\s*-\s*["']?[0-9]+:443["']?\s*$`)

type containerSite struct {
	Domain string `json:"domain"`
	Target string `json:"target"`
}

func containerCertDir(domainName string) string {
	return filepath.Join(containerDataRoot, "certs", strings.ReplaceAll(domainName, "*.", "_wildcard."))
}

func containerConfPath(domainName string) string {
	return filepath.Join(containerDataRoot, "conf.d", "snail-"+strings.ReplaceAll(domainName, "*.", "_wildcard.")+".conf")
}

func (s containerSite) render() (string, error) {
	name := strings.ToLower(strings.TrimSpace(s.Domain))
	if !domain(strings.TrimPrefix(name, "*.")) {
		return "", fmt.Errorf("域名无效")
	}
	safe := strings.ReplaceAll(name, "*.", "_wildcard.")
	certPath := "/etc/nginx/certs/" + safe + "/fullchain.pem"
	keyPath := "/etc/nginx/certs/" + safe + "/privkey.pem"
	meta, _ := json.Marshal(s)
	var body string
	if s.Target == "" {
		body = `    root /usr/share/nginx/html;
    index index.html;

    location / {
        try_files $uri $uri/ =404;
    }`
	} else {
		target, err := normalize(s.Target)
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
		f, err := read(path)
		if err != nil {
			return nil, nil, err
		}
		if !f.Exists {
			continue
		}
		if site, ok := decodeContainerSite(f.Text); ok {
			sites = append(sites, site)
			sitePaths = append(sitePaths, path)
		}
	}
	return sites, sitePaths, nil
}

func validateContainerCertData(name string, certPEM, keyPEM []byte) error {
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return err
	}
	return leaf.VerifyHostname(strings.Replace(name, "*.", "snail-check.", 1))
}

func ensureContainerCompose443() error {
	data, exists, err := storage.ReadRegularFile(filepath.Join(containerDataRoot, "docker-compose.yml"))
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("未找到 %s", filepath.Join(containerDataRoot, "docker-compose.yml"))
	}
	if !containerCompose443.Match(data) {
		return fmt.Errorf("docker-compose.yml 未映射容器 443 端口，请先在 ports 中添加 443 映射并重新启动容器")
	}
	return nil
}

func (c console) containerCertificates(container nginxContainer) error {
	for !c.v.InputEnded() {
		ui.StartPage("Nginx", "Container Nginx", "SSL Certificates")
		sites, paths, err := containerSiteConfigs()
		if err != nil {
			return err
		}
		if len(sites) == 0 {
			fmt.Println("  暂未配置 HTTPS 站点")
		} else {
			for _, site := range sites {
				target := "静态首页"
				if site.Target != "" {
					target = "代理 " + site.Target
				}
				fmt.Printf("  %s  %s  %s\n", site.Domain, target, expiry(filepath.Join(containerCertDir(site.Domain), "fullchain.pem")))
			}
		}
		fmt.Println()
		ui.MenuOption("1", "配置 HTTPS 站点（导入已有证书）")
		total := 1
		if len(sites) > 0 {
			total = 2
			ui.MenuOption("2", "删除 HTTPS 配置与证书")
		}
		ui.MenuExit("0/q", "返回")
		choice, err := c.choose(total)
		if err != nil {
			return err
		}
		switch choice {
		case 0:
			ui.RunAction(c.v, "配置容器 HTTPS 站点失败", func() error {
				return c.configureContainerHTTPS(container)
			})
		case 1:
			ui.RunAction(c.v, "删除容器 HTTPS 站点失败", func() error {
				return c.removeContainerHTTPS(container, sites, paths)
			})
		}
	}
	return ui.ErrReturnToMenu
}

func (c console) configureContainerHTTPS(container nginxContainer) error {
	ui.StartPage("Nginx", "Container Nginx", "SSL Certificates", "配置 HTTPS 站点")
	if err := ensureContainerCompose443(); err != nil {
		return err
	}
	f := &form{v: c.v}
	name := strings.ToLower(strings.TrimSpace(f.ask("域名", "")))
	if f.err != nil {
		return f.err
	}
	if !domain(strings.TrimPrefix(name, "*.")) {
		return fmt.Errorf("域名无效")
	}
	target := strings.TrimSpace(f.ask("反向代理目标（端口 / URL / 输入 d 选择容器 / 留空使用静态首页）", ""))
	if f.err != nil {
		return f.err
	}
	if target == "d" {
		value, err := c.published()
		if err != nil {
			return err
		}
		target = value
	}
	if target != "" {
		if _, err := normalize(target); err != nil {
			return err
		}
	}
	destDir := containerCertDir(name)
	destCert := filepath.Join(destDir, "fullchain.pem")
	destKey := filepath.Join(destDir, "privkey.pem")
	defaultCert, defaultKey := "", ""
	if _, exists, err := storage.ReadRegularFile(destCert); err != nil {
		return err
	} else if exists {
		defaultCert = destCert
	}
	if _, exists, err := storage.ReadRegularFile(destKey); err != nil {
		return err
	} else if exists {
		defaultKey = destKey
	}
	certSource := strings.TrimSpace(f.ask("证书链文件路径（宿主机绝对路径）", defaultCert))
	keySource := strings.TrimSpace(f.ask("私钥文件路径（宿主机绝对路径）", defaultKey))
	if f.err != nil {
		return f.err
	}
	if certSource == "" || keySource == "" {
		return fmt.Errorf("请填写证书链和私钥路径")
	}
	certData, exists, err := storage.ReadRegularFile(certSource)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("证书链文件不存在：%s", certSource)
	}
	keyData, exists, err := storage.ReadRegularFile(keySource)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("私钥文件不存在：%s", keySource)
	}
	if err := validateContainerCertData(name, certData, keyData); err != nil {
		return fmt.Errorf("证书与私钥不匹配或域名不符：%w", err)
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
	fmt.Printf("域名：%s\n目标：%s\n配置：%s\n证书：%s\n私钥：%s\n", name, targetLabel, confPath, destCert, destKey)
	if err := c.confirm("写入以上配置与证书并重载容器内 Nginx？"); err != nil {
		return err
	}
	prevConf, confExists, err := storage.ReadRegularFile(confPath)
	if err != nil {
		return err
	}
	prevCert, certExists, err := storage.ReadRegularFile(destCert)
	if err != nil {
		return err
	}
	prevKey, keyExists, err := storage.ReadRegularFile(destKey)
	if err != nil {
		return err
	}
	if err := storage.EnsurePrivateDir(destDir); err != nil {
		return err
	}
	if err := os.Chmod(destDir, 0755); err != nil {
		return err
	}
	rollback := func() {
		if confExists {
			_ = storage.AtomicWriteFile(confPath, prevConf, storage.AtomicWriteOptions{Mode: 0644, ForceMode: true})
		} else {
			_ = storage.RemoveRegularFile(confPath)
		}
		if certExists {
			_ = storage.AtomicWriteFile(destCert, prevCert, storage.AtomicWriteOptions{Mode: 0644, ForceMode: true})
		} else {
			_ = storage.RemoveRegularFile(destCert)
		}
		if keyExists {
			_ = storage.AtomicWriteFile(destKey, prevKey, storage.AtomicWriteOptions{Mode: 0600, ForceMode: true})
		} else {
			_ = storage.RemoveRegularFile(destKey)
		}
	}
	if err := storage.AtomicWriteFile(destCert, certData, storage.AtomicWriteOptions{Mode: 0644, ForceMode: true}); err != nil {
		return err
	}
	if err := storage.AtomicWriteFile(destKey, keyData, storage.AtomicWriteOptions{Mode: 0600, ForceMode: true}); err != nil {
		rollback()
		return err
	}
	if err := storage.AtomicWriteFile(confPath, []byte(text), storage.AtomicWriteOptions{Mode: 0644, ForceMode: true}); err != nil {
		rollback()
		return err
	}
	if err := system.Run(container.engine, "exec", container.id, "nginx", "-t"); err != nil {
		rollback()
		return fmt.Errorf("容器内 Nginx 配置检查失败，已恢复原文件：%w", err)
	}
	if err := system.Run(container.engine, "exec", container.id, "nginx", "-s", "reload"); err != nil {
		return err
	}
	fmt.Println("HTTPS 站点已配置：" + name)
	return nil
}

func (c console) removeContainerHTTPS(container nginxContainer, sites []containerSite, paths []string) error {
	ui.StartPage("Nginx", "Container Nginx", "SSL Certificates", "删除 HTTPS 站点")
	labels := make([]string, len(sites))
	for i, site := range sites {
		labels[i] = site.Domain
	}
	index, err := c.pick(labels)
	if err != nil {
		return err
	}
	site, confPath := sites[index], paths[index]
	if err := c.confirm("删除 " + site.Domain + " 的 HTTPS 配置及证书文件？"); err != nil {
		return err
	}
	if err := storage.RemoveRegularFile(confPath); err != nil {
		return err
	}
	certDir := containerCertDir(site.Domain)
	for _, name := range []string{"fullchain.pem", "privkey.pem"} {
		path := filepath.Join(certDir, name)
		if _, exists, err := storage.ReadRegularFile(path); err != nil {
			return err
		} else if exists {
			if err := storage.RemoveRegularFile(path); err != nil {
				return err
			}
		}
	}
	_ = os.Remove(certDir)
	if err := system.Run(container.engine, "exec", container.id, "nginx", "-t"); err != nil {
		return err
	}
	if err := system.Run(container.engine, "exec", container.id, "nginx", "-s", "reload"); err != nil {
		return err
	}
	fmt.Println("已删除 HTTPS 站点：" + site.Domain)
	return nil
}
