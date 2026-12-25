package common

import (
	"errors"
	"os"
	"path/filepath"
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
