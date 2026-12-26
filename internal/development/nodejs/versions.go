package nodejs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	"snail_tool/internal/storage"
)

type manager struct{ root, bin string }

var systemNode = manager{"/opt/nodejs", "/usr/local/bin"}
var commands = []string{"node", "npm", "npx"}

const marker = ".servertool-managed"

func (m manager) current() string          { return filepath.Join(m.root, "current") }
func (m manager) target(cmd string) string { return filepath.Join(m.current(), "bin", cmd) }

func trustedDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0022 != 0 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return fmt.Errorf("拒绝使用非本用户所有、可被其他用户写入或非普通目录的路径 %s", path)
	}
	return nil
}

func (m manager) locked(action func() error) error {
	if err := os.MkdirAll(m.root, 0755); err != nil {
		return err
	}
	if err := trustedDir(m.root); err != nil {
		return err
	}
	dir, err := os.Open(m.root)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err = unix.Flock(int(dir.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("无法锁定 Node.js 安装目录，请稍后重试: %w", err)
	}
	return action()
}

func (m manager) managed(v string) bool {
	if !fullVersion.MatchString(v) {
		return false
	}
	dir := filepath.Join(m.root, v)
	if trustedDir(dir) != nil {
		return false
	}
	data, ok, err := storage.ReadRegularFile(filepath.Join(dir, marker))
	return err == nil && ok && string(data) == v+"\n"
}

func (m manager) versions() ([]string, error) {
	entries, err := os.ReadDir(m.root)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var versions []string
	for _, e := range entries {
		if e.IsDir() && m.managed(e.Name()) {
			versions = append(versions, e.Name())
		}
	}
	slices.SortFunc(versions, func(a, b string) int { return compareVersion(b, a) })
	return versions, nil
}

func (m manager) active() (string, error) {
	dest, err := os.Readlink(m.current())
	if os.IsNotExist(err) {
		return "", nil
	}
	v := filepath.Base(dest)
	if err != nil || dest != filepath.Join(m.root, v) || !m.managed(v) {
		return "", fmt.Errorf("%s 未指向托管版本，拒绝覆盖", m.current())
	}
	return v, nil
}

func validate(dir, v string) error {
	for _, name := range commands {
		path := filepath.Join(dir, "bin", name)
		real, err := filepath.EvalSymlinks(path)
		if err != nil || !strings.HasPrefix(real, dir+"/") {
			return fmt.Errorf("%s 缺失或链接越界", path)
		}
		info, err := os.Stat(real)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			return fmt.Errorf("%s 不可执行", path)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		cmd := exec.CommandContext(ctx, path, "--version")
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + filepath.Join(dir, "bin") + ":/usr/bin:/bin", "HOME=/dev/null", "NPM_CONFIG_USERCONFIG=/dev/null", "NPM_CONFIG_UPDATE_NOTIFIER=false"}
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			return fmt.Errorf("%s 运行失败，请检查系统兼容性: %w %s", name, err, out)
		}
		if name == "node" && strings.TrimSpace(string(out)) != v {
			return fmt.Errorf("node 版本与 %s 不符", v)
		}
	}
	return nil
}

func (m manager) install(base, target, v string) error {
	if !fullVersion.MatchString(v) {
		return errors.New("无效版本")
	}
	if _, err := m.active(); err != nil {
		return err
	}
	if m.managed(v) {
		return m.activate(v)
	}
	dest := filepath.Join(m.root, v)
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		return fmt.Errorf("无法安全创建 %s，拒绝覆盖", dest)
	}
	stage, err := os.MkdirTemp(m.root, ".install-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	name := "node-" + v + "-" + target
	if err = download(base+v+"/", name, stage); err != nil {
		return err
	}
	dir := filepath.Join(stage, name)
	if err = validate(dir, v); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, marker), []byte(v+"\n"), 0644); err != nil {
		return err
	}
	if err = os.Rename(dir, dest); err != nil {
		return err
	}
	return m.switchLinks(v)
}

func (m manager) activate(v string) error {
	if !m.managed(v) {
		return errors.New("请选择托管版本")
	}
	if err := validate(filepath.Join(m.root, v), v); err != nil {
		return err
	}
	return m.switchLinks(v)
}

func (m manager) checkLinks() error {
	for _, cmd := range commands {
		path := filepath.Join(m.bin, cmd)
		link, err := os.Readlink(path)
		if !os.IsNotExist(err) && link != m.target(cmd) {
			return fmt.Errorf("%s 已被占用，未切换，请先处理命令冲突", path)
		}
	}
	return nil
}

func (m manager) switchLinks(v string) (err error) {
	if _, err = m.active(); err != nil {
		return err
	}
	if err = os.MkdirAll(m.bin, 0755); err != nil {
		return err
	}
	if err = m.checkLinks(); err != nil {
		return err
	}
	var created []string
	defer func() {
		if err != nil {
			for _, cmd := range created {
				_ = m.unlink(cmd)
			}
		}
	}()
	for _, cmd := range commands {
		path := filepath.Join(m.bin, cmd)
		link, _ := os.Readlink(path)
		if link == m.target(cmd) {
			continue
		}
		if err = os.Symlink(m.target(cmd), path); err != nil {
			return err
		}
		created = append(created, cmd)
	}
	tmp, err := os.MkdirTemp(m.root, ".switch-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	link := filepath.Join(tmp, "current")
	if err = os.Symlink(filepath.Join(m.root, v), link); err != nil {
		return err
	}
	return os.Rename(link, m.current())
}

func (m manager) unlink(cmd string) error {
	path := filepath.Join(m.bin, cmd)
	link, err := os.Readlink(path)
	if os.IsNotExist(err) || errors.Is(err, unix.EINVAL) {
		return nil
	}
	if err != nil {
		return err
	}
	if link == m.target(cmd) {
		return os.Remove(path)
	}
	return nil
}

func (m manager) clearLinks() error {
	for _, cmd := range commands {
		if err := m.unlink(cmd); err != nil {
			return err
		}
	}
	return nil
}

func (m manager) remove(v string, expected os.FileInfo) error {
	path := filepath.Join(m.root, v)
	info, err := os.Lstat(path)
	if err != nil || !m.managed(v) || !os.SameFile(info, expected) {
		return errors.New("版本目录已改变或不受管理，取消删除")
	}
	if err = storage.CheckRemovalTree(path); err != nil {
		return err
	}
	active, err := m.active()
	if err != nil {
		return err
	}
	if active == v {
		versions, err := m.versions()
		if err != nil {
			return err
		}
		remaining := slices.DeleteFunc(versions, func(other string) bool { return other == v })
		if len(remaining) > 0 {
			if err = m.activate(remaining[0]); err != nil {
				return err
			}
		} else {
			if err = m.clearLinks(); err != nil {
				return err
			}
			if err = os.Remove(m.current()); err != nil {
				return err
			}
		}
	}
	return storage.RemovePathTree(path)
}
