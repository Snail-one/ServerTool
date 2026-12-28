package ssl

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func setupAcmeUpdateTest(t *testing.T) (home string) {
	t.Helper()
	home = t.TempDir()
	if err := os.Chmod(home, 0755); err != nil {
		t.Fatal(err)
	}
	previousHome := AcmeHome
	AcmeHome = home
	if err := os.WriteFile(filepath.Join(home, "acme.sh"), []byte("#!/bin/sh\nVER=3.1.0\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(StateDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(StateDir(), "account.conf"), []byte("ACCOUNT_EMAIL='keep@example.org'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { AcmeHome = previousHome })
	return home
}

func TestAutoUpdateCronToggle(t *testing.T) {
	home := setupAcmeUpdateTest(t)
	cron := filepath.Join(t.TempDir(), "acme-update.cron")
	previousCron, previousBinary := AcmeUpdateCronPath, autoUpdateBinary
	AcmeUpdateCronPath = cron
	autoUpdateBinary = func() (string, error) { return "/usr/local/sbin/snail", nil }
	t.Cleanup(func() {
		AcmeUpdateCronPath, autoUpdateBinary = previousCron, previousBinary
	})
	if _, err := AcmeBinary(); err != nil {
		t.Fatalf("acme.sh in %s not executable: %v", home, err)
	}
	if enabled, exists, err := AutoUpdateStatus(); err != nil || enabled || exists {
		t.Fatalf("initial status = %v, %v, %v", enabled, exists, err)
	}
	if err := EnableAutoUpdate(); err != nil {
		t.Fatal(err)
	}
	content := string(mustReadFile(t, cron))
	for _, want := range []string{autoUpdateCronMarker, "17 4 * * 0 root /usr/local/sbin/snail update-acme", "PATH="} {
		if !strings.Contains(content, want) {
			t.Fatalf("cron missing %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "AUTO_UPGRADE") || strings.Contains(content, "acme.sh --upgrade") {
		t.Fatalf("cron must not use acme.sh self-upgrade:\n%s", content)
	}
	if enabled, exists, err := AutoUpdateStatus(); err != nil || !enabled || !exists {
		t.Fatalf("enabled status = %v, %v, %v", enabled, exists, err)
	}
	if err := DisableAutoUpdate(); err != nil {
		t.Fatal(err)
	}
	if enabled, exists, err := AutoUpdateStatus(); err != nil || enabled || !exists {
		t.Fatalf("disabled status = %v, %v, %v", enabled, exists, err)
	}
}

func TestAcmeUpdateProxyHandling(t *testing.T) {
	t.Setenv("SUDO_USER", "")
	t.Setenv("HTTP_PROXY", "")
	t.Setenv("http_proxy", "")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:7890")
	t.Setenv("https_proxy", "")
	env := acmeUpdateEnv([]string{"KEEP=1", "http_proxy=http://old:1", "HTTPS_PROXY=http://old:2"})
	values := map[string]string{}
	for _, item := range env {
		name, value, ok := strings.Cut(item, "=")
		if ok {
			values[name] = value
		}
	}
	if values["KEEP"] != "1" || values["http_proxy"] != "http://127.0.0.1:7890" || values["https_proxy"] != "http://127.0.0.1:7890" ||
		values["HTTP_PROXY"] != "http://127.0.0.1:7890" || values["HTTPS_PROXY"] != "http://127.0.0.1:7890" {
		t.Fatalf("proxy environment = %v", values)
	}
	previous := acmeHTTPClient
	acmeHTTPClient = defaultAcmeHTTPClient
	t.Cleanup(func() { acmeHTTPClient = previous })
	client, err := acmeUpdateHTTPClient()
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodGet, "https://github.com/acmesh-official/acme.sh", nil)
	if err != nil {
		t.Fatal(err)
	}
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("HTTP client transport = %T", client.Transport)
	}
	proxyURL, err := transport.Proxy(req)
	if err != nil || proxyURL.String() != "http://127.0.0.1:7890" {
		t.Fatalf("HTTP client proxy = %v, %v", proxyURL, err)
	}
}

func TestAutoUpdateStateRoundTrip(t *testing.T) {
	previous := AcmeUpdateStatePath
	AcmeUpdateStatePath = filepath.Join(t.TempDir(), "state", "acme-update.json")
	t.Cleanup(func() { AcmeUpdateStatePath = previous })
	if _, exists, err := ReadAutoUpdateState(); err != nil || exists {
		t.Fatalf("missing state = exists %v err %v", exists, err)
	}
	state := AutoUpdateState{Time: "2026-12-27T04:17:00Z", Method: "git 仓库", Success: true, Version: "v3.2.0"}
	if err := WriteAutoUpdateState(state); err != nil {
		t.Fatal(err)
	}
	got, exists, err := ReadAutoUpdateState()
	if err != nil || !exists || got != state {
		t.Fatalf("state = %+v, exists %v, err %v", got, exists, err)
	}
}

func TestUpdateAcmeArchiveStagesAndPreservesState(t *testing.T) {
	home := setupAcmeUpdateTest(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(testAcmeArchiveWithScript(t, "#!/bin/sh\nVER=3.2.0\nexit 0\n"))
	}))
	defer server.Close()
	previousURL, previousClient := acmeArchiveURL, acmeHTTPClient
	acmeArchiveURL = server.URL
	acmeHTTPClient = server.Client()
	t.Cleanup(func() { acmeArchiveURL, acmeHTTPClient = previousURL, previousClient })

	method, version, err := UpdateAcme()
	if err != nil || method != "源码归档" || version != "3.2.0" {
		t.Fatalf("UpdateAcme() = %q, %q, %v", method, version, err)
	}
	if got := string(mustReadFile(t, filepath.Join(home, "acme.sh"))); !strings.Contains(got, "VER=3.2.0") {
		t.Fatalf("acme.sh was not updated:\n%s", got)
	}
	if got := string(mustReadFile(t, filepath.Join(StateDir(), "account.conf"))); got != "ACCOUNT_EMAIL='keep@example.org'\n" {
		t.Fatalf("account.conf changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(home, ".git")); !os.IsNotExist(err) {
		t.Fatalf("archive update unexpectedly created .git: %v", err)
	}
}

