package proxy

import (
	"os"
	"path/filepath"

	"snail_tool/internal/log"
	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

func Cleanup(account *system.Account) error {
	bashrc := filepath.Join(account.Home, ".bashrc")
	changed, err := storage.CleanupManagedBlocks(
		bashrc,
		storage.BlockMarker{Begin: proxyBegin, End: proxyEnd},
	)
	if err != nil {
		return err
	}
	for _, name := range ProxyCleanupEnvNames() {
		_ = os.Unsetenv(name)
	}
	removed, err := clearUpdateProxy(account)
	if err != nil {
		return err
	}
	if removed {
		log.Info("已清理该用户保存的 acme.sh 更新代理")
	}
	if changed {
		log.Info("已清理代理托管配置：", bashrc)
		ui.PrintWarningCard("代理清理提示",
			ui.CardField{Label: "配置文件", Value: bashrc},
			ui.CardField{Label: "当前终端", Value: "已有代理变量可能仍然存在"},
			ui.CardField{Label: "生效方式", Value: "重新登录或手动 unset"},
		)
	} else if !removed {
		log.Info("未发现代理托管配置，跳过")
	}
	return nil
}
