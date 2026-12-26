package container

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	composeupdate "snail_tool/internal/container/compose/update"
	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/storage"
	"snail_tool/internal/ui"
)

var mappingLine = regexp.MustCompile(`(?m)^      - "([0-9]+):([0-9]+)"$`)
var imageLine = regexp.MustCompile(`(?m)^    image: ([a-zA-Z0-9._/:@-]+)$`)

func renderMappings(name, image string, ports []binding) string {
	return renderMappingsWithVolumes(name, image, ports, []string{
		"./conf.d:/etc/nginx/conf.d",
		"./html:/usr/share/nginx/html",
		ssl.Root + ":/etc/nginx/certs:ro",
		ssl.AcmeWebroot + ":/var/lib/nginx/snail-acme:ro",
	})
}

func renderMappingsWithVolumes(name, image string, ports []binding, volumes []string) string {
	var block strings.Builder
	if len(ports) > 0 {
		block.WriteString("    ports:\n")
		for _, b := range ports {
			fmt.Fprintf(&block, "      - \"%d:%d\"\n", b.host, b.inner)
		}
	}
	return composeWithVolumes(name, image, block.String(), volumes)
}

func legacyMappingVolumes() [][]string {
	return [][]string{
		{
			"./conf.d:/etc/nginx/conf.d",
			"./html:/usr/share/nginx/html",
			filepath.Join(storage.DataDir, "certs") + ":/etc/nginx/certs:ro",
			filepath.Join(storage.DataDir, "acme-webroot") + ":/var/lib/nginx/snail-acme:ro",
		},
		{
			"./conf.d:/etc/nginx/conf.d",
			"./html:/usr/share/nginx/html",
			"./certs:/etc/nginx/certs",
		},
	}
}

// Round-trip the entire managed file before allowing changes. Never rewrite
// user-authored services, bind addresses or extra Compose options.
func managedMappings(text, name string) (string, []binding, error) {
	image := imageLine.FindStringSubmatch(text)
	var ports []binding
	seen := map[int]bool{}
	for _, m := range mappingLine.FindAllStringSubmatch(text, -1) {
		host, _ := strconv.Atoi(m[1])
		inner, _ := strconv.Atoi(m[2])
		if !common.Port(host) || !common.Port(inner) || seen[host] {
			return "", nil, fmt.Errorf("端口映射无效或重复")
		}
		seen[host] = true
		ports = append(ports, binding{host: host, inner: inner})
	}
	if image == nil || !containerName.MatchString(name) {
		return "", nil, fmt.Errorf("仅支持本工具生成的单服务 Compose 文件，请手动维护自定义配置")
	}
	matched := renderMappings(name, image[1], ports) == text
	for _, volumes := range legacyMappingVolumes() {
		if matched {
			break
		}
		matched = renderMappingsWithVolumes(name, image[1], ports, volumes) == text
	}
	if !matched {
		return "", nil, fmt.Errorf("仅支持本工具生成的单服务 Compose 文件，请手动维护自定义配置")
	}
	return image[1], ports, nil
}

func (n networkInfo) matches(ports []binding) bool {
	if n.mode == "host" {
		return false
	}
	var active []binding
	for _, b := range n.bindings {
		if b.ip != "" && b.ip != "0.0.0.0" && b.ip != "::" {
			return false
		}
		b.ip = ""
		if !slices.Contains(active, b) {
			active = append(active, b)
		}
	}
	if len(ports) != len(active) {
		return false
	}
	for _, b := range ports {
		if !slices.Contains(active, b) {
			return false
		}
	}
	return true
}

