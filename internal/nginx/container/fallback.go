package container

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/storage"
	"snail_tool/internal/ui"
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
		return "已接入"
	case f.before == legacyWelcomeConfig:
		return "默认欢迎页"
	case common.IsOutdatedFallback(f.before, common.FallbackConfig):
		return "默认模板已更新"
	default:
		return "同名文件，需核对"
	}
}

func (f configChange) fallbackField() ui.CardField {
	field := ui.CardField{Label: "默认兜底", Value: f.fallbackStatus()}
	switch {
	case !f.exists:
		field.Detail = "在 a 添加配置中选择创建默认兜底配置"
	case f.before == common.FallbackConfig:
	default:
		field.Detail = "在 a 添加配置中选择恢复默认兜底配置"
	}
	return field
}

func (f configChange) fallbackAction() (label, hint string, ok bool) {
	switch {
	case !f.exists:
		return "创建默认兜底配置", "拒绝未匹配的 HTTP 请求与 TLS 握手", true
	case f.before == common.FallbackConfig:
		return "", "", false
	case f.before == legacyWelcomeConfig:
		return "恢复默认兜底配置", "替换默认欢迎页为新版默认兜底，覆盖前会备份", true
	case common.IsOutdatedFallback(f.before, common.FallbackConfig):
		return "恢复默认兜底配置", "默认模板已更新，覆盖前会备份", true
	default:
		return "恢复默认兜底配置", "用默认模板覆盖同名文件，覆盖前会备份", true
	}
}

func (c console) createContainerFallback(container nginxContainer) error {
	f, err := containerFallback()
	if err != nil {
		return err
	}
	switch {
	case !f.exists:
		c.page("创建默认兜底配置")
		return c.saveContainerConfigs(container, nil)
	case f.before == common.FallbackConfig:
		c.page("默认兜底配置")
		fmt.Println("默认兜底配置已是最新模板", f.path)
		return nil
	case f.before == legacyWelcomeConfig:
		c.page("恢复默认兜底配置")
		return c.saveContainerConfigs(container, nil)
	case common.IsOutdatedFallback(f.before, common.FallbackConfig):
		c.page("恢复默认兜底配置")
		if err := container.checkMount(); err != nil {
			return err
		}
		fmt.Println("默认兜底模板已更新，将用最新模板覆盖当前文件，原内容会先进入备份历史。")
		return c.confirmConfigs(container, []configChange{f})
	default:
		c.page("恢复默认兜底配置")
		if err := container.checkMount(); err != nil {
			return err
		}
		fmt.Println("将用默认模板覆盖同名文件，原内容会先进入备份历史。")
		return c.confirmConfigs(container, []configChange{f})
	}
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
	case common.IsOutdatedFallback(f.before, common.FallbackConfig):
		return fmt.Errorf("默认兜底模板已更新，请先在站点管理中恢复默认兜底配置：%s", f.path)
	default:
		return fmt.Errorf("已有同名配置，内容与兜底模板不同，请先核对 %s", f.path)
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
		switch {
		case f.remove:
			fmt.Println("合并后删除旧文件")
		case !f.exists:
			fmt.Println(f.after)
		default:
			printContainerDiff(f)
		}
	}
	if err := common.Confirm(c.v, "写入以上配置，检查并重载容器内 Nginx？"); err != nil {
		return err
	}
	store := storage.BackupStore{Root: filepath.Dir(containerDataRoot), Module: "nginx"}
	for _, f := range changes {
		if !f.exists {
			continue
		}
		if _, err := store.Snapshot(f.path); err != nil {
			return fmt.Errorf("备份容器配置失败：%w", err)
		}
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

func printContainerDiff(f configChange) {
	cmd := exec.Command("diff", "-u", "--", f.path, "-")
	cmd.Stdin = strings.NewReader(f.after)
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		fmt.Print(string(out))
		return
	}
	if err != nil {
		fmt.Println("原配置")
		fmt.Print(f.before)
		fmt.Println("新配置")
		fmt.Print(f.after)
		return
	}
	fmt.Print(string(out))
}

func (container nginxContainer) applyConfigs(changes []configChange) error {
	return container.commitConfigs(changes, func(restore bool) error {
		if restore {
			if _, err := output(container.engine, "exec", container.id, "nginx", "-t"); err != nil {
				return err
			}
		}
		_, err := output(container.engine, "exec", container.id, "nginx", "-s", "reload")
		return err
	})
}

func (container nginxContainer) commitConfigs(changes []configChange, activate func(restore bool) error) error {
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
			restore = activate(true)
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
	if err := activate(false); err != nil {
		return rollback(err, true)
	}
	return nil
}
