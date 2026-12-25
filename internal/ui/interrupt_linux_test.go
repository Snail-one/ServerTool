package ui

import (
	"bufio"
	"errors"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestWatchInterruptRequestsGracefulExit(t *testing.T) {
	view := &UI{}
	stop := view.WatchInterrupt()
	defer stop()
	if err := unix.Kill(os.Getpid(), unix.SIGINT); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !view.InputEnded() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !view.InputEnded() {
		t.Fatal("Ctrl+C was not recorded as a graceful exit")
	}
	if _, err := view.ReadLine(); !errors.Is(err, ErrInterrupted) {
		t.Fatalf("ReadLine() error = %v", err)
	}
}

func TestWatchInterruptUnblocksPipeRead(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	view := &UI{reader: bufio.NewReader(reader)}
	stop := view.WatchInterrupt()
	defer stop()
	result := make(chan error, 1)
	go func() {
		_, err := view.ReadLine()
		result <- err
	}()
	time.Sleep(20 * time.Millisecond)
	if err := unix.Kill(os.Getpid(), unix.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, ErrInterrupted) || !view.InputEnded() {
			t.Fatalf("ReadLine() error = %v, ended = %v", err, view.InputEnded())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pipe read did not stop after Ctrl+C")
	}
}

func TestInterruptLeavesPipeInputForNextReader(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	view := New()
	view.terminal.file = reader
	// Simulate a signal delivered while a partial response is pending.
	if _, err := writer.WriteString("partial"); err != nil {
		t.Fatal(err)
	}
	stop := view.WatchInterrupt()
	defer stop()
	result := make(chan error, 1)
	go func() {
		_, err := view.ReadLine()
		result <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		n, err := unix.IoctlGetInt(int(reader.Fd()), unix.TIOCINQ)
		if err != nil || time.Now().After(deadline) {
			t.Fatalf("waiting for partial read: %v", err)
		}
		if n == 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if err := unix.Kill(os.Getpid(), unix.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, ErrInterrupted) || !view.InputEnded() {
			t.Fatalf("err=%v, ended=%v", err, view.InputEnded())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("read did not stop")
	}
	stop()
	if _, err := writer.WriteString("next\n"); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	if line, err := bufio.NewReader(reader).ReadString('\n'); err != nil || line != "next\n" {
		t.Fatalf("next reader got %q, %v", line, err)
	}
}