func (c console) mappingRedirects(before, after []binding) ([]configChange, error) {
	old, next := networkInfo{bindings: before}, networkInfo{bindings: after}
	list, err := containerSiteConfigs()
	if err != nil {
		return nil, err
	}
	var changes []configChange
	for _, path := range list.paths[:list.managed] {
		ch, err := readChange(path, "")
		if err != nil {
			return nil, err
		}
		site, err := common.InspectSource(ch.before, path, "http")
		if err != nil {
			return nil, err
		}
		if !site.Redirect || site.TLSPort == 0 {
			continue
		}
		a, b := old.published(site.TLSPort), next.published(site.TLSPort)
		if slices.Equal(a, b) {
			continue
		}
		fmt.Println("更新 HTTPS 跳转：", path)
		f := common.Form{V: c.v}
		port := next.redirectPort(&f, site.TLSPort)
		if f.Err != nil {
			return nil, f.Err
		}
		if len(b) == 0 {
			fmt.Println("移除 HTTPS 映射后仅按容器内端口跳转：", path)
		}
		ch.after, err = syncRedirect(ch.before, port)
		if err != nil {
			return nil, fmt.Errorf("%s：%w", path, err)
		}
		if ch.after != ch.before {
			changes = append(changes, ch)
		}
	}
	return changes, nil
}

func printNetworkOverview(n networkInfo) {
	fields := []ui.CardField{{Label: "当前模式", Value: n.modeLabel()}}
	if n.mode == "host" {
		fields = append(fields,
			ui.CardField{Label: "网络", Value: "host"},
			ui.CardField{Label: "端口映射", Value: "不使用"},
			ui.CardField{Label: "说明", Value: "容器直接使用宿主机网络，直接监听宿主机端口"},
		)
	} else {
		fields = append(fields, ui.CardField{Label: "网络", Value: n.mode})
		items := n.mappingItems()
		if len(items) == 0 {
			fields = append(fields, ui.CardField{Label: "端口映射", Value: "暂无 TCP 映射"})
		} else {
			fields = append(fields, ui.CardField{Label: "端口映射", Value: fmt.Sprintf("%d 项", len(items))})
			for index, item := range items {
				branch := "├─ "
				if index == len(items)-1 {
					branch = "└─ "
				}
				fields = append(fields, ui.CardField{Value: branch + item})
			}
			if scope := n.listenAddresses(); scope != "" {
				fields = append(fields, ui.CardField{Label: "监听地址", Value: scope})
			}
		}
	}
	ui.PrintInfoCard("当前网络模式", fields...)
}

