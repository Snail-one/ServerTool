package ui

import (
	"errors"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"unsafe"
)

func prepareInput(input *os.File, secret bool) (int, func(), error) {
	if input == nil {
		return 0, nil, nil
	}
	fd := input.Fd()
	var original syscall.Termios
	if err := terminalAttributes(fd, syscall.TCGETS, &original); err != nil {
		if errors.Is(err, syscall.ENOTTY) {
			return 0, nil, nil
		}
		return 0, nil, err
	}

	var size [4]uint16
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdout.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&size)))
	columns := 0
	if errno == 0 && os.Getenv("TERM") != "dumb" && original.Lflag&syscall.ICANON != 0 && (secret || original.Lflag&syscall.ECHO != 0) {
		columns = int(size[1])
		if columns == 0 {
			columns = 80
		}
	} else if !secret {
		return 0, nil, nil
	}

	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, syscall.SIGHUP, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTERM)
	hidden := original
	hidden.Lflag &^= syscall.ECHO | syscall.ECHONL
	if columns > 0 {
		hidden.Lflag &^= syscall.ICANON | syscall.IEXTEN
		hidden.Cc[syscall.VMIN], hidden.Cc[syscall.VTIME] = 1, 0
		hidden.Cc[syscall.VSUSP] = 0
	}
	if err := terminalAttributes(fd, syscall.TCSETS, &hidden); err != nil {
		signal.Stop(interrupts)
		return 0, nil, err
	}

	done := make(chan struct{})
	var once sync.Once
	restore := func() {
		once.Do(func() {
			_ = terminalAttributes(fd, syscall.TCSETS, &original)
			signal.Stop(interrupts)
			close(done)
		})
	}
	go func() {
		select {
		case sig := <-interrupts:
			// Restore the terminal before passing the signal back to the process.
			restore()
			_ = syscall.Kill(os.Getpid(), sig.(syscall.Signal))
		case <-done:
		}
	}()
	return columns, restore, nil
}

func terminalAttributes(fd, request uintptr, attributes *syscall.Termios) error {
	for {
		_, _, err := syscall.Syscall(syscall.SYS_IOCTL, fd, request, uintptr(unsafe.Pointer(attributes)))
		switch err {
		case 0:
			return nil
		case syscall.EINTR:
			continue
		default:
			return err
		}
	}
}
