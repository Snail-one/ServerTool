package container

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/storage"
	"snail_tool/internal/ui"
)

func TestMappingMenuListsEntriesAndAddShortcut(t *testing.T) {
	target := fallbackFixture(t, "docker")
	target.name = "front"
	target.image = "nginx:latest"
	file := filepath.Join(containerDataRoot, "docker-compose.yml")
	initial := containerComposeFile(target.name, target.image, 8080, 8443, false)
	if err := os.WriteFile(file, []byte(initial), 0644); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
case "$*" in
 *"ps -q nginx") echo test;;
 *"NetworkMode"*) echo 'bridge {"80/tcp":[{"HostPort":"8080"}],"443/tcp":[{"HostPort":"8443"}]}';;
 *"conf.d"*) echo "$MOUNT";;
 *".Id"*) echo test;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(os.Getenv("PATH"), "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	c := console{v: scripted(t, "1\nq\na\n0\nq\n")}
	var runErr error
	output := captureContainerTestOutput(t, func() {
		runErr = c.manageMappings(target, nil)
	})
	if !errors.Is(runErr, ui.ErrReturnToMenu) {
		t.Fatalf("manageMappings() error = %v", runErr)
	}
	for _, want := range []string{
		"映射列表",
		"1   8080 → 80",
		"2   8443 → 443",
		"快捷操作",
		"a   添加 TCP 映射",
		"1   修改映射",
		"2   删除映射",
		"0/q 返回",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("mapping list missing %q in:\n%s", want, output)
		}
	}
	for _, unwanted := range []string{"1   添加 TCP 映射", "修改或删除 8080", "e   修改映射", "d   删除映射"} {
		if strings.Contains(output, unwanted) {
			t.Fatalf("mapping list should not contain %q in:\n%s", unwanted, output)
		}
	}
	if got := storage.ReadFileString(file); got != initial {
		t.Fatalf("cancelled add changed compose:\n%s", got)
	}
}

func TestManagedMappings(t *testing.T) {
	base := containerComposeFile("front", "nginx:alpine", 8080, 8443, false)
	image, ports, err := managedMappings(base, "front")
	if err != nil || len(ports) != 2 || ports[1].host != 8443 || ports[1].inner != 443 || image != "nginx:alpine" {
		t.Fatal(image, ports, err)
	}
	for _, v := range []string{base + "# customized\n", strings.Replace(base, "8080:80", "127.0.0.1:8080:80", 1), containerComposeFile("front", "nginx", 80, 443, true), strings.Replace(base, "8443:443", "8080:443", 1)} {
		if _, _, err := managedMappings(v, "front"); err == nil {
			t.Fatal(v)
		}
	}
	if _, ports, err := managedMappings(renderMappings("front", image, nil), "front"); err != nil || len(ports) != 0 {
		t.Fatal(ports, err)
	}
}

func TestManagedMappingsAcceptsLegacyServerToolCompose(t *testing.T) {
	for index, volumes := range legacyMappingVolumes() {
		legacy := renderMappingsWithVolumes("front", "nginx:alpine", []binding{{host: 8080, inner: 80}, {host: 8443, inner: 443}}, volumes)
		image, ports, err := managedMappings(legacy, "front")
		if err != nil || image != "nginx:alpine" || len(ports) != 2 || ports[0].host != 8080 || ports[1].host != 8443 {
			t.Fatalf("legacy compose %d rejected: image=%q ports=%v err=%v", index, image, ports, err)
		}
		if _, _, err := managedMappings(legacy+"# customized\n", "front"); err == nil {
			t.Fatalf("modified legacy compose %d should be rejected", index)
		}
		if _, _, err := managedMappings(strings.Replace(legacy, "8080:80", "127.0.0.1:8080:80", 1), "front"); err == nil {
			t.Fatalf("legacy compose %d with bind address should be rejected", index)
		}
	}
}

func TestResetConfigCancelDoesNotWrite(t *testing.T) {
	c, target, composePath, custom := resetConfigFixture(t, "n\n", false)
	if err := c.resetConfig(target, nil); !errors.Is(err, ui.ErrCancelAction) {
		t.Fatalf("resetConfig() cancel error = %v", err)
	}
	if got := storage.ReadFileString(composePath); got != custom {
		t.Fatalf("cancelled reset changed compose:\n%s", got)
	}
	if trace := storage.ReadFileString(os.Getenv("TRACE")); strings.Contains(trace, "up -d") {
		t.Fatalf("cancelled reset rebuilt container: %s", trace)
	}
}

func TestResetConfigRecreatesAndMigratesCompose(t *testing.T) {
	c, target, composePath, custom := resetConfigFixture(t, "y\n", false)
	var selected nginxContainer
	if err := c.resetConfig(target, func(next nginxContainer) { selected = next }); err != nil {
		t.Fatalf("resetConfig() error = %v", err)
	}
	want := renderMappings(target.name, target.image, []binding{{host: 8080, inner: 80}})
	if got := storage.ReadFileString(composePath); got != want {
		t.Fatalf("compose after reset:\n%s\nwant:\n%s", got, want)
	}
	if selected.id != "newid" {
		t.Fatalf("selected container after reset = %+v", selected)
	}
	trace := storage.ReadFileString(os.Getenv("TRACE"))
	if !strings.Contains(trace, "up -d --no-deps --force-recreate nginx") {
		t.Fatalf("reset did not recreate container: %s", trace)
	}
	store := storage.BackupStore{Root: filepath.Dir(containerDataRoot), Module: "nginx"}
	entries, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	backedUp := false
	for _, entry := range entries {
		if storage.ReadFileString(entry.Path) == custom {
			backedUp = true
			break
		}
	}
	if !backedUp {
		t.Fatalf("original compose was not backed up: %+v", entries)
	}
}

