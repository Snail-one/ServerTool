package ssl

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"snail_tool/internal/storage"
)

var acmeRefURL = "https://api.github.com/repos/acmesh-official/acme.sh/git/ref/heads/"

func checkedCommit(value string) (string, error) {
	if raw, err := hex.DecodeString(value); err != nil || len(raw) != 20 {
		return "", fmt.Errorf("acme.sh 提交 SHA 无效")
	}
	return strings.ToLower(value), nil
}

func remoteCommit(ctx context.Context, git string) (string, error) {
	if git != "" {
		ref := "refs/heads/" + acmeRepoBranch
		cmd := exec.CommandContext(ctx, git, "ls-remote", "--exit-code", "--refs", acmeRepoURL, ref)
		cmd.Env = acmeUpdateEnv(append(os.Environ(), "GIT_TERMINAL_PROMPT=0"))
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("查询 acme.sh 远程提交失败：%w", err)
		}
		fields := strings.Fields(string(out))
		if len(fields) != 2 || fields[1] != ref {
			return "", fmt.Errorf("acme.sh 远程分支响应异常")
		}
		return checkedCommit(fields[0])
	}
	client, err := acmeUpdateHTTPClient()
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, acmeRefURL+acmeRepoBranch, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("查询 acme.sh 远程提交失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("查询 acme.sh 远程提交失败：HTTP %s", resp.Status)
	}
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&ref); err != nil {
		return "", fmt.Errorf("解析 acme.sh 远程提交失败：%w", err)
	}
	return checkedCommit(ref.Object.SHA)
}

// The staged updater copies program files, not .git. A checkout's HEAD can
// therefore differ from the installed program. Exclude mutable account state.
func programDigest() (string, error) {
	digest := sha256.New()
	for _, name := range acmeProgramEntries() {
		root := filepath.Join(AcmeHome, name)
		if _, err := os.Lstat(root); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			data, exists, err := storage.ReadRegularFile(path)
			if err != nil {
				return err
			}
			if !exists {
				return fmt.Errorf("找不到程序文件 %s", path)
			}
			fmt.Fprintf(digest, "%s\x00%x\n", path, sha256.Sum256(data))
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%x", digest.Sum(nil)), nil
}

func revisionPath() string { return filepath.Join(AcmeHome, ".snailtool-revision") }

func installedRevisionMatches(commit string) (bool, error) {
	data, exists, err := storage.ReadRegularFile(revisionPath())
	if err != nil || !exists {
		return false, err
	}
	saved, digest, ok := strings.Cut(strings.TrimSpace(string(data)), " ")
	if !ok || saved != commit {
		return false, nil
	}
	actual, err := programDigest()
	return actual == digest, err
}

func saveRevision(commit string) error {
	digest, err := programDigest()
	if err != nil {
		return err
	}
	return storage.AtomicWriteFile(revisionPath(), []byte(commit+" "+digest+"\n"), storage.AtomicWriteOptions{Mode: 0600, ForceMode: true})
}
