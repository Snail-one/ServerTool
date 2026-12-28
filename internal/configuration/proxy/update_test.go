package proxy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/system"
)

func isolateUpdateProxy(t *testing.T) {
	t.Helper()
	clearProxyEnv(t)
	t.Setenv("SUDO_USER", "")
	old := updateProxyPath
	updateProxyPath = filepath.Join(t.TempDir(), "data", "update-proxy.json")
	t.Cleanup(func() { updateProxyPath = old })
}

func TestSharedUpdateProxyLifecycle(t *testing.T) {
	isolateUpdateProxy(t)
	alice := &system.Account{Name: "alice", Home: t.TempDir()}
	bob := &system.Account{Name: "bob", Home: t.TempDir()}
	const first = "http://alice:secret@proxy.example.org:3128"
	if err := saveUpdateProxy(alice, first); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(updateProxyPath)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	if got, err := resolveUpdateProxy(true); err != nil || got != first {
		t.Fatal("cron proxy missing", err)
	}
	t.Setenv("HTTPS_PROXY", "http://temporary.example.org:8080")
	if got, err := resolveUpdateProxy(true); err != nil || got != "http://temporary.example.org:8080" {
		t.Fatal("environment override missing", err)
	}
	t.Setenv("HTTPS_PROXY", "")
	if got, err := resolveUpdateProxy(true); err != nil || got != first {
		t.Fatal("override persisted", err)
	}
	if err := saveUpdateProxy(bob, "localhost:7890"); err != nil {
		t.Fatal(err)
	}
	if err := Cleanup(alice); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveUpdateProxy(true); err != nil || got != "http://localhost:7890" {
		t.Fatal("other user's proxy removed", err)
	}
	if err := Cleanup(bob); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(updateProxyPath); !os.IsNotExist(err) {
		t.Fatal("stale proxy", err)
	}
}

func TestInvalidSharedUpdateProxyDoesNotSilentlyConnect(t *testing.T) {
	isolateUpdateProxy(t)
	if err := saveUpdateProxy(&system.Account{Name: "alice"}, "localhost:7890"); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{"{", `{"owner":"alice","url":"http://alice:secret@bad"}`} {
		if err := os.WriteFile(updateProxyPath, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := resolveUpdateProxy(true); err == nil || got != "" || strings.Contains(err.Error(), "secret") {
			t.Fatal("expected safe configuration error")
		}
	}
}

func TestProxyCredentialsArePrivateInShell(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".bashrc")
	if err := os.WriteFile(path, nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := writeProxyBlockReplacingUnmanaged(path, "http://alice:secret@localhost:7890"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
}
