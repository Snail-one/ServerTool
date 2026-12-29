package nginx

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"snail_tool/internal/nginx/common"
	nginxcontainer "snail_tool/internal/nginx/container"
	"snail_tool/internal/nginx/ssl"
	nginxsystem "snail_tool/internal/nginx/system"
	platform "snail_tool/internal/system"
	"snail_tool/internal/system/packagemanager"
	"snail_tool/internal/ui"
)

func cronAvailable() bool {
	return platform.CommandExists("cron") || platform.CommandExists("crond") ||
		platform.FileExists("/usr/sbin/cron") || platform.FileExists("/usr/sbin/crond") ||
		platform.FileExists("/usr/bin/crond")
}

func cronPackageName(manager string) string {
	switch manager {
	case "apt", "apt-get":
		return "cron"
	default:
		return "cronie"
	}
}

func ensureCronForRenewal(v *ui.UI) error {
	if cronAvailable() {
		return nil
	}
	ui.StartPage("Nginx", "SSL 证书管理", "更多配置", "安装 cron")
	ui.PrintInfoCard("安装 cron",
		ui.CardField{Label: "用途", Value: "执行证书自动续签和 acme.sh 自动更新任务"},
	)
	fmt.Println()
	pm, err := packagemanager.Detect(platform.CommandExists)
	if err != nil {
		return fmt.Errorf("自动续签需要 cron，但%s", err)
	}
	pkg := cronPackageName(pm.Name)
	if err := common.Confirm(v, fmt.Sprintf("将使用 %s 安装 %s，是否继续？", pm.Name, pkg)); err != nil {
		return err
	}
	if err := pm.Install(platform.Run, []string{pkg}); err != nil {
		return err
	}
	if !cronAvailable() {
		return fmt.Errorf("安装后仍未找到 cron 或 crond")
	}
	ui.PrintSuccessCard("cron 已安装")
	return nil
}

func sslManagement(v *ui.UI) error {
	for !v.InputEnded() {
		certs, listErr := ssl.ListAvailable()
		enabled, cronExists, err := ssl.RenewalStatus()
		if err != nil {
			return err
		}
		cronInstalled := cronAvailable()
		draw := func() {
			ui.StartPage("Nginx", "SSL 证书管理")
			ui.PrintInfoCard("SSL 证书管理", sslInfoFields(certs, enabled, cronExists, cronInstalled)...)
			fmt.Println()
			ui.MenuSection("证书列表")
			if listErr != nil {
				fmt.Println("已跳过异常证书：", listErr)
			}
			if len(certs) == 0 {
				fmt.Println("  暂无证书")
			}
			for index, cert := range certs {
				renewal, renewalDetail := certificateRenewalInfo(cert, enabled)
				if renewalDetail != "" {
					renewal += " · " + renewalDetail
				}
				parts := []string{cert.Domain, certificateSource(cert), certificateProviderLabel(cert), ssl.KeyType(cert)}
				if renewal != "" {
					parts = append(parts, renewal)
				}
				parts = append(parts, common.Expiry(cert.Cert))
				ui.MenuOption(strconv.Itoa(index+1), strings.Join(parts, "  "))
			}
			fmt.Println()
			ui.MenuSection("申请与导入")
			ui.MenuShortcutHint("a", "申请 acme.sh 证书", "HTTP-01 或 DNS API 验证，泛域名请选 DNS")
			ui.MenuShortcutHint("i", "导入已有证书", "从已有证书链和私钥导入统一证书库")
			fmt.Println()
			ui.MenuSection("设置与维护")
			ui.MenuShortcutHint("t", "测试与诊断", "官方测试申请与续签、TLS 重载与健康检查")
			ui.MenuShortcutHint("m", "更多配置", "账户、定时任务、续签维护与代理")
			ui.MenuExit("0/q", "返回")
		}
		choice, err := sslMenuChoiceWithPage(v, len(certs), draw)
		if err != nil {
			return err
		}
		if index, convErr := strconv.Atoi(choice); convErr == nil && index >= 1 && index <= len(certs) {
			cert := certs[index-1]
			ui.RunAction(v, "证书管理失败", func() error { return certificateDetail(v, cert) })
			continue
		}
		switch choice {
		case "a":
			ui.RunAction(v, "申请证书失败", func() error { return issueCertificate(v) })
		case "i":
			ui.RunAction(v, "导入证书失败", func() error { return importCertificate(v) })
		case "t":
			ui.RunAction(v, "证书诊断失败", func() error { return certificateDiagnostics(v) })
		case "m":
			ui.RunAction(v, "更多配置失败", func() error { return sslMoreSettings(v) })
		}
	}
	return ui.ErrReturnToMenu
}

func sslMoreSettings(v *ui.UI) error {
	for !v.InputEnded() {
		cronInstalled := cronAvailable()
		choice, err := sslMoreChoice(v, cronInstalled)
		if err != nil {
			return err
		}
		switch choice {
		case "1":
			ui.RunAction(v, "安装或更新 acme.sh 失败", func() error { return installAcme(v) })
		case "2":
			ui.RunAction(v, "设置默认邮箱失败", func() error { return setDefaultEmail(v) })
		case "3":
			ui.RunAction(v, "自动续签配置失败", func() error { return autoRenewalSettings(v) })
		case "4":
			ui.RunAction(v, "自动更新配置失败", func() error { return autoUpdateSettings(v) })
		case "5":
			if cronInstalled {
				ui.RunAction(v, "读取定时任务状态失败", showCertificateJobs)
			} else {
				ui.RunAction(v, "安装 cron 失败", func() error { return ensureCronForRenewal(v) })
			}

		}
	}
	return ui.ErrReturnToMenu
}

func sslMenuChoice(v *ui.UI, certCount int) (string, error) {
	return sslMenuChoiceWithPage(v, certCount, nil)
}

func sslMenuChoiceWithPage(v *ui.UI, certCount int, draw func()) (string, error) {
	invalid := false
	for {
		if draw != nil {
			draw()
		}
		if invalid {
			ui.InvalidChoice()
			invalid = false
		}
		raw, err := v.AskRequired("请选择：")
		if err != nil {
			return "", err
		}
		if ui.IsReturnChoice(raw) {
			return "", ui.ErrReturnToMenu
		}
		choice := strings.ToLower(strings.TrimSpace(raw))
		switch choice {
		case "a", "i", "m", "t":
			return choice, nil
		}
		if index, convErr := strconv.Atoi(choice); convErr == nil && index >= 1 && index <= certCount {
			return choice, nil
		}
		invalid = true
	}
}