func (c console) manageMappings(t nginxContainer, onSelect func(nginxContainer)) error {
	n, err := t.network()
	if err != nil {
		return err
	}
	if n.mode == "host" {
		c.page("服务管理", "端口映射管理")
		printNetworkOverview(n)
		fmt.Println()
		fmt.Println("Host 网络模式无需端口映射，请在站点设置中修改监听端口。")
		return nil
	}
	if err = t.checkMount(); err != nil {
		return err
	}
	file, err := readChange(filepath.Join(containerDataRoot, "docker-compose.yml"), "")
	if err != nil {
		return err
	}
	image, ports, err := managedMappings(file.before, t.name)
	if err != nil {
		return fmt.Errorf("%s：%w；可在服务管理选择 7 重置配置", file.path, err)
	}
	if !n.matches(ports) {
		return fmt.Errorf("运行中的映射与 Compose 不一致，请先核对")
	}
	compose, err := composeupdate.Runtime(t.engine).DetectComposeCommand()
	if err != nil {
		return err
	}
	id, err := output(compose.Name, append(slices.Clone(compose.Args), "-f", file.path, "ps", "-q", "nginx")...)
	if err != nil {
		return err
	}
	if t.id == "" || id == "" || strings.ContainsAny(id, " \t\n") || !(strings.HasPrefix(id, t.id) || (len(id) >= 12 && strings.HasPrefix(t.id, id))) {
		return fmt.Errorf("Compose 服务与所选容器不匹配")
	}
	invalid := false
	for !c.v.InputEnded() {
		draw := func() {
			c.page("服务管理", "端口映射管理")
			printNetworkOverview(n)
			fmt.Println()
			ui.MenuSection("映射列表")
			if len(ports) == 0 {
				fmt.Println("  暂无 TCP 映射")
			} else {
				for index, b := range ports {
					ui.MenuOptionHint(strconv.Itoa(index+1), fmt.Sprintf("%d → %d", b.host, b.inner), "修改或删除")
				}
			}
			fmt.Println()
			ui.MenuSection("快捷操作")
			ui.MenuShortcutHint("a", "添加 TCP 映射", "添加一条宿主机到容器的 TCP 映射")
			ui.MenuExit("0/q", "返回")
		}
		draw()
		if invalid {
			ui.InvalidChoice()
			invalid = false
		}
		prompt := "请选择映射序号或操作："
		if len(ports) == 0 {
			prompt = "请选择操作："
		}
		raw, err := c.v.AskRequired(prompt)
		if err != nil {
			return err
		}
		if ui.IsReturnChoice(raw) {
			return ui.ErrReturnToMenu
		}
		choice := strings.ToLower(strings.TrimSpace(raw))
		if choice == "a" {
			next, err := c.promptMappingPorts(ports, -1)
			if err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
					continue
				}
				return err
			}
			nextPorts := append(slices.Clone(ports), next)
			if err := c.applyMappingChange(t, file, image, ports, nextPorts, onSelect); err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
					continue
				}
				return err
			}
			return nil
		}
		index, convErr := strconv.Atoi(choice)
		if convErr != nil || index < 1 || index > len(ports) {
			invalid = true
			continue
		}
		action, err := c.chooseMappingAction(index-1, ports[index-1])
		if err != nil {
			return err
		}
		switch action {
		case "back":
			continue
		case "edit":
			updated, err := c.promptMappingPorts(ports, index-1)
			if err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
					continue
				}
				return err
			}
			if updated == ports[index-1] {
				fmt.Println("映射未修改")
				c.v.Pause()
				continue
			}
			next := slices.Clone(ports)
			next[index-1] = updated
			if err := c.applyMappingChange(t, file, image, ports, next, onSelect); err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
					continue
				}
				return err
			}
			return nil
		case "delete":
			next := slices.Delete(slices.Clone(ports), index-1, index)
			if err := c.applyMappingChange(t, file, image, ports, next, onSelect); err != nil {
				if errors.Is(err, ui.ErrReturnToMenu) || errors.Is(err, ui.ErrCancelAction) {
					continue
				}
				return err
			}
			return nil
		}
	}
	return ui.ErrReturnToMenu
}

func (c console) chooseMappingAction(index int, b binding) (string, error) {
	invalid := false
	for {
		c.page("服务管理", "端口映射管理", fmt.Sprintf("映射 %d", index+1))
		ui.PrintInfoCard("TCP 端口映射",
			ui.CardField{Label: "宿主机端口", Value: strconv.Itoa(b.host)},
			ui.CardField{Label: "容器端口", Value: strconv.Itoa(b.inner)},
			ui.CardField{Label: "映射内容", Value: fmt.Sprintf("%d → %d", b.host, b.inner)},
			ui.CardField{Label: "协议", Value: "TCP"},
			ui.CardField{Label: "监听地址", Value: "所有网络接口"},
		)
		fmt.Println()
		ui.MenuSection("映射操作")
		ui.MenuOptionHint("1", "修改映射", "修改宿主机端口和容器端口")
		ui.MenuOptionHint("2", "删除映射", "删除此 TCP 端口映射")
		ui.MenuExit("0/q", "返回映射列表")
		if invalid {
			ui.InvalidChoice()
			invalid = false
		}
		raw, err := c.v.AskRequired("请选择：")
		if err != nil {
			return "", err
		}
		if ui.IsReturnChoice(raw) {
			return "back", nil
		}
		switch strings.TrimSpace(raw) {
		case "1":
			return "edit", nil
		case "2":
			return "delete", nil
		default:
			invalid = true
		}
	}
}

