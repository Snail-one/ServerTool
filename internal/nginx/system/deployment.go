package system

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/storage"
)

// Store paths independently of site configuration: deployment can succeed
// even if the user declines the subsequent nginx.conf update.
type deployment struct{ Cert, Key string }

func (m manager) certDir(name string) string {
	return ssl.Dir(name)
}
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

func certificateCandidates(name string) []string {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return nil
	}
	candidates := []string{name}
	if !strings.HasPrefix(name, "*.") {
		if index := strings.IndexByte(name, '.'); index > 0 && index < len(name)-1 {
			candidates = append(candidates, "*."+name[index+1:])
		}
	}
	return candidates
}

// matchCertificate finds a certificate in the unified store by exact domain,
// then by the direct wildcard parent domain.
func (m manager) matchCertificate(name string) (deployment, string, bool, error) {
	for _, candidate := range certificateCandidates(name) {
		if !ssl.Has(candidate) {
			continue
		}
		d, err := m.deploymentFor(candidate)
		if err != nil {
			return deployment{}, "", false, err
		}
		return d, candidate, true, nil
	}
	return deployment{}, "", false, nil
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

// installPair deploys a certificate pair with acme.sh and records the target
// paths. bindOnly updates the hook binding without executing actions.
func (m manager) installPair(s site, bindOnly bool) error {
	d := deployment{s.Cert, s.Key}
	if !domain(strings.TrimPrefix(s.Name, "*.")) {
		return fmt.Errorf("域名无效")
	}
	if err := m.validatePaths(d); err != nil {
		return err
	}
	if err := prepareTarget(s.Cert, false); err != nil {
		return err
	}
	if err := prepareTarget(s.Key, true); err != nil {
		return err
	}
	record := m.deploymentFile(s.Name)
	if err := prepareTarget(record, true); err != nil {
		return err
	}
	cert, err := read(s.Cert)
	if err != nil {
		return err
	}
	key, err := read(s.Key)
	if err != nil {
		return err
	}
	if cert.Exists || key.Exists {
		existing := d
		// Changing only one destination can reuse the other file from the previous pair.
		if cert.Exists != key.Exists {
			prev, e := m.deploymentFor(s.Name)
			if e != nil {
				return e
			}
			if cert.Exists && s.Cert == prev.Cert || key.Exists && s.Key == prev.Key {
				existing = prev
			}
		}
		if err = validatePair(s.Name, existing); err != nil {
			return fmt.Errorf("已有文件并非该域名的完整证书和私钥，拒绝覆盖：%w", err)
		}
	}
	actions, exists, err := m.readActions(s.Name)
	if err != nil {
		return err
	}
	if !exists {
		if err = m.writeActions(s.Name, actions); err != nil {
			return err
		}
	} else if err = prepareTarget(m.actionPath(s.Name), true); err != nil {
		return err
	}
	// acme.sh also invokes --reloadcmd on initial installation. Defer that
	// invocation until the new key pair has been verified and recorded.
	err = ssl.RunAcme([]string{"SNAIL_ACME_BIND_ONLY=1"}, "--install-cert", "-d", s.Name, "--ecc", "--fullchain-file", s.Cert, "--key-file", s.Key, "--reloadcmd", m.hookCommand(s.Name))
	// A group-writable umask can leave newly created full chains writable
	// by unrelated users and prevent safe re-deployment.
	if err == nil && !cert.Exists {
		err = os.Chmod(s.Cert, 0644)
	}
	if err == nil && !key.Exists {
		err = os.Chmod(s.Key, 0600)
	}
	if err == nil {
		err = validatePair(s.Name, d)
	}
	if err != nil {
		restore := errors.Join(cert.write(), key.write())
		if bindOnly && !exists {
			restore = errors.Join(restore, storage.RemoveRegularFile(m.actionPath(s.Name)))
		}
		if restore != nil {
			return fmt.Errorf("acme.sh 部署失败：%w，恢复原文件失败：%w", err, restore)
		}
		return fmt.Errorf("acme.sh 部署失败，已恢复原文件：%w", err)
	}
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	if err = storage.AtomicWriteFile(record, data, storage.AtomicWriteOptions{Mode: 0600, ForceMode: true}); err != nil {
		return fmt.Errorf("证书已部署，保存路径记录失败：%w", err)
	}
	if !bindOnly {
		if err = runActions(actions); err != nil {
			return fmt.Errorf("证书已部署，但执行动作失败，请检查服务并在证书动作菜单重试：%w", err)
		}
	}
	return nil
}
