package status

import (
	"errors"
	"os"
	"strings"
	"testing"

	"snail_tool/internal/ui"
)

func TestGroupedReport(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	report := Report{Source: "/usr/sbin/sshd -T", Rows: []Row{
		{Name: "SSH 端口", Directive: "Port", Value: "22, 2222", Raw: "22, 2222"},
		{Name: "密码登录", Directive: "PasswordAuthentication", Value: "已开启", Raw: "yes", State: "风险"},
		{Name: "键盘交互认证", Directive: "KbdInteractiveAuthentication", Value: "已开启", Raw: "yes", State: "需确认"},
		{Name: "TCP 转发", Directive: "AllowTcpForwarding", Value: "未检测到", State: "未知"},
		{Name: "Root 登录", Directive: "PermitRootLogin", Value: "仅允许密钥登录", Raw: "prohibit-password", State: "安全"},
		{Name: "允许登录用户", Directive: "AllowUsers", Value: "未限制", State: "信息"},
	}}
	summary := formatReport(report, false)
	if strings.Contains(summary, "[信息]") || strings.Contains(summary, "PasswordAuthentication") || strings.Count(summary, "\n") != 10 {
		t.Fatal(summary)
	}
	rest := summary
	for _, part := range []string{"6 项", "[风险] 1", "[需确认] 1", "[未知] 1", "连接与认证", "22, 2222", "密码登录", "登录限制", "Root 登录", "未限制", "转发与环境", "TCP 转发"} {
		_, after, found := strings.Cut(rest, part)
		if !found {
			t.Fatalf("缺少 %s 或顺序错误\n%s", part, summary)
		}
		rest = after
	}
	details := formatReport(report, true)
	for _, part := range []string{"PasswordAuthentication", "prohibit-password", "AllowUsers", "未返回", "22, 2222"} {
		if !strings.Contains(details, part) {
			t.Fatalf("缺少 %s\n%s", part, details)
		}
	}
	if strings.Contains(details, "未限制") {
		t.Fatal("默认说明不应显示为原始值")
	}
}

func TestToggleReusesReportAndRefreshReloads(t *testing.T) {
	input, e := os.CreateTemp(t.TempDir(), "input")
	if e != nil {
		t.Fatal(e)
	}
	defer input.Close()
	if _, e = input.WriteString("r\nd\nr\nd\nq\nnext\n"); e != nil {
		t.Fatal(e)
	}
	if _, e = input.Seek(0, 0); e != nil {
		t.Fatal(e)
	}
	prev := os.Stdin
	os.Stdin = input
	view := ui.New()
	os.Stdin = prev
	loads := 0
	e = Run(view, func() (Report, error) {
		loads++
		if loads == 1 {
			return Report{}, errors.New("temporary failure")
		}
		return Report{Source: "sshd -T"}, nil
	})
	if !errors.Is(e, ui.ErrReturnToMenu) || loads != 3 {
		t.Fatal(e, loads)
	}
	if value, e := view.ReadLine(); e != nil || value != "next" {
		t.Fatal(value, e)
	}
}

func TestWhiteReportLabels(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	if err := os.Unsetenv("NO_COLOR"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TERM", "xterm")
	t.Setenv("CLICOLOR_FORCE", "1")
	report := Report{Rows: []Row{{Name: "SSH 端口", Directive: "Port", Value: "22", Raw: "22"}}}
	for details, label := range map[bool]string{false: "SSH 端口", true: "Port"} {
		if got := formatReport(report, details); !strings.Contains(got, "\x1b[97m"+label+"\x1b[0m") {
			t.Fatalf("字段名未使用白色：%q", got)
		}
	}
}
