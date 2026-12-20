package ui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"snail_tool/internal/input"
)

func TestEditLine(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"e\u0301X\x1b[D\x7f", "X"},
		{"👍🏽a\x01\x1b[3~", "a"},
		{"中a文\x1b[D\x7f国", "中国文"},
		{"abc\x1b[H\x1b[C\x1b[3~\x1b[F尾", "ac尾"},
		{"abc\x01头\x05尾", "头abc尾"},
		{"abc\x15one 中文  \x17two", "one two"},
		{"abc\x1bOD\x04\x1bOCd", "abd"},
		{"\x1b[D\x7f\x1b[C\x1b[3~", ""},
		{"\x1b[200~粘贴\x1b[201~", "粘贴"},
	} {
		view := &UI{reader: bufio.NewReader(strings.NewReader(tc.keys + "\n"))}
		got, err := view.editLine(false, 80, 5)
		if err != nil || got != tc.want {
			t.Errorf("%q got %q, %v, want %q", tc.keys, got, err, tc.want)
		}
	}
}

func TestEditorDoesNotRecallPreviousInput(t *testing.T) {
	view := &UI{reader: bufio.NewReader(strings.NewReader("first\n草稿\x1b[A\x1b[B\n\x1b[Ahidn\x1b[Dde!\n"))}
	for _, want := range []string{"first", "草稿"} {
		if got, err := view.editLine(false, 80, 5); err != nil || got != want {
			t.Fatalf("got %q, %v, want %q", got, err, want)
		}
	}
	out := captureStdout(t, func() {
		if got, err := view.editLine(true, 80, 5); err != nil || got != "hidde!n" {
			t.Fatal("hidden editing failed")
		}
	})
	if strings.TrimSpace(out) != "" {
		t.Fatal("secret was echoed")
	}
}

func TestEditorEndAndLength(t *testing.T) {
	view := &UI{reader: bufio.NewReader(strings.NewReader(strings.Repeat("x", input.MaxLength+1) + "\nnext\n\x04"))}
	if _, err := view.editLine(true, 80, 0); !errors.Is(err, input.ErrInvalid) {
		t.Fatal(err)
	}
	if got, err := view.editLine(true, 80, 0); got != "next" || err != nil {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := view.editLine(true, 80, 0); !errors.Is(err, io.EOF) || !view.InputEnded() {
		t.Fatal(err)
	}
}

func TestEditorScroll(t *testing.T) {
	var e lineEditor
	e.insert("中文abc")
	if got := e.render(5); got != "\x1b[K文abc" {
		t.Fatalf("%q", got)
	}
	e.apply("\x7f")
	e.apply("\x7f")
	if got := e.render(5); got != "\x1b[K中文a" {
		t.Fatalf("%q", got)
	}
	e.pos = 0
	if got := e.render(5); got != "\x1b[K中文a\x1b[5D" {
		t.Fatalf("%q", got)
	}
}

func TestRefreshRestoresCurrentInputAndCursor(t *testing.T) {
	view := &UI{}
	var e lineEditor
	e.insert("中文abc")
	e.apply("\x1b[D")
	output := captureStdout(t, func() {
		view.drawEditor(&e, 20, false)
		view.Refresh(func() { fmt.Print("new screen > ") })
	})
	if !strings.HasSuffix(output, "new screen > \x1b[K中文abc\x1b[1D") {
		t.Fatalf("redraw: %q", output)
	}
}

func TestPasteRejectsWholeInvalidBlock(t *testing.T) {
	for _, block := range []string{"ok\ny", "ok\ry", "ok\x1b[D", "ok\x00", strings.Repeat("中", input.MaxLength/3+1)} {
		view := &UI{reader: bufio.NewReaderSize(strings.NewReader(pasteBegin+block+pasteEnd+"next\n"), 16)}
		if _, err := view.editLine(false, 80, 0); !errors.Is(err, input.ErrInvalid) {
			t.Fatalf("unexpected error %v", err)
		}
		if got, err := view.editLine(false, 80, 0); got != "next" || err != nil {
			t.Fatalf("next: %q %v", got, err)
		}
	}
}
