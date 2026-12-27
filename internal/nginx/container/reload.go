package container

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Lock the shared data directory, including Compose changes and rollback.
func lockConfigs() (*os.File, error) {
	dir, err := os.Open(containerDataRoot)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		dir.Close()
		return nil, fmt.Errorf("容器配置目录忙，无法加锁：%w", err)
	}
	return dir, nil
}

// Inspect processes through the runtime so minimal images need no ps or shell.
func (t nginxContainer) workers() (map[string]bool, error) {
	args := []string{"top", t.id}
	if t.engine == "podman" {
		args = append(args, "pid", "ppid", "args")
	} else {
		args = append(args, "-eo", "pid,ppid,args")
	}
	out, err := output(t.engine, args...)
	if err != nil {
		return nil, err
	}
	workers := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 5 && f[2] == "nginx:" && f[3] == "worker" && f[4] == "process" {
			workers[f[0]] = true
		}
	}
	return workers, nil
}

// nginx -s reload only confirms signal delivery. A bind failure can leave
// the old workers serving the previous configuration.
func (t nginxContainer) reload() error {
	prior, err := t.workers()
	if err != nil {
		return err
	}
	if len(prior) == 0 {
		return fmt.Errorf("无法识别容器 %s 的 Nginx worker，已取消重载", t.id)
	}
	if _, err = output(t.engine, "exec", t.id, "nginx", "-s", "reload"); err != nil {
		return err
	}
	deadline := time.Now().Add(6 * time.Second)
	for {
		current, err := t.workers()
		if err != nil {
			return err
		}
		for pid := range current {
			if !prior[pid] {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("容器 %s 重载后未检测到新 worker，请检查监听端口及 error.log", t.id)
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// CheckAndReload also handles externally managed certificate consumers.
func CheckAndReload(engine, id string) error {
	target := nginxContainer{engine: engine, id: id}
	mount, err := target.configMount()
	if err != nil {
		return err
	}
	if mount == filepath.Join(containerDataRoot, "conf.d") {
		lock, err := lockConfigs()
		if err != nil {
			return err
		}
		defer lock.Close()
	}
	if _, err := output(engine, "exec", id, "nginx", "-t"); err != nil {
		return err
	}
	return target.reload()
}