func TestResetConfigRollsBackOnRecreateFailure(t *testing.T) {
	c, target, composePath, custom := resetConfigFixture(t, "y\n", true)
	err := c.resetConfig(target, nil)
	if err == nil || !strings.Contains(err.Error(), "已回滚") {
		t.Fatalf("resetConfig() rollback error = %v", err)
	}
	if got := storage.ReadFileString(composePath); got != custom {
		t.Fatalf("failed reset did not restore original compose:\n%s", got)
	}
}

func resetConfigFixture(t *testing.T, answers string, failFirst bool) (console, nginxContainer, string, string) {
	t.Helper()
	previousRoot := containerDataRoot
	containerDataRoot = filepath.Join(t.TempDir(), "nginx")
	t.Cleanup(func() { containerDataRoot = previousRoot })
	confDir := filepath.Join(containerDataRoot, "conf.d")
	if err := os.MkdirAll(confDir, 0755); err != nil {
		t.Fatal(err)
	}
	composePath := filepath.Join(containerDataRoot, "docker-compose.yml")
	custom := "services:\n  nginx:\n    image: nginx:latest\n    container_name: web\n    environment:\n      FOO: bar\n"
	if err := os.WriteFile(composePath, []byte(custom), 0644); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("MOUNT", confDir)
	t.Setenv("TRACE", filepath.Join(t.TempDir(), "trace"))
	failMark := filepath.Join(t.TempDir(), "up-failed")
	t.Setenv("FAIL_MARK", failMark)
	if failFirst {
		t.Setenv("FAIL_UP", "1")
	} else {
		t.Setenv("FAIL_UP", "")
	}
	script := `#!/bin/sh
case "$1" in
inspect)
  case "$*" in
  *"conf.d"*) printf '%s\n' "$MOUNT" ;;
  *"NetworkMode"*) printf '%s\n' 'bridge {"80/tcp":[{"HostIp":"0.0.0.0","HostPort":"8080"}]}' ;;
  *".Id"*) printf '%s\n' 'newid' ;;
  esac
  ;;
exec)
  echo "$*" >> "$TRACE"
  ;;
compose)
  echo "$*" >> "$TRACE"
  case "$*" in
  *"up -d"*)
    if [ "$FAIL_UP" = "1" ] && [ ! -f "$FAIL_MARK" ]; then
      : > "$FAIL_MARK"
      exit 1
    fi
    ;;
  esac
  ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return console{v: scripted(t, answers)}, nginxContainer{engine: "docker", id: "oldid", name: "web", image: "nginx:latest"}, composePath, custom
}

func TestMappingRecreateAndRollback(t *testing.T) {
	for _, fail := range []string{"", "recreate", "verify"} {
		t.Run("failure="+fail, func(t *testing.T) {
			target := fallbackFixture(t, "docker")
			target.name = "front"
			file := filepath.Join(containerDataRoot, "docker-compose.yml")
			initial := containerComposeFile(target.name, "nginx", 8080, 8443, false)
			path := containerConfPath("app.example.org")
			text := (containerSite{Domain: "app.example.org", PublicTLS: 8443}).renderForTest(t)
			for p, s := range map[string]string{file: initial, path: text} {
				if err := os.WriteFile(p, []byte(s), 0644); err != nil {
					t.Fatal(err)
				}
			}
			script := `#!/bin/sh
case "$*" in
 *"ps -q nginx") echo test;;
 *"up -d"*)
  if [ ! -f "$TRACE" ]; then
   echo first > "$TRACE"
   if [ "$FAIL" = recreate ]; then exit 1; fi
  else echo restored > "$TRACE"; fi;;
 *NetworkMode*)
  if [ -f "$TRACE" ] && read state < "$TRACE" && [ "$state" = first ] && [ "$FAIL" != verify ]; then
    echo 'bridge {"80/tcp":[{"HostPort":"8080"}]}'
  else echo 'bridge {"80/tcp":[{"HostPort":"8080"}],"443/tcp":[{"HostPort":"8443"}]}'; fi;;
 *Mounts*) echo "$MOUNT";;
 *".Id"*) echo replacement;;
esac
exit 0
`
			if err := os.WriteFile(filepath.Join(os.Getenv("PATH"), "docker"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("FAIL", fail)
			c := console{v: scripted(t, "2\n2\ny\n")}
			var current nginxContainer
			err := c.manageMappings(target, func(v nginxContainer) { current = v })
			if (err != nil) != (fail != "") || current.id != "replacement" {
				t.Fatal(err, current)
			}
			data, _ := os.ReadFile(file)
			site, _ := os.ReadFile(path)
			if fail != "" {
				if string(data) != initial || string(site) != text || !strings.Contains(err.Error(), "已回滚") {
					t.Fatal(string(data), string(site), err)
				}
			} else if strings.Contains(string(data), "8443:443") || strings.Contains(string(site), ":8443$request_uri") {
				t.Fatal(string(data), string(site))
			}
		})
	}
}
