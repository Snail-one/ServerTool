package system

import (
	"errors"
	"os"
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
		"常用参数、主配置和托管目录",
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
	c := console{manager: fixture(t), v: scripted(t, "a\nq\nq\n")}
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
	for _, want := range []string{"站点与转发", "a   添加配置", "反向代理、静态网站、stream 转发与默认兜底", "暂无站点或 stream 转发", "1   反向代理", "2   静态网站", "3   stream 转发", "4   创建默认兜底配置"} {
		if !strings.Contains(text, want) {
			t.Fatalf("site menu missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "批量原文编辑") {
		t.Fatalf("site menu should not keep batch raw editing:\n%s", text)
	}
}

func TestStreamForwardBlockedWithoutModule(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	previous := streamModuleCheck
	streamModuleCheck = func() bool { return false }
	t.Cleanup(func() { streamModuleCheck = previous })
	c := console{manager: fixture(t), v: scripted(t, "a\n3\n\nq\n")}
	output, err := os.CreateTemp(t.TempDir(), "nginx-stream-missing")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	previousStdout := os.Stdout
	os.Stdout = output
	err = c.sites()
	os.Stdout = previousStdout
	if !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("sites() error = %v", err)
	}
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"未检测到 Nginx stream 模块", "libnginx-mod-stream / nginx-mod-stream"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing stream module warning %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "规则名称") {
		t.Fatalf("stream form opened without stream module:\n%s", text)
	}
}

func TestStreamModuleAvailability(t *testing.T) {
	moduleExists := func(string) bool { return false }
	if streamModuleAvailableFrom("configure arguments: --prefix=/usr --with-stream=dynamic --modules-path=/opt/nginx/modules", moduleExists) {
		t.Fatal("dynamic stream module accepted without module file")
	}
	if !streamModuleAvailableFrom("configure arguments: --prefix=/usr --with-stream", moduleExists) {
		t.Fatal("static stream module not detected")
	}
	var checked string
	if !streamModuleAvailableFrom("configure arguments: --with-stream=dynamic --modules-path=/opt/nginx/modules", func(path string) bool {
		checked = path
		return path == "/opt/nginx/modules/ngx_stream_module.so"
	}) {
		t.Fatal("dynamic stream module file not detected")
	}
	if checked != "/opt/nginx/modules/ngx_stream_module.so" {
		t.Fatalf("modules path not respected: %q", checked)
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
		"基础设置\n\n  1   性能与连接",
		"2   HTTP 设置", "3   安全设置",
		"配置文件\n\n  4   查看主配置",
		"5   查看完整配置", "nginx -T", "6   编辑主配置",
		"托管管理\n\n  7   托管目录管理", "8   公共配置管理",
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
		c := console{manager: m, v: scripted(t, "example.org\n3000\n\n\nn\n\n"+answer+"\n")}
		err := c.configure(file{}, site{Kind: "proxy"})
		if answer == "y" {
			if err != nil {
				t.Fatal(err)
			}
			files, e := m.list()
			files = m.siteFiles(files)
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
func TestProxyTargetContainerPickerReturn(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
case "$1" in
ps) echo 'abc123 myapp image' ;;
port) echo '80/tcp -> 0.0.0.0:4000' ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	for _, tc := range []struct {
		name    string
		answers string
		want    string
	}{
		{name: "return to target prompt", answers: "example.org\nd\n0\n3000\n\n\nn\n\ny\n", want: "proxy_pass http://127.0.0.1:3000;"},
		{name: "select container target", answers: "example.org\nd\n1\n1\n\n\nn\n\ny\n", want: "proxy_pass http://127.0.0.1:4000;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := fixture(t)
			c := console{manager: m, v: scripted(t, tc.answers)}
			if err := c.configure(file{}, site{Kind: "proxy"}); err != nil {
				t.Fatal(err)
			}
			files, err := m.list()
			files = m.siteFiles(files)
			if err != nil || len(files) != 1 || !strings.Contains(files[0].Text, tc.want) {
				t.Fatalf("saved site missing %q: %v %v", tc.want, files, err)
			}
		})
	}
}

func TestCreateProxyValidatesDomain(t *testing.T) {
	for _, name := range []string{"bad_domain", "example..com", "*example.com", "http://example.com"} {
		m := fixture(t)
		c := console{manager: m, v: scripted(t, name+"\n")}
		err := c.configure(file{}, site{Kind: "proxy"})
		if err == nil || !strings.Contains(err.Error(), "域名无效") {
			t.Fatalf("domain %q error = %v", name, err)
		}
	}
	m := fixture(t)
	if err := os.MkdirAll(m.dir("http"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.dir("http"), "www.example.com.conf"), []byte("server {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	c := console{manager: m, v: scripted(t, "www.example.com\n")}
	if err := c.configure(file{}, site{Kind: "proxy"}); err == nil || !strings.Contains(err.Error(), "站点配置已存在") {
		t.Fatalf("duplicate domain error = %v", err)
	}
}

func TestCreateProxyManualCertificateFallback(t *testing.T) {
	m := fixture(t)
	c := console{manager: m, v: scripted(t, "example.org\n3000\n\n\ny\n/manual/fullchain.pem\n/manual/privkey.pem\n\n\n\ny\n")}
	if err := c.configure(file{}, site{Kind: "proxy"}); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(filepath.Join(m.dir("http"), "example.org.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ssl_certificate /manual/fullchain.pem;", "ssl_certificate_key /manual/privkey.pem;"} {
		if !strings.Contains(string(text), want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	c = console{manager: fixture(t), v: scripted(t, "example.org\n3000\n\n\ny\nbad-path\n")}
	if err := c.configure(file{}, site{Kind: "proxy"}); err == nil || !strings.Contains(err.Error(), "证书链路径无效") {
		t.Fatalf("invalid certificate path error = %v", err)
	}
}

func TestCreateConfigValidatesPorts(t *testing.T) {
	m := fixture(t)
	c := console{manager: m, v: scripted(t, "example.org\n3000\n\n80000\n")}
	if err := c.configure(file{}, site{Kind: "proxy"}); err == nil || !strings.Contains(err.Error(), "HTTP 端口无效") {
		t.Fatalf("HTTP port error = %v", err)
	}
	c = console{manager: m, v: scripted(t, "rule\ntcp\n70000\n")}
	if err := c.configure(file{}, site{Kind: "tcp"}); err == nil || !strings.Contains(err.Error(), "监听端口无效") {
		t.Fatalf("stream port error = %v", err)
	}
}

func TestConfigureFormBackPreservesValues(t *testing.T) {
	m := fixture(t)
	c := console{manager: m, v: scripted(t, "example.org\n3000\n\n0\ny\n8080\nn\n\ny\n")}
	if err := c.configure(file{}, site{Kind: "proxy"}); err != nil {
		t.Fatal(err)
	}
	files, err := m.list()
	files = m.siteFiles(files)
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
	v := scripted(t, "1\nq\nq\nparent-next\n")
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
	v := scripted(t, "4\n\nq\n")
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
