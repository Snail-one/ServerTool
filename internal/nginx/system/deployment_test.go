package system

import (
	"os"
	"path/filepath"
	"testing"

	"snail_tool/internal/nginx/ssl"
)

func TestDeploymentPaths(t *testing.T) {
	m := fixture(t)
	shared := m.root() + "/shared"
	d := deployment{shared + "/tls.crt", shared + "/privkey.pem"}
	for _, bad := range []string{"relative.pem", shared + "/../x", d.Cert, d.Cert + "/key", m.main, ssl.AcmeHome + "/account.conf", shared + "/bad;file"} {
		if m.validatePaths(deployment{d.Cert, bad}) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	target := m.root() + "/target"
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, shared); err != nil {
		t.Fatal(err)
	}
	if err := prepareTarget(d.Cert, false); err == nil {
		t.Fatal("symlink directory accepted")
	}
	key := filepath.Join(target, "key")
	if err := os.WriteFile(key, []byte("private"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := prepareTarget(key, true); err == nil {
		t.Fatal("public key file accepted")
	}
	if err := os.Link(key, target+"/other"); err != nil {
		t.Fatal(err)
	}
	if err := prepareTarget(key, false); err == nil {
		t.Fatal("hard link accepted")
	}
}

func TestMatchCertificateByDomain(t *testing.T) {
	m := fixture(t)
	if _, _, ok, err := m.matchCertificate("www.example.com"); err != nil || ok {
		t.Fatalf("empty store matched: %v", err)
	}
	writeCert := func(domainName string) {
		t.Helper()
		if err := os.MkdirAll(ssl.Dir(domainName), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ssl.CertPath(domainName), []byte("cert"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ssl.KeyPath(domainName), []byte("key"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeCert("*.example.com")
	d, matched, ok, err := m.matchCertificate("www.example.com")
	if err != nil || !ok || matched != "*.example.com" || d.Cert != ssl.CertPath("*.example.com") || d.Key != ssl.KeyPath("*.example.com") {
		t.Fatalf("wildcard match = %+v %q %t %v", d, matched, ok, err)
	}
	writeCert("www.example.com")
	d, matched, ok, err = m.matchCertificate("www.example.com")
	if err != nil || !ok || matched != "www.example.com" || d.Cert != ssl.CertPath("www.example.com") || d.Key != ssl.KeyPath("www.example.com") {
		t.Fatalf("exact match = %+v %q %t %v", d, matched, ok, err)
	}
}

func TestDeploymentRecordRequiresValidPaths(t *testing.T) {
	m := fixture(t)
	name := example().Name
	d := deployment{"/srv/custom/full.pem", "/srv/private/server.key"}
	if err := os.MkdirAll(m.certDir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.deploymentFile(name), []byte(`{"Cert":"/srv/custom/full.pem","Key":"/srv/private/server.key"}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := m.deploymentFor(name)
	if err != nil || got != d {
		t.Fatal(got, err)
	}
	if err := os.WriteFile(m.deploymentFile(name), []byte(`{"Cert":"relative","Key":"/srv/private/server.key"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.deploymentFor(name); err == nil {
		t.Fatal("invalid deployment path record accepted")
	}
}
