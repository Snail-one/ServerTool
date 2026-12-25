package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestInteractiveTerminal(t *testing.T) {
	if os.Getenv("SERVERTOOL_TEST_TERMINAL") == "1" {
		view := New()
		for i := 0; i < 2; i++ {
			StartPage("定时器", fmt.Sprintf("步骤 %d", i+1))
			v, err := view.Ask("触发时间：")
			if err != nil {
				if errors.Is(err, ErrInterrupted) && view.InputEnded() {
					return
				}
				t.Fatal(err)
			}

			fmt.Printf("time=%s\n", v)
		}
		v, err := view.AskSecret("隐藏：")
		if err != nil || v != "abc" {
			t.Fatal("secret entry failed")
		}
		return
	}
	for _, interrupt := range []bool{false, true} {
		t.Run(fmt.Sprintf("interrupt=%t", interrupt), func(t *testing.T) {
			master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
			if err != nil {
				t.Skip(err)
			}
			defer master.Close()
			fd := int(master.Fd())
			if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
				t.Fatal(err)
			}
			number, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
			if err != nil {
				t.Fatal(err)
			}
			slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|unix.O_NOCTTY, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer slave.Close()
			attrs := func() unix.Termios {
				state, err := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
				if err != nil {
					t.Fatal(err)
				}
				return *state
			}
			before := attrs()
			resize := func(width uint16) {
				if err := unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: width}); err != nil {
					t.Fatal(err)
				}
			}
			resize(80)
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestInteractiveTerminal$")
			cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
			cmd.Env = append(os.Environ(), "SERVERTOOL_TEST_TERMINAL=1", "TERM=xterm", "NO_COLOR=1")
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if cmd.ProcessState == nil {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			}()
			var output bytes.Buffer
			wait := func(target string) string {
				t.Helper()
				for {
					if idx := bytes.Index(output.Bytes(), []byte(target)); idx >= 0 {
						return string(output.Next(idx + len(target)))
					}
					n, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 3000)
					if err == unix.EINTR {
						continue
					}
					if err != nil || n == 0 {
						t.Fatalf("waiting for %q: %v, output %q", target, err, output.String())
					}
					buf := make([]byte, 4096)
					count, err := master.Read(buf)
					if err != nil {
						t.Fatal(err)
					}
					output.Write(buf[:count])
				}
			}
			send := func(s string) {
				if _, err := master.WriteString(s); err != nil {
					t.Fatal(err)
				}
			}
			wait("\x1b[2J")
			wait("定时器  ›  步骤 1")
			wait("\x1b[?2004h")
			wait("触发时间：")
			if interrupt {
				send(pasteBegin + "unfinished")
				if err := cmd.Process.Signal(os.Interrupt); err != nil {
					t.Fatal(err)
				}
				if err := cmd.Wait(); err != nil || ctx.Err() != nil {
					t.Fatalf("interrupt should exit gracefully: %v", err)
				}
			} else {
				for _, burst := range []string{pasteBegin + "first\nsecond\n" + pasteEnd, "first\rsecond\r"} {
					send(burst)
					if s := wait("触发时间："); !strings.Contains(s, "多行粘贴") || strings.Contains(s, "time=") {
						t.Fatalf("unexpected submission: %q", s)
					}
				}
				send(pasteBegin + "*-*-* 03:30:00" + pasteEnd)
				wait("03:30:00")
				resize(24)
				wait("03:30:00")
				send(strings.Repeat("\x1b[D", 4) + "\x7f4\r")
				wait("time=*-*-* 03:40:00")
				wait("\x1b[2J")
				wait("定时器  ›  步骤 2")
				wait("触发时间：")
				send("\x1b")
				wait("\x1b[K")
				send("\x1b[Anew\x1b[B\r")
				wait("time=new")
				wait("隐藏：")
				send("\x1b[Aac\x1b[Db\r")
				if s := wait("\x1b[?2004l"); strings.Contains(s, "ac") || strings.Contains(s, "abc") {
					t.Fatal("secret echoed")
				}
				if err := cmd.Wait(); err != nil {
					t.Fatal(err)
				}
			}
			if attrs() != before {
				t.Fatal("terminal attributes not restored")
			}
		})
	}
}
