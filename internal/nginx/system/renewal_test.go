package system

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"snail_tool/internal/nginx/ssl"
)

func stagedTestPair(t *testing.T, name string) ([]byte, []byte) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, k.Public(), k)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	private := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: key})
	if e := os.MkdirAll(ssl.StateDir(), 0700); e != nil {
		t.Fatal(e)
	}
	for ext, data := range map[string][]byte{".cer": cert, ".key": private} {
		if e := os.WriteFile(filepath.Join(ssl.StateDir(), "deploy-"+ssl.SafeName(name)+ext), data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	return cert, private
}

func TestRenewalRoundDedupRetry(t *testing.T) {
	m := fixture(t)
	bin := fakeActions(t)
	certs := []ssl.Certificate{{Domain: "example.org", Source: "acme"}, {Domain: "*.example.net", Source: "acme"}}
	for _, c := range certs {
		stagedTestPair(t, c.Domain)
		if err := m.writeActions(c.Domain, []certAction{{"restart", "app.service"}, {"docker-nginx", "broken"}}); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := m.deployRound(certs); err == nil {
			t.Fatal("failed reload not reported")
		}
	}
	if err := os.WriteFile(bin+"/docker", []byte(`#!/bin/sh
if [ "$1" = top ]; then
 if [ -f "$TRACE.reloaded" ]; then echo "102 1 nginx: worker process"; else echo "101 1 nginx: worker process"; fi
 exit 0
fi
echo docker "$@" >> "$TRACE"
if [ "$4" = "-s" ]; then : > "$TRACE.reloaded"; fi
`), 0700); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := m.deployRound(certs); err != nil {
			t.Fatal(err)
		}
	}
	trace, err := os.ReadFile(bin + "/trace")
	if err != nil || strings.Count(string(trace), "restart app.service") != 1 || strings.Count(string(trace), "nginx -t") != 3 || strings.Count(string(trace), "nginx -s reload") != 1 {
		t.Fatalf("trace %s: %v", trace, err)
	}
	for _, c := range certs {
		if _, err := os.Stat(pendingPath(c.Domain)); !os.IsNotExist(err) {
			t.Fatal("stale pending", err)
		}
	}
}

