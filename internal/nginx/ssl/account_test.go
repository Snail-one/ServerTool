package ssl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultEmailReadWritePreserveAccountConf(t *testing.T) {
	previous := AcmeHome
	AcmeHome = t.TempDir()
	t.Cleanup(func() { AcmeHome = previous })

	email, err := DefaultEmail()
	if err != nil || email != "" {
		t.Fatalf("initial email = %q, %v", email, err)
	}
	if err := SetDefaultEmail("ops@example.org"); err != nil {
		t.Fatal(err)
	}
	if email, err = DefaultEmail(); err != nil || email != "ops@example.org" {
		t.Fatalf("email = %q, %v", email, err)
	}

	path := filepath.Join(StateDir(), "account.conf")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("account.conf permissions = %v, %v", info, err)
	}
	if err := os.WriteFile(path, []byte("SAVED_CF_Token='secret'\nACCOUNT_EMAIL='old@example.org'\nOTHER_KEY=1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := SetDefaultEmail("new@example.org"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "SAVED_CF_Token='secret'") || !strings.Contains(text, "OTHER_KEY=1") || !strings.Contains(text, "ACCOUNT_EMAIL='new@example.org'") || strings.Contains(text, "old@example.org") {
		t.Fatalf("account.conf not updated safely:\n%s", text)
	}
	if email, err = DefaultEmail(); err != nil || email != "new@example.org" {
		t.Fatalf("email = %q, %v", email, err)
	}

	if err := SetDefaultEmail(""); err != nil {
		t.Fatal(err)
	}
	if email, err = DefaultEmail(); err != nil || email != "" {
		t.Fatalf("cleared email = %q, %v", email, err)
	}
	data, _ = os.ReadFile(path)
	if strings.Contains(string(data), "ACCOUNT_EMAIL") || !strings.Contains(string(data), "SAVED_CF_Token='secret'") {
		t.Fatalf("clear did not preserve other keys:\n%s", data)
	}
	if err := SetDefaultEmail("not-an-email"); err == nil {
		t.Fatal("invalid email accepted")
	}
}

func TestHasRenewalRecord(t *testing.T) {
	original := AcmeHome
	AcmeHome = t.TempDir()
	t.Cleanup(func() { AcmeHome = original })
	dir := filepath.Join(StateDir(), "example.org_ecc")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "example.org.conf"), []byte("Le_Domain='example.org'\nLe_Alt='app.example.org,api.example.org'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"example.org": true, "api.example.org": true, "other.example.org": false} {
		if got, err := HasRenewalRecord(name); err != nil || got != want {
			t.Fatal(name, got, err)
		}
	}
}

func TestNextRenewalPrefersOwnECCSchedule(t *testing.T) {
	old := AcmeHome
	AcmeHome = t.TempDir()
	t.Cleanup(func() { AcmeHome = old })
	for _, record := range []struct{ dir, name, when string }{
		{"example.org", "example.org", "1900000000"},
		{"alt.org_ecc", "alt.org", "1800000000"},
		{"example.org_ecc", "example.org", "1700000000"},
	} {
		dir := filepath.Join(StateDir(), record.dir)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, record.name+".conf"), []byte("Le_Alt='example.org'\nLe_NextRenewTime='"+record.when+"'\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	next, ok, err := NextRenewalTime("example.org")
	if err != nil || !ok || next.Unix() != 1700000000 {
		t.Fatal(next, ok, err)
	}
}
