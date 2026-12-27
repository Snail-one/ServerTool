package container

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestLiveContainerReload(t *testing.T) {
	engine := os.Getenv("SNAIL_TEST_CONTAINER")
	if engine != "docker" && engine != "podman" {
		t.Skip("set SNAIL_TEST_CONTAINER=docker or podman for isolated reload test")
	}
	prev := containerDataRoot
	containerDataRoot = filepath.Join(t.TempDir(), "nginx")
	defer func() { containerDataRoot = prev }()
	dir := filepath.Join(containerDataRoot, "conf.d")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "default.conf")
	initial := "server { listen 8080; return 200 before; }"
	if err := os.WriteFile(path, []byte(initial), 0640); err != nil {
		t.Fatal(err)
	}
	id, err := output(engine, "run", "--rm", "-d", "--network", "none", "--mount", "type=bind,src="+dir+",dst=/etc/nginx/conf.d,readonly", "nginx:stable-alpine")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := output(engine, "rm", "-f", id); err != nil {
			t.Error(err)
		}
	}()
	target := nginxContainer{engine: engine, id: id}
	expect := func(want string) {
		var got string
		var err error
		for range 20 {
			got, err = output(engine, "exec", id, "wget", "-Y", "off", "-qO-", "http://127.0.0.1:8080/")
			if err == nil && got == want {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		logs, _ := output(engine, "logs", "--tail", "15", id)
		conf, _ := output(engine, "exec", id, "cat", "/etc/nginx/conf.d/default.conf")
		t.Fatalf("missing response %q: %q %v conf=%q %s", want, got, err, conf, logs)
	}
	expect("before")
	next := strings.Replace(initial, "before", "after", 1)
	update, err := readChange(path, next)
	if err != nil {
		t.Fatal(err)
	}
	if err = target.applyConfigs([]configChange{update}); err != nil {
		t.Fatal(err)
	}
	expect("after")
	if _, err = output(engine, "exec", "-d", id, "nc", "-l", "-p", "8081"); err != nil {
		t.Fatal(err)
	}
	conflict, err := readChange(path, "server { listen 8081; return 200 conflict; }")
	if err != nil {
		t.Fatal(err)
	}
	err = target.applyConfigs([]configChange{conflict})
	if err == nil || !strings.Contains(err.Error(), "已回滚") || !strings.Contains(err.Error(), "未检测到新 worker") {
		t.Fatalf("expected reload timeout and rollback, got %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != next {
		t.Fatal(string(data), err)
	}
	expect("after")
}

func TestConfigLockAndMetadata(t *testing.T) {
	target := fallbackFixture(t, "docker")
	path := filepath.Join(os.Getenv("MOUNT"), "private.conf")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	original, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	check := func(name, content string) {
		t.Helper()
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		before, after := original.Sys().(*syscall.Stat_t), info.Sys().(*syscall.Stat_t)
		data, err := os.ReadFile(name)
		if err != nil || string(data) != content || info.Mode().Perm() != 0600 || before.Uid != after.Uid || before.Gid != after.Gid {
			t.Fatalf("unexpected file %s %q %v %v", name, data, info, err)
		}
	}
	update, err := readChange(path, "changed")
	if err != nil {
		t.Fatal(err)
	}
	err = target.commitConfigs([]configChange{update}, func(restore bool) error {
		nested, err := readChange(path, "concurrent")
		if err != nil {
			t.Fatal(err)
		}
		if err = target.applyConfigs([]configChange{nested}); err == nil || !strings.Contains(err.Error(), "无法加锁") {
			t.Fatalf("nested commit: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	check(path, "changed")
	if err = target.applyConfigs([]configChange{update}); err == nil || !strings.Contains(err.Error(), "重新预览") {
		t.Fatalf("stale commit: %v", err)
	}
	toggle, err := containerToggleChanges([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	err = target.commitConfigs(toggle, func(restore bool) error {
		if restore {
			check(path, "changed")
			return nil
		}
		check(path+".off", "changed")
		return errors.New("forced failure")
	})
	if err == nil || !strings.Contains(err.Error(), "已回滚") {
		t.Fatal(err)
	}
	check(path, "changed")
	if _, err = os.Stat(path + ".off"); !os.IsNotExist(err) {
		t.Fatal("unexpected disabled file", err)
	}
	if err = target.applyConfigs(toggle); err != nil {
		t.Fatal(err)
	}
	check(path+".off", "changed")
}

func TestReloadRejectsUnobservableWorkers(t *testing.T) {
	target := fallbackFixture(t, "podman")
	if err := os.WriteFile(filepath.Join(os.Getenv("PATH"), target.engine), []byte(`#!/bin/sh
if [ "$1" = top ]; then
 echo '42 1 nginx: worker process is shutting down'
 echo '43 1 nginx: cache manager process'
else echo "$*" >> "$TRACE"; fi
`), 0700); err != nil {
		t.Fatal(err)
	}
	if err := CheckAndReload(target.engine, target.id); err == nil || !strings.Contains(err.Error(), "无法识别") {
		t.Fatal(err)
	}
	trace, err := os.ReadFile(os.Getenv("TRACE"))
	if err != nil || strings.Contains(string(trace), "-s reload") {
		t.Fatal(string(trace), err)
	}
}