func TestUpdateAcmeRollsBackOnInvalidArchive(t *testing.T) {
	home := setupAcmeUpdateTest(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(testAcmeArchiveWithScript(t, "#!/bin/sh\nexit 0\n"))
	}))
	defer server.Close()
	previousURL, previousClient := acmeArchiveURL, acmeHTTPClient
	acmeArchiveURL = server.URL
	acmeHTTPClient = server.Client()
	t.Cleanup(func() { acmeArchiveURL, acmeHTTPClient = previousURL, previousClient })

	method, version, err := UpdateAcme()
	if err == nil || method != "源码归档" || version != "" || !strings.Contains(err.Error(), "已恢复旧版本") {
		t.Fatalf("UpdateAcme() = %q, %q, %v", method, version, err)
	}
	if got := string(mustReadFile(t, filepath.Join(home, "acme.sh"))); !strings.Contains(got, "VER=3.1.0") {
		t.Fatalf("old acme.sh was not restored:\n%s", got)
	}
	if got, err := AcmeVersion(); err != nil || got != "3.1.0" {
		t.Fatalf("old version = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(home, "dnsapi")); !os.IsNotExist(err) {
		t.Fatalf("new files were not rolled back: %v", err)
	}
	if got := string(mustReadFile(t, filepath.Join(StateDir(), "account.conf"))); got != "ACCOUNT_EMAIL='keep@example.org'\n" {
		t.Fatalf("account.conf changed: %q", got)
	}
}

func TestUpdateAcmeUsesGitWhenRepoExists(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	home := setupAcmeUpdateTest(t)
	if err := os.MkdirAll(filepath.Join(home, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	gitCommand(t, repo, "-c", "init.defaultBranch=master", "init", "-q")
	writeAcmeRepo(t, repo, "#!/bin/sh\nVER=3.3.0\nexit 0\n")
	gitCommand(t, repo, "add", ".")
	gitCommand(t, repo, "commit", "-qm", "update")
	previousURL := acmeRepoURL
	acmeRepoURL = repo
	t.Cleanup(func() { acmeRepoURL = previousURL })

	method, version, err := UpdateAcme()
	if err != nil || method != "git 仓库" || version != "3.3.0" {
		t.Fatalf("UpdateAcme() = %q, %q, %v", method, version, err)
	}
	if got := string(mustReadFile(t, filepath.Join(home, "acme.sh"))); !strings.Contains(got, "VER=3.3.0") {
		t.Fatalf("acme.sh was not updated by git:\n%s", got)
	}
	if got := string(mustReadFile(t, filepath.Join(StateDir(), "account.conf"))); got != "ACCOUNT_EMAIL='keep@example.org'\n" {
		t.Fatalf("account.conf changed: %q", got)
	}
}

func TestRenewalStatusRejectsIncompleteJob(t *testing.T) {
	old := CronPath
	CronPath = filepath.Join(t.TempDir(), "job")
	t.Cleanup(func() { CronPath = old })
	for _, tc := range []struct {
		body    string
		enabled bool
	}{
		{"", false}, {"# disabled\n", false}, {"23 3 * * * root /usr/bin/snail update-acme\n", false},
		{"23 3 * * * root /usr/bin/snail renew-certificates\n", true},
	} {
		if err := os.WriteFile(CronPath, []byte(cronMarker+tc.body), 0644); err != nil {
			t.Fatal(err)
		}
		if enabled, exists, err := RenewalStatus(); err != nil || !exists || enabled != tc.enabled {
			t.Fatal(tc, enabled, exists, err)
		}
	}
}
