package ssl

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"snail_tool/internal/storage"
)

const AcmeUser = "snail-acme"

func StateDir() string { return filepath.Join(AcmeHome, "state") }

// Keep executable plugins and their parent under administrator control. Only
// the account state and the HTTP challenge directory belong to the worker.
func prepareWorker() (*storage.FileOwner, error) {
	return prepareWorkerAt(StateDir())
}

func prepareWorkerAt(dir string) (*storage.FileOwner, error) {
	if err := os.MkdirAll(AcmeHome, 0755); err != nil {
		return nil, err
	}
	info, err := os.Lstat(AcmeHome)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() || (os.Geteuid() == 0 && info.Mode().Perm()&0022 != 0) {
		return nil, fmt.Errorf("acme.sh 安装目录权限不安全")
	}
	if err := storage.EnsurePrivateDir(dir); err != nil {
		return nil, err
	}
	if os.Geteuid() != 0 {
		return nil, nil
	}
	u, err := user.Lookup(AcmeUser)
	if _, missing := err.(user.UnknownUserError); missing {
		cmd := exec.Command("useradd", "--system", "--user-group", "--no-create-home", "--home-dir", StateDir(), "--shell", "/usr/sbin/nologin", AcmeUser)
		if out, e := cmd.CombinedOutput(); e != nil {
			return nil, fmt.Errorf("创建 %s 失败：%w %s", AcmeUser, e, out)
		}
		u, err = user.Lookup(AcmeUser)
	}
	if err != nil {
		return nil, err
	}
	uid, e := strconv.Atoi(u.Uid)
	gid, g := strconv.Atoi(u.Gid)
	if e != nil || g != nil || uid <= 0 || gid <= 0 || u.HomeDir != StateDir() {
		return nil, fmt.Errorf("系统账户 %s 与预期不符", AcmeUser)
	}
	if err = os.Chmod(AcmeHome, 0755); err != nil {
		return nil, err
	}
	return &storage.FileOwner{UID: uid, GID: gid}, os.Chown(dir, uid, gid)
}

func prepareWebroot(root string) error {
	owner, err := prepareWorker()
	if err != nil {
		return err
	}
	return prepareChallengeDir(root, owner)
}

func prepareChallengeDir(root string, owner *storage.FileOwner) error {
	if root != AcmeWebroot {
		return fmt.Errorf("仅允许使用托管的 HTTP-01 目录")
	}
	for _, dir := range []string{root, filepath.Join(root, ".well-known"), filepath.Join(root, ".well-known", "acme-challenge")} {
		if e := os.Mkdir(dir, 0755); e != nil && !os.IsExist(e) {
			return e
		}
		info, e := os.Lstat(dir)
		if e != nil || !info.IsDir() {
			return fmt.Errorf("验证目录异常：%s", dir)
		}
		if owner != nil {
			if dir == filepath.Join(root, ".well-known", "acme-challenge") {
				if e = os.Chown(dir, owner.UID, owner.GID); e != nil {
					return e
				}
			} else if info.Sys().(*syscall.Stat_t).Uid != 0 || (os.Geteuid() == 0 && info.Mode().Perm()&0022 != 0) {
				return fmt.Errorf("验证目录不受管理员控制：%s", dir)
			}
			if e = os.Chmod(dir, 0755); e != nil {
				return e
			}
		}
	}
	return nil
}

func RunAcme(env []string, args ...string) error {
	return runAcmeAt(StateDir(), env, args...)
}

func runAcmeAt(dir string, env []string, args ...string) error {
	bin, err := AcmeBinary()
	if err != nil {
		return err
	}
	owner, err := prepareWorkerAt(dir)
	if err != nil {
		return err
	}
	base := []string{"--home", AcmeHome, "--config-home", dir}
	if dir != StateDir() {
		base = append(base, "--cert-home", dir)
		if len(args) == 0 || args[0] != "--issue" {
			base = append(base, "--server", CertificateProbeURL)
		}
	}
	cmd := exec.Command(bin, append(base, args...)...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	if dir != StateDir() {
		cmd.Env = []string{"HOME=" + dir, "PATH=" + os.Getenv("PATH")}
	}
	if owner != nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(owner.UID), Gid: uint32(owner.GID), Groups: []uint32{}}}
		cmd.Env = []string{"HOME=" + dir, "USER=" + AcmeUser, "LOGNAME=" + AcmeUser, "PATH=/usr/local/bin:/usr/bin:/bin"}
	}
	cmd.Env = append(cmd.Env, env...)
	// DNS plugins run inside --issue and --cron. Never pass proxy credentials
	// to the local --install-cert step or through command line arguments.
	route := UpdateProxy{Direct: true}
	if len(args) > 0 && (args[0] == "--issue" || args[0] == "--cron" || args[0] == "--renew") {
		address, err := CertificateProxy()
		if err != nil {
			return fmt.Errorf("读取证书代理失败：%w", err)
		}
		if address != "" {
			route = UpdateProxy{URL: address}
		}
	}
	cmd.Env = route.acmeUpdateEnv(cmd.Env)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func stagePath(name, suffix string) string {
	return filepath.Join(StateDir(), "deploy-"+SafeName(name)+suffix)
}

// Read untrusted worker output once, through a non-following descriptor.
func readWorkerFile(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, fmt.Errorf("拒绝非普通文件或硬链接 %s", path)
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if len(data) > limit {
		return nil, fmt.Errorf("文件过大 %s", path)
	}
	return data, err
}

func StagedPair(name string) ([]byte, []byte, error) {
	return readPair(stagePath(name, ".cer"), stagePath(name, ".key"))
}

func readPair(certPath, keyPath string) ([]byte, []byte, error) {
	cert, err := readWorkerFile(certPath)
	if err != nil {
		return nil, nil, err
	}
	key, err := readWorkerFile(keyPath)
	if err != nil {
		return nil, nil, err
	}
	// Publish only parsed PEM objects, never additional worker-supplied text.
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return nil, nil, err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	if now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		return nil, nil, fmt.Errorf("待部署证书不在有效期内")
	}
	var chain []byte
	for _, der := range pair.Certificate {
		if _, err = x509.ParseCertificate(der); err != nil {
			return nil, nil, err
		}
		chain = append(chain, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	}
	der, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		return nil, nil, err
	}
	return chain, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}
