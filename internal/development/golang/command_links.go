package golang

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"snail_tool/internal/development/internal/versionmanager"
	"snail_tool/internal/ui"
)

const commandBinDir = "/usr/local/bin"

func goCommandLinks(binDir, current string) versionmanager.Links {
	return versionmanager.Links{Bin: binDir, Current: current, Commands: []string{"go", "gofmt"}}
}

func validateCommands(dir string) error {
	for _, name := range []string{"go", "gofmt"} {
		path := filepath.Join(dir, "bin", name)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			return fmt.Errorf("%s 不是可执行文件，请修复 Go", path)
		}
	}
	return nil
}

func enableVersion(root, binDir, version string) error {
	if !validVersion(version) {
		return errors.New("无效的 Go 版本")
	}
	if err := validateCommands(filepath.Join(root, version)); err != nil {
		return err
	}
	current := filepath.Join(root, "current")
	return goCommandLinks(binDir, current).Apply(func() error { return activateVersion(root, current, version) })
}

func useVersion(version string) error {
	if err := enableVersion(installRoot, commandBinDir, version); err != nil {
		return err
	}
	migrateTargetPath()
	return nil
}

func ensureGoCommandLinks(binDir, current string) error {
	v := activeVersion(current)
	if v == "" {
		return errors.New("当前没有可用的工具管理 Go 版本，请先安装或切换 Go")
	}
	dir := filepath.Join(filepath.Dir(current), v)
	if !isManagedDirectory(dir) {
		return errors.New("当前 Go 目录不是有效的托管目录")
	}
	if err := validateCommands(dir); err != nil {
		return err
	}
	return goCommandLinks(binDir, current).Apply(nil)
}

func createGoCommandLinks() error {
	if err := ensureGoCommandLinks(commandBinDir, currentLink); err != nil {
		return err
	}
	migrateTargetPath()
	configureTargetTools()
	ui.PrintSuccessCard("Go 命令软链接已就绪", ui.CardField{Label: "命令目录", Value: commandBinDir})
	return nil
}

func cleanupGoCommandLinks(binDir, current string) error {
	return goCommandLinks(binDir, current).Cleanup()
}
