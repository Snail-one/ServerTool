package nginx

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/ui"
)

func TestSSLInfoFieldsShowAcmeAndRenewalStatus(t *testing.T) {
	previousHome := ssl.AcmeHome
	ssl.AcmeHome = t.TempDir()
	previousCron, previousState := ssl.AcmeUpdateCronPath, ssl.AcmeUpdateStatePath
	ssl.AcmeUpdateCronPath = filepath.Join(t.TempDir(), "acme-update.cron")
	ssl.AcmeUpdateStatePath = filepath.Join(t.TempDir(), "acme-update.json")
	t.Cleanup(func() {
		ssl.AcmeHome = previousHome
		ssl.AcmeUpdateCronPath, ssl.AcmeUpdateStatePath = previousCron, previousState
	})
	t.Setenv("PATH", t.TempDir())

	fields := sslInfoFields(nil, false, false, false)
	if len(fields) != 6 || fields[0].Label != "证书数量" || fields[0].Value != "0 张" {
		t.Fatalf("unexpected fields: %+v", fields)
	}
	if fields[1].Label != "acme.sh" || fields[1].Value != "未安装" || fields[1].Detail != "按 m 进入更多配置安装" {
		t.Fatalf("unexpected acme field: %+v", fields[1])
	}
	if fields[2].Label != "自动更新" || fields[2].Value != "未开启" {
		t.Fatalf("unexpected auto update field: %+v", fields[2])
	}
	if fields[3].Label != "自动续签" || fields[3].Value != "未开启" {
		t.Fatalf("unexpected renewal field: %+v", fields[3])
	}
	if fields[4].Label != "cron" || fields[4].Value != "未安装" || fields[4].Detail != "按 m 进入更多配置安装" {
		t.Fatalf("unexpected cron field: %+v", fields[4])
	}

	path := filepath.Join(ssl.AcmeHome, "acme.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	fields = sslInfoFields(nil, true, true, true)
	if fields[1].Value != "已安装" || fields[1].Detail == "" {
		t.Fatalf("unexpected installed acme field: %+v", fields[1])
	}
	if fields[3].Value != "已开启" {
		t.Fatalf("unexpected enabled renewal field: %+v", fields[3])
	}
	if fields[4].Value != "已安装" {
		t.Fatalf("unexpected installed cron field: %+v", fields[4])
	}
}

func TestAutoUpdateFieldShowsLastResult(t *testing.T) {
	previousHome, previousCron, previousState := ssl.AcmeHome, ssl.AcmeUpdateCronPath, ssl.AcmeUpdateStatePath
	ssl.AcmeHome = t.TempDir()
	ssl.AcmeUpdateCronPath = filepath.Join(t.TempDir(), "acme-update.cron")
	ssl.AcmeUpdateStatePath = filepath.Join(t.TempDir(), "acme-update.json")
	t.Cleanup(func() {
		ssl.AcmeHome, ssl.AcmeUpdateCronPath, ssl.AcmeUpdateStatePath = previousHome, previousCron, previousState
	})
	if err := ssl.EnableAutoUpdate(); err == nil {
		t.Fatal("auto update enabled without acme.sh")
	}
	if err := ssl.WriteAutoUpdateState(ssl.AutoUpdateState{Time: "2026-12-27T04:17:00Z", Method: "git 仓库", Success: true, Version: "v3.2.0"}); err != nil {
		t.Fatal(err)
	}
	field := sslAutoUpdateField()
	if field.Value != "未开启" || !strings.Contains(field.Detail, "成功 · v3.2.0") || !strings.Contains(field.Detail, "git 仓库") {
		t.Fatalf("success field = %+v", field)
	}
	if last := autoUpdateLastField(); last.Value == "" || !strings.Contains(last.Detail, "成功 · v3.2.0") || !strings.Contains(last.Detail, "git 仓库") {
		t.Fatalf("last update field = %+v", last)
	}
	if err := ssl.WriteAutoUpdateState(ssl.AutoUpdateState{Success: true, Version: "3.2.0", Skipped: true, Commit: strings.Repeat("a", 40)}); err != nil {
		t.Fatal(err)
	}
	if field := sslAutoUpdateField(); !strings.Contains(field.Detail, "已是最新") || !strings.Contains(field.Detail, "aaaaaaaaaaaa") {
		t.Fatal(field)
	}
	if err := ssl.WriteAutoUpdateState(ssl.AutoUpdateState{Time: "2026-12-27T04:17:00Z", Method: "源码归档", Success: false, Error: "network down"}); err != nil {
		t.Fatal(err)
	}
	field = sslAutoUpdateField()
	if !strings.Contains(field.Detail, "失败：network down") {
		t.Fatalf("failure field = %+v", field)
	}
	if err := ssl.DisableAutoUpdate(); err != nil {
		t.Fatal(err)
	}
	field = sslAutoUpdateField()
	if field.Value != "已关闭" {
		t.Fatalf("disabled field = %+v", field)
	}
}

func TestCertificateRenewalLabel(t *testing.T) {
	previousHome := ssl.AcmeHome
	ssl.AcmeHome = t.TempDir()
	t.Cleanup(func() { ssl.AcmeHome = previousHome })
	imported := ssl.Certificate{Domain: "imported.example.org", Source: "imported"}
	if got := certificateRenewalLabel(imported, true); got != "" {
		t.Fatalf("imported renewal label = %q, want blank", got)
	}
	if got := certificateProviderLabel(imported); got != "未设置" {
		t.Fatalf("imported provider label = %q", got)
	}
	acmeCert := ssl.Certificate{Domain: "example.org", Source: "acme", Provider: "letsencrypt"}
	if got := certificateProviderLabel(acmeCert); got != "Let's Encrypt" {
		t.Fatalf("acme provider label = %q", got)
	}
	if got := certificateRenewalLabel(acmeCert, false); got != "" {
		t.Fatalf("disabled renewal label = %q, want blank", got)
	}
	if got := certificateRenewalLabel(acmeCert, true); got != "缺少续签记录" {
		t.Fatalf("missing record renewal label = %q", got)
	}
	failed := acmeCert
	failed.RenewFailed = true
	if got := certificateRenewalLabel(failed, true); got != "续签失败" {
		t.Fatalf("failed renewal label = %q", got)
	}
	dir := filepath.Join(ssl.StateDir(), "example.org_ecc")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "example.org.conf"), []byte("Le_Domain='example.org'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := certificateRenewalLabel(acmeCert, true); got != "续签时间缺失" {
		t.Fatalf("enabled renewal label = %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "example.org.conf"), []byte("Le_Domain='example.org'\nLe_NextRenewTime='1800000000'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	status, detail := certificateRenewalInfo(acmeCert, true)
	wantTime := time.Unix(1800000000, 0).Local().Format("2006-01-02 15:04")
	if status != "自动续签" || detail != wantTime {
		t.Fatalf("renewal info = %q, %q; want 自动续签, %q", status, detail, wantTime)
	}
}

func TestCurrentAcmeStatus(t *testing.T) {
	previousHome := ssl.AcmeHome
	ssl.AcmeHome = t.TempDir()
	t.Cleanup(func() { ssl.AcmeHome = previousHome })
	t.Setenv("PATH", t.TempDir())

	version, path := currentAcmeStatus()
	if version != "未安装" || path != "未安装" {
		t.Fatalf("missing acme status = %q, %q", version, path)
	}
	script := filepath.Join(ssl.AcmeHome, "acme.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nVER=3.1.9\n"), 0755); err != nil {
		t.Fatal(err)
	}
	version, path = currentAcmeStatus()
	if version != "v3.1.9" || path != script {
		t.Fatalf("installed acme status = %q, %q", version, path)
	}
}

func scriptedUI(t *testing.T, answers string) *ui.UI {
	t.Helper()
	path := filepath.Join(t.TempDir(), "answers")
	if err := os.WriteFile(path, []byte(answers), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	prev := os.Stdin
	os.Stdin = f
	t.Cleanup(func() { os.Stdin = prev })
	return ui.New()
}

func TestSSLMenuChoiceMatchesCertificateListAndShortcuts(t *testing.T) {
	for _, tc := range []struct {
		answers   string
		certCount int
		want      string
	}{
		{"1\n", 1, "1"},
		{"2\n", 2, "2"},
		{"a\n", 0, "a"},
		{"i\n", 0, "i"},
		{"m\n", 0, "m"},
		{"T\n", 0, "t"},
		{"3\na\n", 2, "a"},
	} {
		got, err := sslMenuChoice(scriptedUI(t, tc.answers), tc.certCount)
		if err != nil || got != tc.want {
			t.Fatalf("answers %q with %d certs -> %q, %v; want %q", tc.answers, tc.certCount, got, err, tc.want)
		}
	}
	for _, tc := range []struct {
		answers   string
		certCount int
	}{
		{"1\nq\n", 0},
		{"3\nq\n", 2},
		{"x\nq\n", 0},
		{"e\nq\n", 0},
		{"u\nq\n", 0},
		{"c\nq\n", 0},
	} {
		if _, err := sslMenuChoice(scriptedUI(t, tc.answers), tc.certCount); !errors.Is(err, ui.ErrReturnToMenu) {
			t.Fatalf("answers %q with %d certs -> %v; want return", tc.answers, tc.certCount, err)
		}
	}
}

func isolateSSLMenu(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	home, cron, update, state := ssl.AcmeHome, ssl.CronPath, ssl.AcmeUpdateCronPath, ssl.AcmeUpdateStatePath
	ssl.AcmeHome = dir
	ssl.CronPath = filepath.Join(dir, "renew.cron")
	ssl.AcmeUpdateCronPath = filepath.Join(dir, "update.cron")
	ssl.AcmeUpdateStatePath = filepath.Join(dir, "state.json")
	t.Cleanup(func() {
		ssl.AcmeHome, ssl.CronPath, ssl.AcmeUpdateCronPath, ssl.AcmeUpdateStatePath = home, cron, update, state
	})
}

func TestSSLMoreChoiceSupportsConfigShortcuts(t *testing.T) {
	isolateSSLMenu(t)
	for _, tc := range []struct {
		answers       string
		cronInstalled bool
		want          string
	}{
		{"1\n", false, "1"},
		{"2\n", false, "2"},
		{"3\n", false, "3"},
		{"4\n", true, "4"},
		{"6\n3\n", true, "3"},
		{"7\n4\n", false, "4"},
		{"5\n", false, "5"},
		{"5\n", true, "5"},
		{"x\n2\n", false, "2"},
	} {
		got, err := sslMoreChoice(scriptedUI(t, tc.answers), tc.cronInstalled)
		if err != nil || got != tc.want {
			t.Fatalf("answers %q cron=%v -> %q, %v; want %q", tc.answers, tc.cronInstalled, got, err, tc.want)
		}
	}
	for _, tc := range []struct {
		answers       string
		cronInstalled bool
	}{
		{"10\nq\n", true},
		{"q\n", false},
	} {
		if _, err := sslMoreChoice(scriptedUI(t, tc.answers), tc.cronInstalled); !errors.Is(err, ui.ErrReturnToMenu) {
			t.Fatalf("answers %q cron=%v -> %v; want return", tc.answers, tc.cronInstalled, err)
		}
	}
}

func TestPickIssueMethodReturnsToPreviousLayer(t *testing.T) {
	previousHome := ssl.AcmeHome
	ssl.AcmeHome = t.TempDir()
	t.Cleanup(func() { ssl.AcmeHome = previousHome })
	if err := os.WriteFile(filepath.Join(ssl.AcmeHome, "acme.sh"), []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}

	provider := ssl.Provider{Label: "Let's Encrypt"}
	if _, _, err := pickIssueMethod(scriptedUI(t, "0\n"), provider); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("method back error = %v; want return", err)
	}
	v := scriptedUI(t, "2\n0\n1\n")
	method, dnsProvider, err := pickIssueMethod(v, provider)
	if err != nil || method != 0 || dnsProvider.Script != "" {
		t.Fatalf("DNS provider back -> method=%d provider=%+v err=%v", method, dnsProvider, err)
	}
	if err := issueCertificate(scriptedUI(t, "1\n0\nq\n")); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("issue method back should return to provider then exit: %v", err)
	}
}

