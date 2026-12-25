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
}

func readChange(path, after string) (configChange, error) {
	data, exists, err := storage.ReadRegularFile(path)
	return configChange{path, string(data), exists, after}, err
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

func (c console) saveContainerConfigs(container nginxContainer, site *configChange) error {
	dir := filepath.Join(containerDataRoot, "conf.d")
	mount, err := output(container.engine, "inspect", "--format", `{{range .Mounts}}{{if eq .Destination "/etc/nginx/conf.d"}}{{println .Source}}{{end}}{{end}}`, container.id)
	if err != nil {
		return err
	}
	if mount != dir {
		return fmt.Errorf("所选容器未将 %s 挂载到 /etc/nginx/conf.d，已取消写入", dir)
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
		fmt.Println("默认兜底配置", f.path)
		fmt.Print(f.after)
		changes = append(changes, f)
	default:
		return fmt.Errorf("检测到自定义配置，请先核对 %s，已取消写入", f.path)
	}
	if site != nil {
		if common.NeedsUpgradeMap(site.after) {
			ws, err := readChange(filepath.Join(dir, common.UpgradeFilename), common.UpgradeMap)
			if err != nil {
				return err
			}
			if ws.exists && ws.before != ws.after {
				return fmt.Errorf("已有自定义 WebSocket 配置，请核对 %s", ws.path)
			}
			if !ws.exists {
				fmt.Println("WebSocket 公共配置", ws.path)
				fmt.Print(ws.after)
				changes = append(changes, ws)
			}
		}
		changes = append(changes, *site)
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
	for _, change := range changes {
		now, err := readChange(change.path, change.after)
		if err != nil {
			return err
		}
		if now != change {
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
		if err := storage.AtomicWriteFile(f.path, []byte(f.after), opts); err != nil {
			if storage.AtomicWriteReplaced(err) {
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