func sslMoreChoice(v *ui.UI, cronInstalled bool) (string, error) {
	version, path := currentAcmeStatus()
	program, source := "安装 acme.sh", "Git 仓库或源码归档"
	if !ssl.GitAvailable() {
		source = "源码归档（未安装 Git）"
	}
	if path != "未安装" {
		program = "更新 acme.sh"
		source = version + " · " + source
	}
	email, err := ssl.DefaultEmail()
	if err != nil {
		email = "邮箱读取失败"
	} else if email == "" {
		email = "未设置"
	}
	certProxy := certificateProxyField()
	renewEnabled, renewExists, renewErr := ssl.RenewalStatus()
	renewSchedule, renewScheduleErr := ssl.RenewalSchedule()
	renewCard := renewalBaseField(renewEnabled, renewExists)
	renewHint := "任务读取失败"
	if renewErr != nil {
		renewCard.Value = "检测失败"
		renewCard.Detail = renewErr.Error()
	} else {
		renewHint = renewCard.Value + " · " + renewalTime() + " · 证书代理：" + certProxy.Value
	}
	renewPlan := ui.CardField{Label: "续签计划", Value: "读取失败"}
	if renewScheduleErr != nil {
		renewPlan.Detail = renewScheduleErr.Error()
	} else {
		renewPlan.Value = schedulePlanLabel(renewSchedule)
	}
	certProxyCard := certProxy
	if certProxyCard.Detail == "" {
		certProxyCard.Detail = "仅用于证书申请、续签和 DNS API 验证"
	} else {
		certProxyCard.Detail = "仅用于证书申请、续签和 DNS API 验证 · " + certProxyCard.Detail
	}

	updateSchedule, updateScheduleErr := ssl.AutoUpdateSchedule()
	updateHint := "acme.sh · " + sslAutoUpdateField().Value
	if updateScheduleErr == nil {
		updateHint += " · " + updateSchedule.String()
	}
	updateCard := autoUpdateStatusField()
	updatePlan := ui.CardField{Label: "更新计划", Value: "读取失败"}
	if updateScheduleErr != nil {
		updatePlan.Detail = updateScheduleErr.Error()
	} else {
		updatePlan.Value = schedulePlanLabel(updateSchedule)
	}

	cron, cronHint := "安装 cron", "自动续签和程序更新需要此服务"
	cronCard := sslCronField(false)
	cronCard.Detail = "启用自动续签或自动更新前需要安装"
	if cronInstalled {
		cron, cronHint = "查看定时任务", cronHealth()
		cronCard = sslCronField(true)
	}
	groups := []common.MenuGroup{
		{Title: "程序与账户", Items: []string{program, "默认账户邮箱"}, Hints: []string{source, email}},
		{Title: "定时任务", Items: []string{"自动续签配置", "自动更新配置", cron}, Hints: []string{renewHint, updateHint, cronHint}},
	}
	index, err := common.PickGroupsPage(v, groups, func() {
		ui.StartPage("Nginx", "SSL 证书管理", "更多配置")
		ui.PrintInfoCard("证书与任务状态",
			sslAcmeField(),
			ui.CardField{Label: "默认账户邮箱", Value: email},
			renewCard,
			renewPlan,
			certProxyCard,
			updateCard,
			updatePlan,
			updateProxyField(),
			cronCard,
		)
		fmt.Println()
	})
	if err != nil {
		return "", err
	}
	return strconv.Itoa(index + 1), nil
}

func showCertificateJobs() error {
	enabled, exists, err := ssl.RenewalStatus()
	if err != nil {
		return err
	}
	schedule, err := ssl.AutoUpdateSchedule()
	if err != nil {
		return err
	}
	ui.StartPage("Nginx", "SSL 证书管理", "更多配置", "定时任务")
	ui.PrintInfoCard("调度服务", sslCronField(cronAvailable()))
	fmt.Println()
	ui.PrintInfoCard("证书续签", sslRenewalField(enabled, exists), ui.CardField{Label: "检查时间", Value: renewalTime()}, certificateProxyField())
	fmt.Println()
	ui.PrintInfoCard("acme.sh 程序更新", sslAutoUpdateField(),
		ui.CardField{Label: "执行时间", Value: scheduleTimeLabel(schedule)},
		ui.CardField{Label: "时区", Value: schedule.ZoneLabel()},
		ui.CardField{Label: "任务文件", Value: ssl.AcmeUpdateCronPath}, updateProxyField())
	return nil
}

func renewalBaseField(renewalEnabled, cronExists bool) ui.CardField {
	renewal := "未开启"
	renewalDetail := ssl.CronPath
	switch {
	case renewalEnabled:
		renewal = "已开启"
		renewalDetail = ssl.CronPath + " · 所有 acme.sh 证书"
	case cronExists:
		renewal = "已关闭"
		renewalDetail = ssl.CronPath + " · 已停用或配置异常"
	}
	runs, err := ssl.RenewalHistory()
	var last time.Time
	if err == nil && len(runs) > 0 {
		last = time.Unix(runs[0].Time, 0)
	}
	if renewalEnabled && overdue(ssl.CronPath, last, 36*time.Hour) {
		renewal = "超过 36 小时无检查记录"
	}
	return ui.CardField{Label: "自动续签", Value: renewal, Detail: renewalDetail}
}

func renewalLastField() ui.CardField {
	field := ui.CardField{Label: "上次检查", Value: "暂无记录"}
	runs, err := ssl.RenewalHistory()
	if err != nil {
		field.Value = "读取失败"
		field.Detail = err.Error()
		return field
	}
	if len(runs) == 0 {
		return field
	}
	run := runs[0]
	field.Value = time.Unix(run.Time, 0).Format("2006-01-02 15:04")
	if run.Error != "" {
		field.Detail = "失败 · " + run.Error
	} else {
		field.Detail = "成功"
	}
	return field
}

func sslRenewalField(renewalEnabled, cronExists bool) ui.CardField {
	field := renewalBaseField(renewalEnabled, cronExists)
	if renewalEnabled {
		field.Detail = ssl.CronPath + " · " + renewalTime() + " · 所有 acme.sh 证书"
	}
	runs, err := ssl.RenewalHistory()
	if err != nil {
		field.Detail += " · 记录读取失败：" + err.Error()
	} else if len(runs) > 0 {
		field.Detail += " · 上次检查 " + runSummary(runs[0])
	}
	return field
}

