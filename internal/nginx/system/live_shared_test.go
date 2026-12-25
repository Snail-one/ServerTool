package system

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"snail_tool/internal/nginx/common"
)

// The first two hosts share settings. The third is regenerated independently.
func TestLiveSharedProxy(t *testing.T) {
	bin := os.Getenv("SNAIL_TEST_NGINX")
	if bin == "" {
		t.Skip("set SNAIL_TEST_NGINX to exercise shared includes")
	}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Real-IP") == "" || r.Header.Get("X-Forwarded-Proto") != "http" || (r.Host != "independent.example.com" && r.Header.Get("X-Custom") != "from-site") || r.Header.Get("Connection") != "close" || r.Host != r.Header.Get("X-Forwarded-Host") {
			http.Error(w, fmt.Sprint(r.Header), http.StatusBadGateway)
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer backend.Close()
	m := fixture(t)
	dir := m.root()
	sock := dir + "/proxy.sock"
	conf := "daemon off;\nerror_log stderr;\npid " + dir + "/pid;\nevents {}\nhttp {\naccess_log off;\n"
	for _, x := range []string{"client_body", "proxy", "fastcgi", "scgi", "uwsgi"} {
		conf += x + "_temp_path " + dir + "/" + x + ";\n"
	}
	conf += m.block("http") + "}\n"
	if err := os.WriteFile(m.main, []byte(conf), 0600); err != nil {
		t.Fatal(err)
	}
	names := []string{"first.example.com", "second.example.com", "independent.example.com"}
	for i, name := range names {
		s := example()
		s.Headers = "X-Custom=from-site"
		s.Name, s.Target, s.Size, s.Timeout, s.Socket, s.Buffer = name, backend.URL, 1024, 300, true, false
		if i == 1 {
			s.Size = 2
		}
		if i == 2 {
			s.Independent = true
			s.Timeout = 75
			s.Headers = ""
		}
		text, err := s.render()
		if err != nil {
			t.Fatal(err)
		}
		text = strings.NewReplacer("listen 8080;", "listen unix:"+sock+";", "listen [::]:8080;", "", "/var/log/nginx/", dir+"/").Replace(text)
		if s.Independent {
			text, err = common.RegenerateProxy(text)
			if err != nil {
				t.Fatal(err)
			}
		}
		f, err := read(filepath.Join(m.dir("http"), name+".conf"))
		if err != nil {
			t.Fatal(err)
		}
		batch, err := m.withShared([]change{f.set(text)}, true)
		if err != nil {
			t.Fatal(err)
		}
		if err = m.apply(batch); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"-e", "stderr", "-p", dir + "/", "-c", m.main}
	cmd := exec.Command(bin, args...)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Signal(syscall.SIGQUIT); _ = cmd.Wait() }()
	expect := func(host, header string, status int) {
		t.Helper()
		var last string
		for i := 0; i < 100; i++ {
			conn, err := net.DialTimeout("unix", sock, time.Second)
			if err == nil {
				_ = conn.SetDeadline(time.Now().Add(time.Second))
				fmt.Fprintf(conn, "POST / HTTP/1.0\r\nHost: %s\r\nContent-Length: 2\r\n\r\nok", host)
				data, _ := io.ReadAll(conn)
				conn.Close()
				last = string(data)
				if strings.Contains(last, "Strict-Transport-Security:") || strings.Contains(last, "Content-Security-Policy:") {
					t.Fatalf("HTTPS only headers on HTTP: %s", last)
				}
				if strings.Contains(last, fmt.Sprintf(" %d ", status)) && strings.Contains(last, header) {
					return
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("%s: expected %d %q, response %q", host, status, header, last)
	}
	for _, name := range names {
		expect(name, "X-Content-Type-Options: nosniff", 200)
	}
	m.check = func() error { return exec.Command(bin, append(args, "-t")...).Run() }
	m.reload = func() error { return cmd.Process.Signal(syscall.SIGHUP) }
	security, err := read(filepath.Join(m.dir("common"), "ssl.conf"))
	if err != nil {
		t.Fatal(err)
	}
	client, err := read(filepath.Join(m.dir("common"), "proxy.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if err = m.apply([]change{security.set(security.Text + "add_header X-Shared active always;\n"), client.set(strings.Replace(client.Text, "client_max_body_size 1G;", "client_max_body_size 1;", 1))}); err != nil {
		t.Fatal(err)
	}
	expect(names[0], "X-Shared: active", 413)
	expect(names[1], "X-Shared: active", 200)
	expect(names[2], "X-Content-Type-Options: nosniff", 200)
}
