package nginx

import (
	"encoding/pem"
	"net/http/httptest"
	"os"
	"path/filepath"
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
