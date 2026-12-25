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
	file          *os.File
	signals       chan os.Signal
	pendingSignal os.Signal
	interrupted   bool
	active        bool
	tty           bool
	resize        func(int)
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
	t.pendingSignal = nil
	t.interrupted = false
	if t.file == nil {
		return 0, nil, nil
	}
	fd := int(t.file.Fd())
	original, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if t.signals == nil {
		t.signals = make(chan os.Signal, 4)
	}
	t.tty = !errors.Is(err, unix.ENOTTY)
	if !t.tty {
		// Poll pipes synchronously so no abandoned read can consume more input.
		signal.Notify(t.signals, unix.SIGINT)
		t.active = true
		return 0, t.stopSignals, nil
	}
	if err != nil {
		return 0, nil, err
	}
	width := columns()
	if os.Getenv("TERM") == "dumb" || original.Lflag&unix.ICANON == 0 || (!secret && original.Lflag&unix.ECHO == 0) {
		width = 0
	}
	changeMode := width > 0 || secret
	mode := *original
	if changeMode {
		mode.Lflag &^= unix.ECHO | unix.ECHONL
		if width > 0 {
			mode.Lflag &^= unix.ICANON | unix.IEXTEN
			mode.Cc[unix.VMIN], mode.Cc[unix.VTIME], mode.Cc[unix.VSUSP] = 1, 0, 0
		}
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
	if changeMode {
		if err := set(&mode); err != nil {
			signal.Stop(t.signals)
			return 0, nil, err
		}
	}
	t.active = true
	if width > 0 {
		fmt.Print("\x1b[?2004h")
	}
	return width, func() {
		t.resize = nil
		if width > 0 {
			fmt.Print("\x1b[?2004l")
		}
		if changeMode {
			if err := set(original); err != nil {
				fmt.Fprintln(os.Stderr, "无法恢复终端设置", err)
			}
		}
		t.stopSignals()
	}, nil
}

func (t *terminal) stopSignals() {
	t.active = false
	signal.Stop(t.signals)
	handle := func(sig os.Signal) bool {
		s, ok := sig.(unix.Signal)
		if !ok {
			return true
		}
		if s == unix.SIGINT {
			t.interrupted = true
			return true
		}
		_ = unix.Kill(os.Getpid(), s)
		return false
	}
	if t.pendingSignal != nil {
		sig := t.pendingSignal
		t.pendingSignal = nil
		if !handle(sig) {
			return
		}
	}
	for {
		select {
		case sig := <-t.signals:
			if !handle(sig) {
				return
			}
		default:
			return
		}
	}
}

func (t *terminal) ready(ms int) (bool, error) {
	if !t.active {
		return true, nil
	}
	if t.pendingSignal != nil {
		return false, unix.EINTR
	}
	fds := []unix.PollFd{{Fd: int32(t.file.Fd()), Events: unix.POLLIN}}
	for {
		select {
		case sig := <-t.signals:
			if sig == unix.SIGINT {
				t.interrupted = true
				return false, ErrInterrupted
			}
			t.pendingSignal = sig
			return false, unix.EINTR
		default:
		}
		n, err := unix.Poll(fds, ms)
		if !errors.Is(err, unix.EINTR) {
			return n > 0, err
		}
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
