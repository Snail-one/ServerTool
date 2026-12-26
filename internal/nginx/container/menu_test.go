package container

import (
	"errors"
	"os"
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
func TestContainerInfoFieldsFormatsPortsAndMountsAsList(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
case "$1" in
exec) echo "nginx version: nginx/1.27.0" ;;
port)
  printf '%s\n' \
    '80/tcp -> 0.0.0.0:80' \
    '80/tcp -> [::]:80' \
    '443/tcp -> 0.0.0.0:443'
  ;;
inspect)
  printf '%s\n' \
    '/var/lib/snailtool/certs -> /etc/nginx/certs' \
    '/var/lib/snailtool/nginx/conf.d -> /etc/nginx/conf.d' \
    '/var/lib/snailtool/nginx/html -> /usr/share/nginx/html' \
    '/var/lib/snailtool/acme-webroot -> /var/lib/nginx/snail-acme'
  ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	fields := containerInfoFields(nginxContainer{engine: "docker", id: "abc", name: "web", image: "nginx:latest"})
	listRows := func(label string) (string, []string) {
		for index := range fields {
			if fields[index].Label != label {
				continue
			}
			var rows []string
			for _, row := range fields[index+1:] {
				if row.Label != "" {
					break
				}
				rows = append(rows, row.Value)
			}
			return fields[index].Value, rows
		}
		t.Fatalf("missing field %q in %+v", label, fields)
		return "", nil
	}
	for _, tc := range []struct {
		label, summary string
		rows           []string
	}{
		{
			label:   "端口映射",
			summary: "3 项",
			rows: []string{
				"├─ 80/tcp → 0.0.0.0:80",
				"├─ 80/tcp → [::]:80",
				"└─ 443/tcp → 0.0.0.0:443",
			},
		},
		{
			label:   "挂载路径",
			summary: "4 项",
			rows: []string{
				"├─ /var/lib/snailtool/certs → /etc/nginx/certs",
				"├─ /var/lib/snailtool/nginx/conf.d → /etc/nginx/conf.d",
				"├─ /var/lib/snailtool/nginx/html → /usr/share/nginx/html",
				"└─ /var/lib/snailtool/acme-webroot → /var/lib/nginx/snail-acme",
			},
		},
	} {
		summary, rows := listRows(tc.label)
		if summary != tc.summary {
			t.Fatalf("%s summary = %q, want %q", tc.label, summary, tc.summary)
		}
		if len(rows) != len(tc.rows) {
			t.Fatalf("%s rows = %q, want %d rows", tc.label, rows, len(tc.rows))
		}
		for index := range tc.rows {
			if rows[index] != tc.rows[index] {
				t.Fatalf("%s row %d = %q, want %q", tc.label, index, rows[index], tc.rows[index])
			}
		}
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
	field, badge, ok := Summary()
	if !ok || field.Label != "容器 Nginx" || field.Value != "运行中" || !strings.Contains(field.Detail, "Docker · web · nginx:1.27") || !strings.Contains(badge, "运行中 1") {
		t.Fatalf("unexpected mode panel: %+v %q %t", field, badge, ok)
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
	c := console{v: scripted(t, "\n\n\n\n\ny\n")}
	if err := c.installContainer(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"compose pull\n", "compose run --rm --no-deps nginx nginx -t\n", "compose up -d\n"} {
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
		"/var/lib/snailtool/certs:/etc/nginx/certs:ro",
		"/var/lib/snailtool-acme-webroot:/var/lib/nginx/snail-acme:ro",
	} {
		if !strings.Contains(compose, want) {
			t.Fatalf("compose file missing %q:\n%s", want, compose)
		}
	}
	if f, err := containerFallback(); err != nil || f.fallbackStatus() != "已接入" {
		t.Fatalf("missing default fallback: %v", err)
	}
	for _, file := range []string{filepath.Join(root, "conf.d", "default.conf"), filepath.Join(root, "html", "index.html")} {
		if _, err := os.Stat(file); err != nil {
			t.Fatalf("missing initialized file %s: %v", file, err)
		}
	}
}

func TestInstallNginxContainerHostNetwork(t *testing.T) {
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
	c := console{v: scripted(t, "\n\ny\ny\n")}
	if err := c.installContainer(); err != nil {
		t.Fatal(err)
	}
	composeBytes, err := os.ReadFile(filepath.Join(root, "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	compose := string(composeBytes)
	if !strings.Contains(compose, "network_mode: host") || strings.Contains(compose, "ports:") {
		t.Fatalf("unexpected host-network compose file:\n%s", compose)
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
	_, update, err := c.chooseContainerMenu()
	os.Stdout = previous
	if !errors.Is(err, ui.ErrReturnToMenu) || update {
		t.Fatalf("chooseContainerMenu = update %v, error %v", update, err)
	}
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"站点与服务\n\n  1   站点管理",
		"管理容器内 HTTP / HTTPS 站点与证书",
		"2   服务管理",
		"查看状态与配置、重载、重启与切换容器",
		"配置与维护\n\n  3   全局配置",
		"查看完整配置、公共配置管理",
		"4   检查配置",
		"执行 nginx -t 并重载容器内 Nginx",
		"5   查看日志",
		"查看容器最近 100 行日志",
		"6   备份与恢复",
		"备份或恢复容器配置文件",
		"快捷操作\n\n  u   更新",
		"拉取最新镜像并更新当前 Nginx 容器",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("container menu missing %q in:\n%s", want, text)
		}
	}
}

func TestContainerServicesMenuLayout(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	bin := t.TempDir()
	script := `#!/bin/sh
case "$1" in
exec) echo "nginx version: nginx/1.27.0" ;;
port) echo "80/tcp -> 0.0.0.0:80" ;;
inspect) echo "/var/lib/snailtool/certs -> /etc/nginx/certs" ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	c := console{v: scripted(t, "q\n")}
	output, err := os.CreateTemp(t.TempDir(), "container-services-output")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	previous := os.Stdout
	os.Stdout = output
	runErr := c.containerServices(nginxContainer{engine: "docker", id: "abc", name: "web", image: "nginx:1.27"}, nil)
	os.Stdout = previous
	if !errors.Is(runErr, ui.ErrReturnToMenu) {
		t.Fatalf("containerServices() error = %v", runErr)
	}
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"查看信息\n\n  1   查看容器状态",
		"查看容器运行时状态",
		"2   查看容器配置",
		"查看镜像、启动命令、网络、端口、挂载和 Compose 内容",
		"容器控制\n\n  3   重载容器",
		"校验配置后重载容器内 Nginx",
		"4   重启容器",
		"重启当前 Nginx 容器",
		"5   切换容器",
		"选择其他运行中的 Nginx 容器",
		"端口映射\n\n  6   端口映射管理",
		"添加、修改或删除 TCP 映射，确认后重建容器",
		"0/q 返回",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("container service menu missing %q in:\n%s", want, text)
		}
	}
}

func TestOtherNginxContainersFiltersNonNginxAndCurrent(t *testing.T) {
	bin := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' 'abc123|web|nginx:1.27|nginx -g daemon off;|running' 'def456|app|myapp|node server.js|running' 'ghi789|edge|nginx:alpine|nginx -g daemon off;|running'\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	others := otherNginxContainers(nginxContainer{engine: "docker", id: "abc123", name: "web"})
	if len(others) != 1 || others[0].id != "ghi789" || others[0].name != "edge" {
		t.Fatalf("otherNginxContainers() = %+v, want only running nginx container edge", others)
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
		site.Port, site.TLS, site.PortSummary = 80, 443, "80 / 443"
		if !ok || decoded != site {
			t.Fatalf("decode = %+v, %t", decoded, ok)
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
		c := console{v: scripted(t, choice+"\n1\n"+choice+"\n")}
		if got, e := c.published(); e != nil || got != want {
			t.Fatal(got, e)
		}
	}
}

func TestPublishedContainerListReturn(t *testing.T) {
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
	c := console{v: scripted(t, "q\nparent-next\n")}
	if got, err := c.published(); got != "" || !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("published = %q, %v", got, err)
	}
	if next, err := c.v.Ask("parent"); err != nil || next != "parent-next" {
		t.Fatalf("return consumed wrong input: %q, %v", next, err)
	}
}

func TestPublishedContainerListBackToEngineChoice(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
case "$1" in
ps) echo 'abc123 myapp image' ;;
port) echo '80/tcp -> 0.0.0.0:4000' ;;
*) exit 1 ;;
esac
`
	for _, engine := range []string{"docker", "podman"} {
		if err := os.WriteFile(filepath.Join(bin, engine), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	c := console{v: scripted(t, "1\nq\n2\n1\n1\n")}
	got, err := c.published()
	if err != nil || got != "127.0.0.1:4000" {
		t.Fatalf("published = %q, %v", got, err)
	}
}

func TestPublishedPortBackReturnsToContainerList(t *testing.T) {
	bin := t.TempDir()
	for _, engine := range []string{"docker", "podman"} {
		if e := os.WriteFile(filepath.Join(bin, engine), []byte(`#!/bin/sh
case "$1" in
ps) echo 'abc123 myapp image' ;;
port) echo '80/tcp -> 0.0.0.0:4000' ;;
*) exit 1 ;;
esac
`), 0700); e != nil {
			t.Fatal(e)
		}
	}
	t.Setenv("PATH", bin)
	c := console{v: scripted(t, "1\n1\nq\n1\n1\n")}
	got, err := c.published()
	if err != nil || got != "127.0.0.1:4000" {
		t.Fatalf("published = %q, %v", got, err)
	}
}

func TestContainerManagementReturnsToSelectionList(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
case "$1" in
ps) printf 'a1|web1|nginx:latest|nginx -g daemon off;|running\na2|web2|nginx:latest|nginx -g daemon off;|running\n' ;;
port) exit 0 ;;
inspect) exit 0 ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	v := scripted(t, "1\nq\nq\nparent-next\n")
	if err := Run(v); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("Run error = %v", err)
	}
	if next, err := v.Ask("parent"); err != nil || next != "parent-next" {
		t.Fatalf("navigation consumed wrong input: %q, %v", next, err)
	}
}

func TestSwitchContainerCancelReturnsToCurrentManagement(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
case "$1" in
ps) printf 'a1|web1|nginx:latest|nginx -g daemon off;|running\n' ;;
port) exit 0 ;;
inspect) exit 0 ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	v := scripted(t, "2\n5\nq\nq\nq\nparent-next\n")
	if err := Run(v); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("Run error = %v", err)
	}
	if next, err := v.Ask("parent"); err != nil || next != "parent-next" {
		t.Fatalf("navigation consumed wrong input: %q, %v", next, err)
	}
}
