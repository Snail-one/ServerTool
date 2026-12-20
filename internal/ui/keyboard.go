package ui

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"snail_tool/internal/input"
)

const pasteBegin = "\x1b[200~"
const pasteEnd = "\x1b[201~"

// Escape by itself is not the beginning of an indefinitely blocking read.
func (u *UI) readKey() (string, error) {
	r, _, err := u.reader.ReadRune()
	if err != nil || r != '\x1b' {
		return string(r), err
	}
	seq := []byte{27}
	for len(seq) < 25 {
		if u.reader.Buffered() == 0 {
			ready, err := u.terminal.ready(75)
			if err != nil || !ready {
				return "", err
			}
		}
		b, err := u.reader.ReadByte()
		if err != nil {
			return "", err
		}
		if b < 0x20 || len(seq) == 1 && b != '[' && b != 'O' {
			_ = u.reader.UnreadByte()
			return "", nil
		}
		seq = append(seq, b)
		if len(seq) > 2 && b >= 0x40 && b <= 0x7e {
			return string(seq), nil
		}
	}
	return "", nil
}

func (u *UI) readPaste() (string, error) {
	var text strings.Builder
	matched := 0
	for {
		b, err := u.reader.ReadByte()
		if err != nil {
			return "", err
		}
		if b == pasteEnd[matched] {
			matched++
			if matched == len(pasteEnd) {
				break
			}
			continue
		}
		if text.Len() <= input.MaxLength {
			text.WriteString(pasteEnd[:matched])
		}
		matched = 0
		if b == 27 {
			matched = 1
		} else if text.Len() <= input.MaxLength {
			text.WriteByte(b)
		}
	}
	value := text.String()
	if strings.ContainsAny(value, "\r\n") {
		return "", multiLineError()
	}
	if err := input.Text(value); err != nil {
		return "", err
	}
	return value, nil
}

func multiLineError() error {
	return fmt.Errorf("%w：一次只能输入一行，已忽略多行粘贴", input.ErrInvalid)
}

// Older terminals send an unmarked burst. Never feed queued answers from
// the same burst into a subsequent prompt. Pipes keep their line semantics.
func (u *UI) drainBurst() (bool, error) {
	if !u.terminal.active {
		return false, nil
	}
	extra := false
	for {
		if n := u.reader.Buffered(); n > 0 {
			_, _ = u.reader.Discard(n)
			extra = true
		}
		ready, err := u.terminal.ready(12)
		if !ready || err != nil {
			return extra, err
		}
		if _, err := u.reader.Peek(1); err != nil {
			if errors.Is(err, io.EOF) {
				u.inputEnded = true
			}
			return extra, err
		}
	}
}
