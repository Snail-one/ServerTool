package system

import (
	"fmt"
	"strings"

	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/ui"
)

func ApplyCertificate(view *ui.UI, domainName string) error {
	domainName = strings.ToLower(strings.TrimSpace(domainName))
	if !ssl.Has(domainName) {
		return fmt.Errorf("统一证书库中不存在 %s 的证书", domainName)
	}
	m, err := detect()
	if err != nil {
		return err
	}
	c := console{manager: m, v: view}
	files, err := c.list()
	if err != nil {
		return err
	}
	var labels []string
	var siteFiles []file
	var sites []site
	for _, f := range files {
		s, ok := decode(f.Text)
		if !ok || s.stream() {
			continue
		}
		label := s.Name + "  " + f.Path
		if strings.HasSuffix(f.Path, ".off") {
			label += "  停用"
		}
		labels = append(labels, label)
		siteFiles = append(siteFiles, f)
		sites = append(sites, s)
	}
	if len(labels) == 0 {
		return fmt.Errorf("没有可由表单修改的系统 Nginx 站点")
	}
	index, err := c.pick(labels)
	if err != nil {
		return err
	}
	s := sites[index]
	f := siteFiles[index]
	s.Cert = ssl.CertPath(domainName)
	s.Key = ssl.KeyPath(domainName)
	if s.TLS == 0 {
		s.TLS = 443
	}
	s.Redirect = true
	text, err := s.render()
	if err != nil {
		return err
	}
	if f.Text == text {
		fmt.Println("配置无变化")
		return nil
	}
	return c.save([]change{f.set(text)})
}

func CertificateActions(view *ui.UI) error {
	m, err := detect()
	if err != nil {
		return err
	}
	c := console{manager: m, v: view}
	files, err := c.list()
	if err != nil {
		return err
	}
	return c.actionMenu(files)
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
	var refs []string
	for _, f := range append([]file{main}, files...) {
		if f.Exists && (strings.Contains(f.Text, certPath) || strings.Contains(f.Text, keyPath)) {
			refs = append(refs, f.Path)
		}
	}
	return refs, nil
}
