package ssl

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testAcmeArchive(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(gz)
	files := map[string]string{
		"acme.sh-master/acme.sh":            "#!/bin/sh\nexit 0\n",
		"acme.sh-master/acme.sh.completion": "completion\n",
		"acme.sh-master/dnsapi/dns_cf.sh":   "cf\n",
		"acme.sh-master/deploy/example.sh":  "deploy\n",
		"acme.sh-master/notify/example.sh":  "notify\n",
	}
	order := []string{
		"acme.sh-master/",
		"acme.sh-master/acme.sh",
		"acme.sh-master/acme.sh.completion",
		"acme.sh-master/dnsapi/",
		"acme.sh-master/dnsapi/dns_cf.sh",
		"acme.sh-master/deploy/",
		"acme.sh-master/deploy/example.sh",
		"acme.sh-master/notify/",
		"acme.sh-master/notify/example.sh",
	}
	for _, name := range order {
		header := &tar.Header{Name: name, Mode: 0644}
		content := files[name]
		if strings.HasSuffix(name, "/") {
			header.Typeflag = tar.TypeDir
			header.Mode = 0755
		} else {
			header.Typeflag = tar.TypeReg
			header.Size = int64(len(content))
		}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if content != "" {
			if _, err := writer.Write([]byte(content)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestInstallAcmeDownloadsOfficialArchiveAndPreservesConfig(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(testAcmeArchive(t))
	}))
	defer server.Close()
	previousURL, previousClient, previousHome := acmeArchiveURL, acmeHTTPClient, AcmeHome
	acmeArchiveURL = server.URL
	acmeHTTPClient = server.Client()
	AcmeHome = t.TempDir()
	t.Cleanup(func() {
		acmeArchiveURL, acmeHTTPClient, AcmeHome = previousURL, previousClient, previousHome
	})
	if err := os.MkdirAll(StateDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(StateDir(), "account.conf"), []byte("ACCOUNT_EMAIL='keep'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := InstallAcme(); err != nil {
		t.Fatal(err)
	}
	if got, err := AcmeBinary(); err != nil || got != filepath.Join(AcmeHome, "acme.sh") {
		t.Fatalf("AcmeBinary() = %q, %v", got, err)
	}
	info, err := os.Stat(filepath.Join(AcmeHome, "acme.sh"))
	if err != nil || info.Mode().Perm() != 0755 {
		t.Fatalf("acme.sh mode: %v %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(AcmeHome, "dnsapi", "dns_cf.sh")); err != nil {
		t.Fatal(err)
	}
	if got := string(mustReadFile(t, filepath.Join(StateDir(), "account.conf"))); got != "ACCOUNT_EMAIL='keep'\n" {
		t.Fatalf("account.conf changed: %q", got)
	}
}

func TestExtractAcmeArchiveSkipsGlobalPAXHeader(t *testing.T) {
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(gz)
	if err := writer.WriteHeader(&tar.Header{
		Name:       "pax_global_header",
		Typeflag:   tar.TypeXGlobalHeader,
		Format:     tar.FormatPAX,
		PAXRecords: map[string]string{"comment": "test commit"},
	}); err != nil {
		t.Fatal(err)
	}
	body := "#!/bin/sh\nexit 0\n"
	if err := writer.WriteHeader(&tar.Header{Name: "acme.sh-master/acme.sh", Typeflag: tar.TypeReg, Mode: 0755, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	_ = writer.Close()
	_ = gz.Close()
	root, err := extractAcmeArchive(buffer.Bytes(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "acme.sh")); err != nil {
		t.Fatal(err)
	}
}

func TestExtractAcmeArchiveRejectsTraversal(t *testing.T) {
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(gz)
	header := &tar.Header{Name: "acme.sh-master/../../evil", Typeflag: tar.TypeReg, Mode: 0644, Size: 1}
	if err := writer.WriteHeader(header); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	_ = writer.Close()
	_ = gz.Close()
	if _, err := extractAcmeArchive(buffer.Bytes(), t.TempDir()); err == nil {
		t.Fatal("expected unsafe archive path to be rejected")
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