func sslAcmeField() ui.CardField {
	status := "未安装"
	detail := "按 m 进入更多配置安装"
	if path, err := ssl.AcmeBinary(); err == nil {
		status = "已安装"
		detail = path + " · 运行用户 snail-acme · 工作目录 " + ssl.AcmeHome
		if version, versionErr := ssl.AcmeVersion(); versionErr == nil {
			version = strings.TrimPrefix(strings.TrimSpace(version), "v")
			detail = "v" + version + " · " + detail
		}
	}
	return ui.CardField{Label: "acme.sh", Value: status, Detail: detail}
}

func autoUpdateStatusField() ui.CardField {
	enabled, exists, err := ssl.AutoUpdateStatus()
	schedule, _ := ssl.AutoUpdateSchedule()
	field := ui.CardField{Label: "自动更新"}
	if err != nil {
		field.Value = "检测失败"
		field.Detail = err.Error()
		return field
	}
	switch {
	case enabled:
		field.Value = "已开启"
		field.Detail = ssl.AcmeUpdateCronPath + " · " + scheduleTimeLabel(schedule)
	case exists:
		field.Value = "已关闭"
		field.Detail = ssl.AcmeUpdateCronPath + " · 已停用或配置异常"
	default:
		field.Value = "未开启"
	}
	state, _, _ := ssl.ReadAutoUpdateState()
	last, _ := time.Parse(time.RFC3339, state.Time)
	if enabled && overdue(ssl.AcmeUpdateCronPath, last, schedule.AlertAfter()) {
		field.Value = "超过 8 天无更新记录"
		if schedule.Day == 8 {
			field.Value = "超过 36 小时无更新记录"
		}
	}
	return field
}

func autoUpdateResult() (when, detail string, ok bool, err error) {
	state, exists, readErr := ssl.ReadAutoUpdateState()
	if readErr != nil {
		return "", "", false, readErr
	}
	if !exists {
		return "", "", false, nil
	}
	when = state.Time
	if parsed, parseErr := time.Parse(time.RFC3339, state.Time); parseErr == nil {
		when = parsed.Local().Format("2006-01-02 15:04")
	}
	if state.Success {
		version := strings.TrimPrefix(state.Version, "v")
		result := "成功"
		if state.Skipped {
			result = "已是最新"
		}
		detail = result
		if version != "" {
			detail += " · v" + version
		}
		if len(state.Commit) >= 12 {
			detail += " · " + state.Commit[:12]
		}
		if state.Method != "" {
			detail += "（" + state.Method + "）"
		}
		return when, detail, true, nil
	}
	message := state.Error
	if message == "" {
		message = "未知错误"
	}
	return when, "失败：" + message, true, nil
}

func autoUpdateLastField() ui.CardField {
	field := ui.CardField{Label: "上次更新", Value: "暂无记录"}
	when, detail, ok, err := autoUpdateResult()
	if err != nil {
		field.Value = "读取失败"
		field.Detail = err.Error()
		return field
	}
	if !ok {
		return field
	}
	if when == "" {
		field.Value = "时间未知"
	} else {
		field.Value = when
	}
	field.Detail = detail
	return field
}

func sslAutoUpdateField() ui.CardField {
	field := autoUpdateStatusField()
	when, detail, ok, err := autoUpdateResult()
	if err != nil {
		field.Detail = "记录读取失败：" + err.Error()
		return field
	}
	if !ok {
		return field
	}
	field.Detail = "上次 " + when + " · " + detail
	return field
}

func sslCronField(cronInstalled bool) ui.CardField {
	if !cronInstalled {
		return ui.CardField{Label: "cron", Value: "未安装", Detail: "按 m 进入更多配置安装"}
	}
	return ui.CardField{Label: "cron", Value: "已安装", Detail: cronHealth()}
}

func sslInfoFields(certs []ssl.Certificate, renewalEnabled, cronExists, cronInstalled bool) []ui.CardField {
	return []ui.CardField{
		{Label: "证书数量", Value: fmt.Sprintf("%d 张", len(certs))},
		sslAcmeField(),
		sslAutoUpdateField(),
		sslRenewalField(renewalEnabled, cronExists),
		sslCronField(cronInstalled),
		{Label: "证书目录", Value: ssl.Root},
	}
}

func currentAcmeStatus() (version, path string) {
	version, path = "未安装", "未安装"
	binary, err := ssl.AcmeBinary()
	if err != nil {
		return version, path
	}
	path = binary
	version = "未知"
	if value, err := ssl.AcmeVersion(); err == nil {
		value = strings.TrimPrefix(strings.TrimSpace(value), "v")
		if value != "" {
			version = "v" + value
		}
	}
	return version, path
}

func acmeSourceSummary(method string) string {
	if method == "git 仓库" {
		return "官方仓库 master 分支"
	}
	return "GitHub master.tar.gz 源码归档"
}

