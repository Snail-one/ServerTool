package ssl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDNSProvidersAndDocsURL(t *testing.T) {
	providers := DNSProviders()
	if len(providers) != 5 {
		t.Fatalf("expected 5 DNS providers, got %d", len(providers))
	}
	seen := map[string]bool{}
	for _, provider := range providers {
		if provider.Script == "" || provider.Label == "" || len(provider.Fields) == 0 {
			t.Fatalf("incomplete provider: %+v", provider)
		}
		if !strings.HasPrefix(provider.Docs, DNSWikiURL+"#") {
			t.Fatalf("provider %s docs = %q", provider.Script, provider.Docs)
		}
		seen[provider.Script] = true
	}
	for _, script := range []string{"dns_cf", "dns_namesilo", "dns_ali", "dns_dp", "dns_aws"} {
		if !seen[script] {
			t.Fatalf("missing provider %s", script)
		}
	}
	for _, removed := range []string{"dns_gd", "dns_dgon", "dns_namecheap"} {
		if seen[removed] {
			t.Fatalf("removed provider still present: %s", removed)
		}
	}
	namesilo, err := ResolveDNSProvider("dns_namesilo")
	if err != nil || namesilo.DNSSleep != 900 || len(namesilo.Fields) != 1 || namesilo.Fields[0].Env != "Namesilo_Key" || !namesilo.Fields[0].Secret {
		t.Fatalf("NameSilo provider = %+v, %v", namesilo, err)
	}
	if provider, err := ResolveDNSProvider(""); err != nil || provider.Script != "dns_cf" {
		t.Fatalf("default provider = %+v, %v", provider, err)
	}
	if provider, err := ResolveDNSProvider("cloudflare"); err != nil || provider.Script != "dns_cf" {
		t.Fatalf("cloudflare alias = %+v, %v", provider, err)
	}
	if _, err := ResolveDNSProvider("dns_missing"); err == nil {
		t.Fatal("unknown DNS provider accepted")
	}
	if got := DNSDocsURL("dns_ali"); got != DNSWikiURL+"#dns_ali" {
		t.Fatalf("DNSDocsURL = %q", got)
	}
	if env, err := namesilo.Env(map[string]string{"Namesilo_Key": "namesilo_key"}); err != nil || strings.Join(env, " ") != "Namesilo_Key=namesilo_key" {
		t.Fatalf("NameSilo env = %v, %v", env, err)
	}
}

func TestDNSProviderEnvValidation(t *testing.T) {
	cf, _ := ResolveDNSProvider("dns_cf")
	if _, err := cf.Env(map[string]string{"CF_Token": "token"}); err == nil {
		t.Fatal("missing Cloudflare Zone ID accepted")
	}
	if _, err := cf.Env(map[string]string{"CF_Zone_ID": "short", "CF_Token": "token"}); err == nil {
		t.Fatal("invalid Cloudflare Zone ID accepted")
	}
	env, err := cf.Env(map[string]string{
		"CF_Zone_ID": "0123456789abcdef0123456789abcdef",
		"CF_Token":   "token_123",
	})
	if err != nil || !strings.Contains(strings.Join(env, " "), "CF_Token=token_123") {
		t.Fatalf("cloudflare env = %v, %v", env, err)
	}
	ali, _ := ResolveDNSProvider("dns_ali")
	if _, err := ali.Env(map[string]string{"Ali_Key": "key"}); err == nil {
		t.Fatal("missing Aliyun secret accepted")
	}
	if env, err := ali.Env(map[string]string{"Ali_Key": "key", "Ali_Secret": "secret"}); err != nil || len(env) != 2 {
		t.Fatalf("aliyun env = %v, %v", env, err)
	}
	aws, _ := ResolveDNSProvider("dns_aws")
	if env, err := aws.Env(map[string]string{}); err != nil || len(env) != 0 {
		t.Fatalf("optional AWS role env = %v, %v", env, err)
	}
}

func TestIssueWithOptionsDNSProvider(t *testing.T) {
	oldUpdateState := AcmeUpdateStatePath
	AcmeUpdateStatePath = filepath.Join(t.TempDir(), "acme-update.json")
	t.Cleanup(func() { AcmeUpdateStatePath = oldUpdateState })
	t.Setenv("PATH", t.TempDir())
	previousHome, previousCron, previousRoot, previousWebroot := AcmeHome, CronPath, Root, AcmeWebroot
	AcmeHome = t.TempDir()
	CronPath = filepath.Join(t.TempDir(), "cron")
	Root = filepath.Join(t.TempDir(), "certs")
	AcmeWebroot = t.TempDir()
	t.Cleanup(func() {
		AcmeHome, CronPath, Root, AcmeWebroot = previousHome, previousCron, previousRoot, previousWebroot
	})

	trace := filepath.Join(t.TempDir(), "trace")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$TRACE\"\nprintf 'Ali_Key=%s\\nAli_Secret=%s\\n' \"$Ali_Key\" \"$Ali_Secret\" >> \"$TRACE\"\ncase \"$*\" in\n  *--install-cert*) exit 1 ;;\nesac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(AcmeHome, "acme.sh"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TRACE", trace)
	err := IssueWithOptions(IssueOptions{
		Domain:      "*.example.org",
		Method:      "dns",
		Email:       "admin@example.org",
		Provider:    "zerossl",
		DNSProvider: "dns_ali",
		DNSValues: map[string]string{
			"Ali_Key":    "ali-key",
			"Ali_Secret": "ali-secret",
		},
	})
	if err == nil {
		t.Fatal("expected install failure from fake acme.sh")
	}
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{
		"--server zerossl",
		"--dns dns_ali",
		"-d *.example.org",
		"-d example.org",
		"Ali_Key=ali-key",
		"Ali_Secret=ali-secret",
		"--accountemail admin@example.org",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("acme.sh args/env missing %q:\n%s", want, got)
		}
	}

	_ = os.Remove(trace)
	err = IssueWithOptions(IssueOptions{
		Domain:      "app.example.org",
		Method:      "dns",
		Email:       "admin@example.org",
		Provider:    "letsencrypt",
		DNSProvider: "dns_namesilo",
		DNSValues:   map[string]string{"Namesilo_Key": "namesilo-key"},
	})
	if err == nil {
		t.Fatal("expected install failure from fake acme.sh")
	}
	data, err = os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	got = string(data)
	for _, want := range []string{"--dns dns_namesilo", "--dnssleep 900"} {
		if !strings.Contains(got, want) {
			t.Fatalf("NameSilo args missing %q:\n%s", want, got)
		}
	}
}
