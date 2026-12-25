package nginx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/ui"
)

func TestSSLInfoFieldsShowAcmeAndRenewalStatus(t *testing.T) {
	previousHome := ssl.AcmeHome
	ssl.AcmeHome = t.TempDir()
	t.Cleanup(func() { ssl.AcmeHome = previousHome })
	t.Setenv("PATH", t.TempDir())

	fields := sslInfoFields(nil, false, false, false)
	if len(fields) != 5 || fields[0].Label != "证书数量" || fields[0].Value != "0 张" {
		t.Fatalf("unexpected fields: %+v", fields)
	}
	if fields[1].Label != "acme.sh" || fields[1].Value != "未安装" || fields[1].Detail != "按 i 从官方仓库安装" {
		t.Fatalf("unexpected acme field: %+v", fields[1])
	}
	if fields[2].Label != "自动续签" || fields[2].Value != "未启用" {
		t.Fatalf("unexpected renewal field: %+v", fields[2])
	}
	if fields[3].Label != "cron" || fields[3].Value != "未安装" || fields[3].Detail != "按 c 安装 cron 自动续签依赖" {
		t.Fatalf("unexpected cron field: %+v", fields[3])
	}

	path := filepath.Join(ssl.AcmeHome, "acme.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	fields = sslInfoFields(nil, true, true, true)
	if fields[1].Value != "已安装" || fields[1].Detail == "" {
		t.Fatalf("unexpected installed acme field: %+v", fields[1])
	}
	if fields[2].Value != "已启用" {
		t.Fatalf("unexpected enabled renewal field: %+v", fields[2])
	}
	if fields[3].Value != "已安装" {
		t.Fatalf("unexpected installed cron field: %+v", fields[3])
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
	t.Setenv("PATH", t.TempDir())
	t.Setenv("TRACE", trace)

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
		if !strings.Contains(string(data), "--accountemail "+tc.want) {
			t.Fatalf("answer %q: acme.sh args missing email %q: %q", tc.emailAnswer, tc.want, data)
		}
	}
}
