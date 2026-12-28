package ssl

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"snail_tool/internal/log"
	"snail_tool/internal/nginx/common"
	"snail_tool/internal/storage"
	"snail_tool/internal/tempguard"
)

const (
	cronMarker   = "# ServerTool nginx acme.sh\n"
	disabledCron = cronMarker + "# disabled\n"

	maxAcmeArchiveSize = 16 << 20
	maxAcmeExtractSize = 64 << 20
	acmeSubfolders     = "dnsapi deploy notify"
)

var (
	acmeRepoURL           = "https://github.com/acmesh-official/acme.sh.git"
	acmeRepoBranch        = "master"
	acmeGitTimeout        = 5 * time.Minute
	acmeArchiveURL        = "https://github.com/acmesh-official/acme.sh/archive/"
	defaultAcmeHTTPClient = &http.Client{Timeout: 2 * time.Minute}
	acmeHTTPClient        = defaultAcmeHTTPClient
)

// DefaultProvider is the ACME CA used when no explicit provider is chosen.
const DefaultProvider = "letsencrypt"

// Provider describes an ACME certificate authority supported by acme.sh.
type Provider struct {
	Name  string
	Label string
	Hint  string
}

var acmeProviders = []Provider{
	{"letsencrypt", "Let's Encrypt", "免费 DV 证书，默认提供商，支持 HTTP / DNS 验证"},
	{"zerossl", "ZeroSSL", "免费 DV 证书，acme.sh 会按账户邮箱注册"},
	{"google", "Google Trust Services", "Google 公共 ACME CA，部分场景需要 EAB 凭据"},
	{"buypass", "Buypass", "Buypass Go SSL 免费证书"},
	{"sslcom", "SSL.com", "SSL.com DV 证书，部分场景需要 EAB 凭据"},
}

// Providers returns the built-in certificate providers in display order.
func Providers() []Provider {
	return append([]Provider(nil), acmeProviders...)
}

// ResolveProvider validates a provider short name or custom ACME directory URL.
func ResolveProvider(value string) (Provider, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		value = DefaultProvider
	}
	if strings.EqualFold(value, "ssl.com") {
		value = "sslcom"
	}
	for _, provider := range acmeProviders {
		if strings.EqualFold(provider.Name, value) {
			return provider, nil
		}
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return Provider{}, fmt.Errorf("不支持的证书提供商：%s", value)
	}
	return Provider{Name: value, Label: value, Hint: "自定义 ACME 服务器"}, nil
}

// ProviderLabel returns a human-readable name for a stored provider value.
func ProviderLabel(value string) string {
	if value == "" {
		return ""
	}
	if provider, err := ResolveProvider(value); err == nil {
		return provider.Label
	}
	return value
}

func AcmeBinary() (string, error) {
	bin, err := exec.LookPath(filepath.Join(AcmeHome, "acme.sh"))
	if err != nil {
		return "", fmt.Errorf("请先在 Nginx → SSL 证书管理 → 更多配置 中安装 acme.sh")
	}
	return bin, nil
}

func AcmeVersion() (string, error) {
	data, exists, err := storage.ReadRegularFile(filepath.Join(AcmeHome, "acme.sh"))
	if err != nil {
		return "", err
	}
	if !exists {
		return "", fmt.Errorf("acme.sh 未安装")
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		value, ok := strings.CutPrefix(line, "VER=")
		if !ok {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if value != "" {
			return value, nil
		}
	}
	return "", fmt.Errorf("未找到 acme.sh 版本信息")
}

func GitAvailable() bool {
	_, err := exec.LookPath("git")
	return err == nil
}

func syncAcmeGit(ctx context.Context, git, dir, ref string) error {
	if err := runAcmeGit(ctx, git, dir, "init", "-q"); err != nil {
		return err
	}
	_ = runAcmeGit(ctx, git, dir, "remote", "remove", "origin")
	if err := runAcmeGit(ctx, git, dir, "remote", "add", "origin", acmeRepoURL); err != nil {
		return err
	}
	label := ref + " 分支"
	if ref != acmeRepoBranch {
		label = "提交 " + ref
	}
	log.Info("正在通过 git 获取 acme.sh 官方仓库 " + label)
	log.Info("执行：git -C " + dir + " fetch --depth 1 origin " + ref)
	if err := runAcmeGit(ctx, git, dir, "fetch", "--depth", "1", "origin", ref); err != nil {
		return err
	}
	log.Info("执行：git -C " + dir + " checkout -q -f -B " + acmeRepoBranch + " FETCH_HEAD")
	if err := runAcmeGit(ctx, git, dir, "checkout", "-q", "-f", "-B", acmeRepoBranch, "FETCH_HEAD"); err != nil {
		return err
	}
	script := filepath.Join(dir, "acme.sh")
	info, err := os.Lstat(script)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("acme.sh 仓库中未找到 acme.sh 脚本")
	}
	if err := os.Chmod(script, 0755); err != nil {
		return fmt.Errorf("设置 acme.sh 文件权限失败：%w", err)
	}
	return nil
}

