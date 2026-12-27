package container

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/storage"
	"snail_tool/internal/ui"
)

const fakeWorkers = `
if [ "$1" = top ]; then
 pid=100
 if [ -f "$TRACE.pid" ]; then read pid < "$TRACE.pid"; fi
 echo "$pid 1 nginx: worker process"
 exit 0
fi
if [ "$4" = "-s" ]; then
 pid=100
 if [ -f "$TRACE.pid" ]; then read pid < "$TRACE.pid"; fi
 echo "$((pid+1))" > "$TRACE.pid"
fi
`

func fallbackFixture(t *testing.T, engine string) nginxContainer {
	t.Helper()
	prev := containerDataRoot
	containerDataRoot = t.TempDir()
	t.Cleanup(func() { containerDataRoot = prev })
	dir := filepath.Join(containerDataRoot, "conf.d")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MOUNT", dir)
	t.Setenv("TRACE", filepath.Join(containerDataRoot, "trace"))
	t.Setenv("FAIL", "")
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	script := `#!/bin/sh
` + fakeWorkers + `if [ "$1" = inspect ]; then echo "$MOUNT"; exit 0; fi
echo "$*" >> "$TRACE"
if [ "$4" = "$FAIL" ] && [ -f "$MOUNT/snail-site.conf" ]; then exit 1; fi
`
	if err := os.WriteFile(filepath.Join(bin, engine), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return nginxContainer{engine: engine, id: "test"}
}

func TestContainerFallbackMenu(t *testing.T) {
	for _, engine := range []string{"docker", "podman"} {
		t.Run(engine, func(t *testing.T) {
			target := fallbackFixture(t, engine)
			c := console{v: scripted(t, "a\n3\n0\na\n3\ny\n\nq\n")}
			if err := c.containerSites(target); !errors.Is(err, ui.ErrReturnToMenu) {
				t.Fatal(err)
			}
			f, err := containerFallback()
			if err != nil || f.before != common.FallbackConfig {
				t.Fatal("fallback missing", err)
			}
			trace, err := os.ReadFile(os.Getenv("TRACE"))
			if err != nil || string(trace) != "exec test nginx -t\nexec test nginx -s reload\n" {
				t.Fatalf("%q %v", trace, err)
			}
		})
	}
}

func outdatedFallbackTemplate() string {
	body := strings.Replace(common.FallbackTemplateBody(common.FallbackConfig), "return 444;", "return 403;", 1)
	return common.MarkFallbackTemplate(body)
}

func TestContainerFallbackWithSite(t *testing.T) {
	for _, fail := range []string{"", "-t", "-s", "mount", "custom", "outdated"} {
		t.Run("failure="+fail, func(t *testing.T) {
			target := fallbackFixture(t, "docker")
			f, _ := containerFallback()
			before := legacyWelcomeConfig
			switch fail {
			case "custom":
				before = "# custom"
			case "outdated":
				before = outdatedFallbackTemplate()
			}
			if err := os.WriteFile(f.path, []byte(before), 0644); err != nil {
				t.Fatal(err)
			}
			site, err := readChange(filepath.Join(os.Getenv("MOUNT"), "snail-site.conf"), "server {}")
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("FAIL", fail)
			if fail == "mount" {
				t.Setenv("MOUNT", "/another-container")
			}
			c := console{v: scripted(t, "y\n")}
			err = c.saveContainerConfigs(target, &site)
			if (err == nil) != (fail == "") {
				t.Fatalf("unexpected result: %v", err)
			}
			if (fail == "-t" || fail == "-s") && !strings.Contains(err.Error(), "已回滚") {
				t.Fatal(err)
			}
			if fail == "outdated" && !strings.Contains(err.Error(), "恢复默认兜底配置") {
				t.Fatal(err)
			}
			got, err := containerFallback()
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(site.path)
			if fail == "" {
				if got.before != common.FallbackConfig || err != nil || string(data) != site.after {
					t.Fatal("site and fallback not saved")
				}
			} else if got.before != before || !os.IsNotExist(err) {
				t.Fatal("original files not preserved")
			}
		})
	}
}

func captureContainerSitesOutput(t *testing.T, target nginxContainer, answers string) string {
	t.Helper()
	t.Setenv("NO_COLOR", "1")
	c := console{v: scripted(t, answers)}
	output, err := os.CreateTemp(t.TempDir(), "container-sites-output")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	previous := os.Stdout
	os.Stdout = output
	runErr := c.containerSites(target)
	os.Stdout = previous
	if !errors.Is(runErr, ui.ErrReturnToMenu) {
		t.Fatalf("containerSites() error = %v", runErr)
	}
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestContainerFallbackMenuStates(t *testing.T) {
	oldTemplate := outdatedFallbackTemplate()
	for _, tc := range []struct {
		name    string
		content *string
		want    []string
		notWant []string
	}{
		{name: "absent", want: []string{"未创建", "创建默认兜底配置"}},
		{name: "current", content: &common.FallbackConfig, want: []string{"已接入"}, notWant: []string{"创建默认兜底配置", "恢复默认兜底配置"}},
		{name: "outdated", content: &oldTemplate, want: []string{"默认模板已更新", "恢复默认兜底配置"}},
		{name: "custom", content: ptr("# custom\n"), want: []string{"同名文件，需核对", "恢复默认兜底配置"}},
		{name: "legacy", content: ptr(legacyWelcomeConfig), want: []string{"默认欢迎页", "恢复默认兜底配置"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := fallbackFixture(t, "docker")
			if tc.content != nil {
				f, _ := containerFallback()
				if err := os.WriteFile(f.path, []byte(*tc.content), 0644); err != nil {
					t.Fatal(err)
				}
			}
			text := captureContainerSitesOutput(t, target, "a\nq\nq\n")
			for _, want := range tc.want {
				if !strings.Contains(text, want) {
					t.Fatalf("menu missing %q:\n%s", want, text)
				}
			}
			for _, notWant := range tc.notWant {
				if strings.Contains(text, notWant) {
					t.Fatalf("menu should not contain %q:\n%s", notWant, text)
				}
			}
		})
	}
}

func ptr(value string) *string { return &value }

func TestContainerFallbackResetBackupAndRollback(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
	}{
		{name: "outdated", content: outdatedFallbackTemplate()},
		{name: "custom", content: "# custom\n"},
		{name: "legacy", content: legacyWelcomeConfig},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := fallbackFixture(t, "docker")
			f, _ := containerFallback()
			if err := os.WriteFile(f.path, []byte(tc.content), 0644); err != nil {
				t.Fatal(err)
			}
			output := captureContainerSitesOutput(t, target, "a\n3\ny\n\nq\n")
			if !strings.Contains(output, "配置变更 "+f.path) || !strings.Contains(output, "# ServerTool default fallback sha256:") {
				t.Fatalf("restore did not show diff:\n%s", output)
			}
			got, err := containerFallback()
			if err != nil || got.before != common.FallbackConfig {
				t.Fatal("fallback not restored", err, got.before)
			}
			store := storage.BackupStore{Root: filepath.Dir(containerDataRoot), Module: "nginx"}
			entries, err := store.List()
			if err != nil || len(entries) == 0 {
				t.Fatal("fallback restore was not backed up", err)
			}
			data, err := os.ReadFile(entries[0].Path)
			if err != nil || string(data) != tc.content {
				t.Fatal("backup did not preserve original fallback", err)
			}
		})
	}
	t.Run("rollback", func(t *testing.T) {
		target := fallbackFixture(t, "docker")
		f, _ := containerFallback()
		oldTemplate := outdatedFallbackTemplate()
		if err := os.WriteFile(f.path, []byte(oldTemplate), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(os.Getenv("MOUNT"), "snail-site.conf"), []byte("server {}"), 0644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("FAIL", "-t")
		c := console{v: scripted(t, "y\n")}
		err := c.createContainerFallback(target)
		if err == nil || !strings.Contains(err.Error(), "已回滚") {
			t.Fatalf("expected rollback, got %v", err)
		}
		got, readErr := containerFallback()
		if readErr != nil || got.before != oldTemplate {
			t.Fatal("failed restore did not roll back", readErr)
		}
		trace, readErr := os.ReadFile(os.Getenv("TRACE"))
		if readErr != nil || strings.Contains(string(trace), "-s reload") {
			t.Fatalf("unexpected trace %q %v", trace, readErr)
		}
	})
	t.Run("mount", func(t *testing.T) {
		target := fallbackFixture(t, "docker")
		f, _ := containerFallback()
		oldTemplate := outdatedFallbackTemplate()
		if err := os.WriteFile(f.path, []byte(oldTemplate), 0644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("MOUNT", "/another-container")
		c := console{v: scripted(t, "y\n")}
		if err := c.createContainerFallback(target); err == nil || !strings.Contains(err.Error(), "已取消写入") {
			t.Fatalf("expected mount error, got %v", err)
		}
		got, readErr := containerFallback()
		if readErr != nil || got.before != oldTemplate {
			t.Fatal("mount failure changed fallback", readErr)
		}
	})
}

func TestContainerProxyUsesOwnUpgradeMap(t *testing.T) {
	target := fallbackFixture(t, "docker")
	for _, name := range []string{"app.example.com", "api.example.com"} {
		site := containerSite{Domain: name, Port: 80, TLS: 443, PortSummary: "80 / 443", CertDomain: "example.com", Target: "http://backend:8080"}
		text, err := site.render()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(text, "acme-challenge") || strings.Contains(text, "acme.conf") {
			t.Fatal("unexpected HTTP-01 handler")
		}
		for _, want := range []string{"server_name " + name + ";", "ssl_certificate /etc/nginx/certs/example.com/fullchain.pem;", "return 308 https://$server_name$request_uri;", "proxy_pass http://backend:8080;", "include /etc/nginx/conf.d/common/proxy.conf;", "proxy_set_header Connection $connection_upgrade;"} {
			if !strings.Contains(text, want) {
				t.Fatal("missing", want)
			}
		}
		if got, ok := decodeContainerSite(text); !ok || got != site {
			t.Fatal("round trip failed")
		}
		change, err := readChange(containerConfPath(name), text)
		if err != nil {
			t.Fatal(err)
		}
		c := console{v: scripted(t, "y\n")}
		if err := c.saveContainerConfigs(target, &change); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := os.ReadFile(filepath.Join(containerDataRoot, "conf.d", common.UpgradeFilename))
	if err != nil || string(ws) != "include /etc/nginx/conf.d/common/websocket.conf;\n" {
		t.Fatal("missing container map", err)
	}
	sites, err := containerSiteConfigs()
	if err != nil || sites.managed != 2 {
		t.Fatal("expected two container sites", err)
	}
}

func TestContainerToggleSiteLayout(t *testing.T) {
	target := fallbackFixture(t, "docker")
	site := containerSite{Domain: "app.example.com", Target: "8080"}
	text, err := site.render()
	if err != nil {
		t.Fatal(err)
	}
	path := containerConfPath(site.Domain)
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	decoded, ok := decodeContainerSite(text)
	if !ok {
		t.Fatal("failed to decode initial site")
	}
	c := console{v: scripted(t, "y\n")}
	if err := c.toggleContainerSiteLayout(target, decoded, path); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	independent, ok := decodeContainerSite(string(got))
	if !ok || !independent.Independent || strings.Contains(string(got), "include /etc/nginx/conf.d/common/proxy.conf;") {
		t.Fatalf("layout was not switched to independent:\n%s", got)
	}
	if source, _ := common.SiteSource(string(got)); source != "独立配置" {
		t.Fatalf("source = %q", source)
	}
	c.v = scripted(t, "y\n")
	if err := c.toggleContainerSiteLayout(target, independent, path); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	shared, ok := decodeContainerSite(string(got))
	if !ok || shared.Independent || !strings.Contains(string(got), "include /etc/nginx/conf.d/common/proxy.conf;") {
		t.Fatalf("layout was not switched back to shared:\n%s", got)
	}
}

func TestContainerPickSiteLayout(t *testing.T) {
	for _, tc := range []struct {
		answers string
		want    bool
	}{
		{"1\n", false},
		{"2\n", true},
	} {
		c := console{v: scripted(t, tc.answers)}
		got, err := c.pickContainerSiteLayout()
		if err != nil || got != tc.want {
			t.Fatalf("%q -> %t, %v", tc.answers, got, err)
		}
	}
}

func TestContainerSharedMigrationAndOverride(t *testing.T) {
	engine := fallbackFixture(t, "docker")
	s := containerSite{Domain: "app.example.com", Target: "8080"}
	legacy, err := s.renderFor(common.Inline)
	if err != nil {
		t.Fatal(err)
	}
	path := containerConfPath(s.Domain)
	if err = os.WriteFile(path, []byte(legacy), 0644); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(containerConfPath("manual.example.com"), []byte(legacy+"# custom\n"), 0644); err != nil {
		t.Fatal(err)
	}
	changes, err := migrateContainerProxies()
	if err != nil || len(changes) != len(common.SharedFiles)+3 {
		t.Fatal(len(changes), err)
	}
	if err = engine.applyConfigs(changes); err != nil {
		t.Fatal(err)
	}
	c := console{v: scripted(t, "1024\n30\noff\ny\n")}
	if err = c.overrideProxy(engine, s, path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"client_max_body_size 1024m;", "proxy_read_timeout 30s;", "proxy_buffering off;", "include /etc/nginx/conf.d/common/proxy.conf;"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("missing %q in %s", want, data)
		}
	}
	updated, ok := decodeContainerSite(string(data))
	if !ok {
		t.Fatal("lost metadata")
	}
	c.v = scripted(t, "-\n-\n-\ny\n")
	if err = c.overrideProxy(engine, updated, path); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	text := string(got)
	for _, want := range []string{"include /etc/nginx/conf.d/common/proxy.conf;", "proxy_pass http://127.0.0.1:8080;"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q after restoring inheritance:\n%s", want, text)
		}
	}
	for _, removed := range []string{"client_max_body_size", "proxy_read_timeout", "proxy_buffering"} {
		if strings.Contains(text, removed) {
			t.Fatalf("override %q was not removed:\n%s", removed, text)
		}
	}
	if changes, err = migrateContainerProxies(); err != nil || len(changes) != 0 {
		t.Fatal("repeat migration", err, changes)
	}
}

