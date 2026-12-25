package container

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContainerSiteToggleAndListState(t *testing.T) {
	target := fallbackFixture(t, "docker")
	path := containerConfPath("app.example.com")
	text := containerSite{Domain: "app.example.com", CertDomain: "app.example.com", Target: "8080"}.renderForTest(t)
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	list, err := containerSiteConfigs()
	if err != nil || list.managed != 1 || len(list.rows) != 1 || list.rows[0].State != "启用" {
		t.Fatalf("initial list = %+v, %v", list, err)
	}
	changes, err := containerToggleChanges([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	c := console{v: scripted(t, "y\n")}
	if err := c.confirmConfigs(target, changes); err != nil {
		t.Fatal(err)
	}
	disabled := path + ".off"
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("enabled path still exists: %v", err)
	}
	if data, err := os.ReadFile(disabled); err != nil || string(data) != text {
		t.Fatalf("disabled config = %q, %v", data, err)
	}
	list, err = containerSiteConfigs()
	if err != nil || list.managed != 1 || len(list.rows) != 1 || list.rows[0].State != "停用" {
		t.Fatalf("disabled list = %+v, %v", list, err)
	}
	changes, err = containerToggleChanges([]string{disabled})
	if err != nil {
		t.Fatal(err)
	}
	c.v = scripted(t, "y\n")
	if err := c.confirmConfigs(target, changes); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestContainerHTTPOnlySiteRenderAndDecode(t *testing.T) {
	for _, site := range []containerSite{
		{Domain: "app.example.org", Target: "8080", NoHTTPS: true},
		{Domain: "static.example.org", NoHTTPS: true},
	} {
		text, err := site.render()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(text, "ssl_certificate") || strings.Contains(text, "listen 443") || strings.Contains(text, "listen [::]:443") {
			t.Fatalf("HTTP-only site contains TLS config:\n%s", text)
		}
		if !strings.Contains(text, "listen 80;") {
			t.Fatalf("HTTP-only site missing port 80:\n%s", text)
		}
		decoded, ok := decodeContainerSite(text)
		if !ok || !decoded.NoHTTPS || decoded.Target != site.Target || decoded.Domain != site.Domain {
			t.Fatalf("decode = %+v, %t", decoded, ok)
		}
	}
}

func TestContainerGlobalHTTPSettingEdit(t *testing.T) {
	target := fallbackFixture(t, "docker")
	c := console{v: scripted(t, "100m\ny\n")}
	if err := c.editContainerSetting(target, "HTTP 设置", containerHTTPSettings[0]); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(containerGlobalSettingPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "client_max_body_size 100m;") {
		t.Fatalf("global config = %q", data)
	}
	c.v = scripted(t, "-\ny\n")
	if err := c.editContainerSetting(target, "HTTP 设置", containerHTTPSettings[0]); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(containerGlobalSettingPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "client_max_body_size") {
		t.Fatalf("setting was not removed: %q", data)
	}
}

func (s containerSite) renderForTest(t *testing.T) string {
	t.Helper()
	text, err := s.render()
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestUpdateContainerRunsComposePullAndUp(t *testing.T) {
	root := t.TempDir()
	prevRoot := containerDataRoot
	containerDataRoot = root
	t.Cleanup(func() { containerDataRoot = prevRoot })
	if err := os.WriteFile(filepath.Join(root, "docker-compose.yml"), []byte("services:\n  nginx:\n    image: nginx:latest\n    container_name: nginx\n"), 0644); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	trace := filepath.Join(t.TempDir(), "trace")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$TRACE\"\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("TRACE", trace)
	c := console{v: scripted(t, "y\n")}
	target := nginxContainer{engine: "docker", id: "abc", name: "nginx", image: "nginx:latest"}
	if err := c.updateContainer(target); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"compose pull\n", "compose up -d\n"} {
		if !strings.Contains(text, want) {
			t.Fatalf("trace missing %q:\n%s", want, text)
		}
	}
}
