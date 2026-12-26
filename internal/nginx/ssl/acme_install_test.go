package ssl

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func captureAcmeOutput(t *testing.T, run func() error) (string, error) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = writer
	runErr := run()
	os.Stdout = previous
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	return string(data), runErr
}

func testAcmeArchiveWithScript(t *testing.T, script string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(gz)
	files := map[string]string{
		"acme.sh-master/acme.sh":            script,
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

func testAcmeArchive(t *testing.T) []byte {
	return testAcmeArchiveWithScript(t, "#!/bin/sh\nVER=3.1.9\nexit 0\n")
}

func TestAcmeVersionReadsScriptVersion(t *testing.T) {
	previous := AcmeHome
	AcmeHome = t.TempDir()
	t.Cleanup(func() { AcmeHome = previous })
	script := "#!/bin/sh\nVER=3.1.9\n"
	if err := os.WriteFile(filepath.Join(AcmeHome, "acme.sh"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	version, err := AcmeVersion()
	if err != nil || version != "3.1.9" {
		t.Fatalf("AcmeVersion() = %q, %v", version, err)
	}
}

func TestInstallAcmeFromArchiveDownloadsOfficialArchiveAndPreservesConfig(t *testing.T) {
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
	output, err := captureAcmeOutput(t, InstallAcmeFromArchive)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"正在下载 acme.sh 源码归档", "源码归档下载完成"} {
		if !strings.Contains(output, want) {
			t.Fatalf("archive install progress missing %q:\n%s", want, output)
		}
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

func gitCommand(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeAcmeRepo(t *testing.T, dir, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "acme.sh"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		"acme.sh.completion": "completion\n",
		"dnsapi/dns_cf.sh":   "cf\n",
		"deploy/example.sh":  "deploy\n",
		"notify/example.sh":  "notify\n",
	} {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInstallAcmeUsesGitAndPreservesConfig(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	repo := t.TempDir()
	gitCommand(t, repo, "-c", "init.defaultBranch=master", "init", "-q")
	writeAcmeRepo(t, repo, "#!/bin/sh\nexit 0\n")
	gitCommand(t, repo, "add", ".")
	gitCommand(t, repo, "commit", "-qm", "initial")

	previousURL, previousBranch, previousTimeout, previousHome := acmeRepoURL, acmeRepoBranch, acmeGitTimeout, AcmeHome
	acmeRepoURL = repo
	acmeRepoBranch = "master"
	acmeGitTimeout = time.Minute
	AcmeHome = filepath.Join(t.TempDir(), "acme-home")
	t.Cleanup(func() {
		acmeRepoURL, acmeRepoBranch, acmeGitTimeout, AcmeHome = previousURL, previousBranch, previousTimeout, previousHome
	})
	if err := os.MkdirAll(AcmeHome, 0755); err != nil {
		t.Fatal(err)
	}
	// Simulate an installation previously extracted from the source archive.
	if err := os.WriteFile(filepath.Join(AcmeHome, "acme.sh"), []byte("#!/bin/sh\nexit 2\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(StateDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(StateDir(), "account.conf"), []byte("ACCOUNT_EMAIL='keep'\n"), 0600); err != nil {
		t.Fatal(err)
	}

	output, err := captureAcmeOutput(t, InstallAcme)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"正在通过 git 获取 acme.sh 官方仓库 master 分支", "fetch --depth 1 origin master", "checkout -q -f -B master FETCH_HEAD"} {
		if !strings.Contains(output, want) {
			t.Fatalf("git install progress missing %q:\n%s", want, output)
		}
	}
	if got, err := AcmeBinary(); err != nil || got != filepath.Join(AcmeHome, "acme.sh") {
		t.Fatalf("AcmeBinary() = %q, %v", got, err)
	}
	info, err := os.Stat(filepath.Join(AcmeHome, "acme.sh"))
	if err != nil || info.Mode().Perm() != 0755 {
		t.Fatalf("acme.sh mode: %v %v", info, err)
	}
	if got := string(mustReadFile(t, filepath.Join(AcmeHome, "acme.sh"))); got != "#!/bin/sh\nexit 0\n" {
		t.Fatalf("acme.sh content = %q", got)
	}
	if _, err := os.Stat(filepath.Join(AcmeHome, ".git")); err != nil {
		t.Fatal(err)
	}
	if got := gitCommand(t, AcmeHome, "remote", "get-url", "origin"); got != repo {
		t.Fatalf("origin = %q, want %q", got, repo)
	}

	writeAcmeRepo(t, repo, "#!/bin/sh\nexit 1\n")
	gitCommand(t, repo, "add", "acme.sh")
	gitCommand(t, repo, "commit", "-qm", "update")
	if err := InstallAcme(); err != nil {
		t.Fatal(err)
	}
	if got := string(mustReadFile(t, filepath.Join(AcmeHome, "acme.sh"))); got != "#!/bin/sh\nexit 1\n" {
		t.Fatalf("updated acme.sh content = %q", got)
	}
	if got := gitCommand(t, AcmeHome, "rev-parse", "HEAD"); got != gitCommand(t, repo, "rev-parse", "HEAD") {
		t.Fatalf("HEAD = %q", got)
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
