package nginx

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"snail_tool/internal/storage"
	"snail_tool/internal/ui"
)

func expiry(path string) string {
	b, e := os.ReadFile(path)
	if e != nil {
		return e.Error()
	}
	p, _ := pem.Decode(b)
	if p == nil {
		return "PEM 无效"
	}
	cert, e := x509.ParseCertificate(p.Bytes)
	if e != nil {
		return e.Error()
	}
	days := int(time.Until(cert.NotAfter).Hours() / 24)
	state := "正常"
	if days < 30 {
		state = "即将到期"
	}
	if time.Now().After(cert.NotAfter) {
		state = "已过期"
	}
	return fmt.Sprintf("%s  %s  剩余 %d 天", state, cert.NotAfter.Format("2006-01-02"), days)
}
func (c console) certificates() error {
	ui.StartPage("Nginx", "System Nginx", "SSL 证书管理")
	files, e := c.list()
	if e != nil {
		return e
	}
	var labels []string
	var sites []file
	for _, f := range files {
		s, ok := decode(f.Text)
		if !ok || s.stream() {
			continue
		}
		label := s.Name + "  HTTP"
		if s.Cert != "" {
			label = s.Name + "  " + expiry(s.Cert)
		}
		if strings.HasSuffix(f.Path, ".off") {
			label += "  停用"
		}
		fmt.Println(label)
		labels = append(labels, label)
		sites = append(sites, f)
	}
	i, e := c.pick([]string{"为站点申请 / 部署证书", "导入已有证书或关闭 HTTPS", "查看 acme.sh 证书列表", "续签到期证书", "检查自动续签", "启用自动续签", "移出续签列表 / 删除部署文件", "关闭自动续签", "证书部署 / 续签后执行动作"})
	if e != nil {
		return e
	}
	switch i {
	case 0, 1:
		ui.StartPage("Nginx", "System Nginx", "SSL 证书管理", "选择站点")
		j, e := c.pick(labels)
		if e != nil {
			return e
		}
		x := sites[j]
		s, _ := decode(x.Text)
		if i == 1 {
			return c.configure(x, s)
		}
		if strings.HasSuffix(x.Path, ".off") {
			return fmt.Errorf("请先启用站点")
		}
		return c.issue(x, s)
	case 2:
		return c.acme(nil, "--list")
	case 3:
		if e = c.confirm("使用 acme.sh 续签所有到期证书？"); e != nil {
			return e
		}
		return c.acme(nil, "--renew-all")
	case checkRenewal, enableRenewal, disableRenewal:
		return c.schedule(i)
	case 6:
		return c.removeCert(files)
	case 8:
		return c.actionMenu(sites)
	}
	return nil
}

const (
	autoRenewal    = -1
	checkRenewal   = 4
	enableRenewal  = 5
	disableRenewal = 7
)
const disabledCron = cronMarker + "# disabled\n"
const cronMarker = "# ServerTool nginx acme.sh\n"
const reloadHook = "nginx -t && ( ! systemctl is-active --quiet nginx || systemctl reload nginx )"

func (m manager) certDir(name string) string {
	return filepath.Join(m.dir("certs"), strings.ReplaceAll(name, "*.", "_wildcard."))
}

func acmeBinary() (string, error) {
	bin, err := exec.LookPath("acme.sh")
	if err != nil {
		bin, err = exec.LookPath("/root/.acme.sh/acme.sh")
	}
	if err != nil {
		return "", fmt.Errorf("请先安装 acme.sh（系统软件源或 /root/.acme.sh/acme.sh）")
	}
	return filepath.EvalSymlinks(bin)
}