func (c console) promptMappingPorts(ports []binding, index int) (binding, error) {
	var next binding
	var old binding
	if index >= 0 {
		old = ports[index]
		next = old
	} else {
		next.inner = 80
	}
	f := common.Form{V: c.v}
	next.inner = f.ListenPort("容器 TCP 端口", next.inner)
	if f.Err != nil {
		return binding{}, f.Err
	}
	if index < 0 {
		next.host = next.inner
	}
	next.host = f.ListenPort("宿主机 TCP 端口（所有网络接口）", next.host)
	if f.Err != nil {
		return binding{}, f.Err
	}
	if index < 0 || next.host != old.host {
		for i, existing := range ports {
			if i == index {
				continue
			}
			if existing.host == next.host {
				return binding{}, fmt.Errorf("宿主机端口已映射")
			}
		}
		if err := checkHostPort(next.host); err != nil {
			return binding{}, err
		}
	}
	return next, nil
}

func (c console) applyMappingChange(t nginxContainer, file configChange, image string, ports, next []binding, onSelect func(nginxContainer)) error {
	if slices.Equal(ports, next) {
		return nil
	}
	file.after = renderMappings(t.name, image, next)
	changes, err := c.mappingRedirects(ports, next)
	if err != nil {
		return err
	}
	changes = append(changes, file)
	for _, ch := range changes {
		fmt.Println(ch.path)
		printContainerDiff(ch)
	}
	if err := c.confirm("保存上述配置并重建 " + t.name + "？映射将对所有接口发布，服务会短暂中断"); err != nil {
		return err
	}
	store := storage.BackupStore{Root: filepath.Dir(containerDataRoot), Module: "nginx"}
	for _, ch := range changes {
		if _, err := store.Snapshot(ch.path); err != nil {
			return err
		}
	}
	compose, err := composeupdate.Runtime(t.engine).DetectComposeCommand()
	if err != nil {
		return err
	}
	args := []string{"-f", file.path}
	stop := c.v.WatchInterrupt()
	defer stop()
	return t.commitConfigs(changes, func(restore bool) error {
		expected := next
		if restore {
			expected = ports
		}
		if err := composeupdate.RunCompose(compose, containerDataRoot, append(args, "up", "-d", "--no-deps", "--force-recreate", "nginx")...); err != nil {
			return err
		}
		fresh := t
		id, err := output(t.engine, "inspect", "--format", "{{.Id}}", t.name)
		if err != nil {
			return err
		}
		fresh.id = id
		if err := fresh.checkMount(); err != nil {
			return err
		}
		live, err := fresh.network()
		if err != nil {
			return err
		}
		if !live.matches(expected) {
			return fmt.Errorf("重建后的映射与预期不一致")
		}
		if _, err := output(t.engine, "exec", fresh.id, "nginx", "-t"); err != nil {
			return err
		}
		if onSelect != nil {
			onSelect(fresh)
		}
		fmt.Println("容器映射已更新")
		printNetworkOverview(live)
		return nil
	})
}

func canonicalMappingBindings(bindings []binding) (ports []binding, scoped []string) {
	seen := map[[2]int]bool{}
	for _, b := range bindings {
		if b.ip != "" && b.ip != "0.0.0.0" && b.ip != "::" && !slices.Contains(scoped, b.ip) {
			scoped = append(scoped, b.ip)
		}
		key := [2]int{b.host, b.inner}
		if seen[key] {
			continue
		}
		seen[key] = true
		ports = append(ports, binding{host: b.host, inner: b.inner})
	}
	slices.SortFunc(ports, func(a, b binding) int {
		if a.inner != b.inner {
			return a.inner - b.inner
		}
		return a.host - b.host
	})
	slices.Sort(scoped)
	return ports, scoped
}

