package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLexerTokensAndPositions(t *testing.T) {
	src := "# header\nserver {\n    listen 6000; # port\n    server_name \"example.com\" 'alt.example.com';\n    location ~ ^/api/v[0-9]{1,3}$ {\n        proxy_pass http://127.0.0.1:$port;\n        set $x ${host};\n    }\n}\n"
	tokens, err := Lex(src)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		kind TokenKind
		val  string
		line int
	}{
		{TokenWord, "server", 2},
		{TokenLBrace, "{", 2},
		{TokenWord, "listen", 3},
		{TokenWord, "6000", 3},
		{TokenSemicolon, ";", 3},
		{TokenWord, "server_name", 4},
		{TokenString, "example.com", 4},
		{TokenString, "alt.example.com", 4},
		{TokenSemicolon, ";", 4},
		{TokenWord, "location", 5},
		{TokenWord, "~", 5},
		{TokenWord, "^/api/v[0-9]{1,3}$", 5},
		{TokenLBrace, "{", 5},
		{TokenWord, "proxy_pass", 6},
		{TokenWord, "http://127.0.0.1:$port", 6},
		{TokenSemicolon, ";", 6},
		{TokenWord, "set", 7},
		{TokenWord, "$x", 7},
		{TokenWord, "${host}", 7},
		{TokenSemicolon, ";", 7},
		{TokenRBrace, "}", 8},
		{TokenRBrace, "}", 9},
	}
	if len(tokens) != len(want) {
		t.Fatalf("got %d tokens, want %d: %#v", len(tokens), len(want), tokens)
	}
	for i, w := range want {
		got := tokens[i]
		if got.Kind != w.kind || got.Value != w.val || got.Line != w.line {
			t.Errorf("token %d = %#v, want %v %q line %d", i, got, w.kind, w.val, w.line)
		}
		if got.End <= got.Start || got.End > len(src) || src[got.Start:got.End] == "" {
			t.Errorf("token %d has invalid range: %#v", i, got)
		}
	}
}

func TestLexerErrors(t *testing.T) {
	for _, src := range []string{"server { server_name \"unterminated; }", "proxy_pass foo\\"} {
		if _, err := Lex(src); err == nil {
			t.Fatalf("expected lexer error for %q", src)
		}
	}
}

func TestParseTreeAndQueries(t *testing.T) {
	src := `server {
    listen 6000;
    listen [::]:6000;
    server_name dw.dantapi.top;
    include snailtool/common/ssl.conf;
    location / {
        proxy_pass http://127.0.0.1:60001;
    }
    location /admin {
        allow 192.168.1.0/24;
        deny all;
    }
}
`
	cfg, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Directives) != 1 || cfg.Directives[0].Name != "server" {
		t.Fatalf("unexpected directives: %#v", cfg.Directives)
	}
	server := cfg.FindServer("dw.dantapi.top")
	if server == nil {
		t.Fatal("server not found")
	}
	if len(server.ChildrenNamed("listen")) != 2 {
		t.Fatal("listen count")
	}
	loc := FindLocation(server, "/")
	if loc == nil {
		t.Fatal("location not found")
	}
	pp := loc.FirstChild("proxy_pass")
	if pp == nil || pp.Arg(0) != "http://127.0.0.1:60001" {
		t.Fatalf("proxy_pass = %#v", pp)
	}
	if pp.Start != strings.Index(src, "proxy_pass") || pp.End != strings.Index(src, "proxy_pass")+len("proxy_pass http://127.0.0.1:60001;") {
		t.Fatalf("directive span = [%d,%d) %q", pp.Start, pp.End, src[pp.Start:pp.End])
	}
	if FindLocation(server, "/missing") != nil {
		t.Fatal("unexpected location")
	}
}

func TestParseErrors(t *testing.T) {
	for _, src := range []string{
		"server { listen 80;",
		"server { listen 80 }",
		"server }",
		"listen 80; }",
		"server { listen 80; } }",
		";",
		"{ listen 80; }",
	} {
		if _, err := Parse(src); err == nil {
			t.Errorf("expected parse error for %q", src)
		}
	}
}

func TestResolveInclude(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "conf.d")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"b.conf", "a.conf"} {
		if err := os.WriteFile(filepath.Join(sub, name), []byte("server {}\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := Parse("include conf.d/*.conf;\n")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ResolveIncludes(cfg, dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(sub, "a.conf"), filepath.Join(sub, "b.conf")}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestDiff(t *testing.T) {
	before := "server {\n    listen 6000;\n    proxy_pass http://127.0.0.1:60001;\n}\n"
	after := "server {\n    listen 7000;\n    proxy_pass http://127.0.0.1:60002;\n}\n"
	d := Diff(before, after)
	if !strings.Contains(d, "-    listen 6000;") || !strings.Contains(d, "+    listen 7000;") || !strings.Contains(d, "-    proxy_pass http://127.0.0.1:60001;") {
		t.Fatalf("unexpected diff:\n%s", d)
	}
	if Diff(before, before) != "" {
		t.Fatal("equal input produced diff")
	}
}