func TestPickCertificateProvider(t *testing.T) {
	for _, tc := range []struct {
		answers string
		name    string
		label   string
	}{
		{"1\n", "letsencrypt", "Let's Encrypt"},
		{"2\n", "zerossl", "ZeroSSL"},
		{"6\nhttps://acme.example.org/directory\n", "https://acme.example.org/directory", "https://acme.example.org/directory"},
	} {
		provider, err := pickCertificateProvider(scriptedUI(t, tc.answers))
		if err != nil {
			t.Fatalf("answers %q: %v", tc.answers, err)
		}
		if provider.Name != tc.name || provider.Label != tc.label {
			t.Fatalf("answers %q -> %+v", tc.answers, provider)
		}
	}
}

func TestPickDNSProvider(t *testing.T) {
	provider, err := pickDNSProvider(scriptedUI(t, "2\n"))
	if err != nil {
		t.Fatal(err)
	}
	if provider.Script != "dns_namesilo" || provider.Label != "NameSilo" || !strings.HasSuffix(provider.Docs, "#dns_namesilo") || !strings.HasPrefix(provider.Docs, ssl.DNSWikiURL) {
		t.Fatalf("unexpected DNS provider: %+v", provider)
	}
	provider, err = pickDNSProvider(scriptedUI(t, "3\n"))
	if err != nil || provider.Script != "dns_ali" {
		t.Fatalf("aliyun provider = %+v, %v", provider, err)
	}
	provider, err = pickDNSProvider(scriptedUI(t, "1\n"))
	if err != nil || provider.Script != "dns_cf" {
		t.Fatalf("cloudflare provider = %+v, %v", provider, err)
	}
}

