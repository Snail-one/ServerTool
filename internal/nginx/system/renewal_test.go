package system

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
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
	if err := os.WriteFile(bin+"/docker", []byte("#!/bin/sh\necho docker \"$@\" >> \"$TRACE\"\n"), 0700); err != nil {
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
