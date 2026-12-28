package ssl

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testCertificate(t *testing.T, domainName string) ([]byte, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: domainName},
		DNSNames:     []string{domainName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM
}

func TestImportListAndDeleteCertificate(t *testing.T) {
	previous := Root
	Root = filepath.Join(t.TempDir(), "certs")
	t.Cleanup(func() { Root = previous })
	certPEM, keyPEM := testCertificate(t, "app.example.org")
	dir := t.TempDir()
	certSource := filepath.Join(dir, "cert.pem")
	keySource := filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certSource, certPEM, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keySource, keyPEM, 0600); err != nil {
		t.Fatal(err)
	}
	cert, err := Import("app.example.org", certSource, keySource)
	if err != nil {
		t.Fatal(err)
	}
	if cert.Domain != "app.example.org" || cert.Source != "imported" || !Has("app.example.org") {
		t.Fatalf("unexpected imported certificate: %+v", cert)
	}
	if got := KeyType(cert); got != "ECC P-256" {
		t.Fatalf("KeyType() = %q, want ECC P-256", got)
	}
	if err := SetRenewFailed("app.example.org", true); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(KeyPath("app.example.org"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("private key permissions = %v, %v", info, err)
	}
	certs, err := List()
	if err != nil || len(certs) != 1 || certs[0].Domain != "app.example.org" || certs[0].RenewFailed {
		t.Fatalf("list = %+v, %v", certs, err)
	}
	if err := Delete("app.example.org"); err != nil {
		t.Fatal(err)
	}
	if Has("app.example.org") {
		t.Fatal("certificate remained after delete")
	}
}

func TestListAvailableIsolatesInvalidMetadata(t *testing.T) {
	old := Root
	Root = t.TempDir()
	t.Cleanup(func() { Root = old })
	for _, name := range []string{"bad.example.org", "ok.example.org"} {
		chain, key := testCertificate(t, name)
		if _, err := Save(name, chain, key, "acme"); err != nil {
			t.Fatal(err)
		}
	}
	for _, content := range []string{"{", `{"domain":"ok.example.org"}`} {
		if err := os.WriteFile(metaPath("bad.example.org"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		list, err := ListAvailable()
		if err == nil || len(list) != 1 || list[0].Domain != "ok.example.org" {
			t.Fatal(list, err)
		}
		if _, err := List(); err == nil {
			t.Fatal("strict list accepted corrupt metadata")
		}
	}
}

func TestRenewalHistoryBounded(t *testing.T) {
	old := Root
	Root = t.TempDir()
	t.Cleanup(func() { Root = old })
	for range 31 {
		if err := LogRenewal(nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := LogRenewal(os.ErrPermission); err != nil {
		t.Fatal(err)
	}
	runs, err := RenewalHistory()
	if err != nil || len(runs) != 30 || runs[0].Error == "" || runs[1].Error != "" {
		t.Fatal(runs, err)
	}
}
