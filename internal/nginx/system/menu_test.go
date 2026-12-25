package system

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/ui"
)

func scripted(t *testing.T, answers string) *ui.UI {
	t.Helper()
	path := filepath.Join(t.TempDir(), "answers")
	if err := os.WriteFile(path, []byte(answers), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	prev := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = prev }()
	return ui.New()
}
func TestSystemMenuRendersCategoriesAndKeepsOptionOrder(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	c := console{manager: fixture(t), v: scripted(t, "6\n")}
	output, err := os.CreateTemp(t.TempDir(), "nginx-menu-output")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	previous := os.Stdout
	os.Stdout = output
	index, err := c.chooseSystemMenu(true)
	os.Stdout = previous
	if err != nil {
		t.Fatal(err)
	}
	if index != 5 {
		t.Fatalf("option 6 mapped to index %d", index)
	}
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"站点与服务\n\n  1   站点与转发",
		"管理 HTTP 站点和 stream 转发",
		"2   服务管理",
		"启动、停止、重载与开机自启",
		"配置与维护\n\n  3   全局配置",
		"主配置、常用指令和外部配置",
		"4   检查配置",
		"检查配置并重新加载 Nginx",
		"5   查看日志",
		"查看站点和 Nginx 服务日志",
		"6   备份与恢复",
		"备份与恢复主配置及托管文件",
		"快捷操作\n\n  u   更新",
		"安装或更新系统 Nginx 与 stream 模块",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("menu missing %q in:\n%s", want, text)
		}
	}
	for _, removed := range []string{"网络转发", "TCP / UDP 转发", "容器内 Nginx"} {
		if strings.Contains(text, removed) {
			t.Fatalf("system menu should not contain %q:\n%s", removed, text)
		}
	}
	if got := systemMenuGroups(true)[0].items[0]; got != "站点与转发" {
		t.Fatalf("installed option 1 = %q, want 站点与转发", got)
	}
	missing := systemMenuGroups(false)
	if len(missing) != 1 || len(missing[0].items) != 1 || missing[0].items[0] != "安装" {
		t.Fatalf("uninstalled system menu = %+v", missing)
	}
}

func TestSiteMenuIncludesStreamForwardAction(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	c := console{manager: fixture(t), v: scripted(t, "q\n")}
	output, err := os.CreateTemp(t.TempDir(), "nginx-site-menu")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	previous := os.Stdout
	os.Stdout = output
	err = c.sites()
	os.Stdout = previous
	if !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("sites() error = %v", err)
	}
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"站点与转发", "f   添加 stream 转发", "暂无站点或 stream 转发"} {
		if !strings.Contains(text, want) {
			t.Fatalf("site menu missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "批量原文编辑") {
		t.Fatalf("site menu should not keep batch raw editing:\n%s", text)
	}
}

func TestGlobalMenuRendersCategoriesAndMapsOptions(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	c := console{manager: fixture(t), v: scripted(t, "7\n")}
	output, err := os.CreateTemp(t.TempDir(), "nginx-global-menu")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	previous := os.Stdout
	os.Stdout = output
	index, err := c.pickGroups(globalMenuGroups())
	os.Stdout = previous
	if err != nil {
		t.Fatal(err)
	}
	if index != 6 {
		t.Fatalf("option 7 mapped to index %d", index)
	}
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"配置查看\n\n  1   查看主配置",
		"查看 nginx.conf 原文",
		"2   查看完整配置 nginx -T",
		"查看最终生效配置",
		"配置修改\n\n  3   手动编辑 nginx.conf",
		"用编辑器直接修改主配置",
		"4   修改常用全局指令",
		"worker_processes / worker_connections 等常用指令",
		"5   管理已有站点配置",
		"查看、编辑或导入外部配置",
		"6   重新接入托管目录",
		"将 http / stream 托管入口写回主配置",
		"配置恢复\n\n  7   恢复主配置",
		"从历史备份恢复 nginx.conf",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("global menu missing %q in:\n%s", want, text)
		}
	}
}