func installAcme(v *ui.UI) error {
	currentVersion, currentPath := currentAcmeStatus()
	action := "安装"
	if currentPath != "未安装" {
		action = "更新"
	}
	method := "源码归档"
	gitAvailable := ssl.GitAvailable()
	if gitAvailable {
		groups := []common.MenuGroup{{
			Title: action + "来源",
			Items: []string{"Git 仓库", "源码归档"},
			Hints: []string{"从官方 master 分支拉取源码", "下载官方压缩包并解压"},
		}}
		index, err := common.PickGroupsPage(v, groups, func() {
			ui.StartPage("Nginx", "SSL 证书管理", "更多配置", action+" acme.sh", "选择方式")
			ui.PrintInfoCard("acme.sh 当前状态",
				ui.CardField{Label: "当前版本", Value: currentVersion},
				ui.CardField{Label: "当前程序", Value: currentPath},
				ui.CardField{Label: "目标目录", Value: ssl.AcmeHome},
				ui.CardField{Label: "说明", Value: "获取官方 master 最新文件，保留账户、DNS 凭据和证书配置"},
			)
			fmt.Println()
		})
		if err != nil {
			return err
		}
		if index == 0 {
			method = "git 仓库"
		}
	}
	ui.StartPage("Nginx", "SSL 证书管理", "更多配置", action+" acme.sh")
	ui.PrintInfoCard("acme.sh "+action,
		ui.CardField{Label: "方式", Value: method},
		ui.CardField{Label: action + "来源", Value: acmeSourceSummary(method)},
		ui.CardField{Label: "当前版本", Value: currentVersion},
		ui.CardField{Label: "当前程序", Value: currentPath},
		ui.CardField{Label: "目标目录", Value: ssl.AcmeHome},
	)
	fmt.Println()
	prompt := fmt.Sprintf("使用 %s 从官方渠道%s到 %s 并配置独立账户 snail-acme？", method, action, ssl.AcmeHome)
	if !gitAvailable {
		prompt = fmt.Sprintf("未找到 git，使用%s%s到 %s 并配置独立账户 snail-acme？", method, action, ssl.AcmeHome)
	}
	if err := common.Confirm(v, prompt); err != nil {
		return err
	}
	if err := nginxsystem.InstallAcmeProgram(method); err != nil {
		return err
	}
	path, err := ssl.AcmeBinary()
	if err != nil {
		return fmt.Errorf("安装后仍未找到 acme.sh: %w", err)
	}
	version := "未知"
	if value, versionErr := ssl.AcmeVersion(); versionErr == nil {
		version = "v" + strings.TrimPrefix(strings.TrimSpace(value), "v")
	}
	ui.PrintSuccessCard("acme.sh "+action+"完成",
		ui.CardField{Label: "方式", Value: method},
		ui.CardField{Label: "版本", Value: version},
		ui.CardField{Label: "程序", Value: path},
		ui.CardField{Label: "工作目录", Value: ssl.AcmeHome},
	)
	return nil
}

func setDefaultEmail(v *ui.UI) error {
	current, err := ssl.DefaultEmail()
	if err != nil {
		return err
	}
	ui.StartPage("Nginx", "SSL 证书管理", "更多配置", "默认账户邮箱")
	display := current
	if display == "" {
		display = "未设置"
	}
	ui.PrintInfoCard("默认账户邮箱",
		ui.CardField{Label: "当前默认邮箱", Value: display},
		ui.CardField{Label: "作用", Value: "申请证书时自动填入，可手动修改"},
		ui.CardField{Label: "留空处理", Value: "申请时未输入邮箱则使用此默认邮箱"},
	)
	fmt.Println()
	f := common.Form{V: v}
	value := strings.TrimSpace(f.Ask("默认账户邮箱（输入 - 清除默认邮箱）", current))
	if f.Err != nil {
		return f.Err
	}
	if value != "" && !ssl.ValidEmail(value) {
		return fmt.Errorf("邮箱无效")
	}
	if err := ssl.SetDefaultEmail(value); err != nil {
		return err
	}
	if value == "" {
		fmt.Println("已清除默认账户邮箱")
	} else {
		fmt.Println("默认账户邮箱已设置为 " + value)
	}
	return nil
}

func pickCertificateProvider(v *ui.UI) (ssl.Provider, error) {
	providers := ssl.Providers()
	for !v.InputEnded() {
		items := make([]string, 0, len(providers))
		hints := make([]string, 0, len(providers))
		for _, provider := range providers {
			items = append(items, provider.Label)
			hints = append(hints, provider.Hint)
		}

		groups := []common.MenuGroup{
			{Title: "内置证书提供商", Items: items, Hints: hints},
			{Title: "其他提供商", Items: []string{"自定义 ACME 服务器"}, Hints: []string{"输入 ACME 目录 URL"}},
		}
		index, err := common.PickGroupsPage(v, groups, func() {
			ui.StartPage("Nginx", "SSL 证书管理", "申请 acme.sh 证书", "选择证书提供商")
		})
		if err != nil {
			return ssl.Provider{}, err
		}
		if index < len(providers) {
			return providers[index], nil
		}
		ui.StartPage("Nginx", "SSL 证书管理", "申请 acme.sh 证书", "自定义 ACME 服务器")
		ui.PrintInfoCard("自定义 ACME 服务器",
			ui.CardField{Label: "目录 URL", Value: "填写符合 RFC 8555 的 ACME directory URL", Detail: "例如 https://acme.example.org/directory"},
		)
		fmt.Println()
		for !v.InputEnded() {
			f := common.Form{V: v}
			raw := f.Ask("ACME 服务器目录 URL（https://...）", "")
			if f.Err != nil {
				if errors.Is(f.Err, ui.ErrReturnToMenu) {
					break
				}
				return ssl.Provider{}, f.Err
			}
			provider, err := ssl.ResolveProvider(raw)
			if err != nil {
				fmt.Println(ui.WarningText(err.Error()))
				continue
			}
			return provider, nil
		}
	}
	return ssl.Provider{}, ui.ErrReturnToMenu
}

func pickDNSProvider(v *ui.UI) (ssl.DNSProvider, error) {
	providers := ssl.DNSProviders()
	for !v.InputEnded() {
		items := make([]string, 0, len(providers))
		hints := make([]string, 0, len(providers))
		for _, provider := range providers {
			items = append(items, provider.Label)
			hints = append(hints, provider.Hint)
		}
		groups := []common.MenuGroup{{
			Title: "DNS 提供商",
			Items: items,
			Hints: hints,
		}}
		index, err := common.PickGroupsPage(v, groups, func() {
			ui.StartPage("Nginx", "SSL 证书管理", "申请 acme.sh 证书", "选择 DNS 提供商")
			ui.PrintInfoCard("DNS 提供商文档",
				ui.CardField{Label: "acme.sh DNS API", Value: ssl.DNSWikiURL, Detail: "查看各 DNS API 的环境变量、权限和配置说明"},
			)
			fmt.Println()
		})
		if err != nil {
			return ssl.DNSProvider{}, err
		}
		provider := providers[index]
		return provider, nil
	}
	return ssl.DNSProvider{}, ui.ErrReturnToMenu
}

func pickIssueMethod(v *ui.UI, provider ssl.Provider) (int, ssl.DNSProvider, error) {
	methods := []string{"HTTP-01 验证", "DNS API 验证"}
	groups := []common.MenuGroup{{
		Title: "验证方式",
		Items: methods,
		Hints: []string{"需要公网 80 端口可用", "自动添加 DNS 验证记录，支持泛域名"},
	}}
	for !v.InputEnded() {
		method, err := common.PickGroupsPage(v, groups, func() {
			ui.StartPage("Nginx", "SSL 证书管理", "申请 acme.sh 证书", provider.Label)
		})
		if err != nil {
			return 0, ssl.DNSProvider{}, err
		}
		if method == 0 {
			return method, ssl.DNSProvider{}, nil
		}
		dnsProvider, err := pickDNSProvider(v)
		if err != nil {
			if errors.Is(err, ui.ErrReturnToMenu) {
				continue
			}
			return 0, ssl.DNSProvider{}, err
		}
		return method, dnsProvider, nil
	}
	return 0, ssl.DNSProvider{}, ui.ErrReturnToMenu
}

