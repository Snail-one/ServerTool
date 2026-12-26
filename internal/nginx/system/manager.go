package system

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/storage"
	platform "snail_tool/internal/system"
)

func output(cmd string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, cmd, args...).CombinedOutput()
	out := strings.TrimSpace(string(b))
	if err != nil {
		return out, fmt.Errorf("%s %s：%w %s", cmd, strings.Join(args, " "), err, out)
	}
	return out, nil
}

func nginxDump(m manager) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "nginx", "-T", "-c", m.main)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("nginx -T 失败: %s", detail)
	}
	return stdout.String(), nil
}
func active() bool { _, err := output("systemctl", "is-active", "--quiet", "nginx"); return err == nil }

func stateText() string {
	if active() {
		return "运行中"
	}
	return "已停止"
}

func versionText() string {
	version, _ := output("nginx", "-v")
	version = strings.TrimSpace(strings.TrimPrefix(version, "nginx version:"))
	if version == "" {
		return "未知"
	}
	return version
}

func autostartText() string {
	enabled, _ := output("systemctl", "is-enabled", "nginx")
	switch enabled {
	case "enabled":
		return "已开启"
	case "disabled":
		return "已关闭"
	default:
		return "未知"
	}
}
func detect() (manager, error) {
	m := manager{cronPath: ssl.CronPath, main: "/etc/nginx/nginx.conf", store: storage.BackupStore{Root: storage.DataDir, Module: "nginx"}}
	if platform.CommandExists("nginx") {
		v, err := output("nginx", "-V")
		if err != nil {
			return m, err
		}
		for _, part := range strings.Fields(v) {
			if p, ok := strings.CutPrefix(part, "--conf-path="); ok {
				m.main = p
			}
		}
	}
	if !pathOK(m.main) || filepath.Dir(m.main) == "/" {
		return m, fmt.Errorf("无法安全识别配置路径：%q", m.main)
	}
	m.check = func() error {
		out, e := output("nginx", "-t", "-c", m.main)
		if e != nil {
			if strings.Contains(out, "duplicate default server") {
				return fmt.Errorf("默认监听冲突，请检查已有站点的 default_server（如 sites-enabled/default）：%w", e)
			}
			return e
		}
		if strings.Contains(out, "conflicting server name") || strings.Contains(out, "protocol options redefined") {
			return fmt.Errorf("发现监听冲突：%s", out)
		}
		fmt.Println(out)
		return nil
	}
	m.reload = func() error {
		if !active() {
			fmt.Println("nginx.service 未运行或未由 systemd 管理，仅保存配置。请手动启动或重载对应实例。")
			return nil
		}
		return reload()
	}
	return m, nil
}

