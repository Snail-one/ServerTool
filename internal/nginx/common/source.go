package common

import (
	"strings"

	"snail_tool/internal/nginx/config"
	"snail_tool/internal/ui"
)

// isKnownCommonInclude reports whether an include path points at one of the
// instance-level common files managed by ServerTool. Both relative paths used
// in system nginx.conf includes and absolute container paths are recognized.
func isKnownCommonInclude(path string) bool {
	p := "/" + strings.TrimPrefix(strings.ReplaceAll(path, "\\", "/"), "/")
	return strings.HasSuffix(p, "/common/ssl.conf") ||
		strings.HasSuffix(p, "/common/proxy.conf")
}

func collectSourceInfo(dirs []*config.Directive) (common, custom bool, labels []string) {
	seenLabel := map[string]bool{}
	addLabel := func(label string) {
		if !seenLabel[label] {
			seenLabel[label] = true
			labels = append(labels, label)
		}
	}
	var walk func([]*config.Directive)
	walk = func(items []*config.Directive) {
		for _, d := range items {
			switch d.Name {
			case "include":
				if len(d.Args) == 0 || IsACMEInclude(d) {
					continue
				}
				inc := d.Args[0].Value
				if isKnownCommonInclude(inc) {
					common = true
				} else {
					custom = true
				}
			case "client_max_body_size":
				addLabel("上传限制")
			case "proxy_read_timeout", "proxy_send_timeout":
				addLabel("读写超时")
			case "proxy_buffering":
				addLabel("响应缓冲")
			}
			if d.Block {
				walk(d.Children)
			}
		}
	}
	walk(dirs)
	return
}

// classifySource determines the configuration source for a server block or a
// fragment of directives. It never reads included files, so unknown custom
// includes are conservatively reported as custom configuration.
func classifySource(site *Site, dirs []*config.Directive, server *config.Directive) (string, string) {
	common, custom, labels := collectSourceInfo(dirs)
	if custom {
		return SourceCustom, "引用了自定义公共配置"
	}
	if common {
		if len(labels) > 0 {
			return SourcePartial, "独立设置：" + strings.Join(labels, "、")
		}
		return SourceShared, ""
	}
	return SourceIndependent, ""
}

// SiteSource inspects a configuration text fragment and returns its source
// classification. It is kept for callers that only have raw text.
func SiteSource(text string) (string, string) {
	site, err := InspectSource(text, "site.conf", "http")
	if err != nil {
		return SourceUnknown, ""
	}
	return site.Source, site.SourceDetail
}

// SourceField returns the UI card field for a configuration text.
func SourceField(text string) ui.CardField {
	mode, detail := SiteSource(text)
	return ui.CardField{Label: "配置来源", Value: mode, Detail: detail}
}

// SourceFieldForSite returns the UI card field from an inspected site.
func SourceFieldForSite(site *Site) ui.CardField {
	if site == nil {
		return ui.CardField{Label: "配置来源", Value: SourceUnknown}
	}
	return ui.CardField{Label: "配置来源", Value: site.Source, Detail: site.SourceDetail}
}
