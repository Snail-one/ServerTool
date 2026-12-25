package system

import (
	"crypto/tls"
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
	"snail_tool/internal/ui"
)

func TestFallbackMenuAndReuse(t *testing.T) {
	m := fixture(t)
	c := console{manager: m, v: scripted(t, "a\n4\n0\nq\n")}
	if err := c.sites(); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.fallbackPath()); !os.IsNotExist(err) {
		t.Fatal("cancel created fallback")
	}
	c.v = scripted(t, "a\n4\ny\n\nq\n")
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

func captureSitesOutput(t *testing.T, m manager, answers string) string {
	t.Helper()
	t.Setenv("NO_COLOR", "1")
	c := console{manager: m, v: scripted(t, answers)}
	output, err := os.CreateTemp(t.TempDir(), "sites-output")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	previous := os.Stdout
	os.Stdout = output
	runErr := c.sites()
	os.Stdout = previous
	if !errors.Is(runErr, ui.ErrReturnToMenu) {
		t.Fatalf("sites() error = %v", runErr)
	}
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func attachHTTP(t *testing.T, m manager) {
	t.Helper()
	main, err := read(m.main)
	if err != nil {
		t.Fatal(err)
	}
	next := strings.Replace(main.Text, "http {\n", "http {\n"+m.block("http")+"\n", 1)
	if err := os.WriteFile(m.main, []byte(next), main.Mode); err != nil {
		t.Fatal(err)
	}
}

func writeFallbackFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func outdatedFallbackTemplate() string {
	body := strings.Replace(common.FallbackTemplateBody(fallbackConfig), "return 444;", "return 403;", 1)
	return common.MarkFallbackTemplate(body)
}

func TestFallbackMenuHidesCreateWhenCurrent(t *testing.T) {
	m := fixture(t)
	attachHTTP(t, m)
	writeFallbackFile(t, m.fallbackPath(), fallbackConfig)
	text := captureSitesOutput(t, m, "a\nq\nq\n")
	if !strings.Contains(text, "已接入") {
		t.Fatalf("missing current fallback status:\n%s", text)
	}
	for _, hidden := range []string{"创建默认兜底配置", "恢复默认兜底配置", "接入默认兜底配置", "恢复默认兜底模板", "e   启用默认兜底配置"} {
		if strings.Contains(text, hidden) {
			t.Fatalf("current fallback should not show %q:\n%s", hidden, text)
		}
	}
}

func TestFallbackResetOutdatedAndCustom(t *testing.T) {
	oldTemplate := outdatedFallbackTemplate()
	t.Run("outdated", func(t *testing.T) {
		m := fixture(t)
		attachHTTP(t, m)
		writeFallbackFile(t, m.fallbackPath(), oldTemplate)
		text := captureSitesOutput(t, m, "a\nq\nq\n")
		for _, want := range []string{"默认模板已更新", "4   恢复默认兜底配置"} {
			if !strings.Contains(text, want) {
				t.Fatalf("menu missing %q:\n%s", want, text)
			}
		}
		output := captureSitesOutput(t, m, "a\n4\ny\n\nq\n")
		if !strings.Contains(output, "+# ServerTool default fallback sha256:") {
			t.Fatalf("restore did not show diff:\n%s", output)
		}
		f, err := read(m.fallbackPath())
		if err != nil || f.Text != fallbackConfig {
			t.Fatal("outdated fallback not restored", err)
		}
		history, err := m.history()
		if err != nil || len(history) == 0 {
			t.Fatal("fallback restore was not backed up", err)
		}
	})
	t.Run("custom", func(t *testing.T) {
		m := fixture(t)
		attachHTTP(t, m)
		writeFallbackFile(t, m.fallbackPath(), "# custom\n")
		text := captureSitesOutput(t, m, "a\nq\nq\n")
		for _, want := range []string{"同名文件，需核对", "4   恢复默认兜底配置"} {
			if !strings.Contains(text, want) {
				t.Fatalf("menu missing %q:\n%s", want, text)
			}
		}
		output := captureSitesOutput(t, m, "a\n4\ny\n\nq\n")
		if !strings.Contains(output, "-# custom") || !strings.Contains(output, "+# ServerTool default fallback sha256:") {
			t.Fatalf("restore did not show diff:\n%s", output)
		}
		f, err := read(m.fallbackPath())
		if err != nil || f.Text != fallbackConfig {
			t.Fatal("custom fallback not reset", err)
		}
		history, err := m.history()
		if err != nil || len(history) == 0 {
			t.Fatal("custom fallback reset was not backed up", err)
		}
		saved, err := loadBatch(history[0].Path)
		if err != nil || len(saved) == 0 || saved[0].Before.Text != "# custom\n" {
			t.Fatalf("backup did not preserve custom fallback: %+v %v", saved, err)
		}
	})
	t.Run("rollback", func(t *testing.T) {
		m := fixture(t)
		attachHTTP(t, m)
		writeFallbackFile(t, m.fallbackPath(), "# custom\n")
		m.check = func() error { return errors.New("nginx -t failed") }
		captureSitesOutput(t, m, "a\n4\ny\n\nq\n")
		f, err := read(m.fallbackPath())
		if err != nil || f.Text != "# custom\n" {
			t.Fatalf("failed restore did not roll back: %v", err)
		}
	})
}

func TestFallbackDisabledRestoreAndEnable(t *testing.T) {
	m := fixture(t)
	attachHTTP(t, m)
	offPath := m.fallbackPath() + ".off"
	writeFallbackFile(t, offPath, fallbackConfig)
	text := captureSitesOutput(t, m, "q\n")
	for _, want := range []string{"已停用", "e   启用默认兜底配置"} {
		if !strings.Contains(text, want) {
			t.Fatalf("disabled menu missing %q:\n%s", want, text)
		}
	}
	submenu := captureSitesOutput(t, m, "a\nq\nq\n")
	if strings.Contains(submenu, "恢复默认兜底模板") {
		t.Fatalf("current disabled fallback should not offer restore:\n%s", submenu)
	}
	captureSitesOutput(t, m, "e\ny\n\nq\n")
	f, err := read(m.fallbackPath())
	if err != nil || f.Text != fallbackConfig {
		t.Fatal("disabled fallback not enabled", err)
	}
	if _, err := os.Stat(offPath); !os.IsNotExist(err) {
		t.Fatal("disabled fallback still exists", err)
	}
}

func TestFallbackDisabledOutdatedRestoreStaysDisabled(t *testing.T) {
	m := fixture(t)
	attachHTTP(t, m)
	offPath := m.fallbackPath() + ".off"
	writeFallbackFile(t, offPath, outdatedFallbackTemplate())
	text := captureSitesOutput(t, m, "a\nq\nq\n")
	for _, want := range []string{"已停用", "4   恢复默认兜底模板", "e   启用默认兜底配置"} {
		if !strings.Contains(text, want) {
			t.Fatalf("disabled outdated menu missing %q:\n%s", want, text)
		}
	}
	captureSitesOutput(t, m, "a\n4\ny\n\nq\n")
	f, err := read(offPath)
	if err != nil || f.Text != fallbackConfig {
		t.Fatal("disabled outdated fallback not restored", err)
	}
	if _, err := os.Stat(m.fallbackPath()); !os.IsNotExist(err) {
		t.Fatal("restoring disabled fallback enabled it", err)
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