func issueCertificate(v *ui.UI) error {
	if _, err := ssl.AcmeBinary(); err != nil {
		return err
	}
	defaultEmail, err := ssl.DefaultEmail()
	if err != nil {
		return err
	}
	for !v.InputEnded() {
		provider, err := pickCertificateProvider(v)
		if err != nil {
			return err
		}
		method, dnsProvider, err := pickIssueMethod(v, provider)
		if err != nil {
			if errors.Is(err, ui.ErrReturnToMenu) {
				continue
			}
			return err
		}
		options, err := certificateForm(v, provider, method, dnsProvider, defaultEmail, false)
		if errors.Is(err, ui.ErrReturnToMenu) {
			continue
		}
		if err != nil {
			return err
		}
		domainName := options.Domain
		if err := nginxsystem.IssueCertificate(options); err != nil {
			return err
		}
		successFields := []ui.CardField{
			{Label: "域名", Value: domainName},
			{Label: "证书提供商", Value: provider.Label},
		}
		if method == 1 {
			successFields = append(successFields, ui.CardField{Label: "DNS 提供商", Value: dnsProvider.Label})
		}
		successFields = append(successFields,
			ui.CardField{Label: "证书", Value: ssl.CertPath(domainName)},
			ui.CardField{Label: "私钥", Value: ssl.KeyPath(domainName)},
		)
		enabled, exists, err := ssl.RenewalStatus()
		if err != nil {
			return err
		}
		successFields = append(successFields, sslRenewalField(enabled, exists), sslCronField(cronAvailable()))
		ui.PrintSuccessCard("证书申请完成", successFields...)
		return nil
	}
	return ui.ErrReturnToMenu
}

func importCertificate(v *ui.UI) error {
	ui.StartPage("Nginx", "SSL 证书管理", "导入已有证书")
	certs, err := ssl.List()
	if err != nil {
		return err
	}
	ui.PrintInfoCard("导入已有证书",
		ui.CardField{Label: "证书库", Value: ssl.Root, Detail: "导入后统一供系统 Nginx 和容器 Nginx 使用"},
		ui.CardField{Label: "已有证书", Value: fmt.Sprintf("%d 张", len(certs))},
		ui.CardField{Label: "校验", Value: "证书链与私钥匹配且证书包含所填域名"},
		ui.CardField{Label: "续签", Value: "导入证书不参与 acme.sh 自动续签"},
	)
	fmt.Println()
	domainName, certSource, keySource := "", "", ""
	steps := []ui.PromptStep{
		{Run: func() error {
			f := common.Form{V: v}
			domainName = strings.ToLower(strings.TrimSpace(f.Ask("域名（泛域名保留 *.）", domainName)))
			if f.Err != nil {
				return f.Err
			}
			if !common.Domain(strings.TrimPrefix(domainName, "*.")) {
				return fmt.Errorf("域名无效")
			}
			return nil
		}},
		{Run: func() error {
			f := common.Form{V: v}
			certSource = strings.TrimSpace(f.Ask("证书链文件路径（宿主机绝对路径）", certSource))
			if f.Err != nil {
				return f.Err
			}
			if certSource == "" {
				return fmt.Errorf("请填写证书链路径")
			}
			return nil
		}},
		{Run: func() error {
			f := common.Form{V: v}
			keySource = strings.TrimSpace(f.Ask("私钥文件路径（宿主机绝对路径）", keySource))
			if f.Err != nil {
				return f.Err
			}
			if keySource == "" {
				return fmt.Errorf("请填写私钥路径")
			}
			return nil
		}},
		{Run: func() error {
			return common.Confirm(v, "将以上证书导入统一证书库 "+ssl.Dir(domainName)+"？")
		}},
	}
	if err := common.RunSteps(steps...); err != nil {
		if errors.Is(err, ui.ErrReturnToMenu) {
			return ui.ErrCancelAction
		}
		return err
	}
	cert, err := nginxsystem.ImportCertificate(domainName, certSource, keySource)
	if err != nil {
		return err
	}
	ui.PrintSuccessCard("证书导入完成",
		ui.CardField{Label: "域名", Value: cert.Domain},
		ui.CardField{Label: "证书", Value: cert.Cert},
		ui.CardField{Label: "私钥", Value: cert.Key},
	)
	return nil
}

func certificateSource(cert ssl.Certificate) string {
	if cert.Source == "imported" {
		return "导入"
	}
	return "acme.sh"
}

func certificateProviderLabel(cert ssl.Certificate) string {
	if strings.TrimSpace(cert.Provider) == "" {
		return "未设置"
	}
	return ssl.ProviderLabel(cert.Provider)
}

func certificateRenewalLabel(cert ssl.Certificate, renewalEnabled bool) string {
	status, _ := certificateRenewalInfo(cert, renewalEnabled)
	return status
}

func certificateRenewalInfo(cert ssl.Certificate, renewalEnabled bool) (status, detail string) {
	if cert.Source == "imported" {
		return "", ""
	}
	if cert.RenewFailed {
		return "续签失败", ""
	}
	if !renewalEnabled {
		return "", ""
	}
	hasRecord, err := ssl.HasRenewalRecord(cert.Domain)
	if err != nil {
		return "续签记录异常", ""
	}
	if !hasRecord {
		return "缺少续签记录", ""
	}
	next, ok, err := ssl.NextRenewalTime(cert.Domain)
	if err != nil {
		return "续签记录异常", ""
	}
	if ok {
		return "自动续签", next.Local().Format("2006-01-02 15:04")
	}
	return "续签时间缺失", renewalTime() + " 检查"
}

