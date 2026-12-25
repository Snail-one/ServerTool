package system

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/nginx/ssl"
)

func TestDeploymentPaths(t *testing.T) {
	m := fixture(t)
	name := example().Name
	shared := m.root() + "/shared"
	c := console{manager: m, v: scripted(t, shared+"/tls.crt\n\n")}
	d, e := c.deploymentPrompt(name)
	if e != nil || d.Cert != shared+"/tls.crt" || d.Key != shared+"/privkey.pem" {
		t.Fatal(d, e)
	}
	for _, bad := range []string{"relative.pem", shared + "/../x", d.Cert, d.Cert + "/key", m.main, ssl.AcmeHome + "/account.conf", shared + "/bad;file"} {
		if m.validatePaths(deployment{d.Cert, bad}) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	target := m.root() + "/target"
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, shared); err != nil {
		t.Fatal(err)
	}
	if err := prepareTarget(d.Cert, false); err == nil {
		t.Fatal("symlink directory accepted")
	}
	key := filepath.Join(target, "key")
	if err := os.WriteFile(key, []byte("private"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := prepareTarget(key, true); err == nil {
		t.Fatal("public key file accepted")
	}
	if err := os.Link(key, target+"/other"); err != nil {
		t.Fatal(err)
	}
	if err := prepareTarget(key, false); err == nil {
		t.Fatal("hard link accepted")
	}
}

func TestDeploymentRemovalChecksCustomReferences(t *testing.T) {
	m := fixture(t)
	name := example().Name
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if err := os.WriteFile(bin+"/nginx", []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	d := deployment{"/srv/custom/full.pem", "/srv/private/server.key"}
	data, e := json.Marshal(d)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.MkdirAll(m.certDir(name), 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(m.deploymentFile(name), data, 0600); e != nil {
		t.Fatal(e)
	}
	c := console{manager: m, v: scripted(t, "\n\n"+name+"\n")}
	got, e := c.deploymentPrompt(name)
	if e != nil || got != d {
		t.Fatal(got, e)
	}
	e = c.removeCert([]file{{Path: "disabled.conf.off", Text: "ssl_certificate_key " + d.Key + ";"}})
	if e == nil || !strings.Contains(e.Error(), "disabled.conf.off") {
		t.Fatal(e)
	}
}
