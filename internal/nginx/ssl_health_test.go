package nginx

import (
	"crypto/x509"
	"encoding/pem"
	"net/http/httptest"
	"os"
	"path/filepath"
	"snail_tool/internal/nginx/ssl"
	"strings"
	"testing"
	"time"
)

func TestLocalTLSChecksStoredLeaf(t *testing.T) {
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	path := filepath.Join(t.TempDir(), "cert.pem")
	leaf := server.Certificate()
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyLocalTLS(path, leaf.DNSNames[0], server.Listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
	if err := verifyLocalTLS(path, "wrong.example.org", server.Listener.Addr().String()); err == nil {
		t.Fatal("accepted wrong domain")
	}
}

func TestOverdueUsesNewerJobOrRunTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "job")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if overdue(path, old, 36*time.Hour) {
		t.Fatal("new job overdue")
	}
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if !overdue(path, time.Time{}, 36*time.Hour) || overdue(path, time.Now(), 36*time.Hour) {
		t.Fatal("incorrect overdue status")
	}
}

func TestStoredChainReportsUntrustedAndInvalidKey(t *testing.T) {
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	leaf := server.Certificate()
	dir := t.TempDir()
	c := ssl.Certificate{Domain: leaf.DNSNames[0], Cert: filepath.Join(dir, "cert.pem"), Key: filepath.Join(dir, "key.pem")}
	der, err := x509.MarshalPKCS8PrivateKey(server.TLS.Certificates[0].PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	for path, block := range map[string]*pem.Block{c.Cert: {Type: "CERTIFICATE", Bytes: leaf.Raw}, c.Key: {Type: "PRIVATE KEY", Bytes: der}} {
		if err := os.WriteFile(path, pem.EncodeToMemory(block), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := checkStoredChain(c); err == nil || !strings.Contains(err.Error(), "信任链") {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.Key, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkStoredChain(c); err == nil || strings.Contains(err.Error(), "信任链") {
		t.Fatal(err)
	}
}