// InstallAcme clones or updates the official acme.sh repository into AcmeHome
// with git. Existing account files and certificates in AcmeHome are preserved.
func InstallAcme() error {
	git, err := exec.LookPath("git")
	if err != nil {
		return fmt.Errorf("未找到 git，请先安装 git 后再安装或更新 acme.sh")
	}
	release, err := tempguard.Use()
	if err != nil {
		return err
	}
	defer release()
	if _, err := prepareWorker(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), acmeGitTimeout)
	defer cancel()
	if err := syncAcmeGit(ctx, git, AcmeHome, acmeRepoBranch); err != nil {
		return err
	}
	out, err := exec.CommandContext(ctx, git, "-C", AcmeHome, "rev-parse", "HEAD").Output()
	if err != nil {
		return err
	}
	sha, err := checkedCommit(strings.TrimSpace(string(out)))
	if err != nil {
		return err
	}
	return saveRevision(sha)
}

func runAcmeGit(ctx context.Context, git, dir string, args ...string) error {
	full := append([]string{"-C", dir, "-c", "core.hooksPath=/dev/null"}, args...)
	cmd := exec.CommandContext(ctx, git, full...)
	cmd.Env = acmeUpdateEnv(append(os.Environ(), "GIT_TERMINAL_PROMPT=0"))
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("git %s 超时", args[0])
	}
	if msg := strings.TrimSpace(string(out)); msg != "" {
		return fmt.Errorf("git %s 失败：%w：%s", args[0], err, msg)
	}
	return fmt.Errorf("git %s 失败：%w", args[0], err)
}

func downloadAcmeArchive(staging, commit string) (string, error) {
	if commit == "" {
		commit = "refs/heads/" + acmeRepoBranch
	}
	archiveURL := acmeArchiveURL + commit + ".tar.gz"
	log.Info("正在下载 acme.sh 源码归档：" + archiveURL)
	req, err := http.NewRequest(http.MethodGet, archiveURL, nil)
	if err != nil {
		return "", err
	}
	client, err := acmeUpdateHTTPClient()
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载 acme.sh 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载 acme.sh 失败: HTTP %s", resp.Status)
	}
	if resp.ContentLength > maxAcmeArchiveSize {
		return "", fmt.Errorf("acme.sh 归档超过大小限制")
	}
	archive, err := io.ReadAll(io.LimitReader(resp.Body, maxAcmeArchiveSize+1))
	if err != nil {
		return "", fmt.Errorf("下载 acme.sh 失败: %w", err)
	}
	if len(archive) > maxAcmeArchiveSize {
		return "", fmt.Errorf("acme.sh 归档超过大小限制")
	}
	log.Info(fmt.Sprintf("源码归档下载完成（%d 字节），正在解压并安装 acme.sh", len(archive)))
	return extractAcmeArchive(archive, staging)
}

// InstallAcmeFromArchive downloads the official acme.sh source archive into
// AcmeHome when git is unavailable. Existing account files remain intact.
func InstallAcmeFromArchive() error {
	release, err := tempguard.Use()
	if err != nil {
		return err
	}
	defer release()
	staging, err := os.MkdirTemp("", "servertool-acme-*")
	if err != nil {
		return fmt.Errorf("创建 acme.sh 临时目录失败: %w", err)
	}
	defer os.RemoveAll(staging)
	// Manual installation remains available when the GitHub API is unavailable.
	commit, lookupErr := remoteCommit(context.Background(), "")
	root, err := downloadAcmeArchive(staging, commit)
	if err != nil {
		return err
	}
	if err := publishAcme(root); err != nil {
		return err
	}
	if lookupErr != nil {
		return storage.RemoveRegularFile(revisionPath())
	}
	return saveRevision(commit)
}

