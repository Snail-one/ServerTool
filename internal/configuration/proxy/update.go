package proxy

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"snail_tool/internal/storage"
	"snail_tool/internal/system"
)

var updateProxyPath = filepath.Join(storage.DataDir, "update-proxy.json")

type updateProxy struct {
	Owner string `json:"owner"`
	URL   string `json:"url"`
}

// Only an explicit proxy configuration writes the shared copy. Never import
// credentials from an interactive environment into a scheduled root task.
func saveUpdateProxy(account *system.Account, raw string) error {
	value, err := normalizeProxy(raw)
	if err != nil {
		return err
	}
	data, err := json.Marshal(updateProxy{Owner: account.Name, URL: value})
	if err != nil {
		return err
	}
	if err := storage.EnsurePrivateDir(filepath.Dir(updateProxyPath)); err != nil {
		return err
	}
	return storage.AtomicWriteFile(updateProxyPath, append(data, '\n'), storage.AtomicWriteOptions{Mode: 0600, ForceMode: true})
}

func readUpdateProxy() (updateProxy, error) {
	data, exists, err := storage.ReadRegularFile(updateProxyPath)
	if err != nil || !exists {
		return updateProxy{}, err
	}
	var saved updateProxy
	if json.Unmarshal(data, &saved) != nil || saved.Owner == "" {
		return updateProxy{}, fmt.Errorf("更新代理配置损坏，请重新设置 HTTP/HTTPS 代理")
	}
	return saved, nil
}

func clearUpdateProxy(account *system.Account) (bool, error) {
	saved, err := readUpdateProxy()
	if err != nil || saved.Owner == "" || saved.Owner != account.Name {
		return false, err
	}
	if err := storage.RemoveRegularFile(updateProxyPath); err != nil {
		return false, err
	}
	return true, nil
}

// UpdateProxyURL resolves explicit environment overrides first. A root cron
// job normally has neither SUDO_USER nor an interactive shell environment.
func UpdateProxyURL() (string, error) {
	return resolveUpdateProxy(system.IsRoot())
}

func resolveUpdateProxy(useShared bool) (string, error) {
	if value, ok := currentProxyURLFromInvokerEnv(); ok {
		return value, nil
	}
	if value, ok := currentProxyURLFromEnv(); ok {
		return value, nil
	}
	if useShared {
		saved, err := readUpdateProxy()
		if err != nil {
			return "", err
		}
		if saved.Owner != "" {
			return normalizeProxy(saved.URL)
		}
	}
	account, err := system.CurrentTargetUser()
	if err != nil {
		return "", nil
	}
	value, _ := ConfiguredProxyURL(account)
	return value, nil
}
