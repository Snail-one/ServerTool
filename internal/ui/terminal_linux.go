package ui

import (
	"errors"
	"fmt"
	"os"
	"os/signal"

	"golang.org/x/sys/unix"
)

// terminal owns stdin only during a prompt. External commands must inherit
// normal terminal settings and retain their own interrupt handling.
type terminal struct {
	file    *os.File
	signals chan os.Signal
	active  bool
	resize  func(int)
}

func columns() int {
	size, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0
	}
	if size.Col == 0 {
		return 80
	}
	return int(size.Col)
}

func (t *terminal) prepare(secret bool) (int, func(), error) {
	if t.file == nil {
		return 0, nil, nil
	}
	fd := int(t.file.Fd())
	original, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if errors.Is(err, unix.ENOTTY) {
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	width := columns()
	if os.Getenv("TERM") == "dumb" || original.Lflag&unix.ICANON == 0 || (!secret && original.Lflag&unix.ECHO == 0) {
		width = 0
	}
	if width == 0 && !secret {
		return 0, nil, nil
	}

	mode := *original
	mode.Lflag &^= unix.ECHO | unix.ECHONL
	if width > 0 {
		mode.Lflag &^= unix.ICANON | unix.IEXTEN
		mode.Cc[unix.VMIN], mode.Cc[unix.VTIME], mode.Cc[unix.VSUSP] = 1, 0, 0
	}
	if t.signals == nil {
		t.signals = make(chan os.Signal, 4)
	}
	signal.Notify(t.signals, unix.SIGHUP, unix.SIGINT, unix.SIGQUIT, unix.SIGTERM)
	set := func(attrs *unix.Termios) error {
		for {
			err := unix.IoctlSetTermios(fd, unix.TCSETS, attrs)
			if !errors.Is(err, unix.EINTR) {
				return err
			}
		}
	}
	if err := set(&mode); err != nil {
		signal.Stop(t.signals)
		return 0, nil, err
	}
	t.active = true
	if width > 0 {
		fmt.Print("\x1b[?2004h")
	}
	return width, func() {
		t.active = false
		t.resize = nil
		if width > 0 {
			fmt.Print("\x1b[?2004l")
		}
		if err := set(original); err != nil {
			fmt.Fprintln(os.Stderr, "无法恢复终端设置", err)
		}
		signal.Stop(t.signals)
		select {
		case sig := <-t.signals:
			_ = unix.Kill(os.Getpid(), sig.(unix.Signal))
		default:
		}
	}, nil
}

func (t *terminal) ready(ms int) (bool, error) {
	if !t.active {
		return true, nil
	}
	fds := []unix.PollFd{{Fd: int32(t.file.Fd()), Events: unix.POLLIN}}
	for {
		if len(t.signals) > 0 {
			return false, unix.EINTR
		}
		n, err := unix.Poll(fds, ms)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		return n > 0, err
	}
}

// Poll on the input goroutine so interrupted reads unwind through the same
// restore path as EOF, including a partial UTF-8 character or paste.
func (t *terminal) Read(p []byte) (int, error) {
	if !t.active {
		return t.file.Read(p)
	}
	for {
		ok, err := t.ready(120)
		if err != nil {
			return 0, err
		}
		if t.resize != nil {
			t.resize(columns())
		}
		if ok {
			return t.file.Read(p)
		}
	}
}
