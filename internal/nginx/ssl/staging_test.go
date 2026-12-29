package ssl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStagingWorker(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("do not create a system worker in tests")
	}
	home, root, settings := AcmeHome, AcmeWebroot, AcmeUpdateStatePath
	defer func() { AcmeHome, AcmeWebroot, AcmeUpdateStatePath = home, root, settings }()
	AcmeHome = t.TempDir()
	AcmeWebroot = filepath.Join(t.TempDir(), "web")
	AcmeUpdateStatePath = filepath.Join(t.TempDir(), "settings")
	cert, key := testCertificate(t, "app.example.org")
	for name, data := range map[string][]byte{"cert": cert, "key": key, "acme.sh": []byte(`#!/bin/sh
set -eu
test "$HOME" = "$PWD"
echo "$*" >> calls
case " $* " in
 *" --install-cert "*) cp ../cert test.cer; cp ../key test.key ;;
 *" --dns dns_cf "*) test "$CF_Token" = "token_123" ;;
esac
`)} {
		if err := os.WriteFile(filepath.Join(AcmeHome, name), data, 0700); err != nil {
			t.Fatal(err)
		}
	}
	o := IssueOptions{Domain: "app.example.org", Email: "ops@example.org", Method: "http", Provider: "zerossl"}
	for slot := 1; slot <= 2; slot++ {
		want := "--webroot " + AcmeWebroot
		if slot == 2 {
			o.Method = "dns"
			o.DNSProvider = "dns_cf"
			o.DNSValues = map[string]string{"CF_Zone_ID": "0123456789abcdef0123456789abcdef", "CF_Token": "token_123"}
			want = "--dns dns_cf"
		}
		for _, renew := range []bool{false, true} {
			if _, _, err := StagingPair(o, slot, renew); err != nil {
				t.Fatal(err)
			}
		}
		dir := stagingDir(slot)
		data, err := os.ReadFile(filepath.Join(dir, "calls"))
		if err != nil {
			t.Fatal(err)
		}
		calls := strings.Split(strings.TrimSpace(string(data)), "\n")
		if len(calls) != 4 || !strings.Contains(calls[0], want) || !strings.Contains(calls[2], "--renew -d app.example.org --ecc --force") {
			t.Fatal(calls)
		}
		for _, call := range calls {
			if !strings.Contains(call, "--config-home "+dir+" --cert-home "+dir) || strings.Count(call, "--server "+CertificateProbeURL) != 1 || strings.Contains(call, "token_123") || strings.Contains(call, StateDir()) {
				t.Fatal(call)
			}
		}
		if err := ClearStaging(slot); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(StateDir()); !os.IsNotExist(err) {
		t.Fatal("production state touched")
	}
}
