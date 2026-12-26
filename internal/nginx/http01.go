package nginx

import (
	"fmt"
	"strings"

	"snail_tool/internal/nginx/common"
	nginxcontainer "snail_tool/internal/nginx/container"
	"snail_tool/internal/nginx/ssl"
	nginxsystem "snail_tool/internal/nginx/system"
	"snail_tool/internal/ui"
)

func http01Targets(v *ui.UI, domain string, remove bool) []common.HTTP01Target {
	var targets []common.HTTP01Target
	for _, find := range []func(*ui.UI, string, bool) ([]common.HTTP01Target, error){nginxsystem.HTTP01Targets, nginxcontainer.HTTP01Targets} {
		matches, err := find(v, domain, remove)
		if err != nil {
			fmt.Println("检查 HTTP-01 站点失败", err)
			continue
		}
		targets = append(targets, matches...)
	}
	return targets
}

func prepareHTTP01(v *ui.UI, domain string) (string, error) {
	if strings.HasPrefix(domain, "*.") {
		return "", fmt.Errorf("泛域名请使用 DNS API 验证")
	}
	targets := http01Targets(v, domain, false)
	if len(targets) == 0 {
		return "", fmt.Errorf("未找到 %s 对应的已启用 HTTP 站点，请确认站点已接入，公网 80 端口可用，或改用 DNS API 验证", domain)
	}
	idx := 0
	if len(targets) > 1 {
		var labels []string
		for _, t := range targets {
			labels = append(labels, t.Label)
		}
		groups := []common.MenuGroup{{Title: "选择提供公网 HTTP-01 验证的实例", Items: labels}}
		draw := func() {
			ui.StartPage("Nginx", "SSL 证书管理", "申请 acme.sh 证书", "选择 HTTP-01 验证实例")
			ui.PrintInfoCard("HTTP-01 验证",
				ui.CardField{Label: "域名", Value: domain},
				ui.CardField{Label: "可用实例", Value: fmt.Sprintf("%d 个", len(targets))},
			)
			fmt.Println()
		}
		var err error
		idx, err = common.PickGroupsPage(v, groups, draw)
		if err != nil {
			return "", err
		}
	}
	t := targets[idx]
	fmt.Println("HTTP-01 验证站点", t.Label)
	if len(t.Edits) > 0 {
		fmt.Println("将添加 HTTP-01 验证入口，供本次签发及后续自动续签使用。")
		if err := t.Save(t.Edits); err != nil {
			return "", err
		}
	} else {
		fmt.Println("复用已有 HTTP-01 验证入口")
	}
	return t.Webroot, nil
}

// Removing a library copy does not cancel acme.sh renewals. Only offer
// removal of a single-name include when no renewal record depends on it.
func offerHTTP01Removal(v *ui.UI, domain string) {
	if strings.HasPrefix(domain, "*.") {
		return
	}
	targets := http01Targets(v, domain, true)
	if len(targets) == 0 {
		return
	}
	needed, err := ssl.HasRenewalRecord(domain)
	if err != nil || needed {
		fmt.Println("仍有续签记录或无法确认续签状态，已保留 HTTP-01 验证入口。")
		return
	}
	for _, t := range targets {
		if err := common.Confirm(v, "未发现续签依赖，移除 "+t.Label+" 的 HTTP-01 验证引用？"); err != nil {
			continue
		}
		if err := t.Save(t.Edits); err != nil {
			fmt.Println("证书已删除，验证入口未移除", err)
		}
	}
}
