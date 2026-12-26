package assemblytools

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"snail_tool/internal/system/packagemanager"
	"snail_tool/internal/ui"
)

func restoreDependencies(t *testing.T) {
	t.Helper()
	previousExists, previousRun, previousOutput, previousRoot := commandExists, commandRun, commandOutput, isRoot
	t.Cleanup(func() {
		commandExists, commandRun, commandOutput, isRoot = previousExists, previousRun, previousOutput, previousRoot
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

func TestPackagesForManagers(t *testing.T) {
	for _, tc := range []struct {
		id, manager string
		want        []string
	}{
		{"nasm", "apt-get", []string{"nasm"}},
		{"binutils", "dnf", []string{"binutils"}},
		{"gdb", "pacman", []string{"gdb"}},
		{"qemu", "apt-get", []string{"qemu-user"}},
		{"qemu", "zypper", []string{"qemu-linux-user"}},
		{"cross-arm", "apt-get", []string{"binutils-arm-linux-gnueabihf"}},
		{"cross-arm", "dnf", []string{"binutils-arm-linux-gnu"}},
		{"cross-aarch64", "pacman", []string{"aarch64-linux-gnu-binutils"}},
		{"cross-riscv64", "zypper", []string{"cross-riscv64-binutils"}},
	} {
		if got := packagesFor(tc.id, tc.manager); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("packagesFor(%q, %q) = %v, want %v", tc.id, tc.manager, got, tc.want)
		}
	}
}

func TestRunInstallsNASM(t *testing.T) {
	restoreDependencies(t)
	installed := false
	commandExists = func(name string) bool { return name == "apt-get" }
	commandOutput = func(string, ...string) (string, error) {
		if installed {
			return "nasm\tinstall ok installed\n", nil
		}
		return "", nil
	}
	isRoot = func() bool { return true }
	var calls [][]string
	commandRun = func(name string, args ...string) error {
		calls = append(calls, append([]string{name}, args...))
		if len(args) > 0 && args[0] == "install" {
			installed = true
		}
		return nil
	}
	if err := Run(newUIWithInput(t, "1\ny\n\nq\n")); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("Run() error = %v", err)
	}
	want := [][]string{{"apt-get", "update"}, {"apt-get", "install", "-y", "nasm"}}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestCrossToolchainMenuInstallsTarget(t *testing.T) {
	restoreDependencies(t)
	installed := false
	commandExists = func(name string) bool { return name == "apt-get" }
	commandOutput = func(string, ...string) (string, error) {
		if installed {
			return "binutils-aarch64-linux-gnu\tinstall ok installed\n", nil
		}
		return "", nil
	}
	isRoot = func() bool { return true }
	var calls [][]string
	commandRun = func(name string, args ...string) error {
		calls = append(calls, append([]string{name}, args...))
		if len(args) > 0 && args[0] == "install" {
			installed = true
		}
		return nil
	}
	if err := Run(newUIWithInput(t, "4\n2\ny\n\nq\nq\n")); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("Run() error = %v", err)
	}
	want := [][]string{{"apt-get", "update"}, {"apt-get", "install", "-y", "binutils-aarch64-linux-gnu"}}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestCrossBadgeUsesUnifiedStatusLabels(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for state, want := range map[int]string{0: "[未安装]", 1: "[部分安装]", 3: "[已安装]"} {
		installed := map[string]bool{}
		for index := 0; index < state; index++ {
			for _, pkg := range packagesFor(crossTools[index].id, "apt-get") {
				installed[pkg] = true
			}
		}
		inventory := &Inventory{manager: packagemanager.Manager{Name: "apt-get"}, installed: installed}
		if got := inventory.CrossBadge(); got != want {
			t.Fatalf("CrossBadge() with %d/3 = %q, want %q", state, got, want)
		}
	}
}

func TestInstallRequiresRoot(t *testing.T) {
	restoreDependencies(t)
	commandExists = func(name string) bool { return name == "apt-get" }
	commandOutput = func(string, ...string) (string, error) { return "", nil }
	isRoot = func() bool { return false }
	commandRun = func(string, ...string) error {
		t.Fatal("non-root install should not invoke package manager")
		return nil
	}
	inventory := NewInventory()
	if err := runTool(newUIWithInput(t, ""), inventory, hostTools[0]); err == nil || !strings.Contains(err.Error(), "root") {
		t.Fatalf("runTool() error = %v", err)
	}
}
