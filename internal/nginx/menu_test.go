package nginx

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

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
	c := console{fixture(t), scripted(t, "11\n")}
	output, err := os.CreateTemp(t.TempDir(), "nginx-menu-output")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	previous := os.Stdout
	os.Stdout = output
	index, err := c.pickGroups(systemMenuGroups(true))
	os.Stdout = previous
	if err != nil {
		t.Fatal(err)
	}
	if index != 10 {
		t.Fatalf("option 11 mapped to index %d", index)
	}
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"安装与服务\n\n  1   更新\n  2   服务管理",
		"站点与证书\n\n  3   站点管理\n  4   添加反向代理\n  5   添加静态网站\n  6   SSL 证书管理",
		"配置与维护\n\n  7   全局配置\n  8   检查配置\n  9   查看日志\n  10  备份与恢复",
		"网络转发\n\n  11  TCP / UDP 转发",
		"卸载\n\n  12  卸载 System Nginx",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("menu missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "容器内 Nginx") {
		t.Fatalf("system menu should not mix container actions:\n%s", text)
	}
	if got := systemMenuGroups(true)[0].items[0]; got != "更新" {
		t.Fatalf("installed option 1 = %q, want 更新", got)
	}
	missing := systemMenuGroups(false)
	if len(missing) != 1 || len(missing[0].items) != 1 || missing[0].items[0] != "安装" {
		t.Fatalf("uninstalled system menu = %+v", missing)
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

func TestContainerNginxDetectedInInfoPanel(t *testing.T) {
	bin := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' 'abc|web|nginx:1.27|nginx -g daemon off;' 'def|app|myapp|node server.js'\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	containers := nginxContainers()
	if len(containers) != 1 || containers[0].engine != "docker" || containers[0].name != "web" || containers[0].image != "nginx:1.27" {
		t.Fatalf("unexpected containers: %+v", containers)
	}
	fields := modeFields(false, containers)
	if len(fields) != 2 || fields[0].Label != "System Nginx" || fields[0].Value != "未安装" || fields[1].Label != "Container Nginx" || fields[1].Value != "运行中" || !strings.Contains(fields[1].Detail, "Docker · web · nginx:1.27") {
		t.Fatalf("unexpected mode panel: %+v", fields)
	}
}

func TestInstallNginxContainerRunsPullAndRun(t *testing.T) {
	bin := t.TempDir()
	trace := filepath.Join(t.TempDir(), "trace")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$TRACE\"\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("TRACE", trace)
	root := filepath.Join(t.TempDir(), "nginx")
	previousRoot := containerDataRoot
	containerDataRoot = root
	t.Cleanup(func() { containerDataRoot = previousRoot })
	c := console{v: scripted(t, "\n\n\n\ny\n")}
	if err := c.installContainer(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"compose pull\n", "compose up -d\n"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("trace missing %q: %q", want, string(data))
		}
	}
	composeBytes, err := os.ReadFile(filepath.Join(root, "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	compose := string(composeBytes)
	for _, want := range []string{
		"image: nginx:latest",
		"container_name: nginx",
		"ports:\n      - \"80:80\"\n      - \"443:443\"",
		"./conf.d:/etc/nginx/conf.d",
		"./html:/usr/share/nginx/html",
		"./certs:/etc/nginx/certs",
	} {
		if !strings.Contains(compose, want) {
			t.Fatalf("compose file missing %q:\n%s", want, compose)
		}
	}
	for _, file := range []string{filepath.Join(root, "conf.d", "default.conf"), filepath.Join(root, "html", "index.html")} {
		if _, err := os.Stat(file); err != nil {
			t.Fatalf("missing initialized file %s: %v", file, err)
		}
	}
}

func TestContainerMenuRendersCategories(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	c := console{v: scripted(t, "q\n")}
	output, err := os.CreateTemp(t.TempDir(), "nginx-container-menu-output")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	previous := os.Stdout
	os.Stdout = output
	_, err = c.pickGroups(containerMenuGroups())
	os.Stdout = previous
	if !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("pickGroups error = %v", err)
	}
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"配置与检查\n\n  1   查看完整配置\n  2   测试配置\n  3   测试并重载\n  4   SSL 证书管理",
		"日志与信息\n\n  5   查看容器日志\n  6   查看配置挂载路径",
		"容器操作\n\n  7   重启容器\n  8   切换容器\n  9   卸载容器",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("container menu missing %q in:\n%s", want, text)
		}
	}
}

