package system

import (
	"fmt"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/storage"
	"snail_tool/internal/ui"
)

func CertificateActionsFor(view *ui.UI, name string) error {
	m, err := detect()
	if err != nil {
		return err
	}
	c := console{manager: m, v: view, absolute: true, path: []string{"Nginx", "SSL 证书管理"}}
	return c.editActions(name)
}

func CertificateReferences(domainName string) ([]string, error) {
	if !Installed() {
		return nil, nil
	}
	m, err := detect()
	if err != nil {
		return nil, err
	}
	c := console{manager: m}
	files, err := c.list()
	if err != nil {
		return nil, err
	}
	main, _ := read(m.main)
	certPath := ssl.CertPath(domainName)
	keyPath := ssl.KeyPath(domainName)
	d, err := m.deploymentFor(domainName)
	if err != nil {
		return nil, err
	}
	var refs []string
	for _, f := range append([]file{main}, files...) {
		if f.Exists && (strings.Contains(f.Text, certPath) || strings.Contains(f.Text, keyPath) || strings.Contains(f.Text, d.Cert) || strings.Contains(f.Text, d.Key)) {
			refs = append(refs, f.Path)
		}
	}
	return refs, nil
}

func DeploymentPaths(name string) (string, string, error) {
	m, err := detect()
	if err != nil {
		return "", "", err
	}
	d, err := m.deploymentFor(name)
	return d.Cert, d.Key, err
}

func ConfigureDeployment(v *ui.UI, c ssl.Certificate) error {
	m, err := detect()
	if err != nil {
		return err
	}
	current, err := m.deploymentFor(c.Domain)
	if err != nil {
		return err
	}
	ui.StartPage("Nginx", "SSL 证书管理", c.Domain, "部署路径")
	ui.PrintInfoCard("部署路径",
		ui.CardField{Label: "域名", Value: c.Domain},
		ui.CardField{Label: "当前证书链", Value: current.Cert},
		ui.CardField{Label: "当前私钥", Value: current.Key},
	)
	fmt.Println()
	f := common.Form{V: v}
	fmt.Println("填写宿主机绝对路径。统一证书库始终保留，旧部署文件不会自动删除。")
	next := deployment{f.Ask("证书链路径", current.Cert), f.Ask("私钥路径", current.Key)}
	if f.Err != nil {
		return f.Err
	}
	if err = m.validatePaths(next); err != nil {
		return err
	}
	if next != current {
		used, e := m.usesCertificate(c.Domain)
		if e != nil {
			return e
		}
		if used && current.Cert != c.Cert {
			fmt.Println("请同步检查站点的证书路径，旧部署位置将停止更新。")
		}
	}
	if err = common.Confirm(v, "保存部署路径并同步当前证书？内容变更后将执行关联动作"); err != nil {
		return err
	}
	return withCertificateLock(func() error {
		cert, key, e := loadPair(c.Cert, c.Key)
		if e != nil {
			return e
		}
		if _, e = m.publish(c, cert, key, next, true); e != nil {
			return e
		}
		return m.applyPending([]string{c.Domain})
	})
}

func loadPair(certPath, keyPath string) ([]byte, []byte, error) {
	cert, _, err := storage.ReadRegularFile(certPath)
	if err != nil {
		return nil, nil, err
	}
	key, _, err := storage.ReadRegularFile(keyPath)
	return cert, key, err
}

func ImportCertificate(name, certPath, keyPath string) (ssl.Certificate, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	c := ssl.Certificate{Domain: name, Source: "imported", Cert: ssl.CertPath(name), Key: ssl.KeyPath(name)}
	err := withCertificateLock(func() error {
		m, err := detect()
		if err != nil {
			return err
		}
		d, err := m.deploymentFor(name)
		if err != nil {
			return err
		}
		cert, key, err := loadPair(certPath, keyPath)
		if err != nil {
			return err
		}
		if _, err = m.publish(c, cert, key, d, false); err != nil {
			return err
		}
		return m.applyPending([]string{name})
	})
	return c, err
}
