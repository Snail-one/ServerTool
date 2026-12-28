package ssl

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	configproxy "snail_tool/internal/configuration/proxy"
	"snail_tool/internal/storage"
	"snail_tool/internal/system"
)

// The zero value inherits the normal installation proxy. Overrides are
// loaded only by update-acme, never by manual installation or renewal.
type UpdateProxy struct {
	URL             string `json:"url,omitempty"`
	Direct          bool   `json:"direct,omitempty"`
	DisableFallback bool   `json:"disable_fallback,omitempty"`
}

func updateProxyFile() string {
	return filepath.Join(filepath.Dir(AcmeUpdateStatePath), "acme-update-proxy.json")
}

func (p UpdateProxy) normalized() (UpdateProxy, error) {
	if p.URL != "" {
		if p.Direct {
			return UpdateProxy{}, fmt.Errorf("直连模式不能指定代理地址")
		}
		value, err := configproxy.NormalizeProxy(p.URL)
		if err != nil {
			return UpdateProxy{}, err
		}
		p.URL = value
	}
	return p, nil
}

// A separate certificate address keeps cron independent of the interactive
// environment and of later changes to the program update route.
type acmeProxySettings struct {
	UpdateProxy
	CertificateURL string `json:"certificate_url,omitempty"`
}

func readProxySettings() (acmeProxySettings, error) {
	var settings acmeProxySettings
	data, exists, err := storage.ReadRegularFile(updateProxyFile())
	if err != nil || !exists {
		return settings, err
	}
	if json.Unmarshal(data, &settings) != nil {
		return acmeProxySettings{}, fmt.Errorf("acme.sh 代理配置损坏，请检查 %s", updateProxyFile())
	}
	return settings, nil
}

func ReadUpdateProxy() (UpdateProxy, error) {
	settings, err := readProxySettings()
	if err != nil {
		return UpdateProxy{}, err
	}
	return settings.UpdateProxy.normalized()
}

func SaveUpdateProxy(p UpdateProxy) error {
	settings, err := readProxySettings()
	if err != nil {
		return err
	}
	settings.UpdateProxy, err = p.normalized()
	if err != nil {
		return err
	}
	return settings.save()
}

func CertificateProxy() (string, error) {
	settings, err := readProxySettings()
	if err != nil || settings.CertificateURL == "" {
		return "", err
	}
	return configproxy.NormalizeProxy(settings.CertificateURL)
}

func SaveCertificateProxy(address string) error {
	settings, err := readProxySettings()
	if err != nil {
		return err
	}
	if address != "" {
		address, err = configproxy.NormalizeProxy(address)
		if err != nil {
			return err
		}
	}
	settings.CertificateURL = address
	return settings.save()
}

// SuggestedCertificateProxy is only used to preselect an address for explicit confirmation.
func SuggestedCertificateProxy() string {
	p, err := ReadUpdateProxy()
	if err != nil {
		return ""
	}
	address, _ := configproxy.NormalizeProxy(p.resolve())
	return address
}

func (settings acmeProxySettings) save() error {
	path := updateProxyFile()
	if settings == (acmeProxySettings{}) {
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			return nil
		}
		return storage.RemoveRegularFile(path)
	}
	if err := storage.EnsurePrivateDir(filepath.Dir(path)); err != nil {
		return err
	}
	data, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	return storage.AtomicWriteFile(path, append(data, '\n'), storage.AtomicWriteOptions{Mode: 0600, ForceMode: true})
}

func (p UpdateProxy) resolve() string {
	if p.Direct {
		return ""
	}
	if p.URL != "" {
		return p.URL
	}
	account, _ := system.CurrentTargetUser()
	value, _ := configproxy.CurrentProxyURL(account)
	return value
}

func FallbackBlocked() bool {
	_, err := os.Lstat(filepath.Join(AcmeHome, ".no-direct-fallback"))
	return !os.IsNotExist(err)
}
