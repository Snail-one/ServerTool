package container

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Set NGINX_TEST_BIN to run an isolated nginx instance with temporary files.
func TestLiveSitePorts(t *testing.T) {
	bin := os.Getenv("NGINX_TEST_BIN")
	if bin == "" {
		t.Skip("set NGINX_TEST_BIN to run the local nginx smoke test")
	}
	dir := t.TempDir()
	var ports []int
	var listeners []net.Listener
	for range 2 {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		listeners = append(listeners, l)
		ports = append(ports, l.Addr().(*net.TCPAddr).Port)
		if checkHostPort(ports[len(ports)-1]) == nil {
			t.Fatal("occupied port was accepted")
		}
	}
	cert, key := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if out, err := exec.Command("openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1", "-subj", "/CN=localhost", "-addext", "subjectAltName=IP:127.0.0.1", "-keyout", key, "-out", cert).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	s := containerSite{Domain: "app.example.org", Port: ports[0], TLS: ports[1]}
	text := strings.NewReplacer("/etc/nginx/certs/app.example.org/fullchain.pem", cert, "/etc/nginx/certs/app.example.org/privkey.pem", key, "/usr/share/nginx/html", dir, "listen [::]:", "listen [::1]:", "listen "+fmt.Sprint(s.Port), "listen 127.0.0.1:"+fmt.Sprint(s.Port), "listen "+fmt.Sprint(s.TLS), "listen 127.0.0.1:"+fmt.Sprint(s.TLS)).Replace(s.renderForTest(t))
	conf := "daemon off; master_process off; error_log stderr; pid nginx.pid; events {} http { access_log off; client_body_temp_path body; proxy_temp_path proxy; fastcgi_temp_path fcgi; uwsgi_temp_path uwsgi; scgi_temp_path scgi;\n" + text + "}\n"
	for name, data := range map[string]string{"nginx.conf": conf, "check": "ok"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(bin, "-p", dir, "-e", "stderr", "-c", "nginx.conf")
	var logs bytes.Buffer
	cmd.Stderr = &logs
	// Release the reserved test ports immediately before starting nginx.
	for _, l := range listeners {
		l.Close()
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
		if t.Failed() {
			t.Log(logs.String())
		}
	}()
	roots := x509.NewCertPool()
	pem, err := os.ReadFile(cert)
	if err != nil || !roots.AppendCertsFromPEM(pem) {
		t.Fatal("failed to load temporary certificate", err)
	}
	client := http.Client{Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}}
	defer client.CloseIdleConnections()
	var resp *http.Response
	for range 50 {
		resp, err = client.Get(fmt.Sprintf("http://127.0.0.1:%d/check?q=1", s.Port))
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	want := fmt.Sprintf("https://127.0.0.1:%d/check?q=1", s.TLS)
	if resp.StatusCode != 301 || resp.Header.Get("Location") != want {
		t.Fatal(resp.Status, resp.Header)
	}
	resp, err = client.Get(want)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || string(data) != "ok" {
		t.Fatal(err, string(data))
	}
}
