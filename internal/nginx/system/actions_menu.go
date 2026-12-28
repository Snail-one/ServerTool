package system

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"

	"snail_tool/internal/ui"
)

func showActions(name string, actions []certAction) {
	fmt.Println("证书部署后执行动作 ·", name)
	ui.MenuSection("自定义动作")
	if len(actions) == 0 {
		fmt.Println("  暂无自定义动作")
	}
	for i, a := range actions {
		ui.MenuOption(strconv.Itoa(i+1), a.label())
	}
}

func (c console) actionMenu(sites []file) error {
	for !c.v.InputEnded() {
		var names []string
		certs, err := ssl.List()
		if err != nil {
			return err
		}
		for _, cert := range certs {
			names = append(names, cert.Domain)
		}
		for _, x := range sites {
			s, ok := decode(x.Text)
			if ok && !s.stream() {
				names = append(names, s.Name)
			}
		}
		records, err := filepath.Glob(filepath.Join(ssl.Root, "*", "deployment.json"))
		if err != nil {
			return err
		}
		for _, p := range records {
			name := filepath.Base(filepath.Dir(p))
			if strings.HasPrefix(name, "_wildcard.") {
				name = "*." + strings.TrimPrefix(name, "_wildcard.")
			}
			if domain(strings.TrimPrefix(name, "*.")) {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		names = slices.Compact(names)
		if len(names) == 0 {
			invalid := false
			for {
				c.page("证书动作")
				fmt.Println("  暂无可配置证书动作的域名")
				fmt.Println()
				ui.MenuExit("0/q", "返回")
				if invalid {
					ui.InvalidChoice()
					invalid = false
				}
				choice, err := c.v.AskRequired("请选择：")
				if err != nil {
					return err
				}
				if ui.IsReturnChoice(choice) {
					return ui.ErrReturnToMenu
				}
				invalid = true
			}
		}
		hints := make([]string, len(names))
		for i := range hints {
			hints[i] = "配置该域名的证书动作"
		}
		draw := func() {
			c.page("证书动作")
			fmt.Println("  请选择签发时的主域名，未部署的站点可预先设置")
		}
		i, err := c.pickGroupsPage([]menuGroup{{title: "证书域名", items: names, hints: hints}}, draw)
		if err != nil {
			return err
		}
		if err := c.child("证书动作").editActions(names[i]); err != nil {
			if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
				continue
			}
			return err
		}
		c.v.PauseWithPrompt("按回车返回证书动作域名列表…")
	}
	return ui.ErrReturnToMenu
}

func (c console) editActions(name string) error {
	initial, exists, err := c.readActions(name)
	if err != nil {
		return err
	}
	draft := slices.Clone(initial)
	invalid := false
	for {
		c.page(name)
		auto, e := c.automaticActions(name)
		if e != nil {
			fmt.Println("自动关联检查失败", e)
		} else if len(auto) > 0 {
			ui.MenuSection("自动关联 · 按启用的站点配置识别")
			for _, a := range auto {
				fmt.Println("  ", a.label())
			}
		}
		showActions(name, draft)
		fmt.Println()
		ui.MenuSection("编辑动作")
		ui.MenuShortcutHint("a", "添加动作", "选择重载服务、重启容器或执行命令")
		ui.MenuShortcutHint("d", "删除动作（可多选）", "从列表中选择要移除的动作")
		ui.MenuShortcutHint("m", "调整顺序", "输入原序号和新序号，例如 3,1")
		fmt.Println()
		ui.MenuSection("测试与保存")
		ui.MenuShortcutHint("t", "实际测试当前列表", "立即以 root 执行自定义动作列表")
		ui.MenuShortcutHint("s", "保存", "保存动作并在部署或续签后执行")
		ui.MenuExit("0/q", "放弃修改并返回")
		if invalid {
			ui.InvalidChoice()
			invalid = false
		}
		choice, err := c.v.AskRequired("请选择：")
		if err != nil {
			return err
		}
		if ui.IsReturnChoice(choice) {
			return ui.ErrReturnToMenu
		}
		switch strings.ToLower(choice) {
		case "a":
			added, e := c.addActions()
			if errors.Is(e, ui.ErrReturnToMenu) || errors.Is(e, ui.ErrCancelAction) {
				continue
			}
			if e != nil {
				fmt.Println(e)
				continue
			}
			for _, a := range added {
				if !slices.Contains(draft, a) {
					draft = append(draft, a)
				}
			}
		case "d":
			indices, e := c.actionIndices(len(draft))
			if e != nil {
				if !errors.Is(e, ui.ErrReturnToMenu) {
					fmt.Println(e)
				}
				continue
			}
			slices.Sort(indices)
			for _, n := range slices.Backward(indices) {
				draft = slices.Delete(draft, n, n+1)
			}
		case "m":
			idx, e := c.actionIndices(len(draft))
			if e != nil || len(idx) != 2 {
				fmt.Println("请输入两个不同的动作序号")
				continue
			}
			a := draft[idx[0]]
			draft = slices.Delete(draft, idx[0], idx[0]+1)
			draft = slices.Insert(draft, idx[1], a)
		case "t":
			if len(draft) == 0 {
				fmt.Println("没有可测试的动作")
				continue
			}
			if e := c.confirm("立即以 root 实际执行以上动作，重启可能中断服务，继续？"); e != nil {
				if errors.Is(e, ui.ErrReturnToMenu) || errors.Is(e, ui.ErrCancelAction) {
					continue
				}
				return e
			}
			if e := runActions(draft); e != nil {
				fmt.Println("测试失败", e)
			}
			c.v.PauseWithPrompt("按回车返回证书动作编辑…")
		case "s":
			if e = c.confirm("保存以上动作，之后每次部署和续签均以 root 按顺序执行？"); e != nil {
				if errors.Is(e, ui.ErrReturnToMenu) || errors.Is(e, ui.ErrCancelAction) {
					continue
				}
				return e
			}
			current, present, e := c.readActions(name)
			if e != nil {
				return e
			}
			if exists != present || !slices.Equal(initial, current) {
				return fmt.Errorf("动作已变更，请重新打开")
			}
			if e = c.writeActions(name, draft); e != nil {
				return e
			}
			fmt.Println("已保存证书动作", name)
			return nil
		default:
			invalid = true
		}
	}
}

func (c console) actionIndices(count int) ([]int, error) {
	if count == 0 {
		return nil, fmt.Errorf("没有可选项目")
	}
	val, e := c.v.Ask("请输入序号，可用逗号分隔：")
	if e != nil {
		return nil, e
	}
	if ui.IsReturnChoice(val) {
		return nil, ui.ErrReturnToMenu
	}
	var indices []int
	for _, part := range strings.Split(strings.ReplaceAll(val, "，", ","), ",") {
		n, e := strconv.Atoi(strings.TrimSpace(part))
		if e != nil || n < 1 || n > count {
			return nil, fmt.Errorf("序号无效")
		}
		if !slices.Contains(indices, n-1) {
			indices = append(indices, n-1)
		}
	}
	return indices, nil
}

func (c console) addActions() ([]certAction, error) {
	kinds := []string{"nginx", "docker", "podman", "reload", "restart", "script", "command", "docker-nginx", "podman-nginx"}
	labels := []string{"检查并重载宿主机 Nginx", "重启 Docker 容器", "重启 Podman 容器", "重载 systemd 服务", "重启 systemd 服务", "执行自定义脚本", "执行自定义命令", "重载 Docker 容器内 Nginx", "重载 Podman 容器内 Nginx"}
	groups := []menuGroup{
		{
			title: "服务与容器",
			items: labels[:5],
			hints: []string{"校验后重载宿主机 nginx 服务", "重启指定 Docker 容器", "重启指定 Podman 容器", "重载指定 systemd 服务", "重启指定 systemd 服务"},
		},
		{
			title: "自定义",
			items: labels[5:7],
			hints: []string{"执行指定的可执行脚本", "以 root 执行单行 shell 命令"},
		},
		{
			title: "容器内 Nginx",
			items: labels[7:],
			hints: []string{"在指定 Docker 容器内重载 Nginx", "在指定 Podman 容器内重载 Nginx"},
		},
	}
	draw := func() { c.child("添加动作").page() }
	i, e := c.pickGroupsPage(groups, draw)
	if e != nil {
		return nil, e
	}
	kind := kinds[i]
	switch kind {
	case "nginx":
		return []certAction{{Kind: kind}}, nil
	case "script", "command":
		prompt := "脚本绝对路径（需可执行）"
		if kind == "command" {
			prompt = "输入受信任的单行 shell 命令（root 执行，请勿填写密钥）"
		}
		f := common.Form{V: c.v}
		a := certAction{kind, f.Ask(prompt, "")}
		if f.Err != nil {
			return nil, f.Err
		}
		if _, e := a.command(); e != nil {
			return nil, e
		}
		result := []certAction{a}
		return result, checkActions(result)
	}
	var out string
	service := kind == "reload" || kind == "restart"
	if service {
		out, e = output("systemctl", "list-units", "--type=service", "--state=running", "--no-legend", "--no-pager", "--plain")
	} else {
		engine, _, _ := strings.Cut(kind, "-")
		out, e = output(engine, "ps", "--format", "{{.Names}}")
	}
	if e != nil {
		return nil, e
	}
	var targets []string
	for _, row := range strings.Split(out, "\n") {
		fields := strings.Fields(row)
		if len(fields) == 0 {
			continue
		}
		target := fields[0]
		if service && serviceName.MatchString(target) || !service && containerName.MatchString(target) {
			targets = append(targets, target)
		}
	}
	slices.Sort(targets)
	targets = slices.Compact(targets)
	c.child("添加动作", "选择目标").page()
	ui.MenuSection("选择目标")
	for i, target := range targets {
		ui.MenuOptionHint(strconv.Itoa(i+1), target, "选择此目标")
	}
	indices, e := c.actionIndices(len(targets))
	if e != nil {
		return nil, e
	}
	var result []certAction
	for _, n := range indices {
		result = append(result, certAction{kind, targets[n]})
	}
	return result, nil
}
