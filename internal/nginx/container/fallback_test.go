package container

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/ui"
)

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
if [ "$1" = inspect ]; then echo "$MOUNT"; exit 0; fi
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
			c := console{v: scripted(t, "d\n0\nd\ny\n\nd\n\nq\n")}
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

func TestContainerFallbackWithSite(t *testing.T) {
	for _, fail := range []string{"", "-t", "-s", "mount", "custom"} {
		t.Run("failure="+fail, func(t *testing.T) {
			target := fallbackFixture(t, "docker")
			f, _ := containerFallback()
			before := legacyWelcomeConfig
			if fail == "custom" {
				before = "# custom"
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
