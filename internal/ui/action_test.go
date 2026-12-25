package ui

import (
	"os/exec"
	"strings"
	"testing"
)

func TestRunActionTreatsInterruptedCommandAsGracefulExit(t *testing.T) {
	view := &UI{}
	interrupted := exec.Command("sh", "-c", "exit 130").Run()
	output := captureStdout(t, func() {
		RunAction(view, "命令失败", func() error { return interrupted })
	})
	if !view.InputEnded() {
		t.Fatal("interrupted command must end the session")
	}
	if strings.Contains(output, "错误") || strings.Contains(output, "按回车") {
		t.Fatalf("interrupted command should exit quietly: %q", output)
	}
}

func TestIsReturnChoice(t *testing.T) {
	for _, choice := range []string{"0", "q", "Q", "exit", " EXIT ", "返回", " 返回 "} {
		if !IsReturnChoice(choice) {
			t.Fatalf("IsReturnChoice(%q) = false", choice)
		}
	}
	for _, choice := range []string{"", "1", "quit"} {
		if IsReturnChoice(choice) {
			t.Fatalf("IsReturnChoice(%q) = true", choice)
		}
	}
}

func TestInterruptedNestedActionStopsSession(t *testing.T) {
	view := &UI{}
	output := captureStdout(t, func() {
		RunAction(view, "外层失败", func() error {
			RunAction(view, "内层失败", func() error { return ErrInterrupted })
			RunAction(view, "下一项", func() error {
				t.Fatal("started another action after interrupt")
				return nil
			})
			return nil
		})
	})
	if !view.InputEnded() || output != "" {
		t.Fatalf("ended=%v, output=%q", view.InputEnded(), output)
	}
}
