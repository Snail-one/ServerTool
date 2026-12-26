package buildtools

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"snail_tool/internal/ui"
)

func restoreDependencies(t *testing.T) {
	t.Helper()
	previousExists, previousRun, previousOutput, previousRoot := commandExists, commandRun, commandOutput, isRoot
	t.Cleanup(func() {
		commandExists, commandRun, commandOutput, isRoot = previousExists, previousRun, previousOutput, previousRoot
	})
}

func TestPackagesForManagers(t *testing.T) {
	for manager, expected := range map[string][]string{
		"apt-get": {"build-essential"}, "apt": {"build-essential"},
		"dnf": {"gcc", "gcc-c++", "make"}, "yum": {"gcc", "gcc-c++", "make"},
		"pacman": {"base-devel"}, "zypper": {"gcc", "gcc-c++", "make"}, "apk": {"build-base"},
	} {
		t.Run(manager, func(t *testing.T) {
			if got := packagesFor(manager); !reflect.DeepEqual(got, expected) {
				t.Fatalf("packagesFor(%q) = %v, want %v", manager, got, expected)
			}
		})
	}
}

func TestInventoryRequiresAllMappedPackages(t *testing.T) {
	restoreDependencies(t)
	commandExists = func(name string) bool { return name == "dnf" }
	output := "gcc\nmake\n"
	commandOutput = func(string, ...string) (string, error) { return output, nil }
	inventory := NewInventory()
	if inventory.installed {
		t.Fatal("partial compiler packages were marked installed")
	}
	output += "gcc-c++\n"
	if err := inventory.Refresh(); err != nil || !inventory.installed {
		t.Fatalf("full compiler packages not detected: %v", err)
	}
}

func TestRunInstallsAndVerifies(t *testing.T) {
	restoreDependencies(t)
	commandExists = func(name string) bool { return name == "apt-get" }
	installed := false
	commandOutput = func(string, ...string) (string, error) {
		if installed {
			return "build-essential\tinstall ok installed\n", nil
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
	inventory := NewInventory()
	view := newUIWithInput(t, "y\n")
	if err := inventory.Run(view); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"apt-get", "update"},
		{"apt-get", "install", "-y", "build-essential"},
	}
	if !reflect.DeepEqual(calls, want) || !inventory.installed {
		t.Fatalf("calls=%v, installed=%v", calls, inventory.installed)
	}
}

func TestRunRejectsNonRootInstall(t *testing.T) {
	restoreDependencies(t)
	commandExists = func(name string) bool { return name == "apt-get" }
	commandOutput = func(string, ...string) (string, error) { return "", nil }
	isRoot = func() bool { return false }
	commandRun = func(string, ...string) error {
		t.Fatal("non-root install should not run package manager")
		return nil
	}
	if err := NewInventory().Run(newUIWithInput(t, "")); err == nil || !strings.Contains(err.Error(), "root") {
		t.Fatalf("non-root install error = %v", err)
	}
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
