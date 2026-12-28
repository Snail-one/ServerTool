package nginx

import (
	"fmt"
	"time"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/nginx/ssl/diagnostics"
	"snail_tool/internal/ui"
)

func certificateDiagnostics(v *ui.UI) error {
	store := diagnostics.Local()
	groups := []common.MenuGroup{
		{Title: "测试证书", Items: []string{"生成本地测试证书", "模拟证书申请", "模拟证书即将过期"}, Hints: []string{"替换当前测试证书 · 自签 90 天", "本地生成并校验 CSR，模拟 CA 签发", "替换为 72 小时有效的测试证书"}},
		{Title: "续签与部署", Items: []string{"模拟证书续签成功", "模拟证书续签失败", "测试证书部署与重载"}, Hints: []string{"换发 90 天证书并清零失败次数", "保留原证书，记录验证失败", "进程内模拟重载，验证 TLS 握手"}},
		{Title: "网络与维护", Items: []string{"测试代理连通性", "清理测试数据", "查看测试记录"}, Hints: []string{"确认后通过指定代理联网，不直连重试", "仅删除测试证书、私钥和记录", "最近 30 次本地模拟操作"}},
	}
	for !v.InputEnded() {
		summary, readErr := store.Summary()
		choice, err := common.PickGroupsPage(v, groups, func() {
			ui.StartPage("Nginx", "SSL 证书管理", "测试与诊断")
			fields := []ui.CardField{{Label: "测试域名", Value: diagnostics.Domain, Detail: "独立测试库，不修改生产证书，不重载 Nginx"}}
			switch {
			case readErr != nil:
				fields = append(fields, ui.CardField{Label: "读取失败", Value: readErr.Error()})
			case summary.Serial == "":
				fields = append(fields, ui.CardField{Label: "测试证书", Value: "暂无，请先选择 1 或 2"})
			default:
				fields = append(fields, ui.CardField{Label: "测试证书", Value: summary.Source + " · " + summary.Expiry, Detail: "序列号 " + summary.Serial})
				if summary.CheckedAt != 0 {
					status := "成功"
					if summary.Failures > 0 {
						status = fmt.Sprintf("连续失败 %d 次 · %s", summary.Failures, summary.Error)
					}
					fields = append(fields, ui.CardField{Label: "模拟续签", Value: status, Detail: "上次检查 " + diagnosticTime(summary.CheckedAt)})
				}
				if summary.RenewedAt != 0 {
					fields = append(fields, ui.CardField{Label: "上次换发", Value: diagnosticTime(summary.RenewedAt)})
				}
				if len(summary.Events) > 0 {
					fields = append(fields, ui.CardField{Label: "最近操作", Value: summary.Events[0].Result})
				}
			}
			ui.PrintInfoCard("本地证书测试", fields...)
			fmt.Println()
		})
		if err != nil {
			return err
		}
		ui.RunAction(v, "证书诊断操作失败", func() error {
			switch choice {
			case 6:
				return probeCertificateProxy(v)
			case 7:
				if err := common.Confirm(v, "删除 "+diagnostics.Directory+" 中的测试证书、私钥和全部测试记录？"); err != nil {
					return err
				}
				if err := store.Clear(); err != nil {
					return err
				}
				fmt.Println("已清理测试数据")
			case 8:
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
			default:
				actions := []diagnostics.Action{diagnostics.Generate, diagnostics.Issue, diagnostics.Expiring, diagnostics.Renew, diagnostics.Fail, diagnostics.Reload}
				result, err := store.Run(actions[choice])
				if err != nil {
					return err
				}
				fmt.Println(result)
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
