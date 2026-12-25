package container

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/nginx/ssl"
)

func TestHTTP01PublishedPort(t *testing.T) {
	for _, engine := range []string{"docker", "podman"} {
		t.Run(engine, func(t *testing.T) {
			target := fallbackFixture(t, engine)
			t.Setenv("ROOT", ssl.AcmeWebroot)
			script := `#!/bin/sh
case "$1" in
 ps) echo 'test|nginx|nginx|nginx|running';;
 inspect)
 case "$3" in
 *HostConfig*) echo "$NETWORK";;
 *snail-acme*) echo "$ROOT";;
 *) echo "$MOUNT";;
 esac;;
esac
`
			if err := os.WriteFile(filepath.Join(os.Getenv("PATH"), engine), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			s := containerSite{Domain: "app.example.org"}
			src, err := s.render()
			if err != nil || strings.Contains(src, "acme-challenge") {
				t.Fatal(src, err)
			}
			path := containerConfPath(s.Domain)
			if err = os.WriteFile(path, []byte(src), 0644); err != nil {
				t.Fatal(err)
			}
			for _, network := range []string{`bridge {"80/tcp":[{"HostIp":"127.0.0.1","HostPort":"80"}]}`, `bridge {"80/tcp":[{"HostPort":"8080"}]}`} {
				t.Setenv("NETWORK", network)
				if ports, e := target.http01Ports(); e != nil || len(ports) != 0 {
					t.Fatal(ports, e)
				}
			}
			t.Setenv("NETWORK", `bridge {"80/tcp":[{"HostIp":"0.0.0.0","HostPort":"80"}]}`)
			targets, err := HTTP01Targets(scripted(t, "y\n"), s.Domain, false)
			if err != nil || len(targets) != 1 {
				t.Fatal(targets, err)
			}
			if err = targets[0].Save(targets[0].Edits); err != nil {
				t.Fatal(err)
			}
			body, _ := os.ReadFile(path)
			snippet, _ := os.ReadFile(filepath.Join(sharedDir(), "acme.conf"))
			if !strings.Contains(string(body), "include /etc/nginx/conf.d/common/acme.conf;") || !strings.Contains(string(snippet), "root /var/lib/nginx/snail-acme;") {
				t.Fatal(string(body), string(snippet))
			}
		})
	}
}
