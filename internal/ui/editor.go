package ui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"snail_tool/internal/input"
)

type historyEntry struct{ prompt, value string }

func keepHistory(prompt string) bool {
	if prompt == "" {
		return false
	}
	lower := strings.ToLower(prompt)
	for _, word := range []string{"密码", "口令", "钥", "令牌", "代理", "对端配置", "确认", "password", "secret", "token", "key", "psk"} {
		if strings.Contains(lower, word) {
			return false
		}
	}
	return true
}

type lineEditor struct {
	text               []rune
	pos, start, column int
	history            []string
	index              int
	draft              string
}

func (u *UI) editLine(prompt string, secret bool, columns, prefix int) (string, error) {
	var e lineEditor
	remember := !secret && keepHistory(prompt)
	if remember {
		for _, item := range u.history {
			if item.prompt == prompt {
				e.history = append(e.history, item.value)
			}
		}
		e.index = len(e.history)
	}
	if !secret && columns-prefix < 12 {
		fmt.Println()
		prefix = 0
	}
	width := max(2, columns-prefix-1)
	for {
		key, err := readKey(u.reader)
		if errors.Is(err, io.EOF) || key == "\x04" && len(e.text) == 0 {
			u.inputEnded = true
			return "", io.EOF
		}
		if err != nil {
			return "", err
		}
		if key == "\n" || key == "\r" {
			break
		}
		e.apply(key)
		if len(e.text) > input.MaxLength {
			// Discard the remainder so it cannot be interpreted as a new answer.
			for {
				_, err := u.reader.ReadSlice('\n')
				if !errors.Is(err, bufio.ErrBufferFull) {
					break
				}
			}
			return "", fmt.Errorf("%w：单行内容不能超过 64 KiB", input.ErrInvalid)
		}
		if !secret && u.reader.Buffered() == 0 {
			fmt.Print(e.render(width))
		}
	}
	value := string(e.text)
	if err := input.Text(value); err != nil {
		return "", err
	}
	if !secret {
		e.pos = len(e.text)
		fmt.Print(e.render(width))
	}
	value = strings.TrimSpace(value)
	if remember && value != "" && len(value) <= 4096 && !strings.Contains(value, "@") && !strings.Contains(value, "--psk=") &&
		(len(e.history) == 0 || value != e.history[len(e.history)-1]) {
		u.history = append(u.history, historyEntry{prompt, value})
		if len(u.history) > 100 {
			u.history = u.history[1:]
		}
	}
	return value, nil
}

// Read a single character or a bounded CSI/SS3 terminal key sequence.
func readKey(reader *bufio.Reader) (string, error) {
	r, _, err := reader.ReadRune()
	if err != nil || r != '\x1b' {
		return string(r), err
	}
	next, err := reader.ReadByte()
	if err != nil {
		return "", err
	}
	if next != '[' && next != 'O' {
		_ = reader.UnreadByte()
		return "", nil
	}
	var seq strings.Builder
	seq.WriteByte(next)
	for seq.Len() < 24 {
		b, err := reader.ReadByte()
		if err != nil {
			return "", err
		}
		if b < 0x20 {
			_ = reader.UnreadByte()
			break
		}
		seq.WriteByte(b)
		if b >= 0x40 && b <= 0x7e {
			return "\x1b" + seq.String(), nil
		}
	}
	return "", nil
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
			e.text = slices.Delete(e.text, e.pos-1, e.pos)
			e.pos--
		}
	case "\x04", "\x1b[3~":
		if e.pos < len(e.text) {
			e.text = slices.Delete(e.text, e.pos, e.pos+1)
		}
	case "\x15":
		e.text = nil
		e.pos = 0
	case "\x17":
		end := e.pos
		for e.pos > 0 && unicode.IsSpace(e.text[e.pos-1]) {
			e.pos--
		}
		for e.pos > 0 && !unicode.IsSpace(e.text[e.pos-1]) {
			e.pos--
		}
		e.text = slices.Delete(e.text, e.pos, end)
	case "\x1b[A", "\x1bOA":
		if e.index == 0 {
			return
		}
		if e.index == len(e.history) {
			e.draft = string(e.text)
		}
		e.index--
		e.text = []rune(e.history[e.index])
		e.pos = len(e.text)
	case "\x1b[B", "\x1bOB":
		if e.index == len(e.history) {
			return
		}
		e.index++
		if e.index == len(e.history) {
			e.text = []rune(e.draft)
		} else {
			e.text = []rune(e.history[e.index])
		}
		e.pos = len(e.text)
	default:
		if utf8.RuneCountInString(key) != 1 {
			return
		}
		r, _ := utf8.DecodeRuneInString(key)
		e.text = slices.Insert(e.text, e.pos, r)
		e.pos++
	}
}

// Scroll within the input area, leaving the prompt untouched.
func (e *lineEditor) render(width int) string {
	// Keep the character under the cursor visible, including wide characters.
	limit := width
	if e.pos < len(e.text) {
		limit -= editorWidth(e.text[e.pos])
	}
	e.start = min(e.start, e.pos)
	cursor := 0
	for i := e.pos - 1; i >= e.start; i-- {
		w := editorWidth(e.text[i])
		if cursor+w > limit {
			e.start = i + 1
			break
		}
		cursor += w
	}
	// Reclaim space after deleting text or recalling a shorter history entry.
	right := 0
	for _, r := range e.text[e.pos:] {
		right += editorWidth(r)
		if cursor+right >= width {
			break
		}
	}
	for e.start > 0 {
		w := editorWidth(e.text[e.start-1])
		if cursor+right+w > width {
			break
		}
		e.start--
		cursor += w
	}
	var out strings.Builder
	if e.column > 0 {
		fmt.Fprintf(&out, "\x1b[%dD", e.column)
	}
	out.WriteString("\x1b[K")
	used := 0
	for _, r := range e.text[e.start:] {
		w := editorWidth(r)
		if used+w > width {
			break
		}
		if !unicode.IsPrint(r) {
			r = ' '
		}
		out.WriteRune(r)
		used += w
	}
	if used > cursor {
		fmt.Fprintf(&out, "\x1b[%dD", used-cursor)
	}
	e.column = cursor
	return out.String()
}

func editorWidth(r rune) int {
	if unicode.Is(unicode.Mn, r) {
		return 0
	}
	if r >= 0x2e80 && unicode.IsPrint(r) {
		return 2
	}
	return 1
}
