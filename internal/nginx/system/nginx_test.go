package system

import (
	"errors"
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
	"snail_tool/internal/storage"
)

func example() site {
	return site{Name: "app.example.org", Kind: "proxy", Target: "3000", Port: 8080, TLS: 8443, Host: true, Size: 100, Timeout: 60, Buffer: true}
}
func TestRender(t *testing.T) {
	s := example()
	s.Target = "3000|127.0.0.1:4000"
	s.Routes = "/api/=https://example.org"
	s.Headers = "X-App=example"
	s.Allow = "127.0.0.1,10.0.0.0/8"
	s.Rate = 5
	s.Cache = 10
	text, e := s.render()
	if e != nil {
		t.Fatal(e)
	}
	for _, want := range []string{"upstream snail_", "server 127.0.0.1:3000;", "location /api/", "proxy_ssl_server_name on;", "deny all;", "proxy_cache_valid 200 10m;", "limit_req_zone"} {
		if !strings.Contains(text, want) {
			t.Fatal(want)
		}
	}
	if got, ok := decode(text); !ok {
		t.Fatal("native parse failed")
	} else {
		if got.Name != s.Name || got.Kind != s.Kind || got.Port != s.Port || got.Size != s.Size || got.Timeout != s.Timeout || got.Buffer != s.Buffer || got.Rate != s.Rate || got.Cache != s.Cache || got.Routes != s.Routes || got.Headers != s.Headers || got.Allow != s.Allow {
			t.Fatalf("parsed fields differ:\nwant=%+v\ngot =%+v", s, got)
		}
		if parsed, err := common.InspectSource(text, "site.conf", "http"); err != nil || parsed.UpstreamRef == "" || parsed.Target != "http://"+parsed.UpstreamRef {
			t.Fatalf("upstream reference not recognized: %+v %v", parsed, err)
		}
		if !got.Local.Size || !got.Local.Timeout || !got.Local.Buffer {
			t.Fatalf("explicit overrides should be detected: %+v", got.Local)
		}
	}
	if _, ok := decode(text + "# edit"); !ok {
		t.Fatal("manual comment edit broke native parsing")
	}
	for _, bad := range []string{"0", "65536", "x;return", "a\nb", "http://user@host", "https://host/abc", "a:12345;", "https://x:0", "x:123|;", "x$host"} {
		s.Target = bad
		if _, e := s.render(); e == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
func fixture(t *testing.T) manager {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ssl.Root = filepath.Join(dir, "certs")
	ssl.AcmeHome = filepath.Join(dir, "acme")
	ssl.AcmeWebroot = filepath.Join(dir, "acme-webroot")
	m := manager{cronPath: filepath.Join(t.TempDir(), "snail-nginx-acme"), main: filepath.Join(dir, "nginx.conf"), store: storage.BackupStore{Root: t.TempDir(), Module: "nginx"}, check: func() error { return nil }, reload: func() error { return nil }}
	if e := os.WriteFile(m.main, []byte("events {}\nhttp {\n}\n"), 0640); e != nil {
		t.Fatal(e)
	}
	return m
}
func TestTransaction(t *testing.T) {
	for _, failure := range []string{"check", "reload", "stale", "none"} {
		t.Run(failure, func(t *testing.T) {
			m := fixture(t)
			batch, e := m.newConfig("http", "demo", "server {}\n")
			if e != nil || len(batch) != 3 || batch[0].After.Path != m.fallbackPath() {
				t.Fatal(e)
			}
			reloads := 0
			m.reload = func() error {
				reloads++
				if failure == "reload" && reloads == 1 {
					return errors.New("reload")
				}
				return nil
			}
			if failure == "check" {
				m.check = func() error { return errors.New("bad") }
			}
			if failure == "stale" {
				if e = os.WriteFile(m.main, []byte("# concurrent"), 0640); e != nil {
					t.Fatal(e)
				}
			}
			e = m.apply(batch)
			if failure == "none" {
				if e != nil || reloads != 1 {
					t.Fatal(e, reloads)
				}
				list, e := m.history()
				if e != nil || len(list) != 1 {
					t.Fatal(e, list)
				}
				undo, e := m.restore(list[0].Path)
				if e != nil {
					t.Fatal(e)
				}
				if e = m.apply(undo); e != nil {
					t.Fatal(e)
				}
			} else if e == nil {
				t.Fatal("wanted failure")
			}
			if failure == "reload" && reloads != 2 || failure == "check" && reloads != 0 {
				t.Fatal(reloads)
			}
			for _, change := range batch[:2] {
				f, e := read(change.Before.Path)
				if e != nil || f.Exists {
					t.Fatal(e, f)
				}
			}
			main, e := read(m.main)
			if e != nil || main.Mode != 0640 {
				t.Fatal(e, main)
			}
			want := batch[2].Before.Text
			if failure == "stale" {
				want = "# concurrent"
			}
			if main.Text != want {
				t.Fatal(main)
			}
		})
	}
}
func TestToggleAndHistory(t *testing.T) {
	m := fixture(t)
	batch, e := m.newConfig("http", "example", "server {}")
	if e != nil {
		t.Fatal(e)
	}
	if e = m.apply(batch); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 22; i++ {
		files, e := m.list()
		files = m.siteFiles(files)
		if e != nil || len(files) != 1 {
			t.Fatal(e, files)
		}
		if strings.HasSuffix(files[0].Path, ".off") != (i%2 == 1) {
			t.Fatal(files)
		}
		moves, e := toggle(files)
		if e != nil {
			t.Fatal(e)
		}
		if e = m.apply(moves); e != nil {
			t.Fatal(e)
		}
	}
	hist, e := m.history()
	if e != nil || len(hist) != 2*storage.MaxBackupSnapshots {
		t.Fatal(e, len(hist))
	}
}
func TestRealNginx(t *testing.T) {
	bin := os.Getenv("SNAIL_TEST_NGINX")
	if bin == "" {
		t.Skip("set SNAIL_TEST_NGINX to test against a local binary")
	}
	testFallbackPorts(t)
	m := fixture(t)
	dir := m.root()
	cert, key := dir+"/cert.pem", dir+"/key.pem"
	if out, e := exec.Command("openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-subj", "/CN=example.org", "-days", "1", "-keyout", key, "-out", cert).CombinedOutput(); e != nil {
		t.Fatal(e, string(out))
	}
	module := os.Getenv("SNAIL_TEST_STREAM")
	prefix := ""
	if module != "" {
		prefix = "load_module " + module + ";\n"
	}
	main := prefix + "error_log stderr;\npid " + dir + "/nginx.pid;\nevents {}\nhttp {\naccess_log off;\n"
	for _, x := range []string{"client_body", "proxy", "fastcgi", "scgi", "uwsgi"} {
		main += x + "_temp_path " + dir + "/" + x + ";\n"
	}
	if e := os.WriteFile(m.main, []byte(main+"}\n"), 0600); e != nil {
		t.Fatal(e)
	}
	m.check = func() error {
		out, e := exec.Command(bin, "-e", "stderr", "-p", dir+"/", "-t", "-c", m.main).CombinedOutput()
		if e != nil || strings.Contains(string(out), "[warn]") {
			return fmt.Errorf("%v %s", e, out)
		}
		return nil
	}
	kinds := []string{"proxy", "static", "spa", "index", "proxy", "proxy"}
	if module != "" {
		kinds = append(kinds, "tcp", "udp")
	}
	for i, kind := range kinds {
		s := example()
		s.Kind = kind
		s.Name = fmt.Sprintf("test%d.example.org", i)
		s.Target = dir
		group := "http"
		if i == 0 {
			s.Cert = cert
			s.Key = key
			s.Redirect = true
			s.Target = "3000|4000"
			s.Routes = "/api/=8081"
			s.Cache = 1
			s.Rate = 2
		}
		if i == 4 || i == 5 {
			s.Cert, s.Key, s.Redirect = cert, key, true
			s.Size, s.Timeout, s.Buffer = 1024, 300, false
			s.Socket = true
			s.Target = "http://127.0.0.1:9090"
			s.Allow = "127.0.0.1"
			s.Auth = dir + "/passwd"
		}
		if s.stream() {
			group = "stream"
			s.Port = 9100
			s.Target = "127.0.0.1:9000"
		}
		text, e := s.render()
		if e != nil {
			t.Fatal(e)
		}
		text = strings.NewReplacer("/var/log/nginx/", dir+"/", "/var/cache/", dir+"/").Replace(text)
		batch, e := m.newConfig(group, s.Name, text)
		if e != nil {
			t.Fatal(e)
		}
		if e = m.apply(batch); e != nil {
			t.Fatalf("%s: %v", kind, e)
		}
	}
	mainFile, e := read(m.main)
	if e != nil {
		t.Fatal(e)
	}
	if e = m.apply([]change{mainFile.set("broken;")}); e == nil {
		t.Fatal("accepted broken configuration")
	}
	if e = m.check(); e != nil {
		t.Fatal(e)
	}
}

// Use a private Unix socket so the test never exposes a network listener.
func TestLiveReload(t *testing.T) {
	bin := os.Getenv("SNAIL_TEST_NGINX")
	if bin == "" {
		t.Skip("set SNAIL_TEST_NGINX to exercise a running instance")
	}
	m := fixture(t)
	dir := m.root()
	sock := dir + "/test.sock"
	conf := "daemon off;\nerror_log stderr;\npid " + dir + "/pid;\nevents {}\nhttp {\naccess_log off;\n"
	for _, x := range []string{"client_body", "proxy", "fastcgi", "scgi", "uwsgi"} {
		conf += x + "_temp_path " + dir + "/" + x + ";\n"
	}
	conf += "server { listen unix:" + sock + "; location / { return 200 before; } }\n}\n"
	if e := os.WriteFile(m.main, []byte(conf), 0600); e != nil {
		t.Fatal(e)
	}
	args := []string{"-e", "stderr", "-p", dir + "/", "-c", m.main}
	cmd := exec.Command(bin, args...)
	cmd.Stderr = os.Stderr
	if e := cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { _ = cmd.Process.Signal(syscall.SIGQUIT); _ = cmd.Wait() }()
	expect := func(want string) error {
		for i := 0; i < 100; i++ {
			conn, e := net.DialTimeout("unix", sock, time.Second)
			if e == nil {
				_ = conn.SetDeadline(time.Now().Add(time.Second))
				fmt.Fprint(conn, "GET / HTTP/1.0\r\nHost: localhost\r\n\r\n")
				b, _ := io.ReadAll(conn)
				conn.Close()
				if strings.HasSuffix(string(b), want) {
					return nil
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		return fmt.Errorf("missing response %s", want)
	}
	if e := expect("before"); e != nil {
		t.Fatal(e)
	}
	m.check = func() error { return exec.Command(bin, append(args, "-t")...).Run() }
	m.reload = func() error {
		if e := cmd.Process.Signal(syscall.SIGHUP); e != nil {
			return e
		}
		return expect("after")
	}
	f, e := read(m.main)
	if e != nil {
		t.Fatal(e)
	}
	if e = m.apply([]change{f.set(strings.Replace(conf, "before", "after", 1))}); e != nil {
		t.Fatal(e)
	}
	f, e = read(m.main)
	if e != nil {
		t.Fatal(e)
	}
	if e = m.apply([]change{f.set("invalid;")}); e == nil {
		t.Fatal("invalid configuration accepted")
	}
	if e = expect("after"); e != nil {
		t.Fatal(e)
	}
}

func TestAttachAfterExistingSites(t *testing.T) {
	m := fixture(t)
	src := "events {}\nhttp { # }\n server { location / { return 200 'a}'; } }\n include conf.d/*.conf;\n}\n"
	if e := os.WriteFile(m.main, []byte(src), 0644); e != nil {
		t.Fatal(e)
	}
	changes, e := m.attach("http")
	if e != nil {
		t.Fatal(e)
	}
	out := changes[0].After.Text
	if strings.Index(out, m.block("http")) < strings.Index(out, "conf.d") || strings.Replace(out, m.block("http"), "", 1) != src {
		t.Fatal(out)
	}
}
func TestStreamPortConflict(t *testing.T) {
	m := fixture(t)
	a := example()
	b := a
	b.Name = "db"
	b.Kind = "tcp"
	b.Target = "127.0.0.1:3306"
	makeChange := func(s site) change {
		text, e := s.render()
		if e != nil {
			t.Fatal(e)
		}
		return file{Path: m.dir("http") + "/" + s.Name + ".conf"}.set(text)
	}
	if m.checkListeners([]change{makeChange(a), makeChange(b)}) == nil {
		t.Fatal("TCP conflicts with HTTP")
	}
	b.Kind = "udp"
	if e := m.checkListeners([]change{makeChange(a), makeChange(b)}); e != nil {
		t.Fatal(e)
	}
}
