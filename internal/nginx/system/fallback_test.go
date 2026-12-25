package system

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"snail_tool/internal/ui"
)

func TestFallbackMenuAndReuse(t *testing.T) {
	m := fixture(t)
	c := console{manager: m, v: scripted(t, "d\n0\nq\n")}
	if err := c.sites(); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.fallbackPath()); !os.IsNotExist(err) {
		t.Fatal("cancel created fallback")
	}
	c.v = scripted(t, "d\ny\n\nd\n\nq\n")
	if err := c.sites(); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	f, err := read(m.fallbackPath())
	if err != nil || f.Text != fallbackConfig {
		t.Fatal("missing fallback", err)
	}
	main, err := read(m.main)
	if err != nil || strings.Count(main.Text, m.block("http")) != 1 {
		t.Fatal(err, main)
	}
	history, err := m.history()
	if err != nil || len(history) != 1 {
		t.Fatalf("unexpected snapshots: %v %v", history, err)
	}
	batch, err := m.newConfig("http", "app.example.org", "server {}")
	if err != nil || len(batch) != 1 || batch[0].After.Path == f.Path {
		t.Fatal(err, batch)
	}
	if err := os.WriteFile(f.Path, []byte("# custom"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.newConfig("http", "other", "server {}"); err == nil {
		t.Fatal("ignored custom file")
	}
	if err := c.createFallback(); err == nil {
		t.Fatal("accepted custom file")
	}
	if got, _ := os.ReadFile(f.Path); string(got) != "# custom" {
		t.Fatal("overwrote existing file")
	}
}

func TestFallbackStreamConflict(t *testing.T) {
	m := fixture(t)
	s := example()
	s.Kind, s.Target, s.Port = "tcp", "127.0.0.1:9000", 443
	text, err := s.render()
	if err != nil {
		t.Fatal(err)
	}
	batch, err := m.newConfig("stream", "tcp", text)
	if err != nil || len(batch) != 2 || batch[0].After.Path == m.fallbackPath() {
		t.Fatal(err, batch)
	}
	fallback, err := m.fallbackChange()
	if err != nil {
		t.Fatal(err)
	}
	if err := m.checkListeners(append(batch, fallback...)); err == nil {
		t.Fatal("missed TCP 443 conflict")
	}
}

// Use loopback on unprivileged ports for integration tests only.
func testFallbackPorts(t *testing.T) (string, string) {
	t.Helper()
	var addr []string
	for i := 0; i < 2; i++ {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		addr = append(addr, l.Addr().String())
	}
	original := fallbackConfig
	t.Cleanup(func() { fallbackConfig = original })
	fallbackConfig = strings.NewReplacer(
		"listen 80 ", "listen "+addr[0]+" ",
		"listen 443 ", "listen "+addr[1]+" ",
		"listen [::]:80 ", "listen [::1]"+strings.TrimPrefix(addr[0], "127.0.0.1")+" ",
		"listen [::]:443 ", "listen [::1]"+strings.TrimPrefix(addr[1], "127.0.0.1")+" ",
	).Replace(original)
	return addr[0], addr[1]
}

func TestLiveFallback(t *testing.T) {
	bin := os.Getenv("SNAIL_TEST_NGINX")
	if bin == "" {
		t.Skip("set SNAIL_TEST_NGINX to test HTTP and TLS refusals")
	}
	httpAddr, tlsAddr := testFallbackPorts(t)
	m := fixture(t)
	dir := m.root()
	conf := "daemon off;\nerror_log stderr;\npid " + dir + "/pid;\nevents {}\nhttp {\naccess_log off;\n"
	for _, x := range []string{"client_body", "proxy", "fastcgi", "scgi", "uwsgi"} {
		conf += x + "_temp_path " + dir + "/" + x + ";\n"
	}
	conf += fallbackConfig + "server { listen " + httpAddr + "; server_name known.example; return 200 matched; }\n}\n"
	if err := os.WriteFile(m.main, []byte(conf), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-e", "stderr", "-p", dir+"/", "-c", m.main)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Signal(syscall.SIGQUIT); _ = cmd.Wait() }()
	request := func(host string) string {
		t.Helper()
		for i := 0; i < 100; i++ {
			conn, err := net.DialTimeout("tcp", httpAddr, time.Second)
			if err != nil {
				time.Sleep(20 * time.Millisecond)
				continue
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(time.Second))
			fmt.Fprintf(conn, "GET / HTTP/1.0\r\nHost: %s\r\n\r\n", host)
			b, err := io.ReadAll(conn)
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		t.Fatal("Nginx did not start")
		return ""
	}
	if !strings.HasSuffix(request("known.example"), "matched") || request("unknown.example") != "" || request("127.0.0.1") != "" {
		t.Fatal("unexpected HTTP fallback response")
	}
	for _, name := range []string{"unknown.example", "127.0.0.1"} {
		// A literal IP omits SNI. Neither handshake should reach certificate verification.
		conn, err := tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", tlsAddr, &tls.Config{ServerName: name})
		if err == nil {
			conn.Close()
			t.Fatal("unexpected TLS connection", name)
		}
		if !strings.Contains(err.Error(), "unrecognized name") {
			t.Fatal(err)
		}
	}
}