func TestServiceMenuRendersCategoriesAndMapsOptions(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	c := console{manager: fixture(t), v: scripted(t, "7\n")}
	output, err := os.CreateTemp(t.TempDir(), "nginx-service-menu")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	previous := os.Stdout
	os.Stdout = output
	index, err := c.pickGroups(serviceMenuGroups())
	os.Stdout = previous
	if err != nil {
		t.Fatal(err)
	}
	if index != 6 {
		t.Fatalf("option 7 mapped to index %d", index)
	}
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"服务控制\n\n  1   查看状态",
		"查看 systemctl 服务状态",
		"2   启动",
		"3   停止",
		"4   重启",
		"5   重载",
		"重新加载 Nginx 配置",
		"开机自启\n\n  6   开启自启",
		"设置开机自动启动",
		"7   关闭自启",
		"取消开机自动启动",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("service menu missing %q in:\n%s", want, text)
		}
	}
}

func TestSystemFieldsShowsNotInstalledPanel(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	m := fixture(t)
	fields := systemFields(m, false)
	if len(fields) != 2 || fields[0].Label != "状态" || fields[0].Value != "未安装" || fields[1].Label != "主配置" || fields[1].Value != m.main {
		t.Fatalf("unexpected fields: %+v", fields)
	}
}

func TestCreateProxyForm(t *testing.T) {
	for _, answer := range []string{"n", "y", "q"} {
		m := fixture(t)
		c := console{manager: m, v: scripted(t, "example.org\n3000\n\n\n\n\n"+answer+"\n")}
		err := c.configure(file{}, site{Kind: "proxy"})
		if answer == "y" {
			if err != nil {
				t.Fatal(err)
			}
			files, e := m.list()
			if e != nil || len(files) != 1 || !strings.Contains(files[0].Text, "proxy_pass http://127.0.0.1:3000;") {
				t.Fatal(files, e)
			}
		} else {
			if !errors.Is(err, ui.ErrReturnToMenu) && !errors.Is(err, ui.ErrCancelAction) {
				t.Fatal(err)
			}
			if _, e := os.Stat(m.dir("http")); !os.IsNotExist(e) {
				t.Fatal("cancel created directory")
			}
		}
	}
}
func TestWildcardAcme(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("ARGS", bin+"/args")
	if e := os.WriteFile(bin+"/acme.sh", []byte(`#!/bin/sh
printf '%s\n' "$@" >> "$ARGS"
if [ "$3" = "--issue" ]; then
 [ "$CF_Token" = 'fake-secret' ] && [ "$CF_Zone_ID" = '0123456789abcdef0123456789abcdef' ] || exit 1
 exit 2
fi
[ -z "$CF_Token" ] && [ "$3" = "--install-cert" ] || exit 1
printf broken > "${10}"
`), 0700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("CF_Token", "")
	c := console{manager: fixture(t), v: scripted(t, "2\n0123456789abcdef0123456789abcdef\nfake-secret\nadmin@example.org\ny\n\n\n\n\ny\nn\n")}
	s := example()
	s.Name = "*.example.org"
	dir := c.certDir(s.Name)
	if e := c.issue(file{}, s); e == nil || !strings.Contains(e.Error(), "部署失败") {
		t.Fatal(e)
	}
	if _, err := os.Stat(dir + "/privkey.pem"); !os.IsNotExist(err) {
		t.Fatal("未清除错误私钥", err)
	}
	b, e := os.ReadFile(bin + "/args")
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(string(b), "fake-secret") {
		t.Fatal("token in command arguments")
	}
	for _, arg := range []string{"--issue\n--server\nletsencrypt\n", "-d\n*.example.org\n", "-d\nexample.org\n", "--dns\ndns_cf\n", "--install-cert\n-d\n*.example.org\n--ecc\n", "--fullchain-file\n" + c.certDir(s.Name) + "/fullchain.pem\n", "--reloadcmd\n" + c.hookCommand(s.Name) + "\n"} {
		if !strings.Contains(string(b), arg) {
			t.Fatal(string(b))
		}
	}
	if c.certDir(s.Name) == c.certDir("wildcard.example.org") {
		t.Fatal("wildcard path collision")
	}
}

func TestRealAcmeInstall(t *testing.T) {
	bin := os.Getenv("SNAIL_TEST_ACME")
	if bin == "" {
		t.Skip("set SNAIL_TEST_ACME to run the offline acme.sh deployment test")
	}
	m := fixture(t)
	mock := t.TempDir()
	if err := os.Symlink(bin, mock+"/acme.sh"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"nginx", "systemctl"} {
		if err := os.WriteFile(mock+"/"+name, []byte("#!/bin/sh\necho \"$@\" >> \"$HOOKS\"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOOKS", mock+"/hooks")
	t.Setenv("PATH", mock+":"+os.Getenv("PATH"))
	s := example()
	dir := ssl.AcmeHome + "/" + s.Name + "_ecc"
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("openssl", "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1", "-nodes", "-subj", "/CN="+s.Name, "-addext", "subjectAltName=DNS:"+s.Name, "-days", "1", "-keyout", dir+"/"+s.Name+".key", "-out", dir+"/fullchain.cer").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	shared := t.TempDir()
	if err := os.Chmod(shared, 0755); err != nil {
		t.Fatal(err)
	}
	s.Cert = shared + "/tls.crt"
	s.Key = shared + "/private/tls.key"
	c := console{manager: m, v: scripted(t, "3\n"+s.Cert+"\n"+s.Key+"\n\n\ny\nn\n")}
	if err := c.issue(file{}, example()); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatal(err)
	}
	if st, err := os.Stat(shared); err != nil || st.Mode().Perm() != 0755 {
		t.Fatal("existing directory permissions changed")
	}
	if err := validatePair(s.Name, deployment{s.Cert, s.Key}); err != nil {
		t.Fatal(err)
	}
	prev, err := m.deploymentFor(s.Name)
	if err != nil || prev.Cert != s.Cert || prev.Key != s.Key {
		t.Fatal(prev, err)
	}
	conf, err := os.ReadFile(dir + "/" + s.Name + ".conf")
	if err != nil || !strings.Contains(string(conf), "Le_RealKeyPath='"+s.Key+"'") || !strings.Contains(string(conf), "Le_RealFullChainPath='"+s.Cert+"'") {
		t.Fatal("acme.sh did not persist renewal paths", err)
	}
	// Saving actions for an existing deployment binds its callback without
	// restarting services. Later deployments must reuse the saved list.
	if err = os.Remove(m.actionPath(s.Name)); err != nil {
		t.Fatal(err)
	}
	c.v = scripted(t, "d\n1\na\n7\necho updated >> \"$HOOKS\"\ns\ny\n")
	if err = c.editActions(s.Name); err != nil {
		t.Fatal(err)
	}
	if err = m.deploy(s); err != nil {
		t.Fatal(err)
	}
	info, err := exec.Command(bin, "--home", ssl.AcmeHome, "--info", "-d", s.Name, "--ecc").Output()
	if err != nil || !strings.Contains(string(info), "Le_ReloadCmd="+m.hookCommand(s.Name)) {
		t.Fatal("acme.sh did not persist reload command", err, string(info))
	}
	orig, err := os.ReadFile(s.Key)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(dir+"/"+s.Name+".key", []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = m.deploy(s); err == nil {
		t.Fatal("invalid key accepted")
	}
	if got, e := os.ReadFile(s.Key); e != nil || string(got) != string(orig) {
		t.Fatal("prior key not restored", e)
	}
	hooks, err := os.ReadFile(mock + "/hooks")
	if err != nil || string(hooks) != "-t\nis-active --quiet nginx\nreload nginx\nupdated\n" {
		t.Fatal(err, string(hooks))
	}
}

func TestAutoRenewalAfterIssue(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if err := os.WriteFile(bin+"/acme.sh", []byte("#!/bin/sh\nexit \"$ISSUE_STATUS\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	m := fixture(t)
	issue := func(status string) {
		t.Helper()
		t.Setenv("ISSUE_STATUS", status)
		c := console{manager: m, v: scripted(t, "2\n0123456789abcdef0123456789abcdef\nfake-token\nadmin@example.org\ny\nq\n")}
		err := c.issue(file{}, example())
		if status == "1" {
			if err == nil || !strings.Contains(err.Error(), "签发失败") {
				t.Fatal(err)
			}
		} else if !errors.Is(err, ui.ErrReturnToMenu) && !errors.Is(err, ui.ErrCancelAction) {
			t.Fatal(err)
		}
	}
	readJob := func() string {
		t.Helper()
		b, err := os.ReadFile(m.cronPath)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, status := range []string{"1", "2"} {
		issue(status)
		if _, err := os.Stat(m.cronPath); !os.IsNotExist(err) {
			t.Fatalf("unexpected renewal job after exit %s", status)
		}
	}
	issue("0")
	job := readJob()
	if !strings.Contains(job, "23 3 * * * root "+bin+"/acme.sh --cron --home "+ssl.AcmeHome+"\n") {
		t.Fatal(job)
	}
	c := console{manager: m, v: scripted(t, "y\ny\n")}
	if err := c.schedule(disableRenewal); err != nil {
		t.Fatal(err)
	}
	issue("0")
	if readJob() != disabledCron {
		t.Fatal("opt-out was lost")
	}
	if err := c.schedule(enableRenewal); err != nil {
		t.Fatal(err)
	}
	if readJob() != job {
		t.Fatal("manual enable failed")
	}
	for _, existing := range []string{job + "# custom\n", "# unrelated\n"} {
		if err := os.WriteFile(m.cronPath, []byte(existing), 0644); err != nil {
			t.Fatal(err)
		}
		issue("0")
		if readJob() != existing {
			t.Fatal("existing job overwritten")
		}
	}
}

func TestConfigureFormBackPreservesValues(t *testing.T) {
	m := fixture(t)
	c := console{manager: m, v: scripted(t, "example.org\n3000\n\n0\ny\n8080\n\n\ny\n")}
	if err := c.configure(file{}, site{Kind: "proxy"}); err != nil {
		t.Fatal(err)
	}
	files, err := m.list()
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	text := files[0].Text
	if !strings.Contains(text, "listen 8080;") || !strings.Contains(text, "proxy_set_header Upgrade $http_upgrade;") {
		t.Fatalf("back navigation lost values:\n%s", text)
	}
}

func TestSiteHistoryReturnsToSiteDetailThenList(t *testing.T) {
	m := fixture(t)
	s := example()
	s.Name = "example.org"
	text, err := s.render()
	if err != nil {
		t.Fatal(err)
	}
	batch, err := m.newConfig("http", "example.org", text)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.apply(batch); err != nil {
		t.Fatal(err)
	}
	v := scripted(t, "1\n4\nq\n0\nq\nparent-next\n")
	c := console{manager: m, v: v}
	if err := c.sites(); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("sites did not return to parent: %v", err)
	}
	if next, err := v.Ask("parent"); err != nil || next != "parent-next" {
		t.Fatalf("navigation consumed wrong input: %q, %v", next, err)
	}
}

func TestExistingConfigDetailReturnsToList(t *testing.T) {
	m := fixture(t)
	v := scripted(t, "i\n1\n"+m.main+"\nq\nq\nq\nparent-next\n")
	c := console{manager: m, v: v}
	if err := c.sites(); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("sites did not return to parent: %v", err)
	}
	if next, err := v.Ask("parent"); err != nil || next != "parent-next" {
		t.Fatalf("navigation consumed wrong input: %q, %v", next, err)
	}
}

func TestGlobalNestedMenuReturnsToGlobal(t *testing.T) {
	m := fixture(t)
	v := scripted(t, "4\nq\nq\nparent-next\n")
	c := console{manager: m, v: v}
	if err := c.global(); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("global did not return to parent: %v", err)
	}
	if next, err := v.Ask("parent"); err != nil || next != "parent-next" {
		t.Fatalf("navigation consumed wrong input: %q, %v", next, err)
	}
}

func TestGlobalViewConfigUsesDedicatedPage(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := fixture(t)
	v := scripted(t, "1\n\nq\n")
	c := console{manager: m, v: v}
	output, err := os.CreateTemp(t.TempDir(), "nginx-global-view")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	previous := os.Stdout
	os.Stdout = output
	err = c.global()
	os.Stdout = previous
	if !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("global error = %v", err)
	}
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	title := strings.Index(text, "全局配置  ›  查看主配置")
	content := strings.Index(text, "events {}\nhttp {\n}")
	if title < 0 || content < 0 || title > content {
		t.Fatalf("main config should open on its own page:\n%s", text)
	}
}

func TestCertificateActionDomainListReturnsToItsOwnMenu(t *testing.T) {
	m := fixture(t)
	if err := os.MkdirAll(ssl.Dir("example.org"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ssl.Dir("example.org"), "deployment.json"), []byte(`{"Cert":"/tmp/c","Key":"/tmp/k"}`), 0600); err != nil {
		t.Fatal(err)
	}
	v := scripted(t, "1\nq\nq\nparent-next\n")
	c := console{manager: m, v: v, absolute: true, path: []string{"Nginx", "SSL 证书管理"}}
	if err := c.actionMenu(nil); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("action menu error = %v", err)
	}
	if next, err := v.Ask("parent"); err != nil || next != "parent-next" {
		t.Fatalf("navigation consumed wrong input: %q, %v", next, err)
	}
}

func TestIncludeWarningsAreIndependent(t *testing.T) {
	m := fixture(t)
	check := func(main string, want ...string) {
		t.Helper()
		got := m.includeWarnings(main)
		if len(got) != len(want) {
			t.Fatalf("warnings = %+v, want %v", got, want)
		}
		for i, group := range want {
			if !strings.Contains(got[i].Detail, m.dir(group)) || !strings.Contains(strings.ToLower(got[i].Label), group) {
				t.Fatalf("warning = %+v, want %s", got[i], group)
			}
		}
	}
	check("")
	for _, group := range []string{"http", "stream"} {
		if err := os.MkdirAll(m.dir(group), 0700); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{"disabled.conf.off", "notes.txt"} {
			if err := os.WriteFile(filepath.Join(m.dir(group), file), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	check("")
	if err := os.WriteFile(filepath.Join(m.dir("http"), "site.conf"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	check("", "http")
	check(m.block("http"))
	if err := os.WriteFile(filepath.Join(m.dir("stream"), "proxy.conf"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	check("", "http", "stream")
	check(m.block("http"), "stream")
	check(m.block("stream"), "http")
	check(m.block("stream") + m.block("http"))
}

func TestSaveInterruptAllowsRollback(t *testing.T) {
	c := console{manager: fixture(t), v: scripted(t, "y\n")}
	before, err := read(c.main)
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("check failed")
	c.check = func() error {
		if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(2 * time.Second)
		for !c.v.InputEnded() && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		return failure
	}
	if err := c.save([]change{before.set("invalid;")}); !errors.Is(err, failure) || !c.v.InputEnded() {
		t.Fatalf("save = %v, ended = %v", err, c.v.InputEnded())
	}
	if after, err := read(c.main); err != nil || after.Text != before.Text {
		t.Fatalf("rollback = %q, %v", after.Text, err)
	}
}
