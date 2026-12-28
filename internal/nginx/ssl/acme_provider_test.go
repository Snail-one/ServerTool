package ssl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveProvider(t *testing.T) {
	for _, tc := range []struct {
		input string
		name  string
		label string
	}{
		{"", "letsencrypt", "Let's Encrypt"},
		{"letsencrypt", "letsencrypt", "Let's Encrypt"},
		{"zerossl", "zerossl", "ZeroSSL"},
		{"google", "google", "Google Trust Services"},
		{"ssl.com", "sslcom", "SSL.com"},
		{"https://acme.example.org/directory", "https://acme.example.org/directory", "https://acme.example.org/directory"},
	} {
		provider, err := ResolveProvider(tc.input)
		if err != nil {
			t.Fatalf("ResolveProvider(%q): %v", tc.input, err)
		}
		if provider.Name != tc.name || provider.Label != tc.label {
			t.Fatalf("ResolveProvider(%q) = %+v", tc.input, provider)
		}
	}
	for _, bad := range []string{"unknown", "ftp://example.org/directory", "https://", "letsencrypt;rm -rf /"} {
		if _, err := ResolveProvider(bad); err == nil {
			t.Fatalf("ResolveProvider(%q) should fail", bad)
		}
	}
}

func TestIssueWithProviderPassesServer(t *testing.T) {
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
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$TRACE\"\ncase \"$*\" in\n  *--install-cert*) exit 1 ;;\nesac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(AcmeHome, "acme.sh"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TRACE", trace)
	err := IssueWithProvider("app.example.org", "http", "", "", "admin@example.org", "zerossl")
	if err == nil {
		t.Fatal("expected install failure from fake acme.sh")
	}
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{"--issue", "--server zerossl", "-d app.example.org", "--accountemail admin@example.org"} {
		if !strings.Contains(got, want) {
			t.Fatalf("acme.sh args missing %q: %q", want, got)
		}
	}
	if _, err := ResolveProvider("invalid-provider"); err == nil {
		t.Fatal("invalid provider accepted")
	}
	if err := IssueWithProvider("app.example.org", "http", "", "", "admin@example.org", "not-a-provider"); err == nil {
		t.Fatal("IssueWithProvider accepted invalid provider")
	}
}

func TestCertificateProxyWorkerEnvironment(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("fake worker runs without system account changes")
	}
	home := setupAcmeUpdateTest(t)
	t.Setenv("HTTP_PROXY", "http://ambient.invalid:9000")
	t.Setenv("https_proxy", "http://ambient.invalid:9000")
	t.Setenv("ALL_PROXY", "http://ambient.invalid:9000")
	t.Setenv("NO_PROXY", "*")
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("TRACE", trace)
	script := `#!/bin/sh
printf '%s|%s|%s|%s|%s|%s|%s\n' "$5" "$http_proxy" "$https_proxy" "$HTTP_PROXY" "$HTTPS_PROXY" "$ALL_PROXY" "$Ali_Key" >> "$TRACE"
`
	if err := os.WriteFile(filepath.Join(home, "acme.sh"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	update := UpdateProxy{URL: "http://update.example.org:7890", DisableFallback: true}
	if err := SaveUpdateProxy(update); err != nil {
		t.Fatal(err)
	}
	if err := RunAcme(nil, "--cron"); err != nil {
		t.Fatal(err)
	}
	const addr = "http://user:secret@proxy.example.org:3128"
	if err := SaveCertificateProxy(addr); err != nil {
		t.Fatal(err)
	}
	if err := IssueWithOptions(IssueOptions{Method: "dns", Domain: "*.example.org", Email: "admin@example.org", DNSProvider: "dns_ali", DNSValues: map[string]string{"Ali_Key": "test-key", "Ali_Secret": "test-secret"}}); err != nil {
		t.Fatal(err)
	}
	if err := SaveUpdateProxy(UpdateProxy{Direct: true}); err != nil {
		t.Fatal(err)
	}
	if err := RunAcme(nil, "--cron"); err != nil {
		t.Fatal(err)
	}
	if err := SaveCertificateProxy(""); err != nil {
		t.Fatal(err)
	}
	if err := RunAcme(nil, "--issue"); err != nil {
		t.Fatal(err)
	}
	if p, err := ReadUpdateProxy(); err != nil || !p.Direct {
		t.Fatal("certificate switch changed program settings", err)
	}
	want := "--cron||||||\n--issue" + strings.Repeat("|"+addr, 4) + "||test-key\n--install-cert||||||\n--cron" + strings.Repeat("|"+addr, 4) + "||\n--issue||||||\n"
	if got := string(mustReadFile(t, trace)); got != want {
		t.Fatalf("unexpected worker environment: %q", got)
	}
}
