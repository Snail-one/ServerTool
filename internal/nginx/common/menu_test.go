package common

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/ui"
)

func scriptedView(t *testing.T, answers string) *ui.UI {
	t.Helper()
	path := filepath.Join(t.TempDir(), "answers")
	if err := os.WriteFile(path, []byte(answers), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	prev := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = prev }()
	return ui.New()
}

func TestFormNavigationInputs(t *testing.T) {
	view := scriptedView(t, "\n-\n0\nq\n")
	f := &Form{V: view}
	if got := f.Ask("默认值", "default"); got != "default" || f.Err != nil {
		t.Fatalf("empty input = %q, %v", got, f.Err)
	}
	if got := f.Ask("可清空", "value"); got != "" || f.Err != nil {
		t.Fatalf("dash input = %q, %v", got, f.Err)
	}
	f.Ask("上一步", "value")
	if !errors.Is(f.Err, ui.ErrReturnToMenu) {
		t.Fatalf("0 error = %v", f.Err)
	}
	f.Err = nil
	f.Ask("取消", "value")
	if !errors.Is(f.Err, ui.ErrCancelAction) {
		t.Fatalf("q error = %v", f.Err)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	t.Setenv("NO_COLOR", "1")
	previous := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = writer
	fn()
	writer.Close()
	os.Stdout = previous
	data, err := io.ReadAll(reader)
	reader.Close()
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestProxyTargetHintCard(t *testing.T) {
	text := captureStdout(t, func() { ProxyTargetHintCard(true, false) })
	for _, want := range []string{"代理目标提示", "8080", "127.0.0.1:3000", "https://backend.example.com", "多目标", "8080|127.0.0.1:3000", "选择容器", "d"} {
		if !strings.Contains(text, want) {
			t.Fatalf("hint card missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "静态首页") {
		t.Fatalf("unexpected static hint:\n%s", text)
	}
	text = captureStdout(t, func() { ProxyTargetHintCard(false, true) })
	for _, want := range []string{"静态首页", "留空", "选择容器"} {
		if !strings.Contains(text, want) {
			t.Fatalf("hint card missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "多目标") {
		t.Fatalf("unexpected multi-target hint:\n%s", text)
	}
}

func TestDomainHintCard(t *testing.T) {
	text := captureStdout(t, func() { DomainHintCard() })
	for _, want := range []string{"╭─ 域名规则", "普通域名", "www.example.com", "泛域名", "*.example.com", "格式限制"} {
		if !strings.Contains(text, want) {
			t.Fatalf("domain hint card missing %q:\n%s", want, text)
		}
	}
}

func TestRunStepsBackAndCancel(t *testing.T) {
	var prompts []string
	step := func(name string, err error) func() error {
		return func() error {
			prompts = append(prompts, name)
			return err
		}
	}
	backRun := false
	back := func() error {
		prompts = append(prompts, "back")
		if !backRun {
			backRun = true
			return ui.ErrReturnToMenu
		}
		return nil
	}
	err := RunSteps(
		ui.PromptStep{Run: step("first", nil)},
		ui.PromptStep{Run: step("second", nil)},
		ui.PromptStep{Run: back},
		ui.PromptStep{Run: step("second-again", nil)},
		ui.PromptStep{Run: step("cancel", ui.ErrCancelAction)},
	)
	if !errors.Is(err, ui.ErrCancelAction) {
		t.Fatalf("RunSteps error = %v", err)
	}
	want := []string{"first", "second", "back", "second", "back", "second-again", "cancel"}
	if len(prompts) != len(want) {
		t.Fatalf("prompts = %v", prompts)
	}
	for i := range want {
		if prompts[i] != want[i] {
			t.Fatalf("prompts = %v", prompts)
		}
	}
}
