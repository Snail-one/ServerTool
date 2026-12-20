package security

import (
	"os"
	"path/filepath"
	"testing"

	"snail_tool/internal/storage"
)

func TestCleanupSSHDKeepsManualContentAndPreflightsBothFiles(t *testing.T) {
	for _, damaged := range []bool{false, true} {
		t.Run(map[bool]string{false: "manual content", true: "damaged custom block"}[damaged], func(t *testing.T) {
			dir := t.TempDir()
			sshdPath, customPath := filepath.Join(dir, "sshd_config"), filepath.Join(dir, "custom.conf")
			include := storage.FormatManagedBlock(managedSSHDIncludeBegin, "Include custom.conf", managedSSHDIncludeEnd)
			begin, end := managedSSHDConfigBegin, managedSSHDConfigEnd
			custom := storage.FormatManagedBlock(begin, "PasswordAuthentication no", end) + "AllowUsers manual-user\n"
			if damaged {
				custom += begin + "\n"
			}
			for path, content := range map[string]string{sshdPath: include, customPath: custom} {
				if err := os.WriteFile(path, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			changed, err := cleanupSSHDConfig(sshdPath, customPath)
			if damaged {
				if err == nil || changed || storage.ReadFileString(sshdPath) != include || storage.ReadFileString(customPath) != custom {
					t.Fatal("damaged custom config caused partial cleanup", err)
				}
			} else if err != nil || !changed || storage.ReadFileString(customPath) != "AllowUsers manual-user\n" {
				t.Fatal("manual SSH directives removed", err)
			}
		})
	}
}

func TestLegacySSHMarkers(t *testing.T) {
	custom := "# ===== BEGIN SNAIL TOOL SERVERTOOL SSHD CONFIG =====\nPort 2222\nPermitRootLogin prohibit-password\n# ===== END SNAIL TOOL SERVERTOOL SSHD CONFIG =====\n"
	include := "# ===== BEGIN SNAIL SSH INCLUDE =====\nInclude /etc/ssh/sshd_config.d/*.conf\n# ===== END SNAIL SSH INCLUDE =====\n"
	if !isManagedSSHDConfig(custom) {
		t.Fatal("legacy config not recognized")
	}
	got, err := replaceManagedRootLogin(custom, "no")
	if err != nil || got != "# ===== BEGIN SNAIL SSHD CONFIG =====\nPort 2222\nPermitRootLogin no\n# ===== END SNAIL SSHD CONFIG =====\n" {
		t.Fatalf("root policy %q %v", got, err)
	}
	if got, err := ensureSSHDInclude(include); err != nil || got != "# ===== BEGIN SNAIL SSH INCLUDE CONFIG =====\nInclude /etc/ssh/sshd_config.d/*.conf\n# ===== END SNAIL SSH INCLUDE CONFIG =====\n" {
		t.Fatalf("include %q %v", got, err)
	}
	dir := t.TempDir()
	main, extra := filepath.Join(dir, "sshd_config"), filepath.Join(dir, "custom.conf")
	for path, block := range map[string]string{main: include, extra: custom} {
		if err := os.WriteFile(path, []byte(block+"# keep\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if changed, err := cleanupSSHDConfig(main, extra); err != nil || !changed || storage.ReadFileString(main) != "# keep\n" || storage.ReadFileString(extra) != "# keep\n" {
		t.Fatalf("legacy cleanup: %v", err)
	}
}
