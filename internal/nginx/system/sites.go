package system

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"snail_tool/internal/nginx/common"
	nginxcontainer "snail_tool/internal/nginx/container"
	"snail_tool/internal/ui"
)

func (c console) configure(old file, s site) error {
	title := "站点配置"
	if !old.Exists {
		switch s.Kind {
		case "proxy":
			title = "添加反向代理"
		case "static":
			title = "添加静态网站"
		case "tcp", "udp":
			title = "TCP / UDP 转发"
		}
	}
	ui.StartPage("Nginx", "System Nginx", title)
	f := common.Form{V: c.v}
	fmt.Println("留空保留默认值，- 清空可选项，0/q 取消")
	if !old.Exists {
		s.Port = 80
		s.TLS = 443
		s.Host = true
		s.Timeout = 60
		s.Size = 100
		s.Buffer = true
	}
	group := "http"
	if s.stream() {
		group = "stream"
		s.Name = f.Ask("规则名称", s.Name)
		s.Kind = f.Ask("协议 tcp / udp", s.Kind)
		if f.Err != nil {
			return f.Err
		}
		if !s.stream() {
			return fmt.Errorf("协议无效")
		}
		s.Port = f.Number("监听端口", s.Port)
		s.Target = f.Ask("目标 host:port", s.Target)
		s.Timeout = f.Number("会话超时（秒）", s.Timeout)
	} else {
		s.Name = strings.ToLower(f.Ask("域名", s.Name))
		if s.Kind == "proxy" {
			s.Target = f.Ask("代理目标（端口 / URL / 多目标用 | 分隔 / 输入 d 选择容器）", s.Target)
			if f.Err != nil {
				return f.Err
			}
			if s.Target == "d" {
				target, e := nginxcontainer.Published(c.v)
				if e != nil {
					return e
				}
				s.Target = target
			}
			s.Socket = f.Yes("启用 WebSocket", s.Socket)
		} else {
			s.Kind = f.Ask("类型 static 普通 / spa 单页 / index 公开目录", s.Kind)
			if f.Err != nil {
				return f.Err
			}
			if s.Kind != "static" && s.Kind != "spa" && s.Kind != "index" {
				return fmt.Errorf("静态类型无效")
			}
			if s.Target == "" {
				s.Target = "/var/www/" + s.Name
			}
			s.Target = f.Ask("网站目录（需已存在）", s.Target)
			if f.Err != nil {
				return f.Err
			}
			if info, e := os.Stat(s.Target); e != nil || !info.IsDir() {
				return fmt.Errorf("网站目录不存在")
			}
			if s.Kind == "index" {
				if e := c.confirm("将公开目录中的文件列表，继续？"); e != nil {
					return e
				}
			}
		}
		s.Port = f.Number("HTTP 端口", s.Port)
		if f.Yes("使用已有 HTTPS 证书（新证书可在创建后申请）", s.Cert != "") {
			if s.Cert == "" {
				d, err := c.deploymentFor(s.Name)
				if err != nil {
					return err
				}
				s.Cert, s.Key = d.Cert, d.Key
			}
			s.Cert = f.Ask("证书链绝对路径", s.Cert)
			s.Key = f.Ask("私钥绝对路径", s.Key)
			if f.Err != nil {
				return f.Err
			}
			if s.Cert == "" || s.Key == "" {
				return fmt.Errorf("请填写证书和私钥路径")
			}
			s.TLS = f.Number("HTTPS 端口", s.TLS)
			s.Redirect = f.Yes("强制跳转 HTTPS", !old.Exists || s.Redirect)
		} else {
			s.Cert = ""
			s.Key = ""
			s.Redirect = false
		}
		if f.Yes("编辑高级参数", false) {
			s.Size = f.Number("请求体上限 MB", s.Size)
			s.Rate = f.Number("限流 次/秒（- 关闭）", s.Rate)
			s.Allow = f.Ask("允许的 IP / CIDR（逗号分隔，其他来源拒绝）", s.Allow)
			s.Auth = f.Ask("Basic Auth 的 htpasswd 文件路径", s.Auth)
			if s.Kind == "proxy" {
				s.Timeout = f.Number("连接及读取超时（秒）", s.Timeout)
				s.Host = f.Yes("保留请求 Host", s.Host)
				s.Buffer = f.Yes("启用代理缓冲", s.Buffer)
				s.Headers = f.Ask("自定义请求头（X-Name=value，逗号分隔）", s.Headers)
				s.Routes = f.Ask("额外路径（/api/=8080,/img/=9000，保留原 URI）", s.Routes)
				s.Cache = f.Number("公开响应缓存分钟数（- 关闭，仅适合公开内容）", s.Cache)
			}
		}
	}
	if f.Err != nil {
		return f.Err
	}
	text, e := s.render()
	if e != nil {
		return e
	}
	if old.Exists {
		if old.Text == text {
			return c.save(nil)
		}
		return c.save([]change{old.set(text)})
	}
	batch, e := c.newConfig(group, strings.ReplaceAll(s.Name, "*.", "wildcard-"), text)
	if e != nil {
		return e
	}
	return c.save(batch)
}
func (c console) selectFiles(files []file) ([]file, error) {
	val, e := c.v.Ask("请输入文件序号（逗号分隔）：")
	if e != nil {
		return nil, e
	}
	if ui.IsReturnChoice(val) {
		return nil, ui.ErrReturnToMenu
	}
	var picked []file
	for _, part := range split(val) {
		n, e := strconv.Atoi(strings.TrimSpace(part))
		if e != nil || n < 1 || n > len(files) {
			return nil, fmt.Errorf("序号无效")
		}
		picked = append(picked, files[n-1])
	}
	if len(picked) == 0 {
		return nil, ui.ErrReturnToMenu
	}
	return picked, nil
}
func toggle(files []file) ([]change, error) {
	var batch []change
	for _, f := range files {
		dst := strings.TrimSuffix(f.Path, ".off")
		if dst == f.Path {
			dst += ".off"
		}
		other, e := read(dst)
		if e != nil {
			return nil, e
		}
		if other.Exists {
			return nil, fmt.Errorf("目标已存在：%s", dst)
		}
		next := f
		next.Path = dst
		batch = append(batch, f.remove(), change{other, next})
	}
	return batch, nil
}
func (c console) sites() error {
	ui.StartPage("Nginx", "System Nginx", "站点管理")
	files, e := c.list()
	if e != nil {
		return e
	}
	main, e := read(c.main)
	if e != nil {
		return e
	}
	var labels []string
	for _, x := range files {
		state := "启用"
		if !strings.Contains(main.Text, c.block(filepath.Base(filepath.Dir(x.Path)))) {
			state = "未接入"
		}
		if strings.HasSuffix(x.Path, ".off") {
			state = "停用"
		}
		label := filepath.Base(x.Path) + "  原文"
		if s, ok := decode(x.Text); ok {
			ports := strconv.Itoa(s.Port)
			if s.Cert != "" {
				ports += fmt.Sprintf(" / HTTPS %d", s.TLS)
			}
			label = fmt.Sprintf("%s  %s  %s → %s", s.Name, s.Kind, ports, s.Target)
		}
		labels = append(labels, state+"  "+label)
	}
	i, e := c.pick(append(labels, "批量切换启停", "批量原文编辑", "已有配置 / 导入"))
	if e != nil {
		return e
	}
	if i == len(files)+2 {
		return c.existing()
	}
	if i >= len(files) {
		picked, e := c.selectFiles(files)
		if e != nil {
			return e
		}
		if i == len(files)+1 {
			return c.edit(picked)
		}
		batch, e := toggle(picked)
		if e != nil {
			return e
		}
		return c.save(batch)
	}
	x := files[i]
	ui.StartPage("Nginx", "System Nginx", "站点管理", filepath.Base(x.Path))
	fmt.Println(x.Path)
	fmt.Println()
	options := []string{"查看完整配置", "表单修改 / HTTPS / 高级设置", "手动编辑", "切换启停", "查看历史并恢复", "删除配置（保留网站文件和证书）", "查看访问日志"}
	action, e := c.pick(options)
	if e != nil {
		return e
	}
	s, ok := decode(x.Text)
	switch action {
	case 0:
		fmt.Print(x.Text)
	case 1:
		if !ok {
			return fmt.Errorf("配置已手动修改或模板版本不同，请使用原文编辑")
		}
		return c.configure(x, s)
	case 2:
		return c.edit([]file{x})
	case 3:
		batch, e := toggle([]file{x})
		if e != nil {
			return e
		}
		return c.save(batch)
	case 4:
		return c.backups(x.Path)
	case 5:
		if e = c.confirm("删除 " + x.Path + "？"); e != nil {
			return e
		}
		return c.save([]change{x.remove()})
	case 6:
		if !ok || s.stream() {
			return fmt.Errorf("请在日志菜单选择实际日志文件")
		}
		return siteLog(s.Name)
	}
	return nil
}
func (c console) existing() error {
	ui.StartPage("Nginx", "System Nginx", "全局配置", "已有配置 / 导入")
	paths := map[string]bool{}
	for _, pattern := range []string{"conf.d/*.conf", "sites-enabled/*", "sites-available/*", "http.d/*.conf"} {
		found, _ := filepath.Glob(filepath.Join(c.root(), pattern))
		for _, path := range found {
			real, e := filepath.EvalSymlinks(path)
			if e == nil && c.valid(real) {
				paths[real] = true
			}
		}
	}
	if dump, e := output("nginx", "-T", "-c", c.main); e == nil {
		for _, line := range strings.Split(dump, "\n") {
			if p, ok := strings.CutPrefix(line, "# configuration file "); ok {
				real, e := filepath.EvalSymlinks(strings.TrimSuffix(p, ":"))
				if e == nil && c.valid(real) && strings.HasSuffix(real, ".conf") {
					paths[real] = true
				}
			}
		}
	}
	var labels []string
	for p := range paths {
		labels = append(labels, p)
	}
	sort.Strings(labels)
	labels = append(labels, "手动输入配置目录内路径")
	i, e := c.pick(labels)
	if e != nil {
		return e
	}
	p := labels[i]
	if i == len(labels)-1 {
		p, e = c.v.Ask("绝对路径：")
		if e != nil {
			return e
		}
		if !c.valid(p) {
			return fmt.Errorf("路径超出管理范围")
		}
	}
	x, e := read(p)
	if e != nil {
		return e
	}
	if !x.Exists {
		return fmt.Errorf("文件不存在")
	}
	ui.StartPage("Nginx", "System Nginx", "全局配置", "已有配置 / 导入", filepath.Base(p))
	fmt.Println(p)
	fmt.Println()
	a, e := c.pick([]string{"查看", "编辑原文件", "历史恢复", "导入独立 HTTP 站点（原文件保留占位注释）"})
	if e != nil {
		return e
	}
	switch a {
	case 0:
		fmt.Print(x.Text)
	case 1:
		return c.edit([]file{x})
	case 2:
		return c.backups(x.Path)
	case 3:
		if p == c.main || strings.HasPrefix(p, c.dir("")+"/") || !strings.Contains(x.Text, "server") {
			return fmt.Errorf("请选择独立的外部站点配置")
		}
		batch, e := c.newConfig("http", "import-"+filepath.Base(p), x.Text)
		if e != nil {
			return e
		}
		return c.save(append(batch, x.set("# Moved to "+batch[0].After.Path+" by ServerTool\n")))
	}
	return nil
}
