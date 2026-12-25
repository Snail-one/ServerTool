package ssl

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/storage"
)

const (
	cronMarker   = "# ServerTool nginx acme.sh\n"
	disabledCron = cronMarker + "# disabled\n"
)

func AcmeBinary() (string, error) {
	bin, err := exec.LookPath("acme.sh")
	if err != nil {
		bin, err = exec.LookPath("/root/.acme.sh/acme.sh")
	}
	if err != nil {
		return "", fmt.Errorf("请先安装 acme.sh（系统软件源或 /root/.acme.sh/acme.sh）")
	}
	return filepath.EvalSymlinks(bin)
}

func RunAcme(env []string, args ...string) error {
	bin, err := AcmeBinary()
	if err != nil {
		return err
	}
	if err := storage.EnsurePrivateDir(AcmeHome); err != nil {
		return err
	}
	cmd := exec.Command(bin, append([]string{"--home", AcmeHome}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func reloadHookPath() string {
	return filepath.Join(Root, ".reload-hook.sh")
}

func writeReloadHook() (string, error) {
	if err := storage.EnsurePrivateDir(Root); err != nil {
		return "", err
	}
	hook := reloadHookPath()
	script := `#!/bin/sh
if command -v nginx >/dev/null 2>&1; then
  if nginx -t >/dev/null 2>&1; then
    systemctl reload nginx >/dev/null 2>&1 || true
  fi
fi
for engine in docker podman; do
  command -v "$engine" >/dev/null 2>&1 || continue
  "$engine" ps --format '{{.ID}}|{{.Image}}|{{.Names}}' 2>/dev/null | while IFS='|' read -r id image name; do
    case "$image $name" in
      *nginx*|*Nginx*)
        "$engine" exec "$id" nginx -t >/dev/null 2>&1 && "$engine" exec "$id" nginx -s reload >/dev/null 2>&1 || true
        ;;
    esac
  done
done
exit 0
`
	if err := storage.AtomicWriteFile(hook, []byte(script), storage.AtomicWriteOptions{Mode: 0755, ForceMode: true}); err != nil {
		return "", err
	}
	return hook, nil
}

func Issue(domainName, method, zone, token, email string) error {
	domainName = strings.ToLower(strings.TrimSpace(domainName))
	if !common.Domain(strings.TrimPrefix(domainName, "*.")) {
		return fmt.Errorf("域名无效")
	}
	base := strings.TrimPrefix(domainName, "*.")
	args := []string{"--issue", "--server", "letsencrypt", "--keylength", "ec-256", "-d", domainName}
	var env []string
	switch method {
	case "http":
		if domainName != base {
			return fmt.Errorf("HTTP 验证不支持泛域名")
		}
		if err := os.MkdirAll(AcmeWebroot, 0755); err != nil {
			return err
		}
		args = append(args, "--webroot", AcmeWebroot)
	case "dns":
		if zone == "" || token == "" {
			return fmt.Errorf("Cloudflare 验证需要 Zone ID 和 API Token")
		}
		env = []string{"CF_Token=" + token, "CF_Zone_ID=" + zone}
		args = append(args, "--dns", "dns_cf")
		if domainName != base {
			args = append(args, "-d", base)
		}
	default:
		return fmt.Errorf("不支持的验证方式")
	}
	args = append(args, "--accountemail", email)
	if err := RunAcme(env, args...); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 2 {
			return fmt.Errorf("acme.sh 签发失败：%w", err)
		}
		fmt.Println("acme.sh 跳过重复签发，将使用已有证书")
	}
	hook, err := writeReloadHook()
	if err != nil {
		return err
	}
	actionHook := filepath.Join(Dir(domainName), "after-install.sh")
	if info, statErr := os.Lstat(actionHook); statErr == nil && info.Mode().IsRegular() {
		hook = actionHook
	}
	dir := Dir(domainName)
	if err := storage.EnsurePrivateDir(dir); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0755); err != nil {
		return err
	}
	if err := RunAcme(nil, "--install-cert", "-d", domainName, "--ecc",
		"--fullchain-file", CertPath(domainName), "--key-file", KeyPath(domainName),
		"--reloadcmd", "/bin/sh "+hook); err != nil {
		return fmt.Errorf("证书安装失败：%w", err)
	}
	_ = os.Chmod(CertPath(domainName), 0644)
	if err := os.Chmod(KeyPath(domainName), 0600); err != nil {
		return err
	}
	certData, _, err := storage.ReadRegularFile(CertPath(domainName))
	if err != nil {
		return err
	}
	keyData, _, err := storage.ReadRegularFile(KeyPath(domainName))
	if err != nil {
		return err
	}
	if err := common.ValidateCertData(domainName, certData, keyData); err != nil {
		return fmt.Errorf("已签发证书校验失败：%w", err)
	}
	if err := WriteMeta(Certificate{Domain: domainName, Source: "acme", Cert: CertPath(domainName), Key: KeyPath(domainName)}); err != nil {
		return err
	}
	if err := EnableRenewal(); err != nil {
		fmt.Printf("证书已签发，但自动续签配置失败：%v，请在 SSL 证书管理菜单中启用自动续签。\n", err)
	}
	return nil
}

func RenewalStatus() (enabled bool, exists bool, err error) {
	data, present, err := storage.ReadRegularFile(CronPath)
	if err != nil {
		return false, false, err
	}
	if !present {
		return false, false, nil
	}
	if string(data) == disabledCron {
		return false, true, nil
	}
	return strings.HasPrefix(string(data), cronMarker), true, nil
}

func EnableRenewal() error {
	bin, err := AcmeBinary()
	if err != nil {
		return err
	}
	if err := storage.EnsurePrivateDir(AcmeHome); err != nil {
		return err
	}
	job := cronMarker + "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n" +
		fmt.Sprintf("23 3 * * * root %s --cron --home %s\n", bin, AcmeHome)
	return storage.AtomicWriteFile(CronPath, []byte(job), storage.AtomicWriteOptions{Mode: 0644, ForceMode: true})
}

func DisableRenewal() error {
	return storage.AtomicWriteFile(CronPath, []byte(disabledCron), storage.AtomicWriteOptions{Mode: 0644, ForceMode: true})
}
