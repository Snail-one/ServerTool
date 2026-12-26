package ui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/clipperhouse/uax29/v2/graphemes"

	"snail_tool/internal/input"
)

type lineEditor struct {
	text               []string
	size               int
	pos, start, column int
}

// Keep cursor positions at grapheme boundaries, including combining accents.
func (e *lineEditor) insert(text string) {
	if text == "" {
		return
	}
	e.size += len(text)
	if len(text) == 1 && text[0] < utf8.RuneSelf {
		e.text = slices.Insert(e.text, e.pos, text)
		e.pos++
		return
	}
	start := max(0, e.pos-1)
	if start < e.pos {
		text = e.text[start] + text
	}
	parts := graphemes.FromString(text)
	var cells []string
	for parts.Next() {
		cells = append(cells, parts.Value())
	}
	e.text = slices.Replace(e.text, start, e.pos, cells...)
	e.pos = start + len(cells)
}

func (e *lineEditor) remove(start, end int) {
	for _, cell := range e.text[start:end] {
		e.size -= len(cell)
	}
	e.text = slices.Delete(e.text, start, end)
	e.pos = start
}

func (e *lineEditor) apply(key string) {
	switch key {
	case "\x1b[D", "\x1bOD":
		e.pos = max(0, e.pos-1)
	case "\x1b[C", "\x1bOC":
		e.pos = min(len(e.text), e.pos+1)
	case "\x01", "\x1b[H", "\x1bOH", "\x1b[1~", "\x1b[7~":
		e.pos = 0
	case "\x05", "\x1b[F", "\x1bOF", "\x1b[4~", "\x1b[8~":
		e.pos = len(e.text)
	case "\x08", "\x7f":
		if e.pos > 0 {
			e.remove(e.pos-1, e.pos)
		}
	case "\x04", "\x1b[3~":
		if e.pos < len(e.text) {
			e.remove(e.pos, e.pos+1)
		}
	case "\x15":
		e.remove(0, len(e.text))
	case "\x17":
		end := e.pos
		for e.pos > 0 && strings.TrimSpace(e.text[e.pos-1]) == "" {
			e.pos--
		}
		for e.pos > 0 && strings.TrimSpace(e.text[e.pos-1]) != "" {
			e.pos--
		}
		e.remove(e.pos, end)
	default:
		if utf8.RuneCountInString(key) != 1 {
			return
		}
		e.insert(key)
	}
}

func (u *UI) editLine(secret bool, columns, prefix int) (value string, err error) {
	return u.editLineMode(secret, columns, prefix, false)
}

func (u *UI) editLineMode(secret bool, columns, prefix int, required bool) (value string, err error) {
	var e lineEditor
	defer func() {
		u.screen.Lock()
		u.redraw = ""
		fmt.Println()
		u.screen.Unlock()
		u.finishInput(err)
	}()
	if !secret && columns-prefix < 12 {
		fmt.Println()
		prefix = 0
	}
	width := max(2, columns-prefix-1)
	if !secret {
		u.terminal.resize = func(n int) {
			if n <= 0 || n == columns {
				return
			}
			columns = n
			if prefix != 0 {
				fmt.Println()
				prefix = 0
			}
			width = max(2, n-1)
			u.drawEditor(&e, width, true)
		}
	}
	for {
		key, err := u.readKey()
		if err != nil {
			return "", err
		}
		if key == "\x03" {
			return "", ErrInterrupted
		}
		if key == "\x04" && len(e.text) == 0 {
			return "", io.EOF
		}
		if key == "\n" || key == "\r" {
			if required && strings.TrimSpace(strings.Join(e.text, "")) == "" {
				continue
			}
			if extra, err := u.drainBurst(); err != nil {
				return "", err
			} else if extra {
				return "", multiLineError()
			}
			break
		}
		if key == pasteBegin {
			text, err := u.readPaste()
			if err != nil {
				if errors.Is(err, input.ErrInvalid) {
					_, _ = u.drainBurst()
				}
				return "", err
			}
			e.insert(text)
		} else {
			e.apply(key)
		}
		if e.size > input.MaxLength {
			if u.terminal.active {
				_, _ = u.drainBurst()
			} else {
				for {
					_, err := u.reader.ReadSlice('\n')
					if !errors.Is(err, bufio.ErrBufferFull) {
						break
					}
				}
			}
			return "", fmt.Errorf("%w：单行内容不能超过 64 KiB", input.ErrInvalid)
		}
		if !secret && u.reader.Buffered() == 0 {
			u.drawEditor(&e, width, false)
		}
	}
	value = strings.Join(e.text, "")
	if err := input.Text(value); err != nil {
		return "", err
	}
	if !secret {
		e.pos = len(e.text)
		u.drawEditor(&e, width, false)
	}
	return strings.TrimSpace(value), nil
}
