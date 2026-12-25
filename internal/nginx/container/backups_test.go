package container

import (
	"os"
	"path/filepath"
	"testing"
)

func TestContainerBackupsListAndRestore(t *testing.T) {
	target := fallbackFixture(t, "docker")
	configPath := filepath.Join(containerDataRoot, "conf.d", "default.conf")
	if err := os.WriteFile(configPath, []byte("# old\n"), 0644); err != nil {
		t.Fatal(err)
	}
	store := containerBackupStore()
	backupPath, err := store.Snapshot(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte("# new\n"), 0644); err != nil {
		t.Fatal(err)
	}
	rows, err := containerBackupRows()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].source != configPath || rows[0].path != backupPath || rows[0].name != "conf.d/default.conf" {
		t.Fatalf("unexpected backup rows: %+v", rows)
	}
	groups := groupContainerBackups(rows)
	if len(groups) != 1 || len(groups[0].rows) != 1 {
		t.Fatalf("unexpected backup groups: %+v", groups)
	}
	c := console{v: scripted(t, "y\n")}
	if err := c.restoreContainerBackup(target, groups[0].rows[0]); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil || string(data) != "# old\n" {
		t.Fatalf("restored config = %q, %v", data, err)
	}
}
