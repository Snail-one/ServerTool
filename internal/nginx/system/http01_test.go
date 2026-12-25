package system

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
)

func TestHTTP01SystemTransaction(t *testing.T) {
	m := fixture(t)
	attachHTTP(t, m)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	if err := os.MkdirAll(m.dir("http"), 0755); err != nil {
		t.Fatal(err)
	}
	s := example()
	s.Kind, s.Target, s.Port = "static", "/srv/www", 80
	src, err := s.render()
	if err != nil || strings.Contains(src, "acme") {
		t.Fatal(err, src)
	}
	path := filepath.Join(m.dir("http"), "site.conf")
	if err = os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	shared := filepath.Join(m.dir("common"), common.ACMEFile)
	for _, fail := range []bool{true, false} {
		m.check = func() error {
			if fail {
				return fmt.Errorf("invalid")
			}
			return nil
		}
		c := console{manager: m, v: scripted(t, "y\n")}
		targets, err := c.http01Targets(s.Name, false)
		if err != nil || len(targets) != 1 {
			t.Fatal(err, targets)
		}
		target := targets[0]
		if err = target.Save(target.Edits); (err != nil) != fail {
			t.Fatal(err)
		}
		got, _ := read(path)
		part, _ := read(shared)
		if fail {
			if got.Text != src || part.Exists {
				t.Fatal("incomplete rollback")
			}
		} else if !strings.Contains(got.Text, "include snailtool/common/acme.conf;") || part.Text != common.HTTP01Snippet(ssl.AcmeWebroot) {
			t.Fatal(got, part)
		}
	}
}

func TestLiveHTTP01(t *testing.T) {
	bin := os.Getenv("SNAIL_TEST_NGINX")
	if bin == "" {
		t.Skip("set SNAIL_TEST_NGINX")
	}
	m := fixture(t)
	dir := m.root()
	sock := filepath.Join(dir, "challenge.sock")
	tokenDir := filepath.Join(ssl.AcmeWebroot, common.ChallengePath)
	if err := os.MkdirAll(tokenDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tokenDir, "token"), []byte("token-value"), 0644); err != nil {
		t.Fatal(err)
	}
	inst := common.HTTP01Instance{Dir: m.dir("common"), IncludeDir: common.SystemDir, Root: ssl.AcmeWebroot, HostRoot: ssl.AcmeWebroot, Port: 80}
	src := "server { listen 80; server_name app.example.org; location / {return 308 https://app.example.org$request_uri;} }"
	plan, err := inst.Target(common.Edit{Path: filepath.Join(m.dir("http"), "test.conf"), Exists: true, Before: src}, "app.example.org", false)
	if err != nil || plan == nil {
		t.Fatal(err)
	}
	for _, edit := range plan.Edits {
		if err = os.MkdirAll(filepath.Dir(edit.Path), 0755); err != nil {
			t.Fatal(err)
		}
		text := strings.Replace(edit.After, "listen 80;", "listen unix:"+sock+";", 1)
		if err = os.WriteFile(edit.Path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	conf := "daemon off; error_log stderr; pid " + dir + "/pid; events {} http { access_log off;\n"
	for _, x := range []string{"client_body", "proxy", "fastcgi", "scgi", "uwsgi"} {
		conf += x + "_temp_path " + dir + "/" + x + ";\n"
	}
	if err = os.WriteFile(m.main, []byte(conf+m.block("http")+"}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-e", "stderr", "-p", dir+"/", "-c", m.main)
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Signal(syscall.SIGQUIT); _ = cmd.Wait() }()
	for path, want := range map[string]string{common.ChallengePath + "token": "token-value", "/": " 308 "} {
		var conn net.Conn
		for i := 0; i < 100; i++ {
			conn, err = net.DialTimeout("unix", sock, time.Second)
			if err == nil {
				break
			}
			time.Sleep(time.Millisecond * 10)
		}
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetDeadline(time.Now().Add(time.Second))
		fmt.Fprintf(conn, "GET %s HTTP/1.0\r\nHost: app.example.org\r\n\r\n", path)
		data, err := io.ReadAll(conn)
		conn.Close()
		if err != nil || !strings.Contains(string(data), want) {
			t.Fatalf("%s %s %v", path, data, err)
		}
	}
}
