// Package markerupgrade migrates existing comment delimiters without running
// any module's configuration writer or service management commands.
package markerupgrade

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"snail_tool/internal/configuration/bash"
	"snail_tool/internal/configuration/proxy"
	"snail_tool/internal/development/golang"
	firewall "snail_tool/internal/firewall/configuration"
	"snail_tool/internal/firewall/settings/ipforwarding"
	"snail_tool/internal/ssh/keys"
	"snail_tool/internal/ssh/security"
	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

type target struct {
	path   string
	blocks []storage.BlockMarker
}

func targets(home string) []target {
	return []target{
		{filepath.Join(home, ".bashrc"), []storage.BlockMarker{bash.AliasBlock(), golang.PathBlock(), proxy.ProxyBlock()}},
		{filepath.Join(home, ".ssh", "authorized_keys"), []storage.BlockMarker{keys.AuthorizedKeysBlock()}},
		{security.SSHDPath, []storage.BlockMarker{security.SSHDIncludeBlock()}},
		{security.CustomSSHDPath, []storage.BlockMarker{security.SSHDConfigBlock()}},
		{firewall.DefaultConfigPath, firewall.ManagedBlocks()},
		{ipforwarding.DefaultConfigPath, []storage.BlockMarker{ipforwarding.ForwardingBlock()}},
	}
}

type change struct {
	path          string
	info          os.FileInfo
	before, after string
	labels        []string
}

func scan(files []target) ([]change, error) {
	var pending []change
	var problems []error
	for _, file := range files {
		c, err := inspect(file)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", file.path, err))
			continue
		}
		if len(c.labels) > 0 {
			pending = append(pending, c)
		}
	}
	if len(problems) != 0 {
		return nil, errors.Join(problems...)
	}
	return pending, nil
}

func inspect(file target) (change, error) {
	data, exists, err := storage.ReadRegularFile(file.path)
	if err != nil || !exists {
		return change{}, err
	}
	c := change{path: file.path, before: string(data)}
	c.after = c.before
	for _, m := range file.blocks {
		next, err := m.Normalize(c.after)
		if err != nil {
			return change{}, err
		}
		if next != c.after {
			old, current := m.MigrationLabels()
			c.labels = append(c.labels, old+" → "+current)
			c.after = next
		}
	}
	// Only the outer nftables block may contain other managed sections.
	for _, m := range file.blocks {
		if m == firewall.TableMarkers || !strings.Contains(c.after, m.Begin) {
			continue
		}
		_, rest, _ := strings.Cut(c.after, m.Begin)
		body, _, _ := strings.Cut(rest, m.End)
		for _, other := range file.blocks {
			if other.Present(body) {
				return change{}, fmt.Errorf("托管标记嵌套或交叉，无法升级")
			}
		}
	}
	if len(c.labels) == 0 {
		return change{}, nil
	}
	c.info, err = os.Lstat(file.path)
	if err != nil {
		return change{}, err
	}
	stat, ok := c.info.Sys().(*syscall.Stat_t)
	if !ok || stat.Nlink != 1 || c.info.Mode() != c.info.Mode().Perm() {
		return change{}, fmt.Errorf("文件类型、硬链接或特殊权限不支持原子替换")
	}
	if err := checkACL(file.path); err != nil {
		return change{}, err
	}
	return c, nil
}

// AtomicWrite preserves Unix mode bits and ownership, but not extended ACLs.
func checkACL(path string) error {
	_, err := unix.Lgetxattr(path, "system.posix_acl_access", nil)
	if errors.Is(err, unix.ENODATA) || errors.Is(err, unix.ENOTSUP) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("检查访问权限失败: %w", err)
	}
	return fmt.Errorf("检测到扩展访问控制列表，无法安全保留权限: %s", path)
}

func (c change) check() error {
	data, exists, err := storage.ReadRegularFile(c.path)
	if err != nil {
		return err
	}
	info, err := os.Lstat(c.path)
	if err != nil {
		return err
	}
	before := c.info.Sys().(*syscall.Stat_t)
	now := info.Sys().(*syscall.Stat_t)
	sameFile := exists && os.SameFile(c.info, info) && info.ModTime().Equal(c.info.ModTime())
	sameMetadata := info.Mode() == c.info.Mode() && before.Uid == now.Uid && before.Gid == now.Gid && now.Nlink == 1
	if !sameFile || !sameMetadata || string(data) != c.before {
		return fmt.Errorf("预览后文件发生变化，请重新扫描：%s", c.path)
	}
	return checkACL(c.path)
}

// Check the whole batch first, then recheck each file immediately before replacement.
func apply(pending []change) error {
	for _, c := range pending {
		if err := c.check(); err != nil {
			return err
		}
	}
	for i, c := range pending {
		err := storage.AtomicWrite(c.path, storage.AtomicWriteOptions{Mode: 0600}, func(w io.Writer) error {
			if _, err := io.WriteString(w, c.after); err != nil {
				return err
			}
			return c.check()
		})
		if err != nil {
			if storage.AtomicWriteReplaced(err) {
				return fmt.Errorf("%s 已替换但同步失败，已停止后续升级: %w", c.path, err)
			}
			return fmt.Errorf("已升级 %d 个文件，在 %s 停止: %w", i, c.path, err)
		}
		ui.PrintField("已升级", c.path)
	}
	return nil
}

func Run(view *ui.UI, account *system.Account) error {
	ui.StartPage("配置管理", "升级配置标记")
	if account == nil || !filepath.IsAbs(account.Home) {
		return fmt.Errorf("无法确定配置用户及主目录")
	}
	ui.PrintField("配置用户", account.Name)
	return run(view, targets(account.Home))
}

func run(view *ui.UI, files []target) error {
	pending, err := scan(files)
	if err != nil {
		return fmt.Errorf("扫描发现异常，未修改任何文件：\n%w", err)
	}
	if len(pending) == 0 {
		ui.PrintInfoCard("没有需要升级的配置标记", ui.CardField{Label: "检查范围", Value: fmt.Sprintf("%d 个配置路径，已跳过不存在的文件", len(files))})
		return nil
	}
	count := 0
	for _, c := range pending {
		fmt.Println()
		fmt.Println(ui.PrimaryBoldText(c.path))
		for _, label := range c.labels {
			fmt.Println("  " + label)
			count++
		}
	}
	fmt.Println()
	ui.PrintInfoCard("升级预览",
		ui.CardField{Label: "待升级", Value: fmt.Sprintf("%d 个文件，%d 对标记", len(pending), count)},
		ui.CardField{Label: "修改范围", Value: "仅替换 BEGIN 和 END 标记，保留配置内容、权限及所有者，不重启服务"},
		ui.CardField{Label: "写入方式", Value: "逐个原子替换，不生成备份", Detail: "写入失败时停止，已完成的文件不会自动回滚"},
	)
	ok, err := view.Confirm("确认升级以上配置标记？(y/N，0/q 返回)：")
	if err != nil {
		return err
	}
	if !ok {
		return ui.ErrReturnToMenu
	}
	if err := apply(pending); err != nil {
		return err
	}
	ui.PrintSuccessCard("配置标记升级完成", ui.CardField{Label: "已升级", Value: fmt.Sprintf("%d 个文件，%d 对标记", len(pending), count)})
	return nil
}