// A successful systemctl reload may only acknowledge delivery of SIGHUP.
// When procfs is available, wait for the replacement workers as well.
func workers(pid string) []string {
	if n, e := strconv.Atoi(pid); e != nil || n <= 1 {
		return nil
	}
	children, err := os.ReadFile("/proc/" + pid + "/task/" + pid + "/children")
	if err != nil {
		return nil
	}
	var ids []string
	for _, child := range strings.Fields(string(children)) {
		cmd, _ := os.ReadFile("/proc/" + child + "/cmdline")
		if strings.HasPrefix(string(cmd), "nginx: worker process") {
			ids = append(ids, child)
		}
	}
	return ids
}
func reload() error {
	pid, _ := output("systemctl", "show", "--property=MainPID", "--value", "nginx")
	previous := workers(pid)
	if _, err := output("systemctl", "reload", "nginx"); err != nil {
		return err
	}
	if len(previous) > 0 {
		deadline := time.Now().Add(6 * time.Second)
		for {
			next := workers(pid)
			if slices.ContainsFunc(next, func(id string) bool { return !slices.Contains(previous, id) }) {
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("未检测到新 worker，请检查端口占用及 error.log")
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	if !active() {
		return fmt.Errorf("重载后服务未运行")
	}
	return nil
}
func (m manager) block(group string) string {
	body := "include " + m.dir(group) + "/*.conf;"
	if group == "stream" {
		body = "stream {\n    " + body + "\n}"
	}
	return "\n# BEGIN ServerTool nginx " + group + "\n" + body + "\n# END ServerTool nginx " + group + "\n"
}

var httpOpen = regexp.MustCompile(`(?m)^[ \t]*http[ \t\r\n]*\{`)
var streamOpen = regexp.MustCompile(`(?m)^[ \t]*stream\s*\{`)

func (m manager) attach(group string) ([]change, error) {
	main, e := read(m.main)
	if e != nil {
		return nil, e
	}
	if !main.Exists {
		return nil, fmt.Errorf("找不到 %s", m.main)
	}
	block := m.block(group)
	if strings.Contains(main.Text, block) {
		return nil, nil
	}
	if strings.Contains(main.Text, "# BEGIN ServerTool nginx "+group) || strings.Contains(main.Text, m.dir(group)+"/*.conf") {
		return nil, fmt.Errorf("已有自定义入口，请检查 %s", m.main)
	}
	if group == "stream" {
		if streamOpen.MatchString(main.Text) {
			return nil, fmt.Errorf("已有 stream 块，请用原文编辑管理，避免重复创建")
		}
		return []change{main.set(main.Text + block)}, nil
	}
	_, pos, err := blockEnd(main.Text, httpOpen)
	if err != nil {
		return nil, err
	}
	return []change{main.set(main.Text[:pos] + block + main.Text[pos:])}, nil
}
func (m manager) newConfig(group, name, data string) ([]change, error) {
	if filepath.Base(name) != name || name == "" {
		return nil, fmt.Errorf("文件名无效")
	}
	dir := m.dir(group)

	path := filepath.Join(dir, name+".conf")
	for _, p := range []string{path, path + ".off"} {
		f, e := read(p)
		if e != nil {
			return nil, e
		}
		if f.Exists {
			return nil, fmt.Errorf("配置已存在：%s", p)
		}
	}
	if path == m.fallbackPath() || path == m.upgradePath() {
		return nil, fmt.Errorf("文件名 %s 保留用于公共配置", name)
	}
	extra, e := m.newConfigInclude(group)
	if e != nil {
		return nil, e
	}
	var batch []change
	if group == "http" {
		batch, e = m.fallbackChange()
		if e != nil {
			return nil, e
		}
	}
	f := file{Path: path, Mode: 0644}
	batch = append(batch, f.set(data))
	batch = append(batch, extra...)
	if group == "http" {
		return m.withUpgradeMap(batch, data)
	}
	return batch, nil
}

func (m manager) upgradePath() string {
	return filepath.Join(m.dir("http"), common.UpgradeFilename)
}

func (m manager) newConfigInclude(group string) ([]change, error) {
	dir := m.dir(group)
	extra, e := m.attach(group)
	if e != nil {
		return nil, e
	}
	if len(extra) > 0 {
		matches, err := filepath.Glob(filepath.Join(dir, "*.conf"))
		if err != nil {
			return nil, err
		}
		if len(matches) > 0 {
			return nil, fmt.Errorf("已有未接入配置，请先在全局配置中检查并重新接入 %s", dir)
		}
	}
	return extra, nil
}

func (m manager) siteFiles(files []file) []file {
	path, upgrade := m.fallbackPath(), m.upgradePath()
	return slices.DeleteFunc(files, func(f file) bool {
		name := strings.TrimSuffix(f.Path, ".off")
		return name == path || name == upgrade
	})
}

func (m manager) list() ([]file, error) {
	var files []file
	for _, group := range []string{"http", "stream"} {
		dir := m.dir(group)
		entries, e := os.ReadDir(dir)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return nil, e
		}
		for _, x := range entries {
			if !strings.HasSuffix(strings.TrimSuffix(x.Name(), ".off"), ".conf") {
				continue
			}
			f, e := read(filepath.Join(dir, x.Name()))
			if e != nil {
				return nil, e
			}
			files = append(files, f)
		}
	}
	return files, nil
}

// Disconnect only intact tool-owned include blocks. Keep data and manual edits.
func Cleanup(_ *platform.Account) error {
	m, e := detect()
	if e != nil {
		return e
	}
	f, e := read(m.main)
	if e != nil || !f.Exists {
		return e
	}
	next := f.Text
	for _, g := range []string{"http", "stream"} {
		next = strings.Replace(next, m.block(g), "", 1)
		if strings.Contains(next, "# BEGIN ServerTool nginx "+g) {
			return fmt.Errorf("Nginx 入口已手动修改，停止清理")
		}
	}
	if f.Text == next {
		return nil
	}
	return m.apply([]change{f.set(next)})
}

// Track braces outside comments and quoted strings. Refuse ambiguous input
// instead of rewriting nested server/location directives as global settings.
func braceDepth(src string) ([]int, error) {
	depths := make([]int, len(src)+1)
	depth := 0
	var quote byte
	comment, escaped := false, false
	for i := 0; i < len(src); i++ {
		ch := src[i]
		depths[i] = depth
		switch {
		case comment:
			comment = ch != '\n'
		case escaped:
			escaped = false
		case ch == '\\':
			escaped = true
		case quote != 0:
			if ch == quote {
				quote = 0
			}
		case ch == '"' || ch == '\'':
			quote = ch
		case ch == '#':
			comment = true
		case ch == '{':
			depth++
		case ch == '}':
			depth--
			if depth < 0 {
				return nil, fmt.Errorf("配置块不匹配")
			}
		}
	}
	if depth != 0 || quote != 0 || escaped {
		return nil, fmt.Errorf("配置块不完整，请手动编辑")
	}
	return depths, nil
}
func blockEnd(text string, open *regexp.Regexp) (int, int, error) {
	depth, e := braceDepth(text)
	if e != nil {
		return 0, 0, e
	}
	loc := open.FindAllStringIndex(text, -1)
	if len(loc) == 1 && depth[loc[0][0]] == 0 {
		start := loc[0][1]
		for i := start; i < len(text); i++ {
			if depth[i+1] == 0 {
				return start, i, nil
			}
		}
	}
	return 0, 0, fmt.Errorf("无法唯一定位配置块，请手动编辑")
}
