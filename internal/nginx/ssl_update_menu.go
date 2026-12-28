package nginx

import (
	"fmt"
	"slices"
	"strings"
	"time"

	configproxy "snail_tool/internal/configuration/proxy"
	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	nginxsystem "snail_tool/internal/nginx/system"
	"snail_tool/internal/shared/timezone"
	"snail_tool/internal/system/packagemanager"
	"snail_tool/internal/ui"
)

func updateProxyField() ui.CardField {
	field := ui.CardField{Label: "自动更新代理"}
	p, err := ssl.ReadUpdateProxy()
	if err != nil {
		field.Value = "读取失败"
		field.Detail = err.Error()
		return field
	}
	switch {
	case p.Direct:
		field.Value = "仅直连"
	case p.URL != "":
		field.Value = "专用代理"
		field.Detail = configproxy.MaskProxyURL(p.URL)
	default:
		field.Value = "跟随现有配置"
		field.Detail = "优先使用任务环境变量，定时任务再读取 root 的 .bashrc"
	}
	return field
}

func autoUpdateSettings(v *ui.UI) error {
	for !v.InputEnded() {
		enabled, _, err := ssl.AutoUpdateStatus()
		if err != nil {
			return err
		}
		schedule, err := ssl.AutoUpdateSchedule()
		if err != nil {
			return err
		}
		toggle := "开启自动更新"
		if enabled {
			toggle = "关闭自动更新"
		}
		groups := []common.MenuGroup{
			{Title: "更新计划", Items: []string{toggle, "设置执行时间", "选择时区"}, Hints: []string{"仅控制 acme.sh 程序更新", scheduleTimeLabel(schedule), schedule.ZoneLabel()}},
			{Title: "网络设置", Items: []string{"自动更新代理配置"}, Hints: []string{updateProxyField().Value}},
			{Title: "手动操作", Items: []string{"立即检查并更新"}, Hints: []string{"检查最新提交，按需安装"}},
		}
		choice, err := common.PickGroupsPage(v, groups, func() {
			ui.StartPage("Nginx", "SSL 证书管理", "更多配置", "自动更新配置")
			ui.PrintInfoCard("acme.sh 程序更新",
				autoUpdateStatusField(),
				ui.CardField{Label: "更新计划", Value: schedulePlanLabel(schedule)},
				autoUpdateLastField(),
				sslCronField(cronAvailable()),
			)
			fmt.Println()
		})
		if err != nil {
			return err
		}
		switch choice {
		case 0:
			ui.RunAction(v, "切换自动更新失败", func() error { return toggleAcmeAutoUpdate(v) })
		case 1:
			ui.RunAction(v, "设置执行时间失败", func() error { return setUpdateSchedule(v) })
		case 2:
			ui.RunAction(v, "设置时区失败", func() error { return pickScheduleZone(v, schedule, updateMenu) })
		case 3:
			ui.RunAction(v, "设置更新代理失败", func() error { return autoUpdateProxySettings(v) })
		case 4:
			ui.RunAction(v, "更新 acme.sh 失败", func() error {
				if err := common.Confirm(v, "立即检查并按需更新 acme.sh？"); err != nil {
					return err
				}
				return nginxsystem.UpdateAcme()
			})
		}
	}
	return ui.ErrReturnToMenu
}

