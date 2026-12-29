package diagnostics

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"snail_tool/internal/nginx/ssl"
)

func TestScenarios(t *testing.T) {
	store := Store{dir: t.TempDir()}
	if _, err := store.Run(Renew); err == nil {
		t.Fatal("renew without certificate")
	}
	run := func(action Action) Summary {
		t.Helper()
		if _, err := store.Run(action); err != nil {
			t.Fatal(action, err)
		}
		s, err := store.Summary()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	first := run(Generate)
	run(Reload)
	cert, key := store.deployPaths()
	for _, path := range []string{cert, key} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("temporary deployment left behind", path, err)
		}
	}
	next := run(Issue)
	if next.Serial == first.Serial {
		t.Fatal("serial did not change")
	}
	expiring := run(Expiring)
	if !strings.Contains(expiring.Expiry, "紧急") {
		t.Fatal(expiring.Expiry)
	}
	before, _ := store.read()
	run(Fail)
	failed := run(Fail)
	after, _ := store.read()
	if failed.Failures != 2 || failed.Error == "" || failed.Serial != expiring.Serial || !bytes.Equal(before.Key, after.Key) {
		t.Fatal("failed renewal changed key or lost state")
	}
	good := run(Renew)
	if good.Failures != 0 || good.Error != "" || good.RenewedAt == 0 || good.Serial == failed.Serial || !strings.Contains(good.Expiry, "正常") {
		t.Fatal(good)
	}
	run(Reload)
	for range 31 {
		run(Fail)
	}
	s, _ := store.Summary()
	if len(s.Events) != 30 || s.Failures != 31 {
		t.Fatal(s)
	}
	info, err := os.Stat(store.path())
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	other := filepath.Join(store.dir, "other")
	if err := os.WriteFile(other, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.path()); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestRejectUnsafeStore(t *testing.T) {
	root := t.TempDir()
	store := Store{dir: filepath.Join(root, "lab")}
	if err := os.Symlink(root, store.dir); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Run(Generate); err == nil {
		t.Fatal("accepted symlink directory")
	}
	if err := store.Clear(); err == nil {
		t.Fatal("cleaned symlink directory")
	}
	store.dir = root
	target := filepath.Join(root, "production")
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, store.path()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Run(Generate); err == nil {
		t.Fatal("accepted symlink state")
	}
	if err := store.Clear(); err == nil {
		t.Fatal("cleaned symlink state")
	}
}

func TestStagingRotation(t *testing.T) {
	s := Store{dir: t.TempDir()}
	o := ssl.IssueOptions{Domain: Domain, Method: "dns"}
	var slots, removed []int
	fail := true
	request := func(_ ssl.IssueOptions, slot int, renew bool) ([]byte, []byte, error) {
		slots = append(slots, slot)
		if fail {
			return nil, nil, errors.New("secret")
		}
		return issue(time.Now(), time.Hour, false)
	}
	run := func(renew bool) Summary {
		err := s.staging(o, renew, request, func(i int) error { removed = append(removed, i); return nil })
		if fail != (err != nil) {
			t.Fatal(err)
		}
		summary, err := s.Summary()
		if err != nil || strings.Contains(summary.Events[0].Result, "secret") {
			t.Fatal(summary, err)
		}
		return summary
	}
	run(false)
	fail = false
	first := run(false)
	fail = true
	if run(false).Serial != first.Serial || run(true).Failures != 1 {
		t.Fatal("lost active certificate")
	}
	fail = false
	next := run(true)
	if next.Serial == first.Serial || next.Failures != 0 || !next.Staging {
		t.Fatal(next)
	}
	run(false)
	if _, err := s.Run(Reload); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(slots, []int{1, 1, 2, 1, 1, 2}) || !slices.Equal(removed, []int{1, 2, 1}) {
		t.Fatal(slots, removed)
	}
}