func TestSetDefaultEmailMenu(t *testing.T) {
	previous := ssl.AcmeHome
	ssl.AcmeHome = t.TempDir()
	t.Cleanup(func() { ssl.AcmeHome = previous })
	if err := setDefaultEmail(scriptedUI(t, "ops@example.org\n")); err != nil {
		t.Fatal(err)
	}
	if got, err := ssl.DefaultEmail(); err != nil || got != "ops@example.org" {
		t.Fatalf("default email = %q, %v", got, err)
	}
	if err := setDefaultEmail(scriptedUI(t, "-\n")); err != nil {
		t.Fatal(err)
	}
	if got, err := ssl.DefaultEmail(); err != nil || got != "" {
		t.Fatalf("cleared default email = %q, %v", got, err)
	}
}

func TestIssueCertificateUsesDefaultEmailUnlessOverridden(t *testing.T) {
	oldUpdateState := ssl.AcmeUpdateStatePath
	ssl.AcmeUpdateStatePath = filepath.Join(t.TempDir(), "acme-update.json")
	t.Cleanup(func() { ssl.AcmeUpdateStatePath = oldUpdateState })
	previousHome, previousRoot, previousWebroot, previousCron := ssl.AcmeHome, ssl.Root, ssl.AcmeWebroot, ssl.CronPath
	ssl.AcmeHome = t.TempDir()
	ssl.Root = filepath.Join(t.TempDir(), "certs")
	ssl.AcmeWebroot = t.TempDir()
	ssl.CronPath = filepath.Join(t.TempDir(), "cron")
	t.Cleanup(func() {
		ssl.AcmeHome, ssl.Root, ssl.AcmeWebroot, ssl.CronPath = previousHome, previousRoot, previousWebroot, previousCron
	})
	if err := ssl.SetDefaultEmail("default@example.org"); err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(t.TempDir(), "trace")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$TRACE\"\ncase \"$*\" in\n  *--install-cert*) exit 1 ;;\nesac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(ssl.AcmeHome, "acme.sh"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("TRACE", trace)
	root := t.TempDir()
	httpDir := filepath.Join(root, "snailtool", "http")
	if err := os.MkdirAll(httpDir, 0755); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{
		filepath.Join(bin, "nginx"):            "#!/bin/sh\necho --conf-path=" + root + "/nginx.conf\n",
		filepath.Join(bin, "systemctl"):        "#!/bin/sh\nexit 0\n",
		filepath.Join(root, "nginx.conf"):      "http {\n# BEGIN ServerTool nginx http\ninclude " + httpDir + "/*.conf;\n# END ServerTool nginx http\n}\n",
		filepath.Join(httpDir, "example.conf"): "server { listen 80; server_name app.example.org; location ^~ /.well-known/acme-challenge/ {root " + ssl.AcmeWebroot + ";} }",
	} {
		if err := os.WriteFile(path, []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		emailAnswer string
		want        string
	}{
		{"\n", "default@example.org"},
		{"manual@example.org\n", "manual@example.org"},
	} {
		_ = os.Remove(trace)
		answers := "1\n1\napp.example.org\n" + tc.emailAnswer + "y\n"
		if err := issueCertificate(scriptedUI(t, answers)); err == nil {
			t.Fatal("expected install-cert failure from fake acme.sh")
		}
		data, err := os.ReadFile(trace)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "--webroot "+ssl.AcmeWebroot) || !strings.Contains(string(data), "--accountemail "+tc.want) {
			t.Fatalf("answer %q: acme.sh args missing email %q: %q", tc.emailAnswer, tc.want, data)
		}
	}
}

