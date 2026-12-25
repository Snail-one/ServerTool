package swap

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestCreateEnablesSwapAndPreservesFstab(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "swapfile")
	fstab := filepath.Join(dir, "fstab")
	const existing = "# existing configuration\n/dev/zram0 none swap defaults 0 0"
	if err := os.WriteFile(fstab, []byte(existing), 0640); err != nil {
		t.Fatal(err)
	}

	var calls []string
	run := func(name string, args ...string) (string, error) {
		if name == "chattr" {
			return "", nil
		}
		calls = append(calls, name)
		if name == "fallocate" {
			if len(args) != 3 || args[0] != "-l" || args[1] != "1048576" {
				t.Fatalf("fallocate arguments = %v", args)
			}
			return "", os.Truncate(args[2], mib)
		}
		if name == "swapon" {
			assertSwapFile(t, args[0])
			if args[0] != path {
				t.Fatalf("swapon path = %q, want %q", args[0], path)
			}
			assertNoTemporarySwap(t, dir)
		}
		return "", nil
	}
	if err := create(path, fstab, mib, run); err != nil {
		t.Fatal(err)
	}
	if err := create(path, fstab, mib, run); err == nil {
		t.Fatal("creating an existing swapfile succeeded")
	}
	if !slices.Equal(calls, []string{"fallocate", "mkswap", "swapon"}) {
		t.Fatalf("command calls = %v", calls)
	}
	data, err := os.ReadFile(fstab)
	if err != nil {
		t.Fatal(err)
	}
	if want := existing + "\n" + path + " none swap sw 0 0\n"; string(data) != want {
		t.Fatalf("fstab = %q, want %q", data, want)
	}
	info, err := os.Stat(fstab)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Fatalf("fstab mode = %v, want 0640", info.Mode().Perm())
	}
}

func TestCreateFallsBackToZeroes(t *testing.T) {
	for _, failure := range []string{"missing fallocate", "fallocate", "mkswap", "swapon"} {
		t.Run(failure, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "swapfile")
			fstab := filepath.Join(dir, "fstab")
			var preallocated string
			var fallbackChecked bool
			var enabled bool
			run := func(name string, args ...string) (string, error) {
				switch name {
				case "chattr":
				case "fallocate":
					preallocated = args[2]
					if failure == "missing fallocate" {
						return "", exec.ErrNotFound
					}
					if err := os.WriteFile(preallocated, bytes.Repeat([]byte{0xff}, mib), 0600); err != nil {
						t.Fatal(err)
					}
					if failure == name {
						return "", errors.New("simulated incomplete allocation")
					}
				case "mkswap":
					if args[0] == preallocated {
						if failure == name {
							return "", errors.New("simulated mkswap failure")
						}
						break
					}
					if _, err := os.Lstat(preallocated); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("preallocated temporary file remains: %v", err)
					}
					data, err := os.ReadFile(args[0])
					if err != nil || !bytes.Equal(data, make([]byte, mib)) {
						t.Fatalf("fallback did not write %d zero bytes: %v", mib, err)
					}
					fallbackChecked = true
				case "swapon":
					if !fallbackChecked {
						return "", errors.New("simulated rejection of preallocated file")
					}
					assertSwapFile(t, args[0])
					assertNoTemporarySwap(t, dir)
					enabled = true
				default:
					t.Fatalf("unexpected command %q", name)
				}
				return "", nil
			}
			if err := create(path, fstab, mib, run); err != nil {
				t.Fatal(err)
			}
			if !fallbackChecked || !enabled {
				t.Fatal("fallback file was not verified and enabled")
			}
		})
	}
}

func TestCreateRollsBackAfterFailure(t *testing.T) {
	for _, failure := range []string{"mkswap", "swapon", "fstab", "swapoff"} {
		t.Run(failure, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "swapfile")
			fstab := filepath.Join(dir, "fstab")
			var calls []string
			run := func(name string, args ...string) (string, error) {
				if name == "chattr" {
					return "", nil
				}
				calls = append(calls, name)
				if name == "fallocate" {
					return "", exec.ErrNotFound
				}
				if name == failure {
					return "", errors.New("simulated command failure")
				}
				if name == "swapon" {
					// A change after preflight blocks the atomic fstab update.
					if err := os.Mkdir(fstab, 0700); err != nil {
						t.Fatal(err)
					}
				}
				return "", nil
			}
			if err := create(path, fstab, mib, run); err == nil {
				t.Fatal("create succeeded despite simulated failure")
			}
			wantCalls := []string{"fallocate", "mkswap", "swapon", "swapoff"}
			if failure == "mkswap" {
				wantCalls = wantCalls[:2]
			}
			if failure == "swapon" {
				wantCalls = wantCalls[:3]
			}
			if !slices.Equal(calls, wantCalls) {
				t.Fatalf("command calls = %v, want %v", calls, wantCalls)
			}
			if failure == "swapoff" {
				assertSwapFile(t, path)
			} else if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("swapfile remained after failure, stat error = %v", err)
			}
			assertNoTemporarySwap(t, dir)
		})
	}
}

func assertSwapFile(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != mib || info.Mode().Perm() != 0600 {
		t.Fatalf("swapfile has size %d and mode %v", info.Size(), info.Mode().Perm())
	}
}

func assertNoTemporarySwap(t *testing.T, dir string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, ".servertool-swap-*"))
	if err != nil || len(matches) > 0 {
		t.Fatalf("temporary Swap files = %v, glob error = %v", matches, err)
	}
}
