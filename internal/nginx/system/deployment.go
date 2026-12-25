package system

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/storage"
)

// Store paths independently of site configuration: deployment can succeed
// even if the user declines the subsequent nginx.conf update.
type deployment struct{ Cert, Key string }

func (m manager) deploymentFile(name string) string {
	return filepath.Join(m.certDir(name), "deployment.json")
}
func (m manager) deploymentFor(name string) (deployment, error) {
	if !domain(strings.TrimPrefix(name, "*.")) {
		return deployment{}, fmt.Errorf("域名无效")
	}
	data, exists, e := storage.ReadRegularFile(m.deploymentFile(name))
	if e != nil {
		return deployment{}, e
	}
	if !exists {
		dir := m.certDir(name)
		return deployment{dir + "/fullchain.pem", dir + "/privkey.pem"}, nil
	}
	var d deployment
	if json.Unmarshal(data, &d) != nil || m.validatePaths(d) != nil {
		return deployment{}, fmt.Errorf("部署路径记录异常：%s", m.deploymentFile(name))
	}
	return d, nil
}
func (m manager) validatePaths(d deployment) error {
	if d.Cert == d.Key || strings.HasPrefix(d.Cert, d.Key+"/") || strings.HasPrefix(d.Key, d.Cert+"/") {
		return fmt.Errorf("证书链与私钥路径冲突")
	}
	for _, p := range []string{d.Cert, d.Key} {
		if !pathOK(p) || filepath.Dir(p) == "/" || p == m.main || p == m.cronPath || filepath.Base(p) == "deployment.json" || filepath.Base(p) == "after-install.sh" {
			return fmt.Errorf("请使用规范的绝对文件路径：%q", p)
		}
		for _, dir := range []string{ssl.AcmeHome, m.dir("http"), m.dir("stream")} {
			if strings.HasPrefix(p, dir+"/") {
				return fmt.Errorf("不能写入配置或 acme.sh 工作目录：%s", p)
			}
		}
	}
	return nil
}
func (c console) deploymentPrompt(name string) (deployment, error) {
	prev, e := c.deploymentFor(name)
	if e != nil {
		return deployment{}, e
	}
	f := common.Form{V: c.v}
	d := prev
	d.Cert = f.Ask("证书链部署路径（绝对文件路径）", prev.Cert)
	if filepath.Dir(d.Cert) != filepath.Dir(prev.Cert) && filepath.Dir(prev.Key) == filepath.Dir(prev.Cert) {
		d.Key = filepath.Join(filepath.Dir(d.Cert), filepath.Base(prev.Key))
	}
	d.Key = f.Ask("私钥部署路径（绝对文件路径）", d.Key)
	if f.Err != nil {
		return deployment{}, f.Err
	}
	if e = c.validatePaths(d); e != nil {
		return deployment{}, e
	}
	if d != prev {
		fmt.Println("续签只更新本次指定的路径。旧文件会保留，请同步修改使用旧路径的服务。")
	}
	return d, nil
}

// acme.sh writes to these directories as root, including on later renewals.
// Never change permissions on an existing shared directory.
func prepareTarget(path string, private bool) error {
	current := "/"
	for _, part := range strings.Split(strings.TrimPrefix(filepath.Dir(path), "/"), "/") {
		current = filepath.Join(current, part)
		info, e := os.Lstat(current)
		if os.IsNotExist(e) {
			if e = os.Mkdir(current, 0700); e != nil {
				return e
			}
			continue
		}
		if e != nil {
			return e
		}
		owner := int(info.Sys().(*syscall.Stat_t).Uid)
		trusted := owner == 0 || owner == os.Geteuid()
		stickyAncestor := info.Mode()&os.ModeSticky != 0 && current != filepath.Dir(path) && (trusted || os.Geteuid() != 0)
		if !info.IsDir() || (!stickyAncestor && (!trusted || info.Mode().Perm()&0022 != 0)) {
			return fmt.Errorf("部署目录必须由管理员控制且不能为软链接：%s", current)
		}
	}
	info, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	st := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || st.Nlink != 1 || int(st.Uid) != os.Geteuid() || info.Mode().Perm()&0022 != 0 {
		return fmt.Errorf("拒绝覆盖链接或权限异常的文件：%s", path)
	}
	if private && info.Mode().Perm()&0007 != 0 {
		return fmt.Errorf("私钥文件允许其他用户访问，请先收紧权限：%s", path)
	}
	return nil
}

func validatePair(name string, d deployment) error {
	pair, err := tls.LoadX509KeyPair(d.Cert, d.Key)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return err
	}
	return leaf.VerifyHostname(strings.Replace(name, "*.", "snail-check.", 1))
}
