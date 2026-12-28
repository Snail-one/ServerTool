package ssl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	configproxy "snail_tool/internal/configuration/proxy"
	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/tempguard"
)

const (
	autoUpdateCronMarker = "# ServerTool acme.sh auto update\n"
	autoUpdateSchedule   = "17 4 * * 0"
)

var (
	autoUpdateCronDisabled = autoUpdateCronMarker + "# disabled\n"
	autoUpdateBinary       = func() (string, error) { return serverBinaryForCron("自动更新") }
)

func updateProxyURL() string {
	account, err := system.CurrentTargetUser()
	if err == nil {
		if proxyURL, ok := configproxy.CurrentProxyURL(account); ok {
			return proxyURL
		}
	}
	for _, name := range []string{"http_proxy", "https_proxy", "HTTP_PROXY", "HTTPS_PROXY"} {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value
		}
	}
	return ""
}

func acmeUpdateEnv(base []string) []string {
	proxyURL := updateProxyURL()
	if proxyURL == "" {
		return base
	}
	env := make([]string, 0, len(base)+4)
	for _, item := range base {
		name, _, _ := strings.Cut(item, "=")
		switch strings.ToLower(name) {
		case "http_proxy", "https_proxy":
			continue
		}
		env = append(env, item)
	}
	return append(env,
		"http_proxy="+proxyURL,
		"https_proxy="+proxyURL,
		"HTTP_PROXY="+proxyURL,
		"HTTPS_PROXY="+proxyURL,
	)
}

func acmeUpdateHTTPClient(proxyURL string) (*http.Client, error) {
	if proxyURL == "" || acmeHTTPClient != defaultAcmeHTTPClient {
		return acmeHTTPClient, nil
	}
	parsed, err := url.Parse(proxyURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("配置的更新代理地址无效")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(parsed)
	// HTTPS CONNECT failures otherwise surface as generic transport errors.
	transport.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, resp *http.Response) error {
		if resp.StatusCode != http.StatusOK && !retryHTTPStatus(resp.StatusCode) {
			return fmt.Errorf("%w：HTTP %d", errProxyRejected, resp.StatusCode)
		}
		return nil
	}
	return &http.Client{Timeout: acmeHTTPClient.Timeout, Transport: transport}, nil
}

// AutoUpdateStatus reports whether the weekly acme.sh program update task is enabled.
func AutoUpdateStatus() (enabled, exists bool, err error) {
	data, present, err := storage.ReadRegularFile(AcmeUpdateCronPath)
	if err != nil {
		return false, false, err
	}
	if !present {
		return false, false, nil
	}
	if string(data) == autoUpdateCronDisabled {
		return false, true, nil
	}
	return validCronJob(string(data), autoUpdateCronMarker, autoUpdateSchedule, "update-acme"), true, nil
}

func EnableAutoUpdate() error {
	if _, err := AcmeBinary(); err != nil {
		return err
	}
	bin, err := autoUpdateBinary()
	if err != nil {
		return err
	}
	job := autoUpdateCronMarker + "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n" +
		fmt.Sprintf("%s root %s update-acme\n", autoUpdateSchedule, bin)
	return storage.AtomicWriteFile(AcmeUpdateCronPath, []byte(job), storage.AtomicWriteOptions{Mode: 0644, ForceMode: true})
}

func DisableAutoUpdate() error {
	return storage.AtomicWriteFile(AcmeUpdateCronPath, []byte(autoUpdateCronDisabled), storage.AtomicWriteOptions{Mode: 0644, ForceMode: true})
}

type AutoUpdateState struct {
	Commit  string `json:"commit,omitempty"`
	Skipped bool   `json:"skipped,omitempty"`
	Time    string `json:"time"`
	Method  string `json:"method"`
	Success bool   `json:"success"`
	Version string `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`
}

func ReadAutoUpdateState() (AutoUpdateState, bool, error) {
	data, exists, err := storage.ReadRegularFile(AcmeUpdateStatePath)
	if err != nil || !exists {
		return AutoUpdateState{}, false, err
	}
	var state AutoUpdateState
	if err := json.Unmarshal(data, &state); err != nil {
		return AutoUpdateState{}, false, fmt.Errorf("解析 acme.sh 自动更新状态失败：%w", err)
	}
	return state, true, nil
}

