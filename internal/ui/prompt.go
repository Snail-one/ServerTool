package ui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"snail_tool/internal/input"
)

func New() *UI {
	u := &UI{}
	u.terminal.file = os.Stdin
	u.reader = bufio.NewReader(&u.terminal)
	return u
}

// InputEnded reports whether standard input reached EOF.
func (u *UI) InputEnded() bool { return u.inputEnded }

func (u *UI) Ask(prompt string) (string, error) {
	return u.ask(prompt, false)
}

func (u *UI) AskSecret(prompt string) (string, error) {
	return u.ask(prompt, true)
}

func (u *UI) ask(prompt string, secret bool) (string, error) {
	prompt = normalizePrompt(prompt)
	for {
		value, err := u.readInput(prompt, secret)
		if !errors.Is(err, input.ErrInvalid) {
			return value, err
		}
		fmt.Println(WarningText(err.Error()))
	}
}

// ReadLine consumes one response without printing a prompt.
func (u *UI) ReadLine() (string, error) {
	return u.readInput("", false)
}

func (u *UI) readInput(prompt string, secret bool) (string, error) {
	columns, restore, err := u.terminal.prepare(secret)
	if err != nil {
		return "", fmt.Errorf("无法设置终端输入: %w", err)
	}
	if restore != nil {
		defer restore()
	}
	prefix := ""
	if prompt != "" {
		prefix = paint(bold+orange, "❯ ") + paint(bold, prompt) + " "
		fmt.Print(prefix)
	}
	if columns > 0 {
		return u.editLine(secret, columns, displayWidth(prefix))
	}
	if secret && restore != nil {
		defer fmt.Println()
	}
	var line []byte
	tooLong := false
	for {
		part, err := u.reader.ReadSlice('\n')
		if !tooLong {
			if len(line)+len(part) > input.MaxLength+2 {
				tooLong = true
				line = nil
			} else {
				line = append(line, part...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				u.inputEnded = true
			}
			return "", err
		}
		break
	}
	if tooLong {
		return "", fmt.Errorf("%w：单行内容不能超过 64 KiB", input.ErrInvalid)
	}
	value := strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r")
	if err := input.Text(value); err != nil {
		return "", err
	}
	return strings.TrimSpace(value), nil
}

func (u *UI) Confirm(prompt string) (bool, error) {
	for {
		value, err := u.Ask(prompt)
		if err != nil {
			return false, err
		}
		if IsReturnChoice(value) {
			return false, ErrReturnToMenu
		}
		switch strings.ToLower(value) {
		case "y", "yes":
			return true, nil
		case "", "n", "no":
			return false, nil
		default:
			fmt.Println(WarningText("请输入 y 或 n，或输入 0/q 返回"))
		}
	}
}

func (u *UI) Pause() {
	u.PauseWithPrompt("按回车返回菜单…")
}

func (u *UI) PauseWithPrompt(prompt string) {
	if u.InputEnded() {
		return
	}
	prompt = strings.TrimSpace(prompt)
	if strings.HasSuffix(prompt, "...") {
		prompt = strings.TrimSuffix(prompt, "...") + "…"
	}
	fmt.Println()
	fmt.Print(paint(dim, prompt) + " ")
	_, _ = u.ReadLine()
	fmt.Println()
}

func normalizePrompt(prompt string) string {
	prompt = strings.TrimSpace(prompt)
	if strings.HasSuffix(prompt, ":") {
		prompt = strings.TrimSuffix(prompt, ":") + "："
	}
	return prompt
}
