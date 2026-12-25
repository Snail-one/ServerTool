package system

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/storage"
)

type file struct {
	Path   string
	Text   string
	Exists bool
	Mode   os.FileMode
	Owner  *storage.FileOwner
}
type change struct{ Before, After file }
type manager struct {
	cronPath string
	main     string
	store    storage.BackupStore
	check    func() error
	reload   func() error
}

func read(path string) (file, error) {
	data, ok, err := storage.ReadRegularFile(path)
	f := file{Path: path, Text: string(data), Exists: ok, Mode: 0644}
	if err != nil || !ok {
		return f, err
	}
	if !utf8.Valid(data) || strings.IndexByte(f.Text, 0) >= 0 {
		return f, fmt.Errorf("非 UTF-8 文本配置：%s", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return f, err
	}
	f.Mode = info.Mode().Perm()
	st := info.Sys().(*syscall.Stat_t)
	f.Owner = &storage.FileOwner{UID: int(st.Uid), GID: int(st.Gid)}
	return f, nil
}
func (f file) set(text string) change { n := f; n.Text = text; n.Exists = true; return change{f, n} }
func (f file) remove() change         { return change{f, file{Path: f.Path}} }
func (f file) write() error {
	if !f.Exists {
		return storage.RemoveRegularFile(f.Path)
	}
	return storage.AtomicWriteFile(f.Path, []byte(f.Text), storage.AtomicWriteOptions{Mode: f.Mode, ForceMode: true, Owner: f.Owner})
}
func (m manager) root() string            { return filepath.Dir(m.main) }
func (m manager) dir(group string) string { return filepath.Join(m.root(), "snailtool", group) }
func (m manager) valid(path string) bool {
	// Never expose credentials or private keys in the raw configuration editor.
	if strings.HasPrefix(path, ssl.AcmeHome+"/") || strings.HasPrefix(path, ssl.Root+"/") {
		return false
	}
	return filepath.IsAbs(path) && filepath.Clean(path) == path && strings.HasPrefix(path, m.root()+"/")
}
func (m manager) backupSource(batch []change) string {
	src := batch[0].Before.Path
	// Keep the first site's snapshot under its own name.
	if src == m.fallbackPath() && len(batch) > 1 && filepath.Dir(batch[1].Before.Path) == m.dir("http") {
		src = batch[1].Before.Path
	}
	return src
}

func (m manager) backup(batch []change) error {
	data, err := json.Marshal(batch)
	if err != nil {
		return err
	}
	src := m.backupSource(batch)
	dir, err := m.store.Directory(src)
	if err != nil {
		return err
	}
	if err = storage.EnsurePrivateDir(dir); err != nil {
		return err
	}
	prefix := filepath.Join(dir, filepath.Base(src)+".bak.")
	now := time.Now()
	path := fmt.Sprintf("%s%s-%d", prefix, now.Format("20060102_150405"), now.UnixNano())
	if err = storage.AtomicWriteFile(path, data, storage.AtomicWriteOptions{Mode: 0600}); err != nil {
		return err
	}
	entries, err := m.store.List()
	if err != nil {
		return err
	}
	var old []storage.BackupEntry
	for _, x := range entries {
		if x.Path != path && strings.HasPrefix(x.Path, prefix) {
			old = append(old, x)
		}
	}
	sort.Slice(old, func(i, j int) bool { return old[i].ModTime().After(old[j].ModTime()) })
	if len(old) >= storage.MaxBackupSnapshots {
		_, err = m.store.Delete(old[storage.MaxBackupSnapshots-1:])
	}
	return err
}
func (m manager) apply(batch []change) error {
	return m.applyWithDisabled(batch, nil)
}

func (m manager) applyWithDisabled(batch []change, disabled []defaultConfigOp) error {
	if len(batch) == 0 && len(disabled) == 0 {
		return nil
	}
	lock, err := os.Open(m.root())
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("配置目录忙：%w", err)
	}
	seen := map[string]bool{}
	for _, c := range batch {
		p := c.Before.Path
		if !m.valid(p) || c.After.Path != p || seen[p] {
			return fmt.Errorf("不允许或重复的配置路径：%s", p)
		}
		seen[p] = true
		f, e := read(p)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(f, c.Before) {
			return fmt.Errorf("%s 已变更，请重新预览", p)
		}
	}
	if err = m.validateDefaultConfigOps(disabled); err != nil {
		return err
	}
	for _, c := range batch {
		dir := filepath.Dir(c.After.Path)
		if c.After.Exists && (dir == m.dir("http") || dir == m.dir("stream") || dir == m.dir("common")) {
			if err = storage.EnsurePrivateDir(dir); err != nil {
				return err
			}
		}
	}
	if err = m.checkListeners(batch); err != nil {
		return err
	}
	if len(batch) > 0 {
		if err = m.backup(batch); err != nil {
			return fmt.Errorf("备份失败：%w", err)
		}
	}
	appliedDisabled := 0
	if len(disabled) > 0 {
		appliedDisabled, err = applyDefaultConfigOps(disabled)
		if err != nil {
			restore := rollbackDefaultConfigOps(disabled, appliedDisabled)
			if restore != nil {
				return fmt.Errorf("停用默认配置失败：%w，回滚异常：%w", err, restore)
			}
			return fmt.Errorf("停用默认配置失败：%w", err)
		}
	}
	written := 0
	rollback := func(cause error, reload bool) error {
		var restore error
		for i := written - 1; i >= 0; i-- {
			restore = errors.Join(restore, batch[i].Before.write())
		}
		restore = errors.Join(restore, rollbackDefaultConfigOps(disabled, appliedDisabled))
		if restore == nil && reload {
			restore = m.check()
			if restore == nil {
				restore = m.reload()
			}
		}
		if restore != nil {
			return fmt.Errorf("应用失败：%w，回滚异常，请检查服务及备份：%w", cause, restore)
		}
		return fmt.Errorf("变更已回滚：%w", cause)
	}
	for _, c := range batch {
		if err = c.After.write(); err != nil {
			if storage.AtomicWriteReplaced(err) || !c.After.Exists {
				written++
			}
			return rollback(err, false)
		}
		written++
	}
	if err = m.check(); err != nil {
		return rollback(err, false)
	}
	if err = m.reload(); err != nil {
		return rollback(err, true)
	}
	return nil
}
func loadBatch(path string) ([]change, error) {
	raw, e := read(path)
	if e != nil {
		return nil, e
	}
	var saved []change
	if e = json.Unmarshal([]byte(raw.Text), &saved); e != nil || len(saved) == 0 {
		return nil, fmt.Errorf("无法读取备份")
	}
	return saved, nil
}
func (m manager) restore(path string) ([]change, error) {
	saved, e := loadBatch(path)
	if e != nil {
		return nil, e
	}
	return m.restoreBatch(saved)
}

