package system

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"snail_tool/internal/ui"
)

func fakeActions(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	if err := os.Chmod(bin, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("TRACE", bin+"/trace")
	for _, cmd := range []string{"docker", "podman", "systemctl", "nginx", "custom"} {
		if err := os.WriteFile(filepath.Join(bin, cmd), []byte(`#!/bin/sh
case "$1" in
 ps) printf 'web-b\nweb-a\n'; exit 0 ;;
 list-units) printf 'proxy.service loaded active running proxy\nworker.service loaded active running worker\n'; exit 0 ;;
esac
echo "${0##*/} $*" >> "$TRACE"
if [ "$*" = "exec broken nginx -t" ]; then exit 1; fi
`), 0700); err != nil {
			t.Fatal(err)
		}
	}
	return bin
}

func TestActionMenu(t *testing.T) {
	m := fixture(t)
	bin := fakeActions(t)
	name := "*.example.org"
	answers := "a\n2\n2,1,2\na\n4\n1,2\nd\n1,3\na\n6\n" + bin + "/custom\nt\nn\ns\ny\n"
	c := console{manager: m, v: scripted(t, answers)}
	if err := c.editActions(name); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin + "/trace"); !os.IsNotExist(err) {
		t.Fatal("save or declined test ran actions")
	}
	want := []certAction{{"docker", "web-b"}, {"reload", "proxy.service"}, {"reload", "worker.service"}, {"script", bin + "/custom"}}
	got, exists, err := m.readActions(name)
	if err != nil || !exists || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
	other, ok, err := m.readActions("example.org")
	if err != nil || ok || !slices.Equal(other, []certAction{{"nginx", ""}}) {
		t.Fatal(other, err)
	}
	c.v = scripted(t, "t\ny\nd\n1\nq\n")
	if err = c.editActions(name); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	got, _, err = m.readActions(name)
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
	trace, err := os.ReadFile(bin + "/trace")
	if err != nil || string(trace) != "docker restart web-b\nsystemctl reload proxy.service\nsystemctl reload worker.service\ncustom \n" {
		t.Fatal(string(trace), err)
	}
}

func TestRenewalHook(t *testing.T) {
	m := fixture(t)
	bin := fakeActions(t)
	name := "app.example.org"
	actions := []certAction{
		{"nginx", ""}, {"docker-nginx", "broken"}, {"podman-nginx", "web"}, {"podman", "app"}, {"restart", "proxy.service"},
		{"command", `printf '%s\n' "it's done" >> "$TRACE"`},
	}
	if err := m.writeActions(name, actions); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("/bin/sh", "-c", m.hookCommand(name)).Run(); err == nil {
		t.Fatal("missing failure")
	}
	got, e := os.ReadFile(bin + "/trace")
	want := "nginx -t\nsystemctl is-active --quiet nginx\nsystemctl reload nginx\ndocker exec broken nginx -t\npodman exec web nginx -t\npodman exec web nginx -s reload\npodman restart app\nsystemctl restart proxy.service\nit's done\n"
	if e != nil || string(got) != want {
		t.Fatal(string(got), e)
	}
	if err := m.writeActions(name, []certAction{}); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("/bin/sh", "-c", m.hookCommand(name)).Run(); err != nil {
		t.Fatal(err)
	}
	if changed, _ := os.ReadFile(bin + "/trace"); string(changed) != want {
		t.Fatal("empty list ran default hook")
	}
}
func TestActionValidation(t *testing.T) {
	for _, a := range []certAction{{"docker", "--help"}, {"podman-nginx", "x;echo"}, {"reload", "a b.service"}, {"script", "../x"}, {"command", "x\ny"}} {
		if _, err := renderActions([]certAction{a}); err == nil {
			t.Fatal(a)
		}
	}
	m := fixture(t)
	name := "example.org"
	if err := m.writeActions(name, []certAction{{"nginx", ""}}); err != nil {
		t.Fatal(err)
	}
	path := m.actionPath(name)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte(strings.Replace(string(b), "nginx -t", "false", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = m.readActions(name); err == nil {
		t.Fatal("edited hook accepted")
	}
}
