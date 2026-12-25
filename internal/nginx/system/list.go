package system

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/ui"
)

var siteKinds = map[string]string{"proxy": "反向代理", "static": "静态网站", "spa": "单页应用", "index": "目录浏览", "tcp": "TCP", "udp": "UDP"}

type siteList struct {
	files   []file
	rows    []common.SiteRow
	summary []ui.CardField
}

func (m manager) siteList(files []file, main string) siteList {
	type entry struct {
		file file
		row  common.SiteRow
	}
	groups := make(map[string][]entry)
	states := make(map[string]int)
	for _, f := range files {
		state := "启用"
		if strings.HasSuffix(f.Path, ".off") {
			state = "停用"
		} else if !strings.Contains(main, m.block(filepath.Base(filepath.Dir(f.Path)))) {
			state = "未接入"
		}
		states[state]++
		row := common.SiteRow{Group: common.OtherGroup, State: state, Name: filepath.Base(f.Path), Kind: "原文配置", Source: "待核对"}
		group := "http"
		if filepath.Base(filepath.Dir(f.Path)) == "stream" {
			group = "stream"
		}
		parsed, err := common.InspectSource(f.Text, f.Path, group)
		if err == nil && parsed.Kind != "unknown" && parsed.Kind != "" {
			row.Name, row.Kind = parsed.Name, siteKinds[parsed.Kind]
			row.Source = parsed.Source
			ports := strconv.Itoa(parsed.Port)
			target := parsed.Target
			if parsed.Stream() {
				row.Group = common.StreamGroup
			} else {
				row.Group, row.Protocol = common.HTTPGroup, "HTTP"
				if parsed.Kind == "proxy" {
					target = common.ProxyTarget(target)
				}
				if parsed.TLSPort != 0 || parsed.Cert != "" {
					row.Protocol, row.Cert = "HTTPS", parsed.Cert
					if parsed.TLSPort != 0 {
						ports += fmt.Sprintf(" / %d", parsed.TLSPort)
					}
				}
			}
			row.Route = ports + " → " + target
		}
		groups[row.Group] = append(groups[row.Group], entry{f, row})
	}
	var list siteList
	for _, group := range []string{common.HTTPGroup, common.StreamGroup, common.OtherGroup} {
		if len(groups[group]) == 0 {
			continue
		}
		list.summary = append(list.summary, ui.CardField{Label: group, Value: fmt.Sprintf("%d 个", len(groups[group]))})
		for _, e := range groups[group] {
			list.files = append(list.files, e.file)
			list.rows = append(list.rows, e.row)
		}
	}
	list.summary = append(list.summary, ui.CardField{Label: "站点状态", Value: fmt.Sprintf("启用 %d · 停用 %d · 未接入 %d", states["启用"], states["停用"], states["未接入"])})
	return list
}
