package nodejs

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"snail_tool/internal/development/internal/versionmanager"
	"snail_tool/internal/storage"
	"snail_tool/internal/system"
)

func TestReleaseSelection(t *testing.T) {
	x := "linux-x64"
	items := []release{
		{"v22.9.2", []string{x}, "A"},
		{"v23.0.0", []string{x}, false},
		{"v24.0.0", []string{"linux-arm64"}, "B"},
		{"v27.0.0-alpha.1", []string{x}, false},
		{"v22.10.1", []string{x}, "A"},
		{"v22.10.11", []string{x}, "A"},
	}
	for q, want := range map[string]string{"lts": "v22.10.11", "latest": "v23.0.0", "22": "v22.10.11", "22.9": "v22.9.2", "v22.10.1": "v22.10.1", "22.10.1": "v22.10.1"} {
		if got, err := chooseRelease(items, x, q); err != nil || got != want {
			t.Errorf("%s: %s %v", q, got, err)
		}
	}
	for _, q := range []string{"2", "22.1", "22.10.0", "../", "v27.0.0-alpha.1", "24", ""} {
		if _, err := chooseRelease(items, x, q); err == nil {
			t.Errorf("accepted %q", q)
		}
	}
	if target, err := platform("arm64"); err != nil || target != "linux-arm64" {
		t.Fatal(target, err)
	}
	if _, err := platform("386"); err == nil {
		t.Fatal("unsupported architecture")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func archive(t *testing.T, dir, v, link string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"bin/node", "lib/npm"} {
		data := "#!/bin/sh\necho " + v + "\n"
		must(t, tw.WriteHeader(&tar.Header{Name: dir + "/" + name, Mode: 0755, Size: int64(len(data)), Typeflag: tar.TypeReg}))
		_, err := tw.Write([]byte(data))
		must(t, err)
	}
	for _, cmd := range []string{"npm", "npx"} {
		must(t, tw.WriteHeader(&tar.Header{Name: dir + "/bin/" + cmd, Typeflag: tar.TypeSymlink, Linkname: link}))
	}
	must(t, tw.Close())
	must(t, gz.Close())
	return buf.Bytes()
}

func TestRejectUnsafeArchive(t *testing.T) {
	for _, link := range []string{"../../outside", "/bin/sh", "../missing"} {
		if err := versionmanager.Extract(bytes.NewReader(archive(t, "node", "v1.0.0", link)), t.TempDir(), "node"); err == nil {
			t.Fatal(link)
		}
	}
	if err := versionmanager.Extract(bytes.NewReader(archive(t, "node/..", "v1.0.0", "../lib/npm")), t.TempDir(), "node"); err == nil {
		t.Fatal("traversal")
	}
}

type fixture map[string][]byte

func (f fixture) RoundTrip(req *http.Request) (*http.Response, error) {
	data, ok := f[req.URL.Path]
	if !ok {
		return nil, fmt.Errorf("unexpected request %s", req.URL)
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data)), ContentLength: int64(len(data))}, nil
}
func mockDist(t *testing.T) fixture {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	f := fixture{}
	http.DefaultTransport = f
	return f
}

func (f fixture) add(t *testing.T, v string) {
	name := "node-" + v + "-linux-x64"
	data := archive(t, name, v, "../lib/npm")
	base := "/dist/" + v + "/"
	f[base+name+".tar.gz"] = data
	f[base+"SHASUMS256.txt"] = fmt.Appendf(nil, "%x  %s.tar.gz\n", sha256.Sum256(data), name)
}

func TestLifecycle(t *testing.T) {
	m := manager{t.TempDir() + "/nodejs", t.TempDir()}
	f := mockDist(t)
	f["/dist/index.json"] = []byte(`[{"version":"v22.9.0","files":["linux-x64"],"lts":"A"}]`)
	old, err := resolve(distURL, "linux-x64", "lts")
	must(t, err)
	latest := "v22.10.0"
	install := func(v string) error { return m.locked(func() error { return m.install(distURL, "linux-x64", v) }) }
	f.add(t, old)
	must(t, install(old))
	f.add(t, latest)
	f["/dist/"+latest+"/node-"+latest+"-linux-x64.tar.gz"] = []byte("invalid")
	if err := install(latest); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatal(err)
	}
	if active, _ := m.active(); active != old {
		t.Fatal(active)
	}
	f.add(t, latest)
	must(t, install(latest))
	if got, err := m.versions(); err != nil || !slices.Equal(got, []string{latest, old}) {
		t.Fatal(got, err)
	}
	must(t, m.clearLinks())
	must(t, m.activate(old))
	for _, cmd := range commands {
		got, err := os.Readlink(filepath.Join(m.bin, cmd))
		if err != nil || got != m.target(cmd) {
			t.Fatal(got, err)
		}
	}
	info, err := os.Stat(filepath.Join(m.root, old))
	must(t, err)
	if err = m.remove(latest, info); err == nil {
		t.Fatal("accepted changed directory")
	}
	must(t, m.remove(old, info))
	if active, _ := m.active(); active != latest {
		t.Fatal(active)
	}
	info, err = os.Stat(filepath.Join(m.root, latest))
	must(t, err)
	must(t, m.remove(latest, info))
	for _, dir := range []string{m.bin, m.root} {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			t.Fatal(entries, err)
		}
	}
}

func TestConflictPreservesExternalFiles(t *testing.T) {
	m := manager{t.TempDir() + "/nodejs", t.TempDir()}
	f := mockDist(t)
	v := "v22.1.0"
	f.add(t, v)
	path := filepath.Join(m.bin, "npm")
	must(t, os.WriteFile(path, []byte("external"), 0644))
	if err := m.locked(func() error { return m.install(distURL, "linux-x64", v) }); err == nil {
		t.Fatal("conflicting npm")
	}
	if _, err := os.Lstat(filepath.Join(m.bin, "node")); !os.IsNotExist(err) {
		t.Fatal("partial link")
	}
	must(t, m.clearLinks())
	if data, err := os.ReadFile(path); err != nil || string(data) != "external" {
		t.Fatal(err)
	}
	must(t, os.Symlink("/other", m.current()))
	if err := m.activate(v); err == nil {
		t.Fatal("replaced external current")
	}
	foreign := filepath.Join(m.root, "v20.1.0")
	must(t, os.Mkdir(foreign, 0755))
	info, err := os.Stat(foreign)
	must(t, err)
	if err = m.remove("v20.1.0", info); err == nil {
		t.Fatal("removed foreign directory")
	}
}

func TestNPMBlock(t *testing.T) {
	account := &system.Account{Home: t.TempDir(), UID: os.Getuid(), GID: os.Getgid()}
	path := filepath.Join(account.Home, ".bashrc")
	must(t, os.WriteFile(path, []byte("export KEEP=1\n"), 0644))
	must(t, writeNPM(account))
	must(t, writeNPM(account))
	data, err := os.ReadFile(path)
	must(t, err)
	if strings.Count(string(data), npmMarker.Begin) != 1 {
		t.Fatal(string(data))
	}
	_, err = storage.CleanupManagedBlocks(path, npmMarker)
	must(t, err)
	data, err = os.ReadFile(path)
	must(t, err)
	if strings.TrimSpace(string(data)) != "export KEEP=1" {
		t.Fatal(string(data))
	}
}
