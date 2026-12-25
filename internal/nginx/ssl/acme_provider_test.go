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