func (m manager) restoreBatch(saved []change) ([]change, error) {
	var changes []change
	for _, c := range saved {
		if !m.valid(c.Before.Path) {
			return nil, fmt.Errorf("备份不属于当前配置目录")
		}
		current, e := read(c.Before.Path)
		if e != nil {
			return nil, e
		}
		if current.Exists != c.Before.Exists || current.Text != c.Before.Text {
			changes = append(changes, change{current, c.Before})
		}
	}
	return changes, nil
}
func (m manager) history() ([]storage.BackupEntry, error) {
	list, e := m.store.List()
	slices.SortFunc(list, func(a, b storage.BackupEntry) int { return b.ModTime().Compare(a.ModTime()) })
	return list, e
}

// nginx -t does not bind ports. Reject overlapping stream and HTTP
// listeners before writing files, even when the service is stopped.
func (m manager) checkListeners(batch []change) error {
	files, err := m.list()
	if err != nil {
		return err
	}
	planned := map[string]file{}
	for _, x := range files {
		planned[x.Path] = x
	}
	for _, c := range batch {
		planned[c.After.Path] = c.After
	}
	used := map[string]string{}
	fallback := planned[m.fallbackPath()]
	hasFallback := fallback.Exists && fallback.Text == fallbackConfig
	if hasFallback {
		used["tcp/80"], used["tcp/443"] = "http", "http"
	}
	for path, x := range planned {
		if !x.Exists || !strings.HasSuffix(path, ".conf") {
			continue
		}
		group := "http"
		if filepath.Base(filepath.Dir(path)) == "stream" {
			group = "stream"
		}
		parsed, err := common.InspectSource(x.Text, path, group)
		if err != nil || parsed == nil {
			continue
		}
		for _, server := range parsed.Servers {
			names := server.Names
			seenListen := map[string]bool{}
			for _, listen := range server.Listens {
				if listen.Port == 0 {
					continue
				}
				protocol := "tcp"
				if parsed.Stream() && listen.UDP {
					protocol = "udp"
				}
				key := fmt.Sprintf("%s/%d", protocol, listen.Port)
				if seenListen[key] {
					continue
				}
				seenListen[key] = true
				prev := used[key]
				if hasFallback && parsed.Stream() && (listen.Port == 80 || listen.Port == 443) {
					return fmt.Errorf("与默认兜底配置冲突，80 用于 HTTP，443 用于 HTTPS：%s", path)
				}
				if hasFallback && !parsed.Stream() && !listen.SSL && listen.Port == 443 {
					return fmt.Errorf("与默认兜底配置冲突，443 用于 HTTPS：%s", path)
				}
				if parsed.Stream() {
					if prev != "" {
						return fmt.Errorf("监听冲突 %s：%s", key, path)
					}
					used[key] = path
					continue
				}
				if prev != "" && prev != "http" {
					return fmt.Errorf("监听冲突 %s：%s", key, path)
				}
				used[key] = "http"
				for _, name := range names {
					if name == "" || name == "_" {
						continue
					}
					domainKey := key + "/" + strings.ToLower(name)
					if used[domainKey] != "" {
						return fmt.Errorf("域名和端口重复 %s", domainKey)
					}
					used[domainKey] = path
				}
			}
		}
	}
	return nil
}
