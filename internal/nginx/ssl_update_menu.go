package nginx

import (
	"fmt"
	"strconv"
	"time"

	configproxy "snail_tool/internal/configuration/proxy"
	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	nginxsystem "snail_tool/internal/nginx/system"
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
		choice, err := ui.AskMenuChoice(v, "请选择", "", map[string]string{"1": "toggle", "2": "schedule", "3": "run", "4": "proxy"}, func() {
			ui.StartPage("Nginx", "SSL 证书管理", "更多配置", "自动更新配置")
			ui.PrintInfoCard("acme.sh 程序更新", sslAutoUpdateField(),
				ui.CardField{Label: "执行时间", Value: schedule.String(), Detail: "服务器本地时间"},
				updateProxyField(), sslCronField(cronAvailable()),
				ui.CardField{Label: "任务文件", Value: ssl.AcmeUpdateCronPath})
			fmt.Println()
			ui.MenuOptionHint("1", toggle, "仅影响 acme.sh 程序更新")
			ui.MenuOptionHint("2", "设置执行时间", "每天或每周指定时间执行")
			ui.MenuOptionHint("3", "立即检查并更新", "有新提交或本地文件变化时安装")
			ui.MenuOption("4", "自动更新代理配置")
			ui.MenuExit("0/q", "返回")
		})
		if err != nil {
			return err
		}
		switch choice {
		case "toggle":
			ui.RunAction(v, "切换自动更新失败", func() error { return toggleAcmeAutoUpdate(v) })
		case "schedule":
			ui.RunAction(v, "设置执行时间失败", func() error { return setUpdateSchedule(v) })
		case "run":
			ui.RunAction(v, "更新 acme.sh 失败", func() error {
				if err := common.Confirm(v, "立即检查并按需更新 acme.sh？"); err != nil {
					return err
				}
				return nginxsystem.UpdateAcme()
			})
		case "proxy":
			ui.RunAction(v, "设置更新代理失败", func() error { return autoUpdateProxySettings(v) })
		}
	}
	return ui.ErrReturnToMenu
}

func setUpdateSchedule(v *ui.UI) error {
	day, err := ui.AskChoice(v, "请选择执行周期（1 到 7 对应周一至周日，8 每天，0/q 返回）", "", map[string]string{"1": "1", "2": "2", "3": "3", "4": "4", "5": "5", "6": "6", "7": "7", "8": "8"})
	if err != nil {
		return err
	}
	d, _ := strconv.Atoi(day)
	for {
		value, err := v.AskRequired("请输入服务器本地时间（HH:MM，例如 04:17，0/q 返回）：")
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
		s := ssl.UpdateSchedule{Day: d, Hour: when.Hour(), Minute: when.Minute()}
		if s.Hour == 3 && s.Minute == 23 {
			fmt.Println("该时间与每日证书续签相同，两个任务共用一把锁，可能跳过其中一个。")
		}
		if err := common.Confirm(v, "将自动更新时间设为"+s.String()+"并保留当前开关状态？"); err != nil {
			return err
		}
		if err := ssl.SaveUpdateSchedule(s); err != nil {
			return err
		}
		fmt.Println("已保存自动更新时间", s)
		return nil
	}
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
		choices := map[string]string{"1": "inherit", "2": "custom", "3": "direct"}
		if !blocked && !p.Direct && readErr == nil {
			choices["4"] = "fallback"
		}
		choice, err := ui.AskMenuChoice(v, "请选择", "", choices, func() {
			ui.StartPage("Nginx", "SSL 证书管理", "更多配置", "自动更新代理配置")
			ui.PrintInfoCard("自动更新代理配置", updateProxyField(),
				ui.CardField{Label: "源码归档", Value: fallback, Detail: "使用代理时，API 查询和下载分别重试，Git 不自动降级"},
				ui.CardField{Label: "适用范围", Value: "定时更新与立即检查，不影响手动安装或证书续签"})
			fmt.Println()
			ui.MenuOptionHint("1", "跟随现有配置", "清除专用地址，使用任务环境或用户的 .bashrc")
			ui.MenuOptionHint("2", "设置专用代理", "仅用于 acme.sh 程序更新")
			ui.MenuOptionHint("3", "仅直连", "清除专用地址并忽略代理环境变量")
			if choices["4"] != "" {
				ui.MenuOptionHint("4", toggle, "仅影响源码归档模式")
			}
			ui.MenuExit("0/q", "返回")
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
			case "inherit":
				p.URL = ""
				p.Direct = false
				question = "清除专用地址并跟随现有代理配置？"
			case "custom":
				value, err := configproxy.PromptURL(v.AskSecret, "请输入代理地址（输入隐藏，支持 http:// 或 https://，含端口，0/q 返回）：")
				if err != nil {
					return err
				}
				p.URL = value
				p.Direct = false
				question = "使用专用代理 " + configproxy.MaskProxyURL(value) + "？"
			case "direct":
				p.URL = ""
				p.Direct = true
				question = "清除专用地址，更新时仅使用直连？"
			case "fallback":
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
	ui.StartPage("Nginx", "SSL 证书管理", "更多配置", "证书代理开关")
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
		ui.MenuOptionHint("1", "使用当前更新代理地址", configproxy.MaskProxyURL(suggested)+" · 独立保存，不跟随之后的修改")
		ui.MenuOption("2", "输入其他代理地址")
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
