package container

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"snail_tool/internal/nginx/common"
)

func TestCustomListeners(t *testing.T) {
	for _, s := range []containerSite{{}, {Target: "5000"}, {Target: "5000", Independent: true}} {
		s.Domain = "app.example.org"
		s.Port, s.TLS = 8081, 9443
		for _, external := range []int{443, 8443, 9443} {
			s.PublicTLS = external
			for _, noRedirect := range []bool{false, true} {
				s.NoRedirect = noRedirect
				text := s.renderForTest(t)
				got, ok := decodeContainerSite(text)
				if !ok || got.Port != 8081 || got.TLS != 9443 || got.NoRedirect != noRedirect || !strings.Contains(text, "listen [::]:9443 ssl;") {
					t.Fatal(text, got)
				}
				if strings.Contains(text, common.HTTPSPortSuffix(external)+"$request_uri;") == noRedirect {
					t.Fatal(text)
				}
			}
		}
	}
	for _, p := range []int{-1, 443, 65536} {
		if _, err := (containerSite{Domain: "bad.example.org", Port: p}).render(); err == nil {
			t.Fatal(p)
		}
	}
}

func TestIdentityPreservesPortsAndLocations(t *testing.T) {
	s := containerSite{Domain: "a.example.org", Port: 8080, NoHTTPS: true}
	text := strings.Replace(s.renderForTest(t), "    root", "    # keep\n    location /other { return 204; }\n    root", 1)
	for _, change := range []func(*containerSite){
		func(next *containerSite) { next.NoHTTPS = false; next.TLS = 9443; next.PublicTLS = 8443 },
		func(next *containerSite) { next.Domain = "b.example.org" },
		func(next *containerSite) { next.NoHTTPS = true },
	} {
		next := s
		change(&next)
		out, err := changeIdentity(text, s, next)
		if err != nil {
			t.Fatal(err, text)
		}
		got, ok := decodeContainerSite(out)
		if !ok || got.Port != 8080 || got.NoHTTPS != next.NoHTTPS || got.Domain != next.Domain || !strings.Contains(out, "# keep\n    location /other { return 204; }") ||
			(!next.NoHTTPS && (got.TLS != 9443 || !strings.Contains(out, ":8443$request_uri") || !strings.Contains(out, "/"+next.Domain+"/privkey.pem"))) {
			t.Fatal(out, got)
		}
		text, s = out, next
	}
}

func TestPortSelection(t *testing.T) {
	n, err := parseNetwork(`bridge {"443/tcp":[{"HostIp":"::","HostPort":"8443"},{"HostIp":"0.0.0.0","HostPort":"8443"},{"HostPort":"9443"}],"42/udp":[{"HostPort":"42"}],"80/tcp":null}`)
	if err != nil || !slices.Equal(n.published(443), []int{8443, 9443}) || len(n.published(42)) > 0 {
		t.Fatal(n, err)
	}
	f := common.Form{V: scripted(t, "9443\n")}
	if p := n.redirectPort(&f, 443); p != 9443 || f.Err != nil {
		t.Fatal(p, f.Err)
	}
	host, err := parseNetwork("host null")
	if err != nil || host.redirectPort(&f, 9443) != 9443 {
		t.Fatal(host, err)
	}
}

func TestContainerPortWorkflow(t *testing.T) {
	for _, engine := range []string{"docker", "podman"} {
		t.Run(engine, func(t *testing.T) {
			target := fallbackFixture(t, engine)
			script := `#!/bin/sh
` + fakeWorkers + `if [ "$1" = inspect ]; then
 case "$3" in
  *NetworkMode*) echo "$NETWORK";;
  *) echo "$MOUNT";;
 esac
fi
`
			if err := os.WriteFile(filepath.Join(os.Getenv("PATH"), engine), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("NETWORK", `bridge {"8080/tcp":[{"HostPort":"80"}],"9443/tcp":[{"HostPort":"8443"}]}`)
			c := console{v: scripted(t, "app.example.org\n#1\nn\ny\n")}
			if err := c.configureContainerHTTPSFor(target, containerSite{Static: true}); err != nil {
				t.Fatal(err)
			}
			path := containerConfPath("app.example.org")
			ch, err := readChange(path, "")
			if err != nil || !strings.Contains(ch.before, "listen 8080;") {
				t.Fatal(ch, err)
			}
			host := networkInfo{mode: "host"}
			if err := host.checkPort(8080, false); err != nil {
				t.Fatal(err)
			}
			if err := host.checkPort(8080, true); err == nil {
				t.Fatal("TLS conflict was accepted")
			}
			s := containerSite{Domain: "app.example.org", Port: 8080, TLS: 443, Target: "3000"}
			text := strings.ReplaceAll(s.renderForTest(t), "443 ssl;", "443 ssl reuseport; # keep")
			if err = os.WriteFile(path, []byte(text), 0644); err != nil {
				t.Fatal(err)
			}
			for _, step := range []struct{ mode, answers, want string }{
				{"tlsPort", "9443\ny\n", ":8443$request_uri"},
				{"redirect", "y\n", "listen 8080;"},
				{"redirect", "y\n", ":8443$request_uri"},
				{"httpPort", "8001\ny\n", "listen [::]:8001;"},
			} {
				c.v = scripted(t, step.answers)
				if err = c.editPorts(target, path, text, step.mode); err != nil {
					t.Fatal(err, text)
				}
				data, err := os.ReadFile(path)
				text = string(data)
				if err != nil || !strings.Contains(text, step.want) || strings.Count(text, "9443 ssl reuseport; # keep") != 2 {
					t.Fatal(err, text)
				}
			}
		})
	}
}