func TestWildcardUsesDNSWithoutNginx(t *testing.T) {
	oldUpdateState := ssl.AcmeUpdateStatePath
	ssl.AcmeUpdateStatePath = filepath.Join(t.TempDir(), "acme-update.json")
	t.Cleanup(func() { ssl.AcmeUpdateStatePath = oldUpdateState })
	home, root, cron := ssl.AcmeHome, ssl.Root, ssl.CronPath
	ssl.AcmeHome = t.TempDir()
	ssl.Root = t.TempDir()
	ssl.CronPath = filepath.Join(t.TempDir(), "cron")
	t.Cleanup(func() { ssl.AcmeHome, ssl.Root, ssl.CronPath = home, root, cron })
	t.Setenv("PATH", t.TempDir())
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("TRACE", trace)
	if err := os.WriteFile(filepath.Join(ssl.AcmeHome, "acme.sh"), []byte("#!/bin/sh\necho \"$*\" >> \"$TRACE\"\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := issueCertificate(scriptedUI(t, "1\n1\napp.example.org\nme@example.org\ny\n")); err == nil || !strings.Contains(err.Error(), "未找到") {
		t.Fatal(err)
	}
	if _, err := os.Stat(trace); !os.IsNotExist(err) {
		t.Fatal("issued before HTTP-01 validation was ready")
	}
	answers := "1\n2\n1\n*.example.org\n" + strings.Repeat("a", 32) + "\nsample-token\nme@example.org\ny\n"
	if err := issueCertificate(scriptedUI(t, answers)); err == nil {
		t.Fatal("expected fake acme failure")
	}
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	if text := string(data); !strings.Contains(text, "-d *.example.org") || !strings.Contains(text, "-d example.org") || !strings.Contains(text, "--dns dns_cf") || strings.Contains(text, "--webroot") {
		t.Fatal(text)
	}
}

func TestAutoUpdateMenus(t *testing.T) {
	oldHome, oldPath, oldState := ssl.AcmeHome, ssl.AcmeUpdateCronPath, ssl.AcmeUpdateStatePath
	ssl.AcmeHome = t.TempDir()
	ssl.AcmeUpdateCronPath = filepath.Join(t.TempDir(), "cron")
	ssl.AcmeUpdateStatePath = filepath.Join(t.TempDir(), "state")
	t.Cleanup(func() { ssl.AcmeHome, ssl.AcmeUpdateCronPath, ssl.AcmeUpdateStatePath = oldHome, oldPath, oldState })
	if err := autoUpdateSettings(scriptedUI(t, "2\n8\n25:00\n02:30\ny\n\nq\n")); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	if got, err := ssl.AutoUpdateSchedule(); err != nil || got.String() != "每天 02:30" {
		t.Fatal(got, err)
	}
	if enabled, _, err := ssl.AutoUpdateStatus(); err != nil || enabled {
		t.Fatal("scheduling enabled inactive job")
	}
	if err := sslMoreSettings(scriptedUI(t, "4\n4\n2\nhttp://admin:secret@localhost:1234\ny\n\n4\ny\n\nq\nq\nq\n")); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	if p, err := ssl.ReadUpdateProxy(); err != nil || !p.DisableFallback || p.URL == "" {
		t.Fatal("dedicated proxy settings missing", err)
	}
	if field := updateProxyField(); field.Value != "专用代理" || strings.Contains(field.Detail, "secret") {
		t.Fatal("incorrect proxy display")
	}
	if err := autoUpdateProxySettings(scriptedUI(t, "3\ny\n\nq\n")); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	if p, err := ssl.ReadUpdateProxy(); err != nil || !p.Direct || p.URL != "" {
		t.Fatal("direct selection failed", err)
	}
	if err := autoUpdateProxySettings(scriptedUI(t, "1\ny\n\nq\n")); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	if field := updateProxyField(); field.Value != "跟随现有配置" {
		t.Fatal(field.Value)
	}
}

func TestCertificateProxySwitch(t *testing.T) {
	isolateSSLMenu(t)
	update := ssl.UpdateProxy{URL: "http://admin:secret@localhost:7890"}
	if err := ssl.SaveUpdateProxy(update); err != nil {
		t.Fatal(err)
	}
	if field := certificateProxyField(); field.Value != "已关闭" {
		t.Fatal(field.Value)
	}
	if err := sslMoreSettings(scriptedUI(t, "3\n4\n1\ny\n\nq\nq\n")); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	if addr, err := ssl.CertificateProxy(); err != nil || addr != update.URL {
		t.Fatal("did not reuse proxy", err)
	}
	if field := certificateProxyField(); field.Value != "已开启" || strings.Contains(field.Detail, "secret") {
		t.Fatal("expected masked proxy")
	}
	if err := toggleCertificateProxy(scriptedUI(t, "y\n")); err != nil {
		t.Fatal(err)
	}
	if addr, err := ssl.CertificateProxy(); err != nil || addr != "" {
		t.Fatal("proxy still active", err)
	}
	if err := toggleCertificateProxy(scriptedUI(t, "2\nlocalhost:8888\ny\n")); err != nil {
		t.Fatal(err)
	}
	if addr, err := ssl.CertificateProxy(); err != nil || addr != "http://localhost:8888" {
		t.Fatal("custom proxy not active", err)
	}
	if got, err := ssl.ReadUpdateProxy(); err != nil || got != update {
		t.Fatal("changed acme.sh update settings", err)
	}
}

func TestSSLMenuGroupingAndReturn(t *testing.T) {
	isolateSSLMenu(t)
	for _, tc := range []struct {
		name   string
		run    func(*ui.UI) error
		labels []string
	}{
		{"installed", func(v *ui.UI) error { _, err := sslMoreChoice(v, true); return err }, []string{"程序与账户", "1   安装 acme.sh", "2   默认账户邮箱", "定时任务", "3   自动续签配置", "4   自动更新配置", "5   查看定时任务"}},
		{"missing", func(v *ui.UI) error { _, err := sslMoreChoice(v, false); return err }, []string{"定时任务", "5   安装 cron"}},
		{"diagnostics", certificateDiagnostics, []string{"测试证书", "1   生成本地测试证书", "2   模拟证书申请", "3   模拟证书即将过期", "续签与部署", "4   模拟证书续签成功", "5   模拟证书续签失败", "6   测试证书部署与重载", "网络与维护", "7   测试代理连通性", "8   清理测试数据", "9   查看测试记录"}},
		{"renewals", autoRenewalSettings, []string{"续签计划", "1   开启自动续签", "2   设置检查时间", "3   选择时区", "网络设置", "4   证书代理配置", "手动操作", "5   立即检查续签", "6   续签检查记录"}},
		{"updates", autoUpdateSettings, []string{"更新计划", "1   开启自动更新", "2   设置执行时间", "3   选择时区", "网络设置", "4   自动更新代理配置", "手动操作", "5   立即检查并更新"}},
		{"proxy", autoUpdateProxySettings, []string{"连接方式", "1   跟随现有配置", "2   设置专用代理", "3   仅直连", "源码归档重试", "4   禁止直连重试"}},
		{"schedule", setUpdateSchedule, []string{"每周执行", "1   周一", "7   周日", "每天执行", "8   每天"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := os.CreateTemp(t.TempDir(), "menu")
			if err != nil {
				t.Fatal(err)
			}
			old := os.Stdout
			os.Stdout = out
			defer func() { os.Stdout = old; out.Close() }()
			if err := tc.run(scriptedUI(t, "q\n")); !errors.Is(err, ui.ErrReturnToMenu) {
				t.Fatal(err)
			}
			data, err := os.ReadFile(out.Name())
			if err != nil {
				t.Fatal(err)
			}
			remaining := string(data)
			for _, label := range append(tc.labels, "0/q 返回") {
				_, rest, ok := strings.Cut(remaining, label)
				if !ok {
					t.Fatalf("missing or misplaced %q in menu: %s", label, data)
				}
				remaining = rest
			}
		})
	}
}

func TestCertificateScheduleZones(t *testing.T) {
	isolateSSLMenu(t)
	if _, err := os.Stat("/usr/share/zoneinfo/Asia/Shanghai"); err != nil {
		t.Skip("tzdata unavailable")
	}
	answers := "3\n3\nAsIa shangai\n\ny\n\n2\n24:10\n05:45\ny\n\nq\n4\n3\nUTC\n\ny\n\nq\nq\n"
	if err := sslMoreSettings(scriptedUI(t, answers)); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	if got := renewalTime(); got != "每天 05:45 · Asia/Shanghai" {
		t.Fatal(got)
	}
	if got, err := ssl.AutoUpdateSchedule(); err != nil || got.String() != "每周日 04:17 · UTC" {
		t.Fatal(got, err)
	}
	if on, _, err := ssl.RenewalStatus(); on || err != nil {
		t.Fatal(on, err)
	}
	if err := autoRenewalSettings(scriptedUI(t, "3\n跟随\n\ny\n\nq\n")); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	if got := renewalTime(); got != "每天 05:45" {
		t.Fatal(got)
	}
}

func TestAutoUpdateLastFieldWithoutRecord(t *testing.T) {
	previousState := ssl.AcmeUpdateStatePath
	ssl.AcmeUpdateStatePath = filepath.Join(t.TempDir(), "state.json")
	t.Cleanup(func() { ssl.AcmeUpdateStatePath = previousState })
	if field := autoUpdateLastField(); field.Value != "暂无记录" || field.Detail != "" {
		t.Fatalf("last update field = %+v", field)
	}
}

func TestScheduleTimeLabelOmitsSeparateZone(t *testing.T) {
	schedule := ssl.UpdateSchedule{Day: 7, Hour: 4, Minute: 17, Zone: "UTC"}
	if got := scheduleTimeLabel(schedule); got != "每周日 04:17" {
		t.Fatalf("scheduleTimeLabel = %q", got)
	}
	if schedule.String() != "每周日 04:17 · UTC" {
		t.Fatalf("schedule.String = %q", schedule.String())
	}
}

func TestAutoUpdateCardShowsScheduleAndLastUpdate(t *testing.T) {
	isolateSSLMenu(t)
	if err := ssl.WriteAutoUpdateState(ssl.AutoUpdateState{Time: "2026-12-27T04:17:00Z", Method: "git 仓库", Success: true, Version: "v3.2.0"}); err != nil {
		t.Fatal(err)
	}
	out, err := os.CreateTemp(t.TempDir(), "menu")
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = out
	defer func() { os.Stdout = old; out.Close() }()
	if err := autoUpdateSettings(scriptedUI(t, "q\n")); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"更新计划：每周日 04:17（跟随服务器时区）",
		"上次更新：",
		"成功 · v3.2.0",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in card:\n%s", want, text)
		}
	}
}

