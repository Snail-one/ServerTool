package docker

import (
	"fmt"
	"os"
	"strings"

	"snail_tool/internal/log"
	"snail_tool/internal/system"
	"snail_tool/internal/tempguard"
	"snail_tool/internal/ui"
)

const dockerInstallScriptURL = "https://get.docker.com"

type dockerScriptInstaller struct {
	tempDir       string
	download      func(string, string) error
	run           func(string, ...string) error
	output        func(string, ...string) (string, error)
	commandExists func(string) bool
	confirm       func() (bool, error)
}

func InstallWithScript(view *ui.UI) error {
	return newDockerScriptInstaller(view).install()
}

func newDockerScriptInstaller(view *ui.UI) *dockerScriptInstaller {
	return &dockerScriptInstaller{
		download:      downloadDockerInstallScript,
		run:           system.Run,
		output:        system.Output,
		commandExists: system.CommandExists,
		confirm: func() (bool, error) {
			ui.PrintWarningCard("Docker 官方脚本安装提示",
				ui.CardField{Label: "脚本来源", Value: dockerInstallScriptURL},
				ui.CardField{Label: "适用场景", Value: "Docker 官方建议主要用于测试和开发环境"},
				ui.CardField{Label: "版本风险", Value: "默认安装最新 stable，可能升级主版本"},
			)
			return confirmInstall(view, "确认继续使用官方脚本安装 Docker？(y/N，0/q 返回安装方式)：")
		},
	}
}

func (installer *dockerScriptInstaller) install() error {
	if !installer.commandExists("sh") {
		return fmt.Errorf("Docker 脚本安装在环境检查阶段失败: 未找到 sh")
	}

	confirmed, err := installer.confirm()
	if err != nil {
		return fmt.Errorf("Docker 脚本安装在确认阶段失败: %w", err)
	}
	if !confirmed {
		log.Info("已取消 Docker 脚本安装，未修改系统")
		return nil
	}

	release, err := tempguard.Use()
	if err != nil {
		return err
	}
	defer release()
	temp, err := os.CreateTemp(installer.tempDir, "servertool-get-docker-*.sh")
	if err != nil {
		return fmt.Errorf("Docker 脚本安装在临时文件创建阶段失败: %w", err)
	}
	tempPath := temp.Name()
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("Docker 脚本安装在临时文件创建阶段失败: %w", err)
	}
	defer os.Remove(tempPath)

	log.Info("[Docker 脚本安装/下载] 来源：", dockerInstallScriptURL)
	if err := installer.download(dockerInstallScriptURL, tempPath); err != nil {
		return fmt.Errorf("Docker 脚本安装在下载阶段失败: %w", err)
	}
	if err := validateDockerInstallScript(tempPath); err != nil {
		return fmt.Errorf("Docker 脚本安装在内容验证阶段失败: %w", err)
	}

	log.Info("[Docker 脚本安装/执行] sh ", tempPath)
	if err := installer.run("sh", tempPath); err != nil {
		return fmt.Errorf("Docker 官方安装脚本执行失败: %w", err)
	}

	if installer.commandExists("systemctl") {
		log.Info("[Docker 脚本安装/服务启动] systemctl enable --now docker")
		if err := installer.run("systemctl", "enable", "--now", "docker"); err != nil {
			return fmt.Errorf("Docker 脚本安装在服务启动阶段失败: %w", err)
		}
	}

	if err := verifyDockerInstallation(installer.output); err != nil {
		return fmt.Errorf("Docker 脚本安装在本地验证阶段失败: %w", err)
	}
	ui.PrintSuccessCard("Docker 官方脚本安装完成",
		ui.CardField{Label: "脚本来源", Value: dockerInstallScriptURL},
		ui.CardField{Label: "本地验证", Value: ui.Badge("已通过", true)},
		ui.CardField{Label: "服务", Value: ui.Badge("已启动", true)},
	)
	return nil
}

func validateDockerInstallScript(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(string(data), "#!/bin/sh") {
		return fmt.Errorf("下载内容不是预期的 Docker Shell 安装脚本，已拒绝执行")
	}
	return nil
}