func resetComposeTarget(t nginxContainer, n networkInfo) (string, []binding, []string, error) {
	if !containerName.MatchString(t.name) || !containerImageName.MatchString(t.image) {
		return "", nil, nil, fmt.Errorf("容器名称或镜像无效")
	}
	if n.mode == "host" {
		return containerComposeFile(t.name, t.image, 0, 0, true), nil, nil, nil
	}
	ports, scoped := canonicalMappingBindings(n.bindings)
	return renderMappings(t.name, t.image, ports), ports, scoped, nil
}

func (c console) resetConfig(t nginxContainer, onSelect func(nginxContainer)) error {
	if err := t.checkMount(); err != nil {
		return err
	}
	n, err := t.network()
	if err != nil {
		return err
	}
	after, expectedPorts, scoped, err := resetComposeTarget(t, n)
	if err != nil {
		return err
	}
	compose, err := composeupdate.Runtime(t.engine).DetectComposeCommand()
	if err != nil {
		return err
	}
	path := filepath.Join(containerDataRoot, "docker-compose.yml")
	change, err := readChange(path, after)
	if err != nil {
		return err
	}
	c.page("服务管理", "重置配置")
	if change.exists && change.before == change.after {
		fmt.Println("Compose 配置已是当前标准模板，无需重置")
		return nil
	}
	fields := []ui.CardField{
		{Label: "配置文件", Value: path},
		{Label: "容器", Value: t.name, Detail: engineTitle(t.engine) + " · " + t.image},
		{Label: "保留", Value: "容器名称、镜像、当前 TCP 端口映射和网络模式"},
		{Label: "移除", Value: "额外服务、环境变量、自定义挂载、注释及其他自定义 Compose 配置"},
		{Label: "挂载路径", Value: "配置目录、静态目录、证书库和验证目录改为当前标准路径"},
	}
	if len(scoped) > 0 {
		fields = append(fields, ui.CardField{Label: "监听地址", Value: "指定地址将改为所有接口发布", Detail: strings.Join(scoped, "、")})
	}
	if n.mode != "" && n.mode != "host" && n.mode != "bridge" {
		fields = append(fields, ui.CardField{Label: "网络模式", Value: "自定义网络 " + n.mode + " 将改为默认网络"})
	}
	ui.PrintWarningCard("重置容器配置", fields...)
	fmt.Println()
	printContainerDiff(change)
	fmt.Println()
	label := "确认重置 " + t.name + " 的 Compose 配置并重建容器？原文件将先备份"
	if len(scoped) > 0 {
		label = "确认重置并改为所有接口发布端口？重建期间服务会短暂中断，原文件将先备份"
	}
	if err := c.confirm(label); err != nil {
		return err
	}
	store := storage.BackupStore{Root: filepath.Dir(containerDataRoot), Module: "nginx"}
	if change.exists {
		if _, err := store.Snapshot(change.path); err != nil {
			return err
		}
	}
	stop := c.v.WatchInterrupt()
	defer stop()
	return t.commitConfigs([]configChange{change}, func(restore bool) error {
		if err := composeupdate.RunCompose(compose, containerDataRoot, append([]string{"-f", path}, "up", "-d", "--no-deps", "--force-recreate", "nginx")...); err != nil {
			return err
		}
		fresh := t
		id, err := output(t.engine, "inspect", "--format", "{{.Id}}", t.name)
		if err != nil {
			return err
		}
		fresh.id = id
		if err = fresh.checkMount(); err != nil {
			return err
		}
		if _, err = output(t.engine, "exec", fresh.id, "nginx", "-t"); err != nil {
			return err
		}
		if !restore {
			live, err := fresh.network()
			if err != nil {
				return err
			}
			if n.mode == "host" {
				if live.mode != "host" {
					return fmt.Errorf("重建后的容器不是 host 网络模式")
				}
			} else if !live.matches(expectedPorts) {
				return fmt.Errorf("重建后的端口映射与预期不一致")
			}
			fmt.Println("容器配置已重置")
			printNetworkOverview(live)
		}
		if onSelect != nil {
			onSelect(fresh)
		}
		return nil
	})
}