func TestMergeContainerPublicFiles(t *testing.T) {
	engine := fallbackFixture(t, "docker")
	if err := os.Mkdir(sharedDir(), 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ssl", "security", "client", "proxy", "headers", "websocket"} {
		if err := os.WriteFile(filepath.Join(sharedDir(), name+".conf"), []byte("# "+name+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	site := containerSite{Domain: "site", Target: "8080"}
	path := containerConfPath(site.Domain)
	legacy, err := site.renderFor(common.SplitLayout)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte(legacy), 0644); err != nil {
		t.Fatal(err)
	}
	changes, err := migrateContainerProxies()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAIL", "-t")
	if err = engine.applyConfigs(changes); err == nil {
		t.Fatal("expected failed nginx check")
	}
	if files, err := os.ReadDir(sharedDir()); err != nil || len(files) != 6 {
		t.Fatal("rollback", files, err)
	}
	t.Setenv("FAIL", "")
	if err = engine.applyConfigs(changes); err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(sharedDir()); err != nil || len(files) != 3 {
		t.Fatal(files, err)
	}
	got, err := os.ReadFile(path)
	if err != nil || common.UsesSplitFiles(string(got)) || !strings.Contains(string(got), "include /etc/nginx/conf.d/common/ssl.conf;") {
		t.Fatal(string(got), err)
	}
}
