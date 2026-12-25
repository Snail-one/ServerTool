package ssl

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/storage"
)

var (
	Root        = filepath.Join(storage.DataDir, "certs")
	AcmeHome    = storage.DataDir + "-acme"
	AcmeWebroot = storage.DataDir + "-acme-webroot"
	CronPath    = "/etc/cron.d/snailtool-nginx-acme"
)

type Certificate struct {
	Domain   string `json:"domain"`
	Source   string `json:"source"`
	Provider string `json:"provider,omitempty"`
	Cert     string `json:"-"`
	Key      string `json:"-"`
}

func SafeName(domainName string) string {
	return strings.ReplaceAll(domainName, "*.", "_wildcard.")
}

func Dir(domainName string) string {
	return filepath.Join(Root, SafeName(domainName))
}

func CertPath(domainName string) string {
	return filepath.Join(Dir(domainName), "fullchain.pem")
}

func KeyPath(domainName string) string {
	return filepath.Join(Dir(domainName), "privkey.pem")
}

func ContainerCertPath(domainName string) string {
	return "/etc/nginx/certs/" + SafeName(domainName) + "/fullchain.pem"
}

func ContainerKeyPath(domainName string) string {
	return "/etc/nginx/certs/" + SafeName(domainName) + "/privkey.pem"
}

func metaPath(domainName string) string {
	return filepath.Join(Dir(domainName), "meta.json")
}

func Has(domainName string) bool {
	_, certErr := os.Lstat(CertPath(domainName))
	_, keyErr := os.Lstat(KeyPath(domainName))
	return certErr == nil && keyErr == nil
}

func WriteMeta(c Certificate) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return storage.AtomicWriteFile(metaPath(c.Domain), append(data, '\n'), storage.AtomicWriteOptions{Mode: 0600, ForceMode: true})
}

func readMeta(domainName string) (Certificate, error) {
	c := Certificate{Domain: domainName, Source: "acme", Cert: CertPath(domainName), Key: KeyPath(domainName)}
	data, exists, err := storage.ReadRegularFile(metaPath(domainName))
	if err != nil {
		return c, err
	}
	if !exists {
		return c, nil
	}
	var meta Certificate
	if err := json.Unmarshal(data, &meta); err != nil {
		return c, err
	}
	if meta.Domain != "" {
		c.Domain = meta.Domain
	}
	if meta.Source != "" {
		c.Source = meta.Source
	}
	if meta.Provider != "" {
		c.Provider = meta.Provider
	}
	return c, nil
}

func List() ([]Certificate, error) {
	entries, err := os.ReadDir(Root)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var certs []Certificate
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		domainName := strings.ReplaceAll(entry.Name(), "_wildcard.", "*.")
		if !common.Domain(strings.TrimPrefix(domainName, "*.")) {
			continue
		}
		if !Has(domainName) {
			continue
		}
		cert, err := readMeta(domainName)
		if err != nil {
			return nil, err
		}
		certs = append(certs, cert)
	}
	sort.Slice(certs, func(i, j int) bool { return certs[i].Domain < certs[j].Domain })
	return certs, nil
}

func Save(domainName string, certData, keyData []byte, source string) (Certificate, error) {
	domainName = strings.ToLower(strings.TrimSpace(domainName))
	if !common.Domain(strings.TrimPrefix(domainName, "*.")) {
		return Certificate{}, fmt.Errorf("域名无效")
	}
	if err := common.ValidateCertData(domainName, certData, keyData); err != nil {
		return Certificate{}, fmt.Errorf("证书与私钥不匹配或域名不符：%w", err)
	}
	dir := Dir(domainName)
	if err := storage.EnsurePrivateDir(dir); err != nil {
		return Certificate{}, err
	}
	if err := os.Chmod(dir, 0755); err != nil {
		return Certificate{}, err
	}
	if err := storage.AtomicWriteFile(CertPath(domainName), certData, storage.AtomicWriteOptions{Mode: 0644, ForceMode: true}); err != nil {
		return Certificate{}, err
	}
	if err := storage.AtomicWriteFile(KeyPath(domainName), keyData, storage.AtomicWriteOptions{Mode: 0600, ForceMode: true}); err != nil {
		return Certificate{}, err
	}
	cert := Certificate{Domain: domainName, Source: source, Cert: CertPath(domainName), Key: KeyPath(domainName)}
	if err := WriteMeta(cert); err != nil {
		return Certificate{}, err
	}
	return cert, nil
}

func Import(domainName, certSource, keySource string) (Certificate, error) {
	certData, exists, err := storage.ReadRegularFile(certSource)
	if err != nil {
		return Certificate{}, err
	}
	if !exists {
		return Certificate{}, fmt.Errorf("证书链文件不存在：%s", certSource)
	}
	keyData, exists, err := storage.ReadRegularFile(keySource)
	if err != nil {
		return Certificate{}, err
	}
	if !exists {
		return Certificate{}, fmt.Errorf("私钥文件不存在：%s", keySource)
	}
	return Save(domainName, certData, keyData, "imported")
}

func Delete(domainName string) error {
	for _, path := range []string{
		CertPath(domainName),
		KeyPath(domainName),
		metaPath(domainName),
		filepath.Join(Dir(domainName), "after-install.sh"),
		filepath.Join(Dir(domainName), "deployment.json"),
		filepath.Join(Dir(domainName), "pending.json"),
	} {
		if _, exists, err := storage.ReadRegularFile(path); err != nil {
			return err
		} else if exists {
			if err := storage.RemoveRegularFile(path); err != nil {
				return err
			}
		}
	}
	_ = os.Remove(Dir(domainName))
	return nil
}
