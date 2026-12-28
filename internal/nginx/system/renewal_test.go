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

func TestRecordRenewalOutcomeUpdatesFailureState(t *testing.T) {
	m := fixture(t)
	certPEM, keyPEM := stagedTestPair(t, "example.org")
	cert, err := ssl.Save("example.org", certPEM, keyPEM, "acme")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(ssl.StateDir(), "example.org_ecc")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(dir, "example.org.conf")
	past := time.Now().Add(-time.Hour).Unix()
	if err := os.WriteFile(record, []byte(fmt.Sprintf("Le_Domain='example.org'\nLe_NextRenewTime='%d'\n", past)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.recordRenewalOutcome([]ssl.Certificate{cert}, map[string]bool{"example.org": true}, errors.New("acme.sh failed"), nil); err == nil {
		t.Fatal("expected recorded renewal failure error")
	}
	certs, err := ssl.List()
	if err != nil || len(certs) != 1 || !certs[0].RenewFailed {
		t.Fatalf("failed renewal state = %+v, %v", certs, err)
	}
	future := time.Now().Add(24 * time.Hour).Unix()
	if err := os.WriteFile(record, []byte(fmt.Sprintf("Le_Domain='example.org'\nLe_NextRenewTime='%d'\n", future)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.recordRenewalOutcome(certs, map[string]bool{"example.org": true}, nil, nil); err != nil {
		t.Fatal(err)
	}
	certs, err = ssl.List()
	if err != nil || len(certs) != 1 || certs[0].RenewFailed {
		t.Fatalf("cleared renewal state = %+v, %v", certs, err)
	}
	if err := m.recordRenewalOutcome(certs, nil, nil, map[string]error{"example.org": errors.New("reload failed")}); err != nil {
		t.Fatal(err)
	}
	certs, err = ssl.List()
	if err != nil || len(certs) != 1 || !certs[0].RenewFailed {
		t.Fatalf("deploy failure state = %+v, %v", certs, err)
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

func TestMissingRenewalRecordDoesNotClearFailure(t *testing.T) {
	m := fixture(t)
	name := "app.example.org"
	chain, key := stagedTestPair(t, name)
	c, err := ssl.Save(name, chain, key, "acme")
	if err != nil {
		t.Fatal(err)
	}
	for count := 1; count <= 2; count++ {
		if err := m.recordRenewalOutcome([]ssl.Certificate{c}, nil, nil, nil); err == nil {
			t.Fatal("missing schedule accepted")
		}
		list, err := ssl.List()
		if err != nil || len(list) != 1 {
			t.Fatal(list, err)
		}
		c = list[0]
		if !c.RenewFailed || c.Failures != count || c.LastError == "" || c.CheckedAt == 0 || c.RenewedAt != 0 {
			t.Fatalf("%+v", c)
		}
	}
}

func TestRenewCertificatesContinuesAfterCorruptMetadata(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(dir, name+".conf"), []byte("Le_NextRenewTime='1'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RenewCertificates(); err == nil || !strings.Contains(err.Error(), "证书未更换") {
		t.Fatalf("unchanged leaf accepted: %v", err)
	}
	list, _ = ssl.ListAvailable()
	if len(list) != 1 || !list[0].RenewFailed || list[0].Failures != 1 {
		t.Fatal(list)
	}

	if err := RenewCertificates(); err == nil || !strings.Contains(err.Error(), "证书未更换") {
		t.Fatalf("lost pending leaf: %v", err)
	}
	stagedTestPair(t, name)
	if err := RenewCertificates(); err == nil || strings.Contains(err.Error(), "证书未更换") {
		t.Fatal(err)
	}
	list, _ = ssl.ListAvailable()
	if len(list) != 1 || list[0].PendingLeaf != "" || list[0].RenewFailed || list[0].Failures != 0 {
		t.Fatal(list)
	}
}
