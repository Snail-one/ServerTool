package system

import (
	"strings"

	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/ui"
)

func CertificateActions(view *ui.UI) error {
	m, err := detect()
	if err != nil {
		return err
	}
	c := console{manager: m, v: view, absolute: true, path: []string{"Nginx", "SSL 证书管理"}}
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
