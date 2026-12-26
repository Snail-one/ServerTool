package tmux

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

var tmuxMarkers = storage.ConfigMarker("TMUX", "")
var tmuxBegin, tmuxEnd = tmuxMarkers.Pair()

const (
	tmuxContent = `# 状态栏位置
set -g status on
set -g status-position bottom

# 整体颜色
set -g status-style "bg=#1e1e2e,fg=#cdd6f4"

# 左侧：会话名称
set -g status-left-length 30
set -g status-left "#[fg=#89b4fa,bold] 󰆍 #S "

# 当前窗口：蓝色背景
set -g window-status-current-style "bg=#89b4fa,fg=#11111b,bold"
set -g window-status-current-format " #I:#W#F "

# 其他窗口
set -g window-status-style "bg=#313244,fg=#cdd6f4"
set -g window-status-format " #I:#W "

# 窗口之间增加空格
set -g window-status-separator "  "

# 右侧：主机名 + 时间
set -g status-right-length 60
set -g status-right "#[fg=#a6e3a1]#H  #[fg=#f9e2af]%H:%M  #[fg=#cdd6f4]%Y-%m-%d "
`
)

func IsTmuxConfigured(account *system.Account) bool {
	content := storage.ReadFileString(filepath.Join(account.Home, ".tmux.conf"))
	managed, ok := storage.ManagedBlockContent(content, tmuxBegin, tmuxEnd)
	return ok && strings.TrimSpace(managed) == strings.TrimSpace(tmuxContent)
}

var targetUser = system.CurrentTargetUser

func Run(view *ui.UI) error {
	account, err := targetUser()
	if err != nil {
		return err
	}
	path := filepath.Join(account.Home, ".tmux.conf")
	configured := IsTmuxConfigured(account)
	status := "未配置"
	if configured {
		status = "已配置"
	}
	ui.PrintInfoCard("tmux 配置信息",
		ui.CardField{Label: "当前用户", Value: account.Name},
		ui.CardField{Label: "配置文件", Value: path},
		ui.CardField{Label: "当前状态", Value: status},
		ui.CardField{Label: "写入方式", Value: "仅写入或替换托管区块，保留区块外内容"},
	)
	fmt.Println()
	prompt := "是否写入 tmux 托管配置？(y/N)："
	if configured {
		prompt = "tmux 配置已存在，是否重新写入托管配置？(y/N)："
	}
	confirmed, err := view.Confirm(prompt)
	if err != nil {
		return err
	}
	if !confirmed {
		fmt.Println("已取消配置")
		return ui.ErrReturnToMenu
	}
	fmt.Println()
	if err := configureTmux(account); err != nil {
		return err
	}
	ui.PrintSuccessCard("tmux 配置完成",
		ui.CardField{Label: "配置文件", Value: path},
		ui.CardField{Label: "生效方式", Value: "新建 tmux 服务时自动加载；已有会话执行 tmux source-file ~/.tmux.conf"},
	)
	return nil
}

func configureTmux(account *system.Account) error {
	path := filepath.Join(account.Home, ".tmux.conf")
	options := storage.AtomicWriteOptions{
		Mode: 0644, Owner: &storage.FileOwner{UID: account.UID, GID: account.GID},
	}
	if err := storage.EnsureFileWithOptions(path, options); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	content, err := storage.RemoveManagedBlockChecked(string(data), tmuxBegin, tmuxEnd)
	if err != nil {
		return err
	}
	block := storage.FormatManagedBlock(tmuxBegin, tmuxContent, tmuxEnd)
	return storage.AtomicWriteFile(path, []byte(storage.AppendBlock(content, block)), options)
}

func Cleanup(account *system.Account) error {
	path := filepath.Join(account.Home, ".tmux.conf")
	if _, exists, err := storage.ReadRegularFile(path); err != nil || !exists {
		return err
	}
	_, err := storage.CleanupManagedBlocks(path, storage.BlockMarker{Begin: tmuxBegin, End: tmuxEnd})
	return err
}