func setUpdateSchedule(v *ui.UI) error {
	groups := []common.MenuGroup{
		{Title: "每周执行", Items: []string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"}},
		{Title: "每天执行", Items: []string{"每天"}},
	}
	day, err := common.PickGroupsPage(v, groups, func() {
		ui.StartPage("Nginx", "SSL 证书管理", "更多配置", "自动更新配置", "执行周期")
	})
	if err != nil {
		return err
	}
	s, err := ssl.AutoUpdateSchedule()
	if err != nil {
		return err
	}
	s.Day = day + 1
	return askScheduleTime(v, s, updateMenu)
}

func scheduleTimeLabel(schedule ssl.UpdateSchedule) string {
	label := schedule.String()
	if schedule.Zone != "" {
		label = strings.TrimSuffix(label, " · "+schedule.Zone)
	}
	return label
}

func schedulePlanLabel(schedule ssl.UpdateSchedule) string {
	zone := "跟随服务器时区"
	if schedule.Zone != "" {
		zone = "时区：" + schedule.Zone
	}
	return scheduleTimeLabel(schedule) + "（" + zone + "）"
}

type scheduleMenu string

const (
	renewalMenu scheduleMenu = "自动续签配置"
	updateMenu  scheduleMenu = "自动更新配置"
)

func askScheduleTime(v *ui.UI, s ssl.UpdateSchedule, menu scheduleMenu) error {
	fmt.Println()
	ui.MenuSection("执行时间 · " + s.ZoneLabel())
	for {
		value, err := v.AskRequired("请输入时间（HH:MM，例如 04:17，0/q 返回）：")
		if err != nil {
			return err
		}
		if ui.IsReturnChoice(value) {
			return ui.ErrReturnToMenu
		}
		when, err := time.Parse("15:04", value)
		if err != nil || len(value) != 5 {
			fmt.Println("请输入 00:00 到 23:59 之间的时间")
			continue
		}
		s.Hour, s.Minute = when.Hour(), when.Minute()
		return saveSchedule(v, s, menu)
	}
}

func pickScheduleZone(v *ui.UI, s ssl.UpdateSchedule, menu scheduleMenu) error {
	source := timezone.Source{Query: packagemanager.QueryOutput}
	zones, err := source.Available()
	if err != nil {
		return err
	}
	const local = "跟随服务器"
	current := source.Current()
	// timedatectl may omit a valid alias saved from the zoneinfo list.
	if s.Zone != "" && timezone.Supported(s.Zone) && !slices.Contains(zones, s.Zone) {
		zones = append([]string{s.Zone}, zones...)
	}
	zone, err := timezone.Pick(v, append([]string{local}, zones...), local, s.Zone, func(title string) {
		ui.StartPage("Nginx", "SSL 证书管理", "更多配置", string(menu), title)
		fmt.Println("服务器当前时间", current, time.Now().Format("2006-01-02 15:04 MST -07:00"))
		fmt.Println("仅修改当前任务的时区，保留原定钟点。输入 shang 模糊搜索，输入“跟随”恢复默认。")
	})
	if err != nil {
		return err
	}
	if zone == local {
		zone = ""
	}
	s.Zone = zone
	return saveSchedule(v, s, menu)
}

func saveSchedule(v *ui.UI, s ssl.UpdateSchedule, menu scheduleMenu) error {
	other, save := ssl.RenewalSchedule, ssl.SaveUpdateSchedule
	if menu == renewalMenu {
		other, save = ssl.AutoUpdateSchedule, ssl.SaveRenewalSchedule
		enabled, _, err := ssl.RenewalStatus()
		if err != nil {
			return err
		}
		if !enabled {
			fmt.Println(ui.WarningText("自动续签当前未开启。保存后申请证书也会保留关闭状态，请在续签计划中手动开启。"))
		}
	}
	if o, err := other(); err == nil && s.Zone == o.Zone && s.Hour == o.Hour && s.Minute == o.Minute {
		fmt.Println("续签与程序更新在同一时间执行，两个任务共用一把锁，可能跳过其中一个。")
	}
	label := s.String()
	if s.Zone == "" {
		label += " · " + s.ZoneLabel()
	}
	if err := common.Confirm(v, "保存"+string(menu)+"（"+label+"）并保留当前开关状态？"); err != nil {
		return err
	}
	if err := save(s); err != nil {
		return err
	}
	fmt.Println("已保存"+string(menu), label)
	return nil
}

func autoUpdateProxySettings(v *ui.UI) error {
	for !v.InputEnded() {
		p, readErr := ssl.ReadUpdateProxy()
		fallback := "允许直连重试"
		toggle := "禁止直连重试"
		blocked := ssl.FallbackBlocked()
		switch {
		case blocked:
			fallback = "已由 .no-direct-fallback 禁止"
		case p.Direct:
			fallback = "仅直连模式下不使用代理"
		case p.DisableFallback:
			fallback = "禁止直连重试"
			toggle = "允许直连重试"
		}
		groups := []common.MenuGroup{
			{Title: "连接方式", Items: []string{"跟随现有配置", "设置专用代理", "仅直连"}, Hints: []string{"使用环境变量或任务用户的 .bashrc", "单独设置 acme.sh 更新代理", "忽略代理环境变量"}},
		}
		if !blocked && !p.Direct && readErr == nil {
			groups = append(groups, common.MenuGroup{Title: "源码归档重试", Items: []string{toggle}, Hints: []string{"API 查询与下载分别处理，Git 不降级"}})
		}
		choice, err := common.PickGroupsPage(v, groups, func() {
			ui.StartPage("Nginx", "SSL 证书管理", "更多配置", "自动更新配置", "自动更新代理配置")
			ui.PrintInfoCard("程序更新连接", updateProxyField(), ui.CardField{Label: "源码归档", Value: fallback})
			fmt.Println()
		})
		if err != nil {
			return err
		}
		ui.RunAction(v, "保存自动更新代理失败", func() error {
			if readErr != nil {
				p = ssl.UpdateProxy{}
			}
			var question string
			switch choice {
			case 0:
				p.URL = ""
				p.Direct = false
				question = "清除专用地址并跟随现有代理配置？"
			case 1:
				value, err := configproxy.PromptURL(v.AskSecret, "请输入代理地址（输入隐藏，支持 http:// 或 https://，含端口，0/q 返回）：")
				if err != nil {
					return err
				}
				p.URL = value
				p.Direct = false
				question = "使用专用代理 " + configproxy.MaskProxyURL(value) + "？"
			case 2:
				p.URL = ""
				p.Direct = true
				question = "清除专用地址，更新时仅使用直连？"
			case 3:
				p.DisableFallback = !p.DisableFallback
				question = "源码归档模式下" + toggle + "？"
			}
			if err := common.Confirm(v, question); err != nil {
				return err
			}
			if err := ssl.SaveUpdateProxy(p); err != nil {
				return err
			}
			fmt.Println("自动更新代理已保存，下次更新时生效")
			return nil
		})
	}
	return ui.ErrReturnToMenu
}

func certificateProxyField() ui.CardField {
	field := ui.CardField{Label: "证书代理", Value: "已关闭"}
	address, err := ssl.CertificateProxy()
	if err != nil {
		field.Value = "读取失败"
		field.Detail = err.Error()
	} else if address != "" {
		field.Value = "已开启"
		field.Detail = configproxy.MaskProxyURL(address)
	}
	return field
}

func toggleCertificateProxy(v *ui.UI) error {
	address, err := ssl.CertificateProxy()
	if err != nil {
		return err
	}
	ui.StartPage("Nginx", "SSL 证书管理", "更多配置", "自动续签配置", "证书代理配置")
	ui.PrintInfoCard("证书代理", certificateProxyField(),
		ui.CardField{Label: "适用范围", Value: "证书申请、续签和 DNS API 验证"},
		ui.CardField{Label: "连接方式", Value: "代理失败时不自动直连，不改变程序更新设置"})
	if address != "" {
		if err := common.Confirm(v, "关闭证书代理并清除证书任务保存的地址？"); err != nil {
			return err
		}
		if err := ssl.SaveCertificateProxy(""); err != nil {
			return err
		}
		fmt.Println("证书代理已关闭")
		return nil
	}
	if suggested := ssl.SuggestedCertificateProxy(); suggested != "" {
		fmt.Println()
		ui.MenuSection("代理地址来源")
		ui.MenuOptionHint("1", "复用更新代理地址", configproxy.MaskProxyURL(suggested)+" · 独立保存")
		ui.MenuOptionHint("2", "输入其他代理地址", "仅用于证书申请与续签")
		ui.MenuExit("0/q", "返回")
		choice, err := ui.AskChoice(v, "请选择", "", map[string]string{"1": "reuse", "2": "custom"})
		if err != nil {
			return err
		}
		if choice == "reuse" {
			address = suggested
		}
	}
	if address == "" {
		address, err = configproxy.PromptURL(v.AskSecret, "请输入 HTTP/HTTPS 代理地址（含端口，输入隐藏，0/q 返回）：")
		if err != nil {
			return err
		}
	}
	if err := common.Confirm(v, "保存 "+configproxy.MaskProxyURL(address)+" 并为证书申请、自动续签和 DNS API 验证启用代理？"); err != nil {
		return err
	}
	if err := ssl.SaveCertificateProxy(address); err != nil {
		return err
	}
	fmt.Println("证书代理已开启，下次申请或续签时生效")
	return nil
}
