package system

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"snail_tool/internal/nginx/ssl"
)

func TestUpdateAcmeRecordsFailureState(t *testing.T) {
	fixture(t)
	previousState := ssl.AcmeUpdateStatePath
	ssl.AcmeUpdateStatePath = filepath.Join(t.TempDir(), "acme-update.json")
	t.Cleanup(func() { ssl.AcmeUpdateStatePath = previousState })
	if err := os.RemoveAll(ssl.AcmeHome); err != nil {
		t.Fatal(err)
	}
	err := UpdateAcme()
	if err == nil || !strings.Contains(err.Error(), "请先安装 acme.sh") {
		t.Fatalf("UpdateAcme() error = %v", err)
	}
	state, exists, readErr := ssl.ReadAutoUpdateState()
	if readErr != nil || !exists || state.Success || !strings.Contains(state.Error, "请先安装 acme.sh") {
		t.Fatalf("recorded state = %+v, exists=%v, err=%v", state, exists, readErr)
	}
}
