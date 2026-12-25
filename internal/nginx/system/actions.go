package system

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"snail_tool/internal/storage"
)

type certAction struct{ Kind, Target string }

var containerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
var serviceName = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.:@-]*\.service$`)

func shellArg(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }

func (a certAction) command() (string, error) {
	target := a.Target
	switch a.Kind {
	case "nginx":
		if target == "" {
			return reloadHook, nil
		}
	case "docker", "podman", "docker-nginx", "podman-nginx":
		if containerName.MatchString(target) {
			engine, _, graceful := strings.Cut(a.Kind, "-")
			if graceful {
				prefix := engine + " exec " + target + " nginx "
				return prefix + "-t && " + prefix + "-s reload", nil
			}
			return engine + " restart " + target, nil
		}
	case "reload", "restart":
		if serviceName.MatchString(target) {
			return "systemctl " + a.Kind + " " + target, nil
		}
	case "script":
		if pathOK(target) {
			return shellArg(target), nil
		}
	case "command":
		if strings.TrimSpace(target) != "" && !strings.ContainsAny(target, "\r\n\x00") {
			return "/bin/sh -c " + shellArg(target), nil
		}
	}
	return "", fmt.Errorf("无效的证书动作 %q %q", a.Kind, target)
}

func (a certAction) label() string {
	switch a.Kind {
	case "nginx":
		return "检查并重载宿主机 Nginx"
	case "docker", "podman":
		return "重启 " + a.Kind + " 容器 " + a.Target
	case "docker-nginx", "podman-nginx":
		return "检查并重载 " + strings.TrimSuffix(a.Kind, "-nginx") + " 容器内 Nginx  " + a.Target
	case "reload":
		return "重载服务 " + a.Target
	case "restart":
		return "重启服务 " + a.Target
	case "script":
		return "执行脚本 " + a.Target
	default:
		return "执行命令 " + a.Target
	}
}

// Keep the editable list and executable hook in one atomic file. The hook
// continues to work even when the ServerTool binary is updated or removed.
const actionHeader = "#!/bin/sh\n# ServerTool certificate actions "
const reloadHook = "nginx -t && ( ! systemctl is-active --quiet nginx || systemctl reload nginx )"

func renderActions(actions []certAction) ([]byte, error) {
	raw, err := json.Marshal(actions)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s%s\n", actionHeader, raw)
	b.WriteString("if [ \"$SNAIL_ACME_BIND_ONLY\" = 1 ]; then exit 0; fi\ncd / || exit 1\nstatus=0\n")
	for i, a := range actions {
		cmd, err := a.command()
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "if ( %s ); then\n  echo '证书动作 %d 成功'\nelse\n  echo '证书动作 %d 失败' >&2\n  status=1\nfi\n", cmd, i+1, i+1)
	}
	b.WriteString("exit \"$status\"\n")
	return b.Bytes(), nil
}

func (m manager) actionPath(name string) string {
	return filepath.Join(m.certDir(name), "after-install.sh")
}
func (m manager) hookCommand(name string) string { return "/bin/sh " + m.actionPath(name) }

func (m manager) readActions(name string) ([]certAction, bool, error) {
	if !domain(strings.TrimPrefix(name, "*.")) {
		return nil, false, fmt.Errorf("无效域名")
	}
	path := m.actionPath(name)
	data, exists, err := storage.ReadRegularFile(path)
	if err != nil {
		return nil, false, err
	}
	if !exists {
		return []certAction{{Kind: "nginx"}}, false, nil
	}
	var actions []certAction
	meta, _, _ := strings.Cut(strings.TrimPrefix(string(data), actionHeader), "\n")
	if err = json.Unmarshal([]byte(meta), &actions); err != nil {
		return nil, false, fmt.Errorf("无法读取动作列表 %s：%w", path, err)
	}
	expected, err := renderActions(actions)
	if err != nil || !bytes.Equal(data, expected) {
		return nil, false, fmt.Errorf("动作文件被手动修改，已停止操作：%s", path)
	}
	return actions, true, nil
}

func checkActions(actions []certAction) error {
	for _, a := range actions {
		if a.Kind != "script" {
			continue
		}
		if !pathOK(a.Target) {
			return fmt.Errorf("请输入脚本绝对路径")
		}
		info, err := os.Lstat(a.Target)
		if err != nil {
			return err
		}
		if info.Mode().Perm()&0111 == 0 {
			return fmt.Errorf("脚本不可执行：%s", a.Target)
		}
		if err = prepareTarget(a.Target, false); err != nil {
			return err
		}
	}
	return nil
}

func (m manager) writeActions(name string, actions []certAction) error {
	if !domain(strings.TrimPrefix(name, "*.")) {
		return fmt.Errorf("无效域名")
	}
	data, err := renderActions(actions)
	if err != nil {
		return err
	}
	if err = checkActions(actions); err != nil {
		return err
	}
	path := m.actionPath(name)
	if err = prepareTarget(path, true); err != nil {
		return err
	}
	return storage.AtomicWriteFile(path, data, storage.AtomicWriteOptions{Mode: 0600, ForceMode: true})
}

func runActions(actions []certAction) error {
	data, err := renderActions(actions)
	if err != nil {
		return err
	}
	if err = checkActions(actions); err != nil {
		return err
	}
	cmd := exec.Command("/bin/sh", "-c", string(data))
	cmd.Env = append(os.Environ(), "SNAIL_ACME_BIND_ONLY=0")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
