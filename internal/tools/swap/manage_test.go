package swap

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDeleteSwap(t *testing.T) {
	for _, failure := range []string{"", "swapoff", "fstab changed", "file changed"} {
		t.Run(failure, func(t *testing.T) {
			target, list := managedSwapFixture(t, true)
			fstab := filepath.Join(filepath.Dir(target.path), "fstab")
			const otherEntries = "# Swap configuration\n/dev/zram0 none swap defaults 0 0"
			original := target.path + " none swap sw 0 0\n" + otherEntries
			if err := os.WriteFile(fstab, []byte(original), 0640); err != nil {
				t.Fatal(err)
			}
			if failure == "file changed" {
				if err := os.Truncate(target.path, 2*mib); err != nil {
					t.Fatal(err)
				}
			}
			var calls []string
			command := func(name string, args ...string) error {
				calls = append(calls, name)
				if name == failure {
					return errors.New("simulated swapoff failure")
				}
				if name == "swapoff" && failure == "fstab changed" {
					return os.WriteFile(fstab, []byte(original+"\n# concurrent change\n"), 0640)
				}
				if name == "swapon" {
					assertOriginalSwap(t, target)
				}
				return nil
			}
			err := deleteSwap(target, fstab, command, list)
			switch failure {
			case "":
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(calls, []string{"swapoff"}) {
					t.Fatalf("command calls = %v", calls)
				}
				if _, err := os.Lstat(target.path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("deleted file stat error = %v", err)
				}
				assertFstab(t, fstab, otherEntries)
			case "file changed":
				if err == nil || len(calls) != 0 {
					t.Fatalf("changed file returned %v, commands = %v", err, calls)
				}
				assertFstab(t, fstab, original)
			case "fstab changed":
				if err == nil || !slices.Equal(calls, []string{"swapoff", "swapon"}) {
					t.Fatalf("delete returned %v, commands = %v", err, calls)
				}
				assertOriginalSwap(t, target)
				assertFstab(t, fstab, original+"\n# concurrent change\n")
			case "swapoff":
				if err == nil || !slices.Equal(calls, []string{"swapoff"}) {
					t.Fatalf("delete returned %v, commands = %v", err, calls)
				}
				assertOriginalSwap(t, target)
				assertFstab(t, fstab, original)
			}
			assertNoTemporarySwap(t, filepath.Dir(target.path))
		})
	}
}

func TestResizeSwap(t *testing.T) {
	for _, scenario := range []string{"active", "inactive", "swapoff fails", "new swapon fails"} {
		t.Run(scenario, func(t *testing.T) {
			target, list := managedSwapFixture(t, scenario != "inactive")
			var calls []string
			command := func(name string, args ...string) error {
				switch name {
				case "fallocate":
					return os.Truncate(args[2], 2*mib)
				case "swapoff":
					calls = append(calls, name)
					assertOriginalSwap(t, target)
					if scenario == "swapoff fails" {
						return errors.New("simulated swapoff failure")
					}
				case "swapon":
					calls = append(calls, name)
					if !slices.Equal(args, []string{"-p", "10", target.path}) {
						t.Fatalf("swapon arguments = %v", args)
					}
					info, err := os.Stat(target.path)
					if err != nil {
						t.Fatal(err)
					}
					if scenario == "new swapon fails" && !os.SameFile(info, target.info) {
						return errors.New("simulated swapon failure")
					}
				}
				return nil
			}
			err := resizeSwap(target, 2*mib, command, list)
			switch scenario {
			case "active", "inactive":
				if err != nil {
					t.Fatal(err)
				}
				if info, err := os.Stat(target.path); err != nil || info.Size() != 2*mib {
					t.Fatalf("resized swapfile = %v, %v", info, err)
				}
				if scenario == "active" && !slices.Equal(calls, []string{"swapoff", "swapon"}) ||
					scenario == "inactive" && len(calls) != 0 {
					t.Fatalf("command calls = %v", calls)
				}
			case "swapoff fails", "new swapon fails":
				if err == nil {
					t.Fatal("resize reported success despite simulated failure")
				}
				assertOriginalSwap(t, target)
				if scenario == "swapoff fails" && !slices.Equal(calls, []string{"swapoff"}) ||
					scenario == "new swapon fails" && !slices.Equal(calls, []string{"swapoff", "swapon", "swapon", "swapon"}) {
					t.Fatalf("command calls = %v", calls)
				}
			}
			assertNoTemporarySwap(t, filepath.Dir(target.path))
		})
	}
}

func managedSwapFixture(t *testing.T, active bool) (swapTarget, func() ([]swapEntry, error)) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "swapfile")
	if err := os.WriteFile(path, []byte("original swap"), 0600); err != nil {
		t.Fatal(err)
	}
	var entries []swapEntry
	if active {
		entries = []swapEntry{{path: path, kind: "file", priority: 10}}
	}
	target, err := inspectSwap(path, entries, func(string, ...string) (string, error) { return "swap\n", nil })
	if err != nil {
		t.Fatal(err)
	}
	return target, func() ([]swapEntry, error) { return entries, nil }
}

func assertOriginalSwap(t *testing.T, target swapTarget) {
	t.Helper()
	info, err := os.Stat(target.path)
	if err != nil || !os.SameFile(info, target.info) {
		t.Fatalf("original swapfile was replaced: %v", err)
	}
}

func assertFstab(t *testing.T, path, want string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil || string(content) != want {
		t.Fatalf("fstab = %q, %v, want %q", content, err, want)
	}
}