func WriteAutoUpdateState(state AutoUpdateState) error {
	state.Error = strings.Join(strings.Fields(state.Error), " ")
	if runes := []rune(state.Error); len(runes) > 300 {
		state.Error = string(runes[:300]) + "…"
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if err := storage.EnsurePrivateDir(filepath.Dir(AcmeUpdateStatePath)); err != nil {
		return err
	}
	return storage.AtomicWriteFile(AcmeUpdateStatePath, append(data, '\n'), storage.AtomicWriteOptions{Mode: 0600, ForceMode: true})
}

// UpdateAcme updates the installed acme.sh program using git when an existing
// repository and git are available, otherwise the official source archive.
// New files are staged and validated first; failures restore the old files.
func UpdateAcme() (state AutoUpdateState, err error) {
	if _, err := AcmeBinary(); err != nil {
		return state, fmt.Errorf("请先安装 acme.sh：%w", err)
	}
	state.Method = "源码归档"
	git := ""
	if info, e := os.Lstat(filepath.Join(AcmeHome, ".git")); e == nil && info.IsDir() {
		if path, e := exec.LookPath("git"); e == nil {
			git = path
			state.Method = "git 仓库"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), acmeGitTimeout)
	defer cancel()
	commit, err := remoteCommit(ctx, git)
	if err != nil {
		return state, err
	}
	matches, err := installedRevisionMatches(commit)
	if err != nil {
		return state, err
	}
	if matches {
		version, err := AcmeVersion()
		if err == nil {
			state.Version = version
			state.Skipped = true
			state.Commit = commit
			return state, nil
		}
	}
	release, err := tempguard.Use()
	if err != nil {
		return state, err
	}
	defer release()
	if _, err := prepareWorker(); err != nil {
		return state, err
	}
	staging, err := os.MkdirTemp("", "servertool-acme-update-*")
	if err != nil {
		return state, fmt.Errorf("创建 acme.sh 更新临时目录失败：%w", err)
	}
	defer os.RemoveAll(staging)
	root := staging
	if git != "" {
		err = syncAcmeGit(ctx, git, staging, commit)
	} else {
		root, err = downloadAcmeArchive(staging, commit)
	}
	if err != nil {
		return state, err
	}
	state.Version, err = activateAcmeStage(root, staging, commit)
	if err == nil {
		state.Commit = commit
	}
	return state, err
}

func activateAcmeStage(root, workDir, commit string) (string, error) {
	stageScript := filepath.Join(root, "acme.sh")
	info, err := os.Lstat(stageScript)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("更新内容中未找到普通的 acme.sh 脚本")
	}
	type savedEntry struct {
		name    string
		existed bool
	}
	backupDir := filepath.Join(workDir, ".backup")
	if err := storage.EnsurePrivateDir(backupDir); err != nil {
		return "", err
	}
	var saved []savedEntry
	for _, name := range append(acmeProgramEntries(), filepath.Base(revisionPath())) {
		source := filepath.Join(AcmeHome, name)
		existing, err := os.Lstat(source)
		if os.IsNotExist(err) {
			saved = append(saved, savedEntry{name: name})
			continue
		}
		if err != nil {
			return "", err
		}
		if existing.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("拒绝更新软链接路径：%s", source)
		}
		if err := copyAcmeEntry(source, filepath.Join(backupDir, name)); err != nil {
			return "", fmt.Errorf("备份 acme.sh 失败：%w", err)
		}
		saved = append(saved, savedEntry{name: name, existed: true})
	}
	restore := func() error {
		var result error
		for _, item := range saved {
			target := filepath.Join(AcmeHome, item.name)
			if current, err := os.Lstat(target); err == nil {
				if current.IsDir() && current.Mode()&os.ModeSymlink == 0 {
					if err := os.RemoveAll(target); err != nil {
						result = errors.Join(result, err)
						continue
					}
				} else if err := os.Remove(target); err != nil {
					result = errors.Join(result, err)
					continue
				}
			} else if !os.IsNotExist(err) {
				result = errors.Join(result, err)
				continue
			}
			if item.existed {
				if err := copyAcmeEntry(filepath.Join(backupDir, item.name), target); err != nil {
					result = errors.Join(result, err)
				}
			}
		}
		return result
	}
	rollback := func(cause error) error {
		if restoreErr := restore(); restoreErr != nil {
			return fmt.Errorf("acme.sh 更新失败：%w；恢复旧版本失败：%v", cause, restoreErr)
		}
		return fmt.Errorf("acme.sh 更新失败，已恢复旧版本：%w", cause)
	}
	if err := publishAcme(root); err != nil {
		return "", rollback(err)
	}
	published, err := os.Lstat(filepath.Join(AcmeHome, "acme.sh"))
	if err != nil || !published.Mode().IsRegular() || published.Mode()&os.ModeSymlink != 0 || published.Mode().Perm()&0111 == 0 {
		return "", rollback(fmt.Errorf("更新后的 acme.sh 不是可执行的普通文件"))
	}
	if _, err := AcmeBinary(); err != nil {
		return "", rollback(fmt.Errorf("更新后的 acme.sh 不可执行：%w", err))
	}
	version, err := AcmeVersion()
	if err != nil {
		return "", rollback(fmt.Errorf("更新后无法读取 acme.sh 版本：%w", err))
	}
	if err := saveRevision(commit); err != nil {
		return "", rollback(fmt.Errorf("写入 acme.sh 提交记录失败：%w", err))
	}
	return version, nil
}
