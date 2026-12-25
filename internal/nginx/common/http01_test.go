package common

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHTTP01Lifecycle(t *testing.T) {
	const domain = "app.example.org"
	in := HTTP01Instance{Dir: t.TempDir(), Root: "/webroot", HostRoot: "/webroot", Port: 80, IncludeDir: SystemDir}
	src := "server {\n    listen 80;\n    server_name app.example.org;\n    location / { proxy_pass http://localhost:8000; }\n}\n"
	f := Edit{Path: "app.conf", Before: src, Exists: true}
	plan, err := in.Target(f, domain, false)
	if err != nil || plan == nil || len(plan.Edits) != 2 {
		t.Fatal(plan, err)
	}
	snippet, update := plan.Edits[0], plan.Edits[1]
	if snippet.Path != filepath.Join(in.Dir, ACMEFile) || !strings.Contains(snippet.After, "root /webroot;") {
		t.Fatal(snippet)
	}
	if err = os.WriteFile(snippet.Path, []byte(snippet.After), 0644); err != nil {
		t.Fatal(err)
	}
	const include = "include snailtool/common/acme.conf;"
	f.Before = update.After
	again, err := in.Target(f, domain, false)
	if err != nil || again == nil || len(again.Edits) != 0 {
		t.Fatal(again, err)
	}
	check := func(text string) *Site {
		t.Helper()
		site, err := InspectSource(text, f.Path, "http")
		if err != nil || site.Source != SourceIndependent || strings.Count(text, include) != 1 {
			t.Fatal(err, text)
		}
		return site
	}
	site := check(update.After)
	enabled, err := EnableHTTPS(update.After, site.Config, site.PrimaryServer(), 443, "/chain", "/key", domain, true)
	if err != nil {
		t.Fatal(err)
	}
	site = check(enabled)
	if site.Servers[0].Directive.FirstChild("include") == nil || site.PrimaryServer().FirstChild("include") != nil {
		t.Fatal(enabled)
	}
	regenerated, err := RegenerateProxy(enabled)
	if err != nil {
		t.Fatal(err)
	}
	site = check(regenerated)
	disabled, err := DisableHTTPS(regenerated, site.Config, site.PrimaryServer())
	if err != nil {
		t.Fatal(err)
	}
	check(disabled)
	regenerated, err = RegenerateProxy(disabled)
	if err != nil {
		t.Fatal(err)
	}
	check(regenerated)
	remove, err := in.Target(f, domain, true)
	if err != nil || remove == nil || len(remove.Edits) != 1 || remove.Edits[0].After != src {
		t.Fatal(remove, err)
	}
	for _, mode := range []string{SourceShared, SourcePartial} {
		repl := include + " include snailtool/common/proxy.conf;"
		if mode == SourcePartial {
			repl += " proxy_read_timeout 12s;"
		}
		got, _ := SiteSource(strings.Replace(f.Before, include, repl, 1))
		if got != mode {
			t.Fatal(got)
		}
	}
}

func TestHTTP01Scope(t *testing.T) {
	in := HTTP01Instance{Dir: t.TempDir(), Root: "/webroot", HostRoot: "/webroot", Port: 80, IncludeDir: SystemDir}
	f := Edit{Path: "app.conf", Exists: true}
	for _, addr := range []string{"6000", "80 ssl", "127.0.0.1:80", "[::1]:80"} {
		f.Before = "server {listen " + addr + "; server_name app.example.org;}"
		if target, err := in.Target(f, "app.example.org", false); target != nil || err != nil {
			t.Fatal(addr, target, err)
		}
	}
	f.Before = "server {listen 80; server_name app.example.org; return 308 https://example.org;}"
	if target, err := in.Target(f, "app.example.org", false); target != nil || err == nil {
		t.Fatal("server-level redirect")
	}
	f.Before = "server {listen 80; server_name app.example.org;}"
	if target, _ := in.Target(f, "other.example.org", false); target != nil {
		t.Fatal("unrelated domain")
	}
	if err := os.WriteFile(filepath.Join(in.Dir, ACMEFile), []byte("# custom"), 0644); err != nil {
		t.Fatal(err)
	}
	if target, err := in.Target(f, "app.example.org", false); target != nil || err == nil {
		t.Fatal("custom snippet overwritten")
	}
	f.Path += ".off"
	if target, err := in.Target(f, "app.example.org", false); target != nil || err != nil {
		t.Fatal("disabled site")
	}
}
