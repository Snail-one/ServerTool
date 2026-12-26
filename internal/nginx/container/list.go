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
	type otherEntry struct{ path, state string }
	var other []otherEntry
	for _, f := range files {
		name := f.Name()
		base := strings.TrimSuffix(name, ".off")
		if !f.Type().IsRegular() || !strings.HasSuffix(base, ".conf") || strings.HasPrefix(name, ".") || base == common.UpgradeFilename || base == "default.conf" || base == "00-global.conf" {
			continue
		}
		path := filepath.Join(dir, name)
		data, exists, err := storage.ReadRegularFile(path)
		if err != nil {
			return list, err
		}
		if !exists {
			continue
		}
		state := "启用"
		if strings.HasSuffix(name, ".off") {
			state = "停用"
		}
		text := string(data)
		site, ok := decodeContainerSite(text)
		if !ok {
			other = append(other, otherEntry{path: path, state: state})
			continue
		}
		source, _ := common.SiteSource(text)
		kind, target := "静态网站", "/usr/share/nginx/html"
		if site.Target != "" {
			kind, target = "反向代理", common.ProxyTarget(site.Target)
		}
		protocol, routePrefix := "HTTPS", site.PortSummary+" → "
		certPath := ssl.CertPath(site.certificateName())
		if site.NoHTTPS {
			protocol, routePrefix, certPath = "HTTP", site.PortSummary+" → ", ""
		}
		list.rows = append(list.rows, common.SiteRow{Group: common.HTTPGroup, State: state, Name: site.Domain, Kind: kind, Protocol: protocol, Source: source, Route: routePrefix + target, Cert: certPath})
		list.paths = append(list.paths, path)
	}
	list.managed = len(list.rows)
	for _, entry := range other {
		list.rows = append(list.rows, common.SiteRow{Group: common.OtherGroup, State: entry.state, Name: filepath.Base(entry.path), Kind: "原文配置", Source: "待核对"})
		list.paths = append(list.paths, entry.path)
	}
	return list, nil
}
