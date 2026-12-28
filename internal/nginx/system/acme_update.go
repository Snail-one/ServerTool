package system

import (
	"errors"
	"fmt"
	"time"

	"snail_tool/internal/nginx/ssl"
)

// InstallAcmeProgram installs or updates acme.sh with the selected method while
// holding the certificate management lock, so manual and automatic updates and
// certificate renewal cannot modify the same installation concurrently.
func InstallAcmeProgram(method string) error {
	return withCertificateLock(func() error {
		if method == "git 仓库" {
			return ssl.InstallAcme()
		}
		return ssl.InstallAcmeFromArchive()
	})
}

// UpdateAcme performs a controlled automatic update of the acme.sh program and
// records the result for display in the certificate management UI.
func UpdateAcme() error {
	return withCertificateLock(func() error {
		state, err := ssl.UpdateAcme()
		state.Time = time.Now().Format(time.RFC3339)
		state.Success = err == nil
		if err != nil {
			state.Error = err.Error()
		}
		stateErr := ssl.WriteAutoUpdateState(state)
		if err != nil {
			if stateErr != nil {
				return errors.Join(err, fmt.Errorf("记录 acme.sh 自动更新状态失败：%w", stateErr))
			}
			return err
		}
		if stateErr != nil {
			return fmt.Errorf("acme.sh 检查完成，但记录自动更新状态失败：%w", stateErr)
		}
		if state.Skipped {
			fmt.Println("acme.sh 已是最新版本：" + state.Version)
		} else {
			fmt.Println("acme.sh 已更新：" + state.Version)
		}
		return nil
	})
}