func extractAcmeArchive(archive []byte, staging string) (string, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return "", fmt.Errorf("解析 acme.sh 归档失败: %w", err)
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	root := ""
	written := int64(0)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("解析 acme.sh 归档失败: %w", err)
		}
		// GitHub source archives include a PAX global header before the
		// actual entries. It is metadata, not a file to extract.
		if header.Typeflag == tar.TypeXGlobalHeader || header.Typeflag == tar.TypeXHeader {
			continue
		}
		name := filepath.Clean(strings.TrimPrefix(header.Name, "./"))
		if name == "." || name == "" || filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(os.PathSeparator)) {
			return "", fmt.Errorf("acme.sh 归档包含不安全路径：%s", header.Name)
		}
		parts := strings.Split(name, string(os.PathSeparator))
		if root == "" {
			root = filepath.Join(staging, parts[0])
		}
		target := filepath.Join(staging, name)
		if target != staging && !strings.HasPrefix(target, staging+string(os.PathSeparator)) {
			return "", fmt.Errorf("acme.sh 归档包含不安全路径：%s", header.Name)
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0755); err != nil {
				return "", fmt.Errorf("创建 acme.sh 目录失败: %w", err)
			}
		case tar.TypeReg, tar.TypeRegA:
			written += header.Size
			if written > maxAcmeExtractSize {
				return "", fmt.Errorf("acme.sh 解压内容超过大小限制")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return "", fmt.Errorf("创建 acme.sh 目录失败: %w", err)
			}
			mode := os.FileMode(0644)
			if header.FileInfo().Mode().Perm()&0111 != 0 || name == filepath.Join(parts[0], "acme.sh") {
				mode = 0755
			}
			file, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return "", fmt.Errorf("解压 acme.sh 文件失败: %w", err)
			}
			_, copyErr := io.Copy(file, io.LimitReader(reader, header.Size))
			closeErr := file.Close()
			if copyErr != nil {
				return "", fmt.Errorf("解压 acme.sh 文件失败: %w", copyErr)
			}
			if closeErr != nil {
				return "", fmt.Errorf("解压 acme.sh 文件失败: %w", closeErr)
			}
			if err := os.Chmod(target, mode); err != nil {
				return "", fmt.Errorf("设置 acme.sh 文件权限失败: %w", err)
			}
		default:
			return "", fmt.Errorf("acme.sh 归档包含不支持的文件类型：%s", header.Name)
		}
	}
	if root == "" {
		return "", fmt.Errorf("acme.sh 归档为空")
	}
	if info, err := os.Stat(filepath.Join(root, "acme.sh")); err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("acme.sh 归档中未找到 acme.sh 脚本")
	}
	return root, nil
}

func acmeProgramEntries() []string {
	entries := []string{"acme.sh", "acme.sh.completion"}
	return append(entries, strings.Fields(acmeSubfolders)...)
}

func publishAcme(root string) error {
	if _, err := prepareWorker(); err != nil {
		return err
	}
	for _, name := range acmeProgramEntries() {
		source := filepath.Join(root, name)
		info, err := os.Lstat(source)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("检查 acme.sh 文件失败: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("acme.sh 归档包含软链接，已停止安装: %s", name)
		}
		if err := copyAcmeEntry(source, filepath.Join(AcmeHome, name)); err != nil {
			return err
		}
	}
	return nil
}

