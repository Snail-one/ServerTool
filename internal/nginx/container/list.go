package container

import (
	"os"
	"path/filepath"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/storage"
)

type containerList struct {
	rows    []common.SiteRow
	paths   []string
	managed int
}

func containerSiteConfigs() (containerList, error) {
	var list containerList
	dir := filepath.Join(containerDataRoot, "conf.d")
	files, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return list, nil
	}
	if err != nil {
		return list, err
	}
	var other []string
	for _, f := range files {
		name := f.Name()
		if !f.Type().IsRegular() || !strings.HasSuffix(name, ".conf") || strings.HasPrefix(name, ".") || name == common.UpgradeFilename || name == "default.conf" {
			continue
		}
		path := filepath.Join(dir, name)
		if !strings.HasPrefix(name, "snail-") {
			other = append(other, path)
			continue
		}
		data, exists, err := storage.ReadRegularFile(path)
		if err != nil {
			return list, err
		}
		if !exists {
			continue
		}
		text := string(data)
		site, ok := decodeContainerSite(text)
		if !ok {
			other = append(other, path)
			continue
		}
		source, _ := common.SiteSource(text)
		kind, target := "静态网站", "/usr/share/nginx/html"
		if site.Target != "" {
			kind, target = "反向代理", common.ProxyTarget(site.Target)
		}
		list.rows = append(list.rows, common.SiteRow{Group: "HTTPS 站点", Name: site.Domain, Kind: kind, Protocol: "HTTPS", Source: source, Route: "80 / 443 → " + target, Cert: ssl.CertPath(site.certificateName())})
		list.paths = append(list.paths, path)
	}
	list.managed = len(list.rows)
	for _, path := range other {
		list.rows = append(list.rows, common.SiteRow{Group: common.OtherGroup, Name: filepath.Base(path), Kind: "原文配置", Source: "待核对"})
		list.paths = append(list.paths, path)
	}
	return list, nil
}
