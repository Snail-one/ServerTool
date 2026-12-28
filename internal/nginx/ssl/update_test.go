package ssl

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func setupAcmeUpdateTest(t *testing.T) (home string) {
	t.Helper()
	home = t.TempDir()
	previousState := AcmeUpdateStatePath
	AcmeUpdateStatePath = filepath.Join(t.TempDir(), "state.json")
	t.Cleanup(func() { AcmeUpdateStatePath = previousState })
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
	env := (UpdateProxy{}).acmeUpdateEnv([]string{"KEEP=1", "http_proxy=http://old:1", "HTTPS_PROXY=http://old:2"})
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
	proxy := (UpdateProxy{}).resolve()
	client, err := acmeUpdateHTTPClient(proxy)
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

const testCommit = "1111111111111111111111111111111111111111"

func mockArchive(t *testing.T, archive []byte, sha string) *atomic.Int32 {
	t.Helper()
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ref/master":
			_, _ = w.Write([]byte(`{"object":{"sha":"` + sha + `"}}`))
		case "/archive/" + sha + ".tar.gz":
			downloads.Add(1)
			_, _ = w.Write(archive)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	oldURL, oldRef, oldClient := acmeArchiveURL, acmeRefURL, acmeHTTPClient
	acmeArchiveURL, acmeRefURL, acmeHTTPClient = server.URL+"/archive/", server.URL+"/ref/", server.Client()
	t.Cleanup(func() { server.Close(); acmeArchiveURL, acmeRefURL, acmeHTTPClient = oldURL, oldRef, oldClient })
	return &downloads
}

func TestUpdateAcmeArchiveStagesAndPreservesState(t *testing.T) {
	home := setupAcmeUpdateTest(t)
	downloads := mockArchive(t, testAcmeArchiveWithScript(t, "#!/bin/sh\nVER=3.2.0\nexit 0\n"), testCommit)
	state, err := UpdateAcme()
	if err != nil || state.Method != "源码归档" || state.Version != "3.2.0" {
		t.Fatalf("UpdateAcme() = %q, %q, %v", state.Method, state.Version, err)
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
	if state.Skipped || state.Commit != testCommit {
		t.Fatal(state)
	}
	if err := os.WriteFile(filepath.Join(StateDir(), "account.conf"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	state, err = UpdateAcme()
	if err != nil || !state.Skipped || state.Commit != testCommit || downloads.Load() != 1 {
		t.Fatal(state, err, downloads.Load())
	}
	if err := os.Remove(filepath.Join(home, "dnsapi", "dns_cf.sh")); err != nil {
		t.Fatal(err)
	}
	state, err = UpdateAcme()
	if err != nil || state.Skipped || downloads.Load() != 2 {
		t.Fatal(state, err)
	}
	if _, err := os.Stat(filepath.Join(home, "dnsapi", "dns_cf.sh")); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateAcmeRollsBackOnInvalidArchive(t *testing.T) {
	home := setupAcmeUpdateTest(t)
	previous := strings.Repeat("2", 40)
	if err := saveRevision(previous); err != nil {
		t.Fatal(err)
	}
	mockArchive(t, testAcmeArchiveWithScript(t, "#!/bin/sh\nexit 0\n"), testCommit)
	state, err := UpdateAcme()
	if err == nil || state.Method != "源码归档" || state.Version != "" || !strings.Contains(err.Error(), "已恢复旧版本") {
		t.Fatalf("UpdateAcme() = %q, %q, %v", state.Method, state.Version, err)
	}
	if got := string(mustReadFile(t, filepath.Join(home, "acme.sh"))); !strings.Contains(got, "VER=3.1.0") {
		t.Fatalf("old acme.sh was not restored:\n%s", got)
	}
	if ok, err := installedRevisionMatches(previous); err != nil || !ok {
		t.Fatal("lost installed revision", err)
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

	state, err := UpdateAcme()
	if err != nil || state.Method != "git 仓库" || state.Version != "3.3.0" {
		t.Fatalf("UpdateAcme() = %q, %q, %v", state.Method, state.Version, err)
	}
	if got := string(mustReadFile(t, filepath.Join(home, "acme.sh"))); !strings.Contains(got, "VER=3.3.0") {
		t.Fatalf("acme.sh was not updated by git:\n%s", got)
	}
	if got := string(mustReadFile(t, filepath.Join(StateDir(), "account.conf"))); got != "ACCOUNT_EMAIL='keep@example.org'\n" {
		t.Fatalf("account.conf changed: %q", got)
	}
	first := state.Commit
	state, err = UpdateAcme()
	if err != nil || !state.Skipped || first != gitCommand(t, repo, "rev-parse", "HEAD") {
		t.Fatal(state, err)
	}
	if err := os.WriteFile(filepath.Join(repo, "dnsapi", "dns_cf.sh"), []byte("changed"), 0644); err != nil {
		t.Fatal(err)
	}
	gitCommand(t, repo, "commit", "-qam", "plugin only")
	state, err = UpdateAcme()
	if err != nil || state.Skipped || state.Commit == first || state.Version != "3.3.0" {
		t.Fatal(state, err)
	}
	if got := string(mustReadFile(t, filepath.Join(home, "dnsapi", "dns_cf.sh"))); got != "changed" {
		t.Fatal(got)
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

func TestInvalidCommitNeverDownloads(t *testing.T) {
	home := setupAcmeUpdateTest(t)
	downloads := mockArchive(t, nil, "bad")
	if _, err := UpdateAcme(); err == nil || downloads.Load() != 0 {
		t.Fatal(err)
	}
	if !strings.Contains(string(mustReadFile(t, filepath.Join(home, "acme.sh"))), "3.1.0") {
		t.Fatal("changed installation")
	}
}

func TestUpdateProxyReadFailureStopsNetwork(t *testing.T) {
	setupAcmeUpdateTest(t)
	downloads := mockArchive(t, testAcmeArchive(t), testCommit)
	if err := os.WriteFile(updateProxyFile(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateAcme(); err == nil || downloads.Load() != 0 {
		t.Fatal("invalid dedicated proxy ignored", err)
	}
}

func TestLegacyProxyIsIgnored(t *testing.T) {
	setupAcmeUpdateTest(t)
	path := filepath.Join(filepath.Dir(AcmeUpdateStatePath), "update-proxy.json")
	const original = `{"owner":"test","url":"http://legacy.example.org:8080"}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadUpdateProxy(); err != nil || got != (UpdateProxy{}) {
		t.Fatal("unexpected migration", err)
	}
	if _, err := os.Stat(updateProxyFile()); !os.IsNotExist(err) {
		t.Fatal("created a new settings file", err)
	}
	for _, p := range []UpdateProxy{{URL: "http://localhost:7890"}, {Direct: true}, {}} {
		if err := SaveUpdateProxy(p); err != nil {
			t.Fatal(err)
		}
		if got := string(mustReadFile(t, path)); got != original {
			t.Fatal("modified legacy proxy")
		}
	}
}

func TestAutoUpdateSchedulePersistsWhileDisabled(t *testing.T) {
	setupAcmeUpdateTest(t)
	oldPath, oldBin := AcmeUpdateCronPath, autoUpdateBinary
	AcmeUpdateCronPath = filepath.Join(t.TempDir(), "job")
	autoUpdateBinary = func() (string, error) { return "/usr/bin/snail", nil }
	t.Cleanup(func() { AcmeUpdateCronPath, autoUpdateBinary = oldPath, oldBin })
	daily := UpdateSchedule{Day: 8, Hour: 0, Minute: 5}
	weekly := UpdateSchedule{Day: 3, Hour: 23, Minute: 59}
	check := func(want UpdateSchedule, enabled bool) {
		t.Helper()
		got, err := AutoUpdateSchedule()
		if err != nil || got != want {
			t.Fatal(got, err)
		}
		active, exists, err := AutoUpdateStatus()
		if err != nil || active != enabled || !exists {
			t.Fatal(active, exists, err)
		}
		if content := string(mustReadFile(t, AcmeUpdateCronPath)); strings.Contains(content, "root /usr/bin/snail update-acme") != enabled {
			t.Fatal(content)
		}
	}
	if err := SaveUpdateSchedule(daily); err != nil {
		t.Fatal(err)
	}
	check(daily, false)
	if err := EnableAutoUpdate(); err != nil {
		t.Fatal(err)
	}
	check(daily, true)
	if err := SaveUpdateSchedule(weekly); err != nil {
		t.Fatal(err)
	}
	check(weekly, true)
	if err := DisableAutoUpdate(); err != nil {
		t.Fatal(err)
	}
	check(weekly, false)
	if err := EnableAutoUpdate(); err != nil {
		t.Fatal(err)
	}
	check(weekly, true)
	if err := SaveUpdateSchedule(UpdateSchedule{Day: 1, Hour: 24}); err == nil {
		t.Fatal("invalid time accepted")
	}
	check(weekly, true)
}

func TestUpdateProxyOverride(t *testing.T) {
	setupAcmeUpdateTest(t)
	const addr = "http://admin:secret@localhost:8888"
	p := UpdateProxy{URL: addr, DisableFallback: true}
	if err := SaveUpdateProxy(p); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(updateProxyFile()); err != nil || st.Mode().Perm() != 0600 {
		t.Fatal(st, err)
	}
	got, err := ReadUpdateProxy()
	if err != nil || got != p {
		t.Fatal(err)
	}
	env := got.acmeUpdateEnv([]string{"ALL_PROXY=old", "HTTPS_PROXY=old", "NO_PROXY=*"})
	if strings.Contains(strings.Join(env, " "), "old") || !strings.Contains(strings.Join(env, " "), "HTTPS_PROXY="+addr) {
		t.Fatal("custom proxy did not override environment")
	}
	env = (UpdateProxy{Direct: true}).acmeUpdateEnv(env)
	if strings.Contains(strings.Join(env, " "), "secret") {
		t.Fatal("direct mode retained proxy")
	}
	if err := SaveUpdateProxy(UpdateProxy{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(updateProxyFile()); !os.IsNotExist(err) {
		t.Fatal("proxy file remained", err)
	}
}
