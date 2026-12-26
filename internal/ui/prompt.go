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

// InputEnded reports whether standard input reached EOF or the session ended
// after Ctrl+C.
func (u *UI) InputEnded() bool { return u.inputEnded.Load() }

func (u *UI) exitChannel() chan struct{} {
	u.exitInit.Do(func() { u.exitCh = make(chan struct{}) })
	return u.exitCh
}

func (u *UI) requestExit() {
	ch := u.exitChannel()
	u.exitRequested.Store(true)
	u.inputEnded.Store(true)
	u.exitClose.Do(func() { close(ch) })
}

func (u *UI) finishInput(err error) {
	if errors.Is(err, io.EOF) {
		u.inputEnded.Store(true)
	}
	if errors.Is(err, ErrInterrupted) {
		u.requestExit()
	}
}

func (u *UI) Ask(prompt string) (string, error) {
	return u.ask(prompt, false, false)
}

// AskSecret reads a hidden value.
func (u *UI) AskSecret(prompt string) (string, error) {
	return u.ask(prompt, true, false)
}

// AskRequired behaves like Ask but keeps waiting when the user submits an
// empty line. Interactive prompts update in place without reprinting.
func (u *UI) AskRequired(prompt string) (string, error) {
	return u.ask(prompt, false, true)
}

func (u *UI) ask(prompt string, secret, required bool) (string, error) {
	prompt = normalizePrompt(prompt)
	for {
		value, err := u.readInput(prompt, secret, required)
		if !errors.Is(err, input.ErrInvalid) {
			return value, err
		}
		fmt.Println(WarningText(err.Error()))
	}
}

// ReadLine consumes one response without printing a prompt.
func (u *UI) ReadLine() (string, error) {
	return u.readInput("", false, false)
}

func (u *UI) readInput(prompt string, secret, required bool) (value string, err error) {
	if u.exitRequested.Load() {
		return "", ErrInterrupted
	}
	columns, restore, err := u.terminal.prepare(secret)
	if err != nil {
		return "", fmt.Errorf("无法设置终端输入: %w", err)
	}
	if restore != nil {
		defer func() {
			restore()
			if u.terminal.interrupted {
				value, err = "", ErrInterrupted
				u.finishInput(err)
			}
		}()
	}
	if u.exitRequested.Load() {
		return "", ErrInterrupted
	}
	if restore == nil && u.terminal.file != nil {
		stopInterrupts := u.WatchInterrupt()
		defer stopInterrupts()
	}
	prefix := ""
	if prompt != "" {
		prefix = paint(bold+orange, "❯ ") + paint(bold, prompt) + " "
		fmt.Print(prefix)
	}
	if columns > 0 {
		return u.editLineMode(secret, columns, displayWidth(prefix), required)
	}
	if secret && u.terminal.tty {
		defer fmt.Println()
	}
	var line []byte
	tooLong := false
	readLine := func() ([]byte, error) {
		if u.terminal.active {
			return u.reader.ReadSlice('\n')
		}
		select {
		case <-u.exitChannel():
			return nil, ErrInterrupted
		default:
		}
		type result struct {
			part []byte
			err  error
		}
		done := make(chan result, 1)
		go func() {
			part, err := u.reader.ReadSlice('\n')
			done <- result{part, err}
		}()
		select {
		case result := <-done:
			return result.part, result.err
		case <-u.exitChannel():
			return nil, ErrInterrupted
		}
	}
	for {
		line = nil
		tooLong = false
		for {
			part, readErr := readLine()
			if !tooLong {
				if len(line)+len(part) > input.MaxLength+2 {
					tooLong = true
					line = nil
				} else {
					line = append(line, part...)
				}
			}
			if errors.Is(readErr, bufio.ErrBufferFull) {
				continue
			}
			if readErr != nil {
				u.finishInput(readErr)
				return "", readErr
			}
			break
		}
		if u.exitRequested.Load() {
			u.finishInput(ErrInterrupted)
			return "", ErrInterrupted
		}
		if tooLong {
			return "", fmt.Errorf("%w：单行内容不能超过 64 KiB", input.ErrInvalid)
		}
		value = strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r")
		if strings.ContainsRune(value, '\x03') {
			u.finishInput(ErrInterrupted)
			return "", ErrInterrupted
		}
		if err := input.Text(value); err != nil {
			return "", err
		}
		value = strings.TrimSpace(value)
		if required && value == "" {
			continue
		}
		return value, nil
	}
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