func TestContainerSiteRenderAndDecode(t *testing.T) {
	for _, site := range []containerSite{
		{Domain: "app.example.org"},
		{Domain: "app.example.org", Target: "3000"},
	} {
		text, err := site.render()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text, "listen 443 ssl;") || !strings.Contains(text, "ssl_certificate /etc/nginx/certs/app.example.org/fullchain.pem;") {
			t.Fatalf("unexpected HTTPS config:\n%s", text)
		}
		if site.Target == "" && !strings.Contains(text, "root /usr/share/nginx/html;") {
			t.Fatalf("static config missing root:\n%s", text)
		}
		if site.Target != "" && !strings.Contains(text, "proxy_pass http://127.0.0.1:3000;") {
			t.Fatalf("proxy config missing target:\n%s", text)
		}
		decoded, ok := decodeContainerSite(text)
		if !ok || decoded != site {
			t.Fatalf("decode = %+v, %t", decoded, ok)
		}
	}
}

func TestCreateProxyForm(t *testing.T) {
	for _, answer := range []string{"n", "y", "q"} {
		m := fixture(t)
		c := console{m, scripted(t, "example.org\n3000\n\n\n\n\n"+answer+"\n")}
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
			if !errors.Is(err, ui.ErrReturnToMenu) {
				t.Fatal(err)
			}
			if _, e := os.Stat(m.dir("http")); !os.IsNotExist(e) {
				t.Fatal("cancel created directory")
			}
		}
	}
}
func TestContainerPort(t *testing.T) {
	bin := t.TempDir()
	for _, engine := range []string{"docker", "podman"} {
		if e := os.WriteFile(filepath.Join(bin, engine), []byte(`#!/bin/sh
case "$1" in
ps) echo 'abc123 myapp image' ;;
port) echo '80/udp -> 0.0.0.0:3000'
      echo '80/tcp -> 0.0.0.0:4000'
      echo '80/tcp -> [::]:4000' ;;
*) exit 1 ;;
esac
`), 0700); e != nil {
			t.Fatal(e)
		}
	}
	t.Setenv("PATH", bin)
	for choice, want := range map[string]string{"1": "127.0.0.1:4000", "2": "[::1]:4000"} {
		c := console{fixture(t), scripted(t, choice+"\n1\n"+choice+"\n")}
		if got, e := c.published(); e != nil || got != want {
			t.Fatal(got, e)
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
	c := console{fixture(t), scripted(t, "2\n0123456789abcdef0123456789abcdef\nfake-secret\nadmin@example.org\ny\n\n\n\n\ny\nn\n")}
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
	dir := m.dir("acme") + "/" + s.Name + "_ecc"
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
	c := console{m, scripted(t, "3\n"+s.Cert+"\n"+s.Key+"\n\n\ny\nn\n")}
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
	info, err := exec.Command(bin, "--home", m.dir("acme"), "--info", "-d", s.Name, "--ecc").Output()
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
		c := console{m, scripted(t, "2\n0123456789abcdef0123456789abcdef\nfake-token\nadmin@example.org\ny\nq\n")}
		err := c.issue(file{}, example())
		if status == "1" {
			if err == nil || !strings.Contains(err.Error(), "签发失败") {
				t.Fatal(err)
			}
		} else if !errors.Is(err, ui.ErrReturnToMenu) {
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
	if !strings.Contains(job, "23 3 * * * root "+bin+"/acme.sh --cron --home "+m.dir("acme")+"\n") {
		t.Fatal(job)
	}
	c := console{m, scripted(t, "y\ny\n")}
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
