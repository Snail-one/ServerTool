package config

import (
	"strings"
	"testing"
)

const sample = `server {
    listen 6000;
    listen [::]:6000;

    server_name dw.dantapi.top;

    # 我的自定义配置
    access_log /var/log/nginx/dw.log;

    location / {
        # 后端服务
        proxy_pass http://127.0.0.1:60001;
    }

    location /admin {
        allow 192.168.1.0/24;
        deny all;
    }
}
`

func TestReplaceArgumentPreservesEverythingElse(t *testing.T) {
	cfg, err := Parse(sample)
	if err != nil {
		t.Fatal(err)
	}
	server := cfg.FindServer("dw.dantapi.top")
	loc := FindLocation(server, "/")
	pp := loc.FirstChild("proxy_pass")
	edit, err := ReplaceArgument(sample, pp, 0, "http://127.0.0.1:60002")
	if err != nil {
		t.Fatal(err)
	}
	out, err := ApplyEdits(sample, []Edit{edit})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(sample, "http://127.0.0.1:60001", "http://127.0.0.1:60002", 1)
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
	if !strings.Contains(out, "# 我的自定义配置") || !strings.Contains(out, "location /admin") {
		t.Fatal("custom content lost")
	}
}

func TestSetListenPortsIPv4AndIPv6(t *testing.T) {
	cfg, err := Parse(sample)
	if err != nil {
		t.Fatal(err)
	}
	var edits []Edit
	for _, d := range cfg.DirectivesNamed("listen") {
		if d.Arg(0) != "6000" && d.Arg(0) != "[::]:6000" {
			continue
		}
		tok := d.Args[0]
		raw := sample[tok.Start:tok.End]
		replacement := strings.Replace(raw, "6000", "7000", 1)
		edits = append(edits, Edit{Start: tok.Start, End: tok.End, Text: replacement})
	}
	out, err := ApplyEdits(sample, edits)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "listen 7000;") || !strings.Contains(out, "listen [::]:7000;") || strings.Contains(out, "listen 6000;") {
		t.Fatalf("ports not updated:\n%s", out)
	}
}

func TestInsertRemoveDirectiveAndBlock(t *testing.T) {
	cfg, err := Parse(sample)
	if err != nil {
		t.Fatal(err)
	}
	loc := FindLocation(cfg.FindServer("dw.dantapi.top"), "/")
	insert, err := InsertDirective(sample, loc, "client_max_body_size", "10G")
	if err != nil {
		t.Fatal(err)
	}
	out, err := ApplyEdits(sample, []Edit{insert})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "        proxy_pass http://127.0.0.1:60001;\n        client_max_body_size 10G;\n    }") {
		t.Fatalf("inserted directive indentation wrong:\n%s", out)
	}
	// Remove the inserted directive and verify the rest is unchanged.
	cfg, err = Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	loc = FindLocation(cfg.FindServer("dw.dantapi.top"), "/")
	directive := loc.FirstChild("client_max_body_size")
	if directive == nil {
		t.Fatal("inserted directive not found")
	}
	removed, err := ApplyEdits(out, []Edit{RemoveDirective(out, directive)})
	if err != nil {
		t.Fatal(err)
	}
	if removed != sample {
		t.Fatalf("remove did not restore source:\n%s", removed)
	}

	// Insert a block and then remove it.
	cfg, _ = Parse(sample)
	server := cfg.FindServer("dw.dantapi.top")
	blockEdit, err := InsertBlock(sample, server, "location", []string{"/new/"}, "proxy_pass http://127.0.0.1:9000;\nreturn 200 ok;")
	if err != nil {
		t.Fatal(err)
	}
	withBlock, err := ApplyEdits(sample, []Edit{blockEdit})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(withBlock, "location /new/ {\n        proxy_pass http://127.0.0.1:9000;\n        return 200 ok;\n    }") {
		t.Fatalf("inserted block wrong:\n%s", withBlock)
	}
	cfg, _ = Parse(withBlock)
	newLoc := FindLocation(cfg.FindServer("dw.dantapi.top"), "/new/")
	if newLoc == nil {
		t.Fatal("inserted block not parsed")
	}
	without, err := ApplyEdits(withBlock, []Edit{RemoveBlock(withBlock, newLoc)})
	if err != nil {
		t.Fatal(err)
	}
	if without != sample {
		t.Fatalf("remove block did not restore source:\n%s", without)
	}
}

func TestApplyEditsConflictAndOrder(t *testing.T) {
	src := "abcdef"
	out, err := ApplyEdits(src, []Edit{{Start: 1, End: 3, Text: "X"}, {Start: 4, End: 5, Text: "Y"}})
	if err != nil || out != "aXdYf" {
		t.Fatalf("got %q, %v", out, err)
	}
	if _, err := ApplyEdits(src, []Edit{{Start: 1, End: 4, Text: "X"}, {Start: 3, End: 5, Text: "Y"}}); err == nil {
		t.Fatal("expected overlap error")
	}
	if _, err := ApplyEdits(src, []Edit{{Start: 0, End: 7, Text: "X"}}); err == nil {
		t.Fatal("expected bounds error")
	}
}

func TestSetDirectiveQuoting(t *testing.T) {
	src := "proxy_set_header X-Test \"old value\";\n"
	cfg, _ := Parse(src)
	d := cfg.FindDirective("proxy_set_header")
	edit, err := SetDirective(src, d, "proxy_set_header", "X-Test", "new value")
	if err != nil {
		t.Fatal(err)
	}
	out, err := ApplyEdits(src, []Edit{edit})
	if err != nil {
		t.Fatal(err)
	}
	if out != "proxy_set_header X-Test \"new value\";\n" {
		t.Fatalf("got %q", out)
	}
}
