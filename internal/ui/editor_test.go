package ui

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"

	"snail_tool/internal/input"
)

func TestEditLine(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"中a文\x1b[D\x7f国", "中国文"},
		{"abc\x1b[H\x1b[C\x1b[3~\x1b[F尾", "ac尾"},
		{"abc\x01头\x05尾", "头abc尾"},
		{"abc\x15one 中文  \x17two", "one two"},
		{"abc\x1bOD\x04\x1bOCd", "abd"},
		{"\x1b[D\x7f\x1b[C\x1b[3~", ""},
		{"\x1b[200~粘贴\x1b[201~", "粘贴"},
	} {
		view := &UI{reader: bufio.NewReader(strings.NewReader(tc.keys + "\n"))}
		got, err := view.editLine("输入", false, 80, 5)
		if err != nil || got != tc.want {
			t.Errorf("%q got %q, %v, want %q", tc.keys, got, err, tc.want)
		}
	}
}

func TestEditorHistory(t *testing.T) {
	view := &UI{}
	check := func(prompt, keys, want string, secret bool) {
		t.Helper()
		view.reader = bufio.NewReader(strings.NewReader(keys + "\n"))
		got, err := view.editLine(prompt, secret, 80, 5)
		if err != nil || got != want {
			t.Fatalf("got %q, %v, want %q", got, err, want)
		}
	}
	check("端口", "80", "80", false)
	check("端口", "443", "443", false)
	check("名称", "\x1b[A", "", false)
	check("端口", "草稿\x1b[A\x1b[B", "草稿", false)
	check("端口", "\x1b[A\x1b[A\x1b[A0", "800", false)
	before := len(view.history)
	out := captureStdout(t, func() { check("端口", "\x1b[Ahidden\x1b[D!", "hidde!n", true) })
	if out != "" {
		t.Fatal("secret was echoed")
	}
	for _, prompt := range []string{"代理地址", "对端配置", "预共享密钥", "密码", "Token"} {
		check(prompt, "sensitive", "sensitive", false)
	}
	if len(view.history) != before {
		t.Fatal("sensitive input was recorded")
	}
}

func TestEditorEndAndLength(t *testing.T) {
	view := &UI{reader: bufio.NewReader(strings.NewReader(strings.Repeat("x", input.MaxLength+1) + "\nnext\n\x04"))}
	if _, err := view.editLine("", true, 80, 0); !errors.Is(err, input.ErrInvalid) {
		t.Fatal(err)
	}
	if got, err := view.editLine("", true, 80, 0); got != "next" || err != nil {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := view.editLine("", true, 80, 0); !errors.Is(err, io.EOF) || !view.InputEnded() {
		t.Fatal(err)
	}
}

func TestEditorScroll(t *testing.T) {
	e := lineEditor{text: []rune("中文abc"), pos: 5}
	if got := e.render(5); got != "\x1b[K文abc" {
		t.Fatalf("%q", got)
	}
	e.apply("\x7f")
	e.apply("\x7f")
	if got := e.render(5); got != "\x1b[5D\x1b[K中文a" {
		t.Fatalf("%q", got)
	}
	e.pos = 0
	if got := e.render(5); got != "\x1b[5D\x1b[K中文a\x1b[5D" {
		t.Fatalf("%q", got)
	}
}