func certificateDetail(v *ui.UI, cert ssl.Certificate) error {
	invalid := false
certificateDetailLoop:
	for !v.InputEnded() {
		ui.StartPage("Nginx", "SSL 证书管理", cert.Domain)
		fields := []ui.CardField{
			{Label: "域名", Value: cert.Domain},
			{Label: "来源", Value: certificateSource(cert)},
			{Label: "证书提供商", Value: certificateProviderLabel(cert)},
			{Label: "密钥类型", Value: ssl.KeyType(cert)},
		}
		renewalEnabled, _, renewalStatusErr := ssl.RenewalStatus()
		if renewalStatusErr != nil {
			return renewalStatusErr
		}
		renewal, renewalDetail := certificateRenewalInfo(cert, renewalEnabled)
		if renewal == "" {
			fields = append(fields, ui.CardField{Label: "自动续签", Value: "未开启"})
		} else {
			fields = append(fields, ui.CardField{Label: "自动续签", Value: renewal})
			if renewalDetail != "" {
				fields = append(fields, ui.CardField{Label: "续签时间", Value: renewalDetail})
			}
		}
		if cert.CheckedAt > 0 {
			fields = append(fields, ui.CardField{Label: "上次检查", Value: time.Unix(cert.CheckedAt, 0).Format("2006-01-02 15:04")})
		}
		if cert.RenewedAt > 0 {
			fields = append(fields, ui.CardField{Label: "上次续签", Value: time.Unix(cert.RenewedAt, 0).Format("2006-01-02 15:04")})
		}
		if cert.Failures > 0 {
			fields = append(fields, ui.CardField{Label: "连续失败", Value: fmt.Sprintf("%d 次", cert.Failures), Detail: cert.LastError})
		}
		fields = append(fields,
			ui.CardField{Label: "有效期", Value: common.Expiry(cert.Cert)},
			ui.CardField{Label: "证书", Value: cert.Cert},
			ui.CardField{Label: "私钥", Value: cert.Key},
		)
		if chain, key, e := nginxsystem.DeploymentPaths(cert.Domain); e == nil && chain != cert.Cert {
			fields = append(fields, ui.CardField{Label: "部署证书", Value: chain}, ui.CardField{Label: "部署私钥", Value: key})
		}
		ui.PrintInfoCard("证书详情", fields...)
		fmt.Println()
		ui.MenuSection("证书与部署")
		ui.MenuOptionHint("1", "替换证书", "重新导入证书链和私钥")
		ui.MenuOptionHint("2", "续签后动作", "部署或续签后重载服务、容器或执行命令")
		ui.MenuOptionHint("3", "部署路径", "同步到自定义证书链和私钥文件")
		fmt.Println()
		ui.MenuSection("维护与检查")
		ui.MenuOptionHint("4", "删除证书", "仍被 Nginx 配置引用时拒绝删除")
		ui.MenuOptionHint("5", "核对本机 HTTPS 证书", "通过 127.0.0.1:443 检查服务实际返回的证书")
		ui.MenuExit("0/q", "返回")
		if invalid {
			ui.InvalidChoice()
			invalid = false
		}
		for {
			raw, err := v.AskRequired("请选择：")
			if err != nil {
				return err
			}
			if ui.IsReturnChoice(raw) {
				return ui.ErrReturnToMenu
			}
			choice := strings.ToLower(strings.TrimSpace(raw))
			switch choice {
			case "1":
				replaced := false
				ui.RunAction(v, "替换证书失败", func() error {
					if err := replaceCertificate(v, cert); err != nil {
						return err
					}
					replaced = true
					return nil
				})
				if replaced {
					return ui.ErrReturnToMenu
				}
				break
			case "2":
				ui.RunAction(v, "证书动作配置失败", func() error { return nginxsystem.CertificateActionsFor(v, cert.Domain) })
				break
			case "3":
				ui.RunAction(v, "部署失败", func() error { return nginxsystem.ConfigureDeployment(v, cert) })
				break
			case "5":
				ui.RunAction(v, "本机 HTTPS 核对失败", func() error {
					host := cert.Domain
					if strings.HasPrefix(host, "*.") {
						var err error
						host, err = v.AskRequired("请输入该证书覆盖的具体站点域名：")
						if err != nil {
							return err
						}
						if ui.IsReturnChoice(host) {
							return ui.ErrReturnToMenu
						}
					}
					if err := verifyLocalTLS(cert.Cert, host, "127.0.0.1:443"); err != nil {
						return err
					}
					fmt.Println("本机 HTTPS 返回的证书与证书库一致，域名和有效期检查通过")
					return nil
				})
			case "4":
				removed := false
				ui.RunAction(v, "删除证书失败", func() error {
					if err := deleteCertificateDomain(v, cert); err != nil {
						return err
					}
					removed = true
					return nil
				})
				if removed {
					return ui.ErrReturnToMenu
				}
				break
			default:
				invalid = true
				continue certificateDetailLoop
			}
			break
		}
	}
	return ui.ErrReturnToMenu
}

func replaceCertificate(v *ui.UI, cert ssl.Certificate) error {
	ui.StartPage("Nginx", "SSL 证书管理", cert.Domain, "替换证书")
	ui.PrintInfoCard("替换证书",
		ui.CardField{Label: "域名", Value: cert.Domain},
		ui.CardField{Label: "证书目录", Value: ssl.Dir(cert.Domain)},
		ui.CardField{Label: "校验", Value: "证书链与私钥匹配且证书包含该域名"},
		ui.CardField{Label: "注意", Value: "替换后来源变为导入证书，不参与 acme.sh 自动续签"},
	)
	fmt.Println()
	certSource, keySource := "", ""
	steps := []ui.PromptStep{
		{Run: func() error {
			f := common.Form{V: v}
			certSource = strings.TrimSpace(f.Ask("新证书链文件路径（宿主机绝对路径）", certSource))
			if f.Err != nil {
				return f.Err
			}
			if certSource == "" {
				return fmt.Errorf("请填写证书链路径")
			}
			return nil
		}},
		{Run: func() error {
			f := common.Form{V: v}
			keySource = strings.TrimSpace(f.Ask("新私钥文件路径（宿主机绝对路径）", keySource))
			if f.Err != nil {
				return f.Err
			}
			if keySource == "" {
				return fmt.Errorf("请填写私钥路径")
			}
			return nil
		}},
		{Run: func() error {
			return common.Confirm(v, "用以上证书替换 "+cert.Domain+" 的当前证书和私钥？")
		}},
	}
	if err := common.RunSteps(steps...); err != nil {
		if errors.Is(err, ui.ErrReturnToMenu) {
			return ui.ErrCancelAction
		}
		return err
	}
	updated, err := nginxsystem.ImportCertificate(cert.Domain, certSource, keySource)
	if err != nil {
		return err
	}
	ui.PrintSuccessCard("证书替换完成",
		ui.CardField{Label: "域名", Value: updated.Domain},
		ui.CardField{Label: "证书", Value: updated.Cert},
		ui.CardField{Label: "私钥", Value: updated.Key},
	)
	return nil
}

