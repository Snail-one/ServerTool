package vnstat

import (
	"errors"
	"os"
	"reflect"
	"testing"

	"snail_tool/internal/ui"
)

func restoreDependencies(t *testing.T) {
	t.Helper()
	previousExists, previousOutput, previousPackageRun, previousProgramRun, previousServiceRun, previousRoot := commandExists, programOutput, packageRun, programRun, serviceRun, isRoot
	t.Cleanup(func() {
		commandExists, programOutput, packageRun, programRun, serviceRun, isRoot = previousExists, previousOutput, previousPackageRun, previousProgramRun, previousServiceRun, previousRoot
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
	programOutput = func(string, ...string) (string, error) { return "vnStat 2.12\n", nil }
	var calls [][]string
	programRun = func(name string, args ...string) error {
		calls = append(calls, append([]string{name}, args...))
		return nil
	}
	view := newUIWithInput(t, "1\n\nq\n")
	if err := Run(view); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("Run() error = %v", err)
	}
	if !reflect.DeepEqual(calls, [][]string{{"vnstat"}}) {
		t.Fatalf("traffic calls = %v", calls)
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
