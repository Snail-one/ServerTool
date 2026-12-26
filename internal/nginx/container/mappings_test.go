package container

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
			c := console{v: scripted(t, "3\ny\ny\n")}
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