func deleteCertificateDomain(v *ui.UI, cert ssl.Certificate) error {
	systemRefs, err := nginxsystem.CertificateReferences(cert.Domain)
	if err != nil {
		return err
	}
	containerRefs, err := nginxcontainer.CertificateReferences(cert.Domain)
	if err != nil {
		return err
	}
	refs := append(systemRefs, containerRefs...)
	if len(refs) > 0 {
		return fmt.Errorf("证书仍被以下配置引用：%s", strings.Join(refs, "、"))
	}
	ui.StartPage("Nginx", "SSL 证书管理", cert.Domain, "删除证书")
	ui.PrintInfoCard("删除证书",
		ui.CardField{Label: "域名", Value: cert.Domain},
		ui.CardField{Label: "证书", Value: cert.Cert},
		ui.CardField{Label: "私钥", Value: cert.Key},
	)
	fmt.Println()
	if err := common.Confirm(v, "从统一证书库删除 "+cert.Domain+" 的证书和私钥？"); err != nil {
		return err
	}
	if err := ssl.Delete(cert.Domain); err != nil {
		return err
	}
	ui.PrintSuccessCard("证书已删除", ui.CardField{Label: "域名", Value: cert.Domain})
	offerHTTP01Removal(v, cert.Domain)
	return nil
}

func toggleAcmeAutoUpdate(v *ui.UI) error {
	enabled, _, err := ssl.AutoUpdateStatus()
	if err != nil {
		return err
	}
	schedule, err := ssl.AutoUpdateSchedule()
	if err != nil {
		return err
	}
	ui.StartPage("Nginx", "SSL 证书管理", "更多配置", "自动更新配置", "任务开关")
	ui.PrintInfoCard("自动更新 acme.sh",
		ui.CardField{Label: "任务文件", Value: ssl.AcmeUpdateCronPath},
		ui.CardField{Label: "执行时间", Value: schedule.String()},
		ui.CardField{Label: "更新方式", Value: "存在 git 仓库且系统有 git 时使用 git，否则使用源码归档"},
		ui.CardField{Label: "说明", Value: "仅更新 acme.sh 程序，不修改自动续签设置和 AUTO_UPGRADE 配置"},
	)
	fmt.Println()
	if enabled {
		if err := common.Confirm(v, "关闭 acme.sh 自动更新任务？"); err != nil {
			return err
		}
		if err := ssl.DisableAutoUpdate(); err != nil {
			return err
		}
		fmt.Println("已关闭 acme.sh 自动更新")
		return nil
	}
	if !cronAvailable() {
		return fmt.Errorf("未检测到 cron，请先在更多配置中安装 cron")
	}
	if _, err := ssl.AcmeBinary(); err != nil {
		return fmt.Errorf("请先安装 acme.sh")
	}
	if err := common.Confirm(v, "写入自动更新任务 "+ssl.AcmeUpdateCronPath+"？将自动更新 acme.sh 程序，不修改自动续签设置。"); err != nil {
		return err
	}
	if err := ssl.EnableAutoUpdate(); err != nil {
		return err
	}
	fmt.Println("已配置 acme.sh 自动更新，"+schedule.String()+" 执行，cron", cronHealth())
	return nil
}

func renewalTime() string {
	s, err := ssl.RenewalSchedule()
	if err != nil {
		return "读取失败"
	}
	return s.String()
}

func autoRenewalSettings(v *ui.UI) error {
	for !v.InputEnded() {
		enabled, exists, err := ssl.RenewalStatus()
		if err != nil {
			return err
		}
		toggle := "开启自动续签"
		if enabled {
			toggle = "关闭自动续签"
		}
		schedule, err := ssl.RenewalSchedule()
		if err != nil {
			return err
		}
		groups := []common.MenuGroup{
			{Title: "续签计划", Items: []string{toggle, "设置检查时间", "选择时区"}, Hints: []string{"每天检查所有 acme.sh 证书，按需续签", scheduleTimeLabel(schedule), schedule.ZoneLabel()}},
			{Title: "网络设置", Items: []string{"证书代理配置"}, Hints: []string{certificateProxyField().Value + " · 申请、续签和 DNS API 验证"}},
			{Title: "手动操作", Items: []string{"立即检查续签", "续签检查记录"}, Hints: []string{"检查证书并重试未完成的部署动作", "最近 30 次手动和定时检查"}},
		}
		choice, err := common.PickGroupsPage(v, groups, func() {
			ui.StartPage("Nginx", "SSL 证书管理", "更多配置", "自动续签配置")
			ui.PrintInfoCard("证书续签",
				renewalBaseField(enabled, exists),
				ui.CardField{Label: "续签计划", Value: schedulePlanLabel(schedule)},
				renewalLastField(),
				sslCronField(cronAvailable()),
			)
			fmt.Println()
		})
		if err != nil {
			return err
		}
		switch choice {
		case 0:
			ui.RunAction(v, "切换自动续签失败", func() error { return toggleRenewal(v) })
		case 1:
			ui.RunAction(v, "设置检查时间失败", func() error {
				ui.StartPage("Nginx", "SSL 证书管理", "更多配置", string(renewalMenu), "检查时间")
				return askScheduleTime(v, schedule, renewalMenu)
			})
		case 2:
			ui.RunAction(v, "设置时区失败", func() error { return pickScheduleZone(v, schedule, renewalMenu) })
		case 3:
			ui.RunAction(v, "切换证书代理失败", func() error { return toggleCertificateProxy(v) })
		case 4:
			ui.RunAction(v, "续签检查失败", func() error {
				ui.StartPage("Nginx", "SSL 证书管理", "更多配置", "自动续签配置", "立即检查续签")
				if err := common.Confirm(v, "立即检查所有 acme.sh 证书并执行待处理的部署及重载动作？"); err != nil {
					return err
				}
				if err := nginxsystem.RenewCertificates(); err != nil {
					return err
				}
				fmt.Println("续签检查完成")
				return nil
			})
		case 5:
			ui.RunAction(v, "读取续签记录失败", showRenewals)
		}
	}
	return ui.ErrReturnToMenu
}

