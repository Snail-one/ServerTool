package vnstat

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"snail_tool/internal/ui"
)

func restoreDependencies(t *testing.T) {
	t.Helper()
	previousExists, previousOutput, previousPackageRun, previousServiceRun, previousRoot := commandExists, programOutput, packageRun, serviceRun, isRoot
	t.Cleanup(func() {
		commandExists, programOutput, packageRun, serviceRun, isRoot = previousExists, previousOutput, previousPackageRun, previousServiceRun, previousRoot
	})
}

func newUIWithInput(t *testing.T, input string) *ui.UI {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.WriteString(input); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	previousStdin := os.Stdin
	os.Stdin = reader
	view := ui.New()
	os.Stdin = previousStdin
	t.Cleanup(func() { _ = reader.Close() })
	return view
}

func TestInspectReadsVersionAndPackageManager(t *testing.T) {
	restoreDependencies(t)
	commandExists = func(name string) bool { return name == "vnstat" || name == "apt-get" }
	programOutput = func(name string, args ...string) (string, error) {
		if name == "vnstat" && reflect.DeepEqual(args, []string{"--version"}) {
			return "vnStat 2.12 by Teemu Toivola\n", nil
		}
		return "", nil
	}
	status := inspect()
	if !status.Installed || status.Version != "vnStat 2.12 by Teemu Toivola" || status.Manager != "apt-get" {
		t.Fatalf("inspect() = %+v", status)
	}
}

func TestRunInstallsAndRefreshesStatus(t *testing.T) {
	restoreDependencies(t)
	installed := false
	commandExists = func(name string) bool {
		return name == "apt-get" || installed && name == "vnstat"
	}
	programOutput = func(string, ...string) (string, error) { return "vnStat 2.12\n", nil }
	isRoot = func() bool { return true }
	var calls [][]string
	packageRun = func(name string, args ...string) error {
		calls = append(calls, append([]string{name}, args...))
		if len(args) > 0 && args[0] == "install" {
			installed = true
		}
		return nil
	}
	view := newUIWithInput(t, "1\ny\n\nq\n")
	if err := Run(view); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("Run() error = %v", err)
	}
	want := [][]string{{"apt-get", "update"}, {"apt-get", "install", "-y", "vnstat"}}
	if !reflect.DeepEqual(calls, want) || !installed {
		t.Fatalf("calls = %v, installed = %v", calls, installed)
	}
}

func TestRunShowsTraffic(t *testing.T) {
	restoreDependencies(t)
	commandExists = func(name string) bool { return name == "vnstat" || name == "apt-get" }
	var calls [][]string
	programOutput = func(name string, args ...string) (string, error) {
		switch {
		case name == "vnstat" && reflect.DeepEqual(args, []string{"--version"}):
			return "vnStat 2.12\n", nil
		case name == "vnstat" && reflect.DeepEqual(args, []string{"--dbiflist", "1"}):
			calls = append(calls, append([]string{name}, args...))
			return "ens33\n", nil
		case name == "vnstat" && reflect.DeepEqual(args, []string{"--short", "--style", "1", "--locale", "C", "-i", "ens33"}):
			calls = append(calls, append([]string{name}, args...))
			return "                      rx      /      tx      /     total    /   estimated\n ens33:\n       2026-12     73.33 MiB  /    2.09 MiB  /   75.43 MiB  /  229.13 MiB\n     yesterday    956.82 KiB  /   57.71 KiB  /    0.99 MiB\n         today    227.61 KiB  /  222.70 KiB  /  450.31 KiB  /    1.32 MiB\n", nil
		default:
			t.Fatalf("unexpected programOutput call: %s %v", name, args)
			return "", nil
		}
	}
	view := newUIWithInput(t, "1\n\nq\n")
	if err := Run(view); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("Run() error = %v", err)
	}
	want := [][]string{
		{"vnstat", "--dbiflist", "1"},
		{"vnstat", "--short", "--style", "1", "--locale", "C", "-i", "ens33"},
	}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("traffic calls = %v, want %v", calls, want)
	}
}

func TestEnableService(t *testing.T) {
	restoreDependencies(t)
	commandExists = func(name string) bool { return name == "systemctl" }
	isRoot = func() bool { return true }
	programOutput = func(name string, args ...string) (string, error) {
		if name == "systemctl" && reflect.DeepEqual(args, []string{"is-active", "vnstat"}) {
			return "active\n", nil
		}
		return "", nil
	}
	var calls [][]string
	serviceRun = func(name string, args ...string) error {
		calls = append(calls, append([]string{name}, args...))
		return nil
	}
	if err := enableService(newUIWithInput(t, "y\n")); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, [][]string{{"systemctl", "enable", "--now", "vnstat"}}) {
		t.Fatalf("service calls = %v", calls)
	}
}

func TestDisableService(t *testing.T) {
	restoreDependencies(t)
	commandExists = func(name string) bool { return name == "systemctl" }
	isRoot = func() bool { return true }
	programOutput = func(name string, args ...string) (string, error) {
		if name == "systemctl" && reflect.DeepEqual(args, []string{"is-active", "vnstat"}) {
			return "inactive\n", nil
		}
		return "", nil
	}
	var calls [][]string
	serviceRun = func(name string, args ...string) error {
		calls = append(calls, append([]string{name}, args...))
		return nil
	}
	if err := disableService(newUIWithInput(t, "y\n")); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, [][]string{{"systemctl", "disable", "--now", "vnstat"}}) {
		t.Fatalf("service calls = %v", calls)
	}
}

func captureStdout(t *testing.T, run func()) string {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = previous }()
	run()
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDrawSeparatesNumericAndShortcutActions(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	output := captureStdout(t, func() {
		draw(Status{
			Installed:      true,
			Path:           "/usr/bin/vnstat",
			Version:        "vnStat 2.13",
			Systemd:        true,
			ServiceActive:  true,
			ServiceEnabled: false,
		})
	})
	toolIndex := strings.Index(output, "工具操作")
	shortcutIndex := strings.Index(output, "快捷操作")
	if toolIndex < 0 || shortcutIndex < 0 || shortcutIndex < toolIndex {
		t.Fatalf("menu sections missing or misordered:\n%s", output)
	}
	toolSection := output[toolIndex:shortcutIndex]
	shortcutSection := output[shortcutIndex:]
	if !strings.Contains(toolSection, "查看流量") || strings.Contains(toolSection, "重新检测工具") {
		t.Fatalf("numeric actions should only contain 查看流量:\n%s", output)
	}
	for _, item := range []string{"刷新状态", "启用并启动 vnStat 服务", "停止并禁用 vnStat 服务"} {
		if strings.Contains(toolSection, item) {
			t.Fatalf("shortcut %q should not be in 工具操作:\n%s", item, output)
		}
		if !strings.Contains(shortcutSection, item) {
			t.Fatalf("shortcut %q missing from 快捷操作:\n%s", item, output)
		}
	}
}

func TestRunRefreshesStatusWithShortcut(t *testing.T) {
	restoreDependencies(t)
	commandExists = func(name string) bool { return name == "vnstat" || name == "apt-get" }
	versionCalls := 0
	programOutput = func(name string, args ...string) (string, error) {
		if name == "vnstat" && reflect.DeepEqual(args, []string{"--version"}) {
			versionCalls++
			return "vnStat 2.12\n", nil
		}
		return "", nil
	}
	view := newUIWithInput(t, "r\nq\n")
	if err := Run(view); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("Run() error = %v", err)
	}
	if versionCalls != 2 {
		t.Fatalf("version calls = %d, want 2", versionCalls)
	}
}