func TestPublishAndRejectInvalidWorkerOutput(t *testing.T) {
	m := fixture(t)
	fakeActions(t)
	c := ssl.Certificate{Domain: "app.example.org", Source: "acme"}
	d := deployment{m.root() + "/external/chain.pem", m.root() + "/external/key.pem"}
	cert, key := stagedTestPair(t, c.Domain)
	if _, err := m.publish(c, cert, key, d, true); err != nil {
		t.Fatal(err)
	}
	if err := m.deployRound([]ssl.Certificate{c}); err != nil {
		t.Fatal(err)
	}
	_, _ = stagedTestPair(t, c.Domain)
	path := filepath.Join(ssl.StateDir(), "deploy-"+c.Domain+".key")
	if err := os.WriteFile(path, key, 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.deployRound([]ssl.Certificate{c}); err == nil {
		t.Fatal("wrong key accepted")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(d.Key, path); err != nil {
		t.Fatal(err)
	}
	if err := m.deployRound([]ssl.Certificate{c}); err == nil {
		t.Fatal("worker symlink accepted")
	}
	for _, path := range []string{d.Cert, ssl.CertPath(c.Domain)} {
		b, err := os.ReadFile(path)
		if err != nil || string(b) != string(cert) {
			t.Fatal("damaged original pair", err)
		}
	}
}

func TestRenewalBatchErrorIsNotAttributedToEveryDomain(t *testing.T) {
	fixture(t)
	name := "example.org"
	chain, key := stagedTestPair(t, name)
	cert, err := ssl.Save(name, chain, key, "acme")
	if err != nil {
		t.Fatal(err)
	}
	digest, err := leafFingerprint(cert.Cert)
	if err != nil {
		t.Fatal(err)
	}
	before := map[string]string{name: digest}
	batch := errors.New("acme.sh failed")
	for _, tc := range []struct {
		cron   error
		deploy map[string]error
		want   int
	}{
		{batch, nil, 0},
		{nil, map[string]error{name: errors.New("reload failed")}, 1},
		{batch, nil, 1},
		{nil, nil, 0},
	} {
		if err := recordRenewalOutcome([]ssl.Certificate{cert}, before, tc.cron, tc.deploy); err != nil {
			t.Fatal(err)
		}
		list, err := ssl.List()
		if err != nil || len(list) != 1 {
			t.Fatal(list, err)
		}
		cert = list[0]
		if cert.Failures != tc.want || cert.RenewFailed != (tc.want > 0) || cert.RenewedAt != 0 || cert.CheckedAt == 0 || (cert.LastError != "") != (tc.want > 0) {
			t.Fatalf("%+v", cert)
		}
	}
}

func TestAutomaticReloadOnlyEnabledReference(t *testing.T) {
	m := fixture(t)
	fakeActions(t)
	name := "app.example.org"
	if err := os.WriteFile(m.main, []byte("http {"+m.block("http")+"}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(m.dir("http"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, prefix string
		want         bool
	}{{"off.conf.off", "", false}, {"comment.conf", "# ", false}, {"on.conf", "", true}} {
		if err := os.WriteFile(filepath.Join(m.dir("http"), tc.path), []byte(tc.prefix+"server {ssl_certificate "+ssl.CertPath(name)+";}"), 0600); err != nil {
			t.Fatal(err)
		}
		got, e := m.usesCertificate(name)
		if e != nil || got != tc.want {
			t.Fatal(tc.path, got, e)
		}
	}
}

func TestIssuePreservesDisabledRenewal(t *testing.T) {
	old := ssl.CronPath
	ssl.CronPath = filepath.Join(t.TempDir(), "cron")
	t.Cleanup(func() { ssl.CronPath = old })
	if err := ssl.DisableRenewal(); err != nil {
		t.Fatal(err)
	}
	if err := ensureRenewalJob(); err != nil {
		t.Fatal(err)
	}
	if enabled, exists, err := ssl.RenewalStatus(); err != nil || !exists || enabled {
		t.Fatal(enabled, exists, err)
	}
}

func TestRenewCertificatesContinuesAfterCorruptMetadata(t *testing.T) {
	oldUpdateState := ssl.AcmeUpdateStatePath
	ssl.AcmeUpdateStatePath = filepath.Join(t.TempDir(), "acme-update.json")
	t.Cleanup(func() { ssl.AcmeUpdateStatePath = oldUpdateState })
	if os.Geteuid() == 0 {
		t.Skip("fake worker must run without system account changes")
	}
	fixture(t)
	t.Setenv("PATH", t.TempDir())
	for _, name := range []string{"bad.example.org", "good.example.org"} {
		chain, key := stagedTestPair(t, name)
		if _, err := ssl.Save(name, chain, key, "acme"); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(ssl.Dir("bad.example.org"), "meta.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	name := "good.example.org"
	stagedTestPair(t, name)
	dir := filepath.Join(ssl.StateDir(), name+"_ecc")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".conf"), []byte("Le_NextRenewTime='1'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\n[ \"$5\" = --cron ] || exit 1\necho Le_NextRenewTime=%d > good.example.org_ecc/good.example.org.conf\n", time.Now().Add(time.Hour).Unix())
	if err := os.WriteFile(filepath.Join(ssl.AcmeHome, "acme.sh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if err := RenewCertificates(); err == nil || !strings.Contains(err.Error(), "bad.example.org") {
		t.Fatalf("missing domain error: %v", err)
	}
	list, _ := ssl.ListAvailable()
	if len(list) != 1 || list[0].RenewedAt == 0 || list[0].RenewFailed {
		t.Fatalf("healthy entry skipped: %+v", list)
	}
	runs, err := ssl.RenewalHistory()
	if err != nil || len(runs) != 1 || !strings.Contains(runs[0].Error, "bad.example.org") {
		t.Fatal(runs, err)
	}
	// acme.sh may move the ARI window without replacing the certificate.
	if err := ssl.Delete("bad.example.org"); err != nil {
		t.Fatal(err)
	}
	renewed := list[0].RenewedAt
	if err := os.WriteFile(filepath.Join(dir, name+".conf"), []byte("Le_NextRenewTime='1'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RenewCertificates(); err != nil {
		t.Fatal(err)
	}
	list, err = ssl.List()
	if err != nil || len(list) != 1 || list[0].RenewedAt != renewed || list[0].RenewFailed {
		t.Fatal(list, err)
	}
	// An early renewal must be recognized even before the stored schedule.
	list[0].RenewedAt = 1
	if err := ssl.WriteMeta(list[0]); err != nil {
		t.Fatal(err)
	}
	stagedTestPair(t, name)
	if err := RenewCertificates(); err != nil {
		t.Fatal(err)
	}
	list, err = ssl.List()
	if err != nil || len(list) != 1 || list[0].RenewedAt <= 1 || list[0].RenewFailed {
		t.Fatal(list, err)
	}
	if err := os.WriteFile(filepath.Join(ssl.AcmeHome, "acme.sh"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := RenewCertificates(); err == nil {
		t.Fatal("missing batch error")
	}
	runs, err = ssl.RenewalHistory()
	if err != nil || len(runs) != 4 || runs[0].Error == "" || runs[1].Error != "" || runs[2].Error != "" {
		t.Fatal(runs, err)
	}
}
