package nginx

import (
	"fmt"
	"time"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/nginx/ssl/diagnostics"
	nginxsystem "snail_tool/internal/nginx/system"
	"snail_tool/internal/ui"
)

func certificateDiagnostics(v *ui.UI) error {
	store := diagnostics.Local()
	groups := []common.MenuGroup{
		{Title: "Let's Encrypt Staging", Items: []string{"官方测试申请（HTTP 验证）", "官方测试申请（DNS 验证）", "官方测试续签"}, Hints: []string{"需要已有 HTTP-01 入口和公网 80 端口", "真实 DNS API 验证，支持泛域名", "按当前测试证书的验证方式强制续签"}},
		{Title: "部署与诊断", Items: []string{"测试证书部署与重载", "测试代理连通性", "证书健康检查"}, Hints: []string{"进程内 TLS 握手，不重载 Nginx", "确认后通过指定代理联网", "正式证书、续签任务与线上 TLS"}},
		{Title: "测试数据", Items: []string{"清理测试数据", "查看测试记录"}, Hints: []string{"删除测试账户、凭据、证书和记录", "最近 30 次测试申请、续签和部署记录"}},
	}
	for !v.InputEnded() {
		summary, readErr := store.Summary()
		choice, err := common.PickGroupsPage(v, groups, func() {
			ui.StartPage("Nginx", "SSL 证书管理", "测试与诊断")
			fields := []ui.CardField{{Label: "测试环境", Value: "Let's Encrypt Staging", Detail: "真实域名验证 · 浏览器不信任测试证书 · 不部署到线上"}}
			switch {
			case readErr != nil:
				fields = append(fields, ui.CardField{Label: "读取失败", Value: readErr.Error()})
			case summary.Serial == "":
				fields = append(fields, ui.CardField{Label: "测试证书", Value: "暂无，请先选择 1 或 2"})
			default:
				fields = append(fields, ui.CardField{Label: "测试证书", Value: summary.Domain + " · " + summary.Source + " · " + summary.Expiry, Detail: "序列号 " + summary.Serial})
				if summary.CheckedAt != 0 {
					status := "成功"
					if summary.Failures > 0 {
						status = fmt.Sprintf("连续失败 %d 次 · %s", summary.Failures, summary.Error)
					}
					fields = append(fields, ui.CardField{Label: "测试续签", Value: status, Detail: "上次检查 " + diagnosticTime(summary.CheckedAt)})
				}
				if summary.RenewedAt != 0 {
					fields = append(fields, ui.CardField{Label: "上次换发", Value: diagnosticTime(summary.RenewedAt)})
				}
				if len(summary.Events) > 0 {
					fields = append(fields, ui.CardField{Label: "最近操作", Value: summary.Events[0].Result})
				}
			}
			ui.PrintInfoCard("证书测试与诊断", fields...)
			fmt.Println()
		})
		if err != nil {
			return err
		}
		ui.RunAction(v, "证书诊断操作失败", func() error {
			switch choice {
			case 0, 1:
				if _, err := ssl.AcmeBinary(); err != nil {
					return err
				}
				email, err := ssl.DefaultEmail()
				if err != nil {
					return err
				}
				var dns ssl.DNSProvider
				if choice == 1 {
					dns, err = pickDNSProvider(v)
					if err != nil {
						return err
					}
				}
				o, err := certificateForm(v, ssl.Provider{Label: "Let's Encrypt Staging", Name: ssl.CertificateProbeURL}, choice, dns, email, true)
				if err != nil {
					return err
				}
				if err = nginxsystem.WithACMEWorker(func() error { return store.Staging(o, false) }); err != nil {
					return err
				}
				fmt.Println("已签发测试证书，未部署到线上")
			case 2:
				if !summary.Staging {
					return fmt.Errorf("请先使用选项 1 或 2 申请官方测试证书")
				}
				if err := common.Confirm(v, "通过 "+summary.Source+" 强制续签 "+summary.Domain+" 的测试证书？可能写入验证文件或增删 DNS TXT 记录。"); err != nil {
					return err
				}
				if err := nginxsystem.WithACMEWorker(func() error {
					return store.Staging(ssl.IssueOptions{Domain: summary.Domain, Method: summary.Source}, true)
				}); err != nil {
					return err
				}
				fmt.Println("测试续签成功")
			case 3:
				result, err := store.Run(diagnostics.Reload)
				if err != nil {
					return err
				}
				fmt.Println(result)
			case 4:
				return probeCertificateProxy(v)
			case 5:
				return certificateHealth(v)
			case 6:
				if err := common.Confirm(v, "删除测试账户、已保存的测试 DNS 凭据、测试证书、私钥和全部测试记录？"); err != nil {
					return err
				}
				if err := nginxsystem.WithACMEWorker(store.Clear); err != nil {
					return err
				}
				fmt.Println("已清理测试数据")
			case 7:
				if readErr != nil {
					return readErr
				}
				ui.StartPage("Nginx", "SSL 证书管理", "测试与诊断", "测试记录")
				if len(summary.Events) == 0 {
					fmt.Println("暂无测试记录")
				}
				for _, event := range summary.Events {
					fmt.Println(diagnosticTime(event.Time), event.Result)
				}

			}
			return nil
		})
	}
	return ui.ErrReturnToMenu
}

func diagnosticTime(ts int64) string { return time.Unix(ts, 0).Local().Format("2006-01-02 15:04:05") }

func probeCertificateProxy(v *ui.UI) error {
	choice, err := common.PickGroupsPage(v, []common.MenuGroup{
		{Title: "选择代理", Items: []string{"证书代理", "自动更新代理"}, Hints: []string{certificateProxyField().Value + " · Let's Encrypt 测试目录", updateProxyField().Value + " · GitHub API"}},
	}, func() { ui.StartPage("Nginx", "SSL 证书管理", "测试与诊断", "测试代理连通性") })
	if err != nil {
		return err
	}
	target := ssl.CertificateProbeURL
	if choice == 1 {
		target = ssl.UpdateProbeURL
	}
	if err := common.Confirm(v, "通过所选代理请求 "+target+"？不会申请证书或直连重试。"); err != nil {
		return err
	}
	if err := ssl.ProbeProxy(choice == 1); err != nil {
		return err
	}
	fmt.Println("代理连通，目标返回成功响应")
	return nil
}