func copyAcmeEntry(source, target string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return fmt.Errorf("读取 acme.sh 文件失败: %w", err)
	}
	if info.IsDir() {
		if err := storage.EnsurePrivateDir(target); err != nil {
			return err
		}
		if err := os.Chmod(target, 0755); err != nil {
			return err
		}
		entries, err := os.ReadDir(source)
		if err != nil {
			return fmt.Errorf("读取 acme.sh 目录失败: %w", err)
		}
		for _, entry := range entries {
			if err := copyAcmeEntry(filepath.Join(source, entry.Name()), filepath.Join(target, entry.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("acme.sh 文件类型不受支持: %s", source)
	}
	data, _, err := storage.ReadRegularFile(source)
	if err != nil {
		return err
	}
	mode := os.FileMode(0644)
	if info.Mode().Perm()&0111 != 0 || filepath.Base(target) == "acme.sh" {
		mode = 0755
	}
	return storage.AtomicWriteFile(target, data, storage.AtomicWriteOptions{Mode: mode, ForceMode: true})
}

// Issue requests a certificate from the default provider (Let's Encrypt).
func Issue(domainName, method, zone, token, email string) error {
	return IssueWithProvider(domainName, method, zone, token, email, DefaultProvider)
}

// IssueOptions contains all parameters for issuing a certificate.
type IssueOptions struct {
	Domain      string
	Webroot     string // HTTP-01 directory selected for this instance
	Method      string // "http" or "dns"
	Email       string
	Provider    string // ACME CA short name or directory URL
	DNSProvider string // acme.sh DNS plugin script, e.g. dns_cf
	DNSValues   map[string]string
}

// IssueWithOptions requests a certificate using the given CA and DNS plugin.
func IssueWithOptions(options IssueOptions) error {
	selected, err := ResolveProvider(options.Provider)
	if err != nil {
		return err
	}
	domainName := strings.ToLower(strings.TrimSpace(options.Domain))
	if !common.Domain(strings.TrimPrefix(domainName, "*.")) {
		return fmt.Errorf("域名无效")
	}
	base := strings.TrimPrefix(domainName, "*.")
	args := []string{"--issue", "--server", selected.Name, "--keylength", "ec-256", "-d", domainName}
	var env []string
	switch options.Method {
	case "http":
		if domainName != base {
			return fmt.Errorf("HTTP 验证不支持泛域名")
		}
		root := options.Webroot
		if root == "" {
			root = AcmeWebroot
		}
		if !common.PathOK(root) {
			return fmt.Errorf("HTTP-01 验证目录无效")
		}
		if err := prepareWebroot(root); err != nil {
			return err
		}
		args = append(args, "--webroot", root)
	case "dns":
		dnsProvider, err := ResolveDNSProvider(options.DNSProvider)
		if err != nil {
			return err
		}
		env, err = dnsProvider.Env(options.DNSValues)
		if err != nil {
			return err
		}
		args = append(args, "--dns", dnsProvider.Script)
		if dnsProvider.DNSSleep > 0 {
			args = append(args, "--dnssleep", fmt.Sprintf("%d", dnsProvider.DNSSleep))
		}
		if domainName != base {
			args = append(args, "-d", base)
		}
	default:
		return fmt.Errorf("不支持的验证方式")
	}
	args = append(args, "--accountemail", options.Email)
	return issuePrepared(domainName, env, args)
}

// IssueWithProvider requests a certificate from the selected ACME provider
// using Cloudflare DNS verification when method is "dns".
func IssueWithProvider(domainName, method, zone, token, email, provider string) error {
	options := IssueOptions{
		Domain:   domainName,
		Method:   method,
		Email:    email,
		Provider: provider,
	}
	if method == "dns" {
		options.DNSProvider = "dns_cf"
		options.DNSValues = map[string]string{
			"CF_Zone_ID": zone,
			"CF_Token":   token,
		}
	}
	return IssueWithOptions(options)
}

func issuePrepared(domainName string, env, args []string) error {
	if err := RunAcme(env, args...); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 2 {
			return fmt.Errorf("acme.sh 签发失败：%w", err)
		}
		fmt.Println("acme.sh 跳过重复签发，将使用已有证书")
	}
	return RunAcme(nil, "--install-cert", "-d", domainName, "--ecc", "--fullchain-file", stagePath(domainName, ".cer"), "--key-file", stagePath(domainName, ".key"), "--reloadcmd", ":")
}

func RenewalStatus() (enabled bool, exists bool, err error) {
	data, present, err := storage.ReadRegularFile(CronPath)
	if err != nil {
		return false, false, err
	}
	if !present {
		return false, false, nil
	}
	if string(data) == disabledCron {
		return false, true, nil
	}
	return validCronJob(string(data), cronMarker, "23 3 * * *", "renew-certificates"), true, nil
}

func validCronJob(data, marker, schedule, command string) bool {
	if !strings.HasPrefix(data, marker) || !strings.HasSuffix(data, "\n") {
		return false
	}
	jobs := 0
	for line := range strings.SplitSeq(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "PATH=") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 8 || strings.Join(fields[:5], " ") != schedule || fields[5] != "root" || !common.PathOK(fields[6]) || fields[7] != command {
			return false
		}
		jobs++
	}
	return jobs == 1
}

func serverBinaryForCron(requirement string) (string, error) {
	bin, err := os.Executable()
	if err != nil {
		return "", err
	}
	if !common.PathOK(bin) {
		return "", fmt.Errorf("无效的 ServerTool 路径 %q", bin)
	}
	if os.Geteuid() == 0 {
		for p := bin; p != "/"; p = filepath.Dir(p) {
			info, e := os.Lstat(p)
			if e != nil {
				return "", e
			}
			if info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0022 != 0 || info.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("%s要求 ServerTool 安装在 root 控制的路径：%s", requirement, p)
			}
		}
	}
	return bin, nil
}

func EnableRenewal() error {
	_, err := AcmeBinary()
	if err != nil {
		return err
	}
	if _, err := prepareWorker(); err != nil {
		return err
	}
	bin, err := serverBinaryForCron("自动续签")
	if err != nil {
		return err
	}
	job := cronMarker + "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n" +
		fmt.Sprintf("23 3 * * * root %s renew-certificates\n", bin)
	return storage.AtomicWriteFile(CronPath, []byte(job), storage.AtomicWriteOptions{Mode: 0644, ForceMode: true})
}

func DisableRenewal() error {
	return storage.AtomicWriteFile(CronPath, []byte(disabledCron), storage.AtomicWriteOptions{Mode: 0644, ForceMode: true})
}
