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

	"snail_tool/internal/nginx/common"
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
		for _, dir := range []string{ssl.AcmeHome, ssl.AcmeWebroot, m.dir("http"), m.dir("stream")} {
			if strings.HasPrefix(p, dir+"/") {
				return fmt.Errorf("不能写入配置或 acme.sh 工作目录：%s", p)
			}
		}
	}
	return nil
}

// Only ServerTool may publish to these administrator-controlled paths.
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

// Commit the library pair, optional external pair and metadata together.
// Never execute a service action until every destination is ready.
func (m manager) publish(c ssl.Certificate, cert, key []byte, d deployment, record bool) (bool, error) {
	name := c.Domain
	if err := common.ValidateCertData(name, cert, key); err != nil {
		return false, err
	}
	if err := m.validatePaths(d); err != nil {
		return false, err
	}
	library := deployment{ssl.CertPath(name), ssl.KeyPath(name)}
	var changes []change
	add := func(path string, data []byte, mode os.FileMode) error {
		if err := prepareTarget(path, mode == 0600); err != nil {
			return err
		}
		f, err := read(path)
		if err != nil {
			return err
		}
		if f.Exists && f.Text == string(data) {
			return nil
		}
		x := f.set(string(data))
		if !f.Exists {
			x.After.Mode = mode
		}
		changes = append(changes, x)
		return nil
	}
	if d != library {
		for _, p := range []string{d.Cert, d.Key} {
			if strings.HasPrefix(p, ssl.Root+"/") {
				return false, fmt.Errorf("自定义路径不能写入统一证书库")
			}
		}
		if err := add(d.Cert, cert, 0644); err != nil {
			return false, err
		}
		if err := add(d.Key, key, 0600); err != nil {
			return false, err
		}
		if _, e := os.Lstat(d.Cert); e == nil || !os.IsNotExist(e) {
			if err := validatePair(name, d); err != nil {
				return false, fmt.Errorf("拒绝覆盖不匹配的证书文件：%w", err)
			}
		} else if _, e = os.Lstat(d.Key); !os.IsNotExist(e) {
			return false, fmt.Errorf("拒绝覆盖已有的独立私钥")
		}
	}
	if err := add(library.Cert, cert, 0644); err != nil {
		return false, err
	}
	if err := add(library.Key, key, 0600); err != nil {
		return false, err
	}
	changed := len(changes) > 0
	meta, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return false, err
	}
	if err = add(filepath.Join(ssl.Dir(name), "meta.json"), append(meta, '\n'), 0600); err != nil {
		return false, err
	}
	if record {
		data, err := json.Marshal(d)
		if err != nil {
			return false, err
		}
		if err = add(m.deploymentFile(name), data, 0600); err != nil {
			return false, err
		}
	}
	if changed {
		if err = add(pendingPath(name), []byte("[]"), 0600); err != nil {
			return false, err
		}
	}
	for i, x := range changes {
		if err := x.After.write(); err != nil {
			if storage.AtomicWriteReplaced(err) {
				i++
			}
			for j := i - 1; j >= 0; j-- {
				err = errors.Join(err, changes[j].Before.write())
			}
			return false, fmt.Errorf("部署失败：%w", err)
		}
	}
	return changed, nil
}
