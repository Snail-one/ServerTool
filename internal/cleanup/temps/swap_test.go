package temps

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSwapCleanupPreservesRecoveryCopyUntilReplacementIsActive(t *testing.T) {
	dir := t.TempDir()
	final := filepath.Join(dir, "swapfile")
	staged := filepath.Join(dir, ".servertool-swap-12")
	activeStage := filepath.Join(dir, ".servertool-swap-13")
	other := filepath.Join(dir, ".servertool-swap-notes")
	emptyBackup := filepath.Join(dir, ".servertool-swap-backup-14")
	backup := filepath.Join(dir, ".servertool-swap-backup-15")
	for _, path := range []string{emptyBackup, backup} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{staged, activeStage, other, filepath.Join(backup, "swapfile")} {
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	active := []string{activeStage}
	mockActiveSwapFiles(t, func() ([]string, error) { return active, nil })

	items, preserved, err := Scan(Locations{SwapDir: dir})
	if err != nil || !slices.Equal(pathsOf(items), []string{staged, emptyBackup}) ||
		!slices.Equal(preserved, []string{activeStage, backup}) {
		t.Fatalf("scan = %v, preserved = %v, error = %v", pathsOf(items), preserved, err)
	}
	if err := Delete(items); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{staged, emptyBackup} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("leftover %s still present: %v", path, err)
		}
	}

	if err := os.WriteFile(final, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	active = append(active, final)
	items, preserved, err = Scan(Locations{SwapDir: dir})
	if err != nil || !slices.Equal(pathsOf(items), []string{backup}) || !slices.Equal(preserved, []string{activeStage}) {
		t.Fatalf("scan = %v, preserved = %v, error = %v", pathsOf(items), preserved, err)
	}
	if err := Delete(items); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(backup); !os.IsNotExist(err) {
		t.Fatalf("old rollback directory remains: %v", err)
	}
	for _, path := range []string{final, activeStage, other} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatalf("preserved file %s is unavailable: %v", path, err)
		}
	}
}

func TestSwapCleanupRechecksRollbackFileAndActivationBeforeRemoving(t *testing.T) {
	for _, change := range []string{"rollback file replaced", "replacement stopped"} {
		t.Run(change, func(t *testing.T) {
			dir := t.TempDir()
			final := filepath.Join(dir, "swapfile")
			backup := filepath.Join(dir, ".servertool-swap-backup-42")
			if err := os.Mkdir(backup, 0700); err != nil {
				t.Fatal(err)
			}
			old := filepath.Join(backup, "swapfile")
			for _, path := range []string{final, old} {
				if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			active := []string{final}
			mockActiveSwapFiles(t, func() ([]string, error) { return active, nil })
			items, _, err := Scan(Locations{SwapDir: dir})
			if err != nil || !slices.Equal(pathsOf(items), []string{backup}) {
				t.Fatalf("scan = %v, error = %v", pathsOf(items), err)
			}
			if change == "rollback file replaced" {
				if err := os.WriteFile(old, []byte("changed after confirmation"), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				active = nil
			}
			if err := Delete(items); err == nil {
				t.Fatal("cleanup accepted a changed rollback candidate")
			}
			if _, err := os.Lstat(old); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func mockActiveSwapFiles(t *testing.T, read func() ([]string, error)) {
	t.Helper()
	previous := activeSwapFiles
	activeSwapFiles = read
	t.Cleanup(func() { activeSwapFiles = previous })
}
