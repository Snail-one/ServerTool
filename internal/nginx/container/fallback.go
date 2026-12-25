package container

import (
	"errors"
	"fmt"
	"path/filepath"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/storage"
)

type configChange struct {
	path   string
	before string
	exists bool
	after  string
	remove bool
}

func readChange(path, after string) (configChange, error) {
	data, exists, err := storage.ReadRegularFile(path)
	return configChange{path: path, before: string(data), exists: exists, after: after}, err
}

func containerFallback() (configChange, error) {
	return readChange(filepath.Join(containerDataRoot, "conf.d", "default.conf"), common.FallbackConfig)
}

func (f configChange) fallbackStatus() string {
	switch {
	case !f.exists:
		return "未创建"
	case f.before == common.FallbackConfig:
		return "已配置"
	case f.before == legacyWelcomeConfig:
		return "默认欢迎页"
	default:
		return "自定义配置"
	}
}

func (c console) createContainerFallback(container nginxContainer) error {
	c.page("创建默认兜底配置")
	return c.saveContainerConfigs(container, nil)
}

func (container nginxContainer) checkMount() error {
	dir := filepath.Join(containerDataRoot, "conf.d")
	mount, err := output(container.engine, "inspect", "--format", `{{range .Mounts}}{{if eq .Destination "/etc/nginx/conf.d"}}{{println .Source}}{{end}}{{end}}`, container.id)
	if err != nil {
		return err
	}
	if mount != dir {
		return fmt.Errorf("所选容器未将 %s 挂载到 /etc/nginx/conf.d，已取消写入", dir)
	}
	return nil
}

func (c console) saveContainerConfigs(container nginxContainer, site *configChange) error {
	if err := container.checkMount(); err != nil {
		return err
	}
	f, err := containerFallback()
	if err != nil {
		return err
	}
	var changes []configChange
	switch {
	case f.before == common.FallbackConfig:
		if site == nil {
			fmt.Println("默认兜底配置已存在", f.path)
			return nil
		}
	case !f.exists || f.before == legacyWelcomeConfig:
		if f.exists {
			fmt.Println("将替换 ServerTool 默认欢迎页，保留网站目录中的文件。")
		}
		changes = append(changes, f)
	default:
		return fmt.Errorf("检测到自定义配置，请先核对 %s，已取消写入", f.path)
	}
	if site != nil {
		if common.NeedsUpgradeMap(site.after) {
			extra, err := sharedChanges(false)
			if err != nil {
				return err
			}
			changes = append(changes, extra...)
		}
		changes = append(changes, *site)
	}
	return c.confirmConfigs(container, changes)
}

func (c console) confirmConfigs(container nginxContainer, changes []configChange) error {
	if len(changes) == 0 {
		fmt.Println("配置无变化")
		return nil
	}
	for _, f := range changes {
		fmt.Println("配置变更", f.path)
		if f.remove {
			fmt.Println("合并后删除旧文件")
		} else {
			fmt.Println(f.after)
		}
	}
	if err := common.Confirm(c.v, "写入以上配置，检查并重载容器内 Nginx？"); err != nil {
		return err
	}
	stop := c.v.WatchInterrupt()
	defer stop()
	if err := container.applyConfigs(changes); err != nil {
		if c.v.InputEnded() {
			fmt.Println(err)
		}
		return err
	}
	fmt.Println("容器配置已保存并重载")
	return nil
}

func (container nginxContainer) applyConfigs(changes []configChange) error {
	if err := container.checkMount(); err != nil {
		return err
	}
	for _, change := range changes {
		now, err := readChange(change.path, change.after)
		if err != nil {
			return err
		}
		if now.exists != change.exists || now.before != change.before {
			return fmt.Errorf("%s 已变更，请重新预览", change.path)
		}
	}
	run := func(args ...string) error {
		_, err := output(container.engine, append([]string{"exec", container.id, "nginx"}, args...)...)
		return err
	}
	opts := storage.AtomicWriteOptions{Mode: 0644, ForceMode: true}
	written := 0
	rollback := func(cause error, reload bool) error {
		var restore error
		for i := written - 1; i >= 0; i-- {
			f := changes[i]
			if f.exists {
				restore = errors.Join(restore, storage.AtomicWriteFile(f.path, []byte(f.before), opts))
			} else {
				restore = errors.Join(restore, storage.RemoveRegularFile(f.path))
			}
		}
		if restore == nil && reload {
			if restore = run("-t"); restore == nil {
				restore = run("-s", "reload")
			}
		}
		if restore != nil {
			return fmt.Errorf("容器配置应用失败：%w，回滚异常：%w", cause, restore)
		}
		return fmt.Errorf("容器配置已回滚：%w", cause)
	}
	for _, f := range changes {
		if filepath.Dir(f.path) == sharedDir() {
			if err := storage.EnsurePrivateDir(sharedDir()); err != nil {
				return rollback(err, false)
			}
		}
		var err error
		if f.remove {
			err = storage.RemoveRegularFile(f.path)
		} else {
			err = storage.AtomicWriteFile(f.path, []byte(f.after), opts)
		}
		if err != nil {
			if f.remove || storage.AtomicWriteReplaced(err) {
				written++
			}
			return rollback(err, false)
		}
		written++
	}
	if err := run("-t"); err != nil {
		return rollback(err, false)
	}
	if err := run("-s", "reload"); err != nil {
		return rollback(err, true)
	}
	return nil
}