func toggleRenewal(v *ui.UI) error {
	enabled, cronExists, err := ssl.RenewalStatus()
	if err != nil {
		return err
	}
	ui.StartPage("Nginx", "SSL 证书管理", "更多配置", "自动续签配置", "任务开关")
	ui.PrintInfoCard("自动续签",
		sslRenewalField(enabled, cronExists),
		ui.CardField{Label: "检查时间", Value: renewalTime()},
		certificateProxyField(),
	)
	fmt.Println()
	if enabled {
		if err := common.Confirm(v, "关闭每日自动续签？将停止所有 acme.sh 证书的自动续签。"); err != nil {
			return err
		}
		if err := ssl.DisableRenewal(); err != nil {
			return err
		}
		fmt.Println("已关闭全部自动续签")
		return nil
	}
	if err := common.Confirm(v, "写入每日续签任务 "+ssl.CronPath+"？将自动续签所有 acme.sh 证书。"); err != nil {
		return err
	}
	if err := ensureCronForRenewal(v); err != nil {
		return err
	}
	if err := ssl.EnableRenewal(); err != nil {
		return err
	}
	fmt.Println("已配置自动续签，"+renewalTime()+" 检查所有 acme.sh 证书，cron", cronHealth())
	return nil
}

func certificateForm(v *ui.UI, provider ssl.Provider, method int, dnsProvider ssl.DNSProvider, defaultEmail string, staging bool) (ssl.IssueOptions, error) {
	title := "申请 acme.sh 证书"
	if staging {
		title = "官方测试申请"
	}
	ui.StartPage("Nginx", "SSL 证书管理", title, "填写证书信息")
	fields := []ui.CardField{
		{Label: "证书提供商", Value: provider.Label},
	}
	if method == 1 {
		fields = append(fields,
			ui.CardField{Label: "验证方式", Value: "DNS API"},
			ui.CardField{Label: "DNS 提供商", Value: dnsProvider.Label},
			ui.CardField{Label: "acme.sh 插件", Value: dnsProvider.Script},
		)
	} else {
		fields = append(fields, ui.CardField{Label: "验证方式", Value: "HTTP-01"})
	}
	ui.PrintInfoCard("申请信息", fields...)
	fmt.Println()
	domainName, email := "", defaultEmail
	dnsValues := map[string]string{}
	var steps []ui.PromptStep
	steps = append(steps, ui.PromptStep{Run: func() error {
		f := common.Form{V: v}
		label := "域名（需有匹配的 HTTP 站点）"
		if method == 1 {
			label = "域名（如 *.example.com，将同时申请 example.com）"
		}
		domainName = strings.ToLower(strings.TrimSpace(f.Ask(label, domainName)))
		if f.Err != nil {
			return f.Err
		}
		if method == 0 && strings.HasPrefix(domainName, "*.") {
			return fmt.Errorf("泛域名请使用 DNS API 验证")
		}
		if !common.Domain(strings.TrimPrefix(domainName, "*.")) {
			return fmt.Errorf("域名无效")
		}
		return nil
	}})
	if method == 1 {
		for _, field := range dnsProvider.Fields {
			field := field
			steps = append(steps, ui.PromptStep{Run: func() error {
				label := field.Label
				if field.Hint != "" {
					label += "（" + field.Hint + "）"
				}
				if field.Secret {
					value, err := v.AskSecret(label + "：")
					if err != nil {
						return err
					}
					value = strings.TrimSpace(value)
					if value == "0" {
						return ui.ErrReturnToMenu
					}
					if ui.IsReturnChoice(value) {
						return ui.ErrCancelAction
					}
					if err := field.Validate(value); err != nil {
						return err
					}
					dnsValues[field.Env] = value
					return nil
				}
				if field.Optional {
					label += "（可留空）"
				}
				f := common.Form{V: v}
				value := strings.TrimSpace(f.Ask(label, dnsValues[field.Env]))
				if f.Err != nil {
					return f.Err
				}
				if err := field.Validate(value); err != nil {
					return err
				}
				dnsValues[field.Env] = value
				return nil
			}})
		}
	}
	steps = append(steps,
		ui.PromptStep{Run: func() error {
			f := common.Form{V: v}
			label := provider.Label + " 账户邮箱"
			if defaultEmail != "" {
				label += "（留空使用默认邮箱）"
			}
			email = strings.TrimSpace(f.Ask(label, email))
			if f.Err != nil {
				return f.Err
			}
			if email == "" {
				return fmt.Errorf("请填写账户邮箱，或先在 SSL 证书管理中设置默认邮箱")
			}
			if !ssl.ValidEmail(email) {
				return fmt.Errorf("邮箱无效")
			}
			return nil
		}},
		ui.PromptStep{Run: func() error {
			names := domainName
			if base, ok := strings.CutPrefix(domainName, "*."); ok {
				names += " 和 " + base
			}
			if staging {
				effect := "将通过已有 HTTP-01 入口提供验证文件"
				if method == 1 {
					effect = "将通过 DNS API 增删 TXT 记录，测试目录可能保存 DNS 凭据供续签"
				}
				return common.Confirm(v, effect+"。同意 Let's Encrypt 服务条款并为 "+names+" 申请浏览器不信任的测试证书？成功后替换当前测试证书。")
			}
			return common.Confirm(v, "同意 "+provider.Label+" 服务条款并为 "+names+" 签发证书？")
		}},
	)
	err := common.RunSteps(steps...)
	if err != nil {
		return ssl.IssueOptions{}, err
	}
	verify := "http"
	if method == 1 {
		verify = "dns"
	}
	options := ssl.IssueOptions{
		Domain:   domainName,
		Method:   verify,
		Email:    email,
		Provider: provider.Name,
	}
	if method == 1 {
		options.DNSProvider = dnsProvider.Script
		options.DNSValues = dnsValues
	} else if staging {
		for _, target := range http01Targets(v, domainName, false) {
			if len(target.Edits) == 0 && target.Webroot == ssl.AcmeWebroot {
				return options, nil
			}
		}
		return ssl.IssueOptions{}, fmt.Errorf("未找到已配置的 HTTP-01 验证入口，请先配置站点或改用 DNS 验证")
	} else {
		options.Webroot, err = prepareHTTP01(v, domainName)
		if err != nil {
			return ssl.IssueOptions{}, err
		}
	}
	return options, nil
}