// Keep account data and DNS credentials separate from other acme.sh installations.
func (m manager) acme(env []string, args ...string) error {
	bin, e := acmeBinary()
	if e != nil {
		return e
	}
	home := m.dir("acme")
	if e = storage.EnsurePrivateDir(home); e != nil {
		return e
	}
	cmd := exec.Command(bin, append([]string{"--home", home}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (c console) schedule(action int) error {
	data, exists, e := storage.ReadRegularFile(c.cronPath)
	if e != nil {
		return e
	}
	if exists && !strings.HasPrefix(string(data), cronMarker) {
		return fmt.Errorf("%s 已由其他程序管理", c.cronPath)
	}
	// A comment-only file records an explicit opt-out without scheduling a job.
	disabled := string(data) == disabledCron
	if disabled && action == autoRenewal {
		fmt.Println("自动续签已手动关闭，本次保持关闭")
		return nil
	}
	running := false
	for _, service := range []string{"cron", "crond"} {
		if _, err := output("systemctl", "is-active", "--quiet", service); err == nil {
			running = true
			break
		}
	}
	if action != autoRenewal {
		fmt.Printf("续签任务已启用：%t，检测到 cron 服务运行：%t\n", exists && !disabled, running)
		if exists && !disabled {
			fmt.Print(string(data))
		}
	}
	if action == checkRenewal {
		return nil
	}
	options := storage.AtomicWriteOptions{Mode: 0644, ForceMode: true}
	if action == disableRenewal {
		if disabled {
			return nil
		}
		if e = c.confirm("关闭每日自动续签，之后申请新证书也保持关闭？"); e != nil {
			return e
		}
		return storage.AtomicWriteFile(c.cronPath, []byte(disabledCron), options)
	}
	if action == autoRenewal && exists {
		if !running {
			fmt.Println("已存在续签任务，但未检测到 cron / crond 运行，请检查服务状态")
		}
		return nil
	}
	bin, e := acmeBinary()
	if e != nil {
		return e
	}
	if !pathOK(bin) || !pathOK(c.dir("acme")) {
		return fmt.Errorf("无法安全生成定时任务路径")
	}
	job := cronMarker + "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n" + fmt.Sprintf("23 3 * * * root %s --cron --home %s\n", bin, c.dir("acme"))
	if action == enableRenewal {
		fmt.Print(job)
		if e = c.confirm("将每日续签任务写入 " + c.cronPath + "？"); e != nil {
			return e
		}
	}
	if e = storage.EnsurePrivateDir(c.dir("acme")); e != nil {
		return e
	}
	if e = storage.AtomicWriteFile(c.cronPath, []byte(job), options); e != nil {
		return e
	}
	fmt.Println("已配置自动续签，每天 03:23 检查证书")
	if !running {
		fmt.Println("未检测到运行中的 cron / crond，请确认服务可用，否则任务不会执行")
	}
	return nil
}

func (c console) removeCert(files []file) error {
	f := form{v: c.v}
	name := f.ask("acme.sh 主域名（泛域名保留 *.）", "")
	if f.err != nil {
		return f.err
	}
	if !domain(strings.TrimPrefix(name, "*.")) {
		return fmt.Errorf("域名无效")
	}
	d, e := c.deploymentFor(name)
	if e != nil {
		return e
	}
	referenced := func(text string) bool { return strings.Contains(text, d.Cert) || strings.Contains(text, d.Key) }
	dump, e := output("nginx", "-T", "-c", c.main)
	if e != nil {
		return e
	}
	if referenced(dump) {
		return fmt.Errorf("仍被本机配置引用")
	}
	for _, x := range files {
		if referenced(x.Text) {
			return fmt.Errorf("仍被 %s 引用", x.Path)
		}
	}
	if e = c.confirm("停止 " + name + " 的自动续签，保留 acme.sh 内部记录和证书？"); e != nil {
		return e
	}
	if e = c.acme(nil, "--remove", "-d", name, "--ecc"); e != nil {
		return e
	}
	fmt.Printf("证书链 %s\n私钥   %s\n", d.Cert, d.Key)
	if e = c.confirm("确认其他服务未引用，同时删除以上两个文件？"); e != nil {
		return e
	}
	if e = validatePair(name, d); e != nil {
		return fmt.Errorf("无法确认部署文件，已保留：%w", e)
	}
	for _, path := range []string{d.Cert, d.Key, c.deploymentFile(name), c.actionPath(name)} {
		if _, ok, e := storage.ReadRegularFile(path); e != nil {
			return e
		} else if ok {
			if e = storage.RemoveRegularFile(path); e != nil {
				return e
			}
		}
	}
	return nil
}

func (c console) issue(x file, s site) error {
	ui.StartPage("Nginx", "System Nginx", "SSL 证书管理", "申请 / 部署证书")
	i, e := c.pick([]string{"HTTP 验证（公网 80 端口）", "Cloudflare DNS 验证（支持泛域名）", "仅部署已签发的 acme.sh ECC 证书"})
	if e != nil {
		return e
	}
	if _, e = acmeBinary(); e != nil {
		return e
	}
	f := form{v: c.v}
	if i != 2 {
		base := strings.TrimPrefix(s.Name, "*.")
		args := []string{"--issue", "--server", "letsencrypt", "--keylength", "ec-256", "-d", s.Name}
		var env []string
		if i == 0 {
			if s.Port != 80 || s.Name != base || !active() {
				return fmt.Errorf("HTTP 验证需要运行中的 80 端口非泛域名站点")
			}
			args = append(args, "--webroot", challengeRoot)
		} else {
			zone := f.ask("Cloudflare Zone ID", "")
			if f.err != nil {
				return f.err
			}
			if !regexp.MustCompile(`^[a-fA-F0-9]{32}$`).MatchString(zone) {
				return fmt.Errorf("Zone ID 应为 32 位十六进制字符")
			}
			token, err := c.v.AskSecret("Cloudflare API Token（acme.sh 将保存用于续签）：")
			if err != nil {
				return err
			}
			if ui.IsReturnChoice(token) {
				return ui.ErrReturnToMenu
			}
			if !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(token) {
				return fmt.Errorf("Token 格式无效")
			}
			env = []string{"CF_Token=" + token, "CF_Zone_ID=" + zone}
			args = append(args, "--dns", "dns_cf")
			if s.Name != base {
				args = append(args, "-d", base)
			}
		}
		email := f.ask("Let's Encrypt 账户邮箱", "")
		if f.err != nil {
			return f.err
		}
		if !regexp.MustCompile(`^[A-Za-z0-9._+-]+@[A-Za-z0-9.-]+$`).MatchString(email) {
			return fmt.Errorf("邮箱无效")
		}
		args = append(args, "--accountemail", email)
		if e = c.confirm("同意 Let's Encrypt 服务条款并为 " + s.Name + " 签发证书？首次成功后将自动配置每日续签（保留手动关闭设置）"); e != nil {
			return e
		}
		if i == 0 {
			if e = os.MkdirAll(challengeRoot, 0755); e != nil {
				return e
			}
		}
		if e = c.acme(env, args...); e != nil {
			var exit *exec.ExitError
			if !errors.As(e, &exit) || exit.ExitCode() != 2 {
				return fmt.Errorf("acme.sh 签发失败：%w", e)
			}
			fmt.Println("acme.sh 跳过重复签发，将使用已有证书")
		} else if err := c.schedule(autoRenewal); err != nil {
			fmt.Printf("证书已签发，但自动续签配置失败：%v。请在证书菜单检查并手动启用。\n", err)
		}
	}
	d, e := c.deploymentPrompt(s.Name)
	if e != nil {
		return e
	}
	s.Cert, s.Key = d.Cert, d.Key
	s.TLS = f.number("HTTPS 端口", 443)
	s.Redirect = f.yes("强制 HTTPS 跳转", true)
	if f.err != nil {
		return f.err
	}
	text, e := s.render()
	if e != nil {
		return e
	}
	fmt.Printf("证书链 %s\n私钥   %s\n", s.Cert, s.Key)
	actions, _, e := c.readActions(s.Name)
	if e != nil {
		return e
	}
	showActions(s.Name, actions)
	if e = c.confirm("部署到以上路径并覆盖同名文件，立即及以后续签时均以 root 执行以上动作？"); e != nil {
		return e
	}
	if e = c.deploy(s); e != nil {
		return e
	}
	fmt.Println("证书已部署，取消配置保存仍保留证书。可在证书菜单检查自动续签状态。")
	if x.Text == text {
		return nil
	}
	return c.save([]change{x.set(text)})
}

// acme.sh writes directly to the deployment paths. Keep the previous pair
// in memory only, separate from the configuration backup inventory.
func (m manager) deploy(s site) error { return m.installPair(s, false) }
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
	err = m.acme([]string{"SNAIL_ACME_BIND_ONLY=1"}, "--install-cert", "-d", s.Name, "--ecc", "--fullchain-file", s.Cert, "--key-file", s.Key, "--reloadcmd", m.hookCommand(s.Name))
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
