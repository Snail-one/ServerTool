package system

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/ui"
)

func TestRegenerateIndependent(t *testing.T) {
	for _, target := range []string{"3000", "3000|127.0.0.1:4000", "https://app.example.org:9000"} {
		for _, redirect := range []bool{false, true} {
			s := example()
			s.Target, s.Independent, s.Redirect, s.Cert, s.Key = target, true, redirect, "/my/cert.pem", "/my/private.key"
			before, err := s.render()
			if err != nil {
				t.Fatal(err)
			}
			got, err := common.RegenerateProxy(before)
			if err != nil {
				t.Fatal(err)
			}
			s.Timeout, s.Size, s.Socket, s.Buffer = 300, 1024, true, false
			want, err := s.render()
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Fatalf("different from default independent template: %s", got)
			}
			again, err := common.RegenerateProxy(got)
			if err != nil || again != got {
				t.Fatalf("non-idempotent: %v", err)
			}
		}
	}
}

func TestRegenerateMenu(t *testing.T) {
	for _, tc := range []struct {
		name, script  string
		changed, fail bool
	}{
		{"all", "r\na\ny\n\nq\n", true, false},
		{"subset", "r\n1,1-2\ny\n\nq\n", true, false},
		{"detail", "2\nr\ny\n\nq\nq\n", true, false},
		{"cancel", "r\na\nn\nq\n", false, false},
		{"rollback", "r\na\ny\n\nq\n", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := fixture(t)
			write := func(path, text string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0644); err != nil {
					t.Fatal(err)
				}
			}
			reloads := 0
			m.reload = func() error { reloads++; return nil }
			if tc.fail {
				m.check = func() error { return errors.New("test failure") }
			}
			before := map[string]string{}
			for _, name := range []string{"a-shared", "b-site", "c-off", "d-custom", "e-static", "f-partial"} {
				s := example()
				s.Name = name + ".example.org"
				s.Independent = true
				if name == "a-shared" || name == "f-partial" {
					s.Independent = false
					s.Size, s.Timeout, s.Buffer = 1024, 300, false
					s.Local.Size = name == "f-partial"
				}
				if name == "e-static" {
					s.Kind = "static"
					s.Target = "/var/www"
				}
				text, err := s.render()
				if err != nil {
					t.Fatal(err)
				}
				if name == "d-custom" {
					text = strings.Replace(text, "location / {", "location /admin { deny all; }\n    location / {", 1)
				}
				path := filepath.Join(m.dir("http"), name+".conf")
				if name == "c-off" {
					path += ".off"
				}
				before[path] = text
			}
			before[m.upgradePath()] = common.UpgradeMap
			before[m.fallbackPath()] = fallbackConfig
			before[filepath.Join(m.dir("common"), "proxy.conf")] = "proxy_read_timeout 123s;\n"
			for path, text := range before {
				write(path, text)
			}
			c := console{manager: m, v: scripted(t, tc.script)}
			if err := c.sites(); !errors.Is(err, ui.ErrReturnToMenu) {
				t.Fatal(err)
			}
			for path, prior := range before {
				now, err := read(path)
				if err != nil {
					t.Fatal(err)
				}
				name := filepath.Base(path)
				change := tc.changed && (name == "b-site.conf" || name == "c-off.conf.off" && tc.name != "detail")
				if change != (now.Text != prior) || change && !strings.Contains(now.Text, "proxy_read_timeout 300s;") {
					t.Errorf("unexpected result for %s", name)
				}
			}
			if tc.changed && reloads != 1 || !tc.changed && reloads != 0 {
				t.Fatal(reloads)
			}
		})
	}
}