func TestAutoRenewalCardShowsScheduleAndLastCheck(t *testing.T) {
	isolateSSLMenu(t)
	previousRoot := ssl.Root
	ssl.Root = t.TempDir()
	t.Cleanup(func() { ssl.Root = previousRoot })
	if err := ssl.LogRenewal(nil); err != nil {
		t.Fatal(err)
	}
	out, err := os.CreateTemp(t.TempDir(), "menu")
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = out
	defer func() { os.Stdout = old; out.Close() }()
	if err := autoRenewalSettings(scriptedUI(t, "q\n")); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"续签计划：每天 03:23（跟随服务器时区）",
		"上次检查：",
		"成功",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in card:\n%s", want, text)
		}
	}
}

func TestSSLMoreChoiceShowsStatusCard(t *testing.T) {
	isolateSSLMenu(t)
	previousRoot := ssl.Root
	ssl.Root = t.TempDir()
	t.Cleanup(func() { ssl.Root = previousRoot })
	out, err := os.CreateTemp(t.TempDir(), "menu")
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = out
	defer func() { os.Stdout = old; out.Close() }()
	if _, err := sslMoreChoice(scriptedUI(t, "q\n"), true); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"证书与任务状态",
		"默认账户邮箱：",
		"自动续签：",
		"续签计划：每天 03:23（跟随服务器时区）",
		"证书代理：已关闭",
		"自动更新：",
		"更新计划：每周日 04:17（跟随服务器时区）",
		"自动更新代理：跟随现有配置",
		"cron：已安装",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in status card:\n%s", want, text)
		}
	}
}
