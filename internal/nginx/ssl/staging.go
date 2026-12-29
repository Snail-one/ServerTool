package ssl

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"snail_tool/internal/nginx/common"
)

// A new issue uses the inactive slot so failed attempts never replace the
// current renewal configuration or reuse another provider's credentials.
func stagingDir(slot int) string {
	return filepath.Join(AcmeHome, fmt.Sprintf("staging-%d", slot))
}

func ClearStaging(slot int) error {
	if slot != 1 && slot != 2 {
		return fmt.Errorf("测试目录编号无效")
	}
	info, err := os.Lstat(AcmeHome)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !info.IsDir() {
		return fmt.Errorf("acme.sh 安装目录异常")
	}
	return os.RemoveAll(stagingDir(slot))
}

func StagingPair(o IssueOptions, slot int, renew bool) ([]byte, []byte, error) {
	if (slot != 1 && slot != 2) || !common.Domain(strings.TrimPrefix(o.Domain, "*.")) {
		return nil, nil, fmt.Errorf("测试参数无效")
	}
	dir := stagingDir(slot)
	run := func(env []string, args ...string) error { return runAcmeAt(dir, env, args...) }
	var err error
	if renew {
		err = run(nil, "--renew", "-d", o.Domain, "--ecc", "--force")
	} else {
		if !ValidEmail(o.Email) {
			return nil, nil, fmt.Errorf("邮箱无效")
		}
		if err = ClearStaging(slot); err != nil {
			return nil, nil, err
		}
		prepare := func(root string) error {
			owner, e := prepareWorkerAt(dir)
			if e != nil {
				return e
			}
			return prepareChallengeDir(root, owner)
		}
		err = issueWith(o, CertificateProbeURL, prepare, func(_ string, env, args []string) error {
			return run(env, append(args, "--force")...)
		})
	}
	if err != nil {
		return nil, nil, fmt.Errorf("Staging 验证或签发失败：%w", err)
	}
	cert, key := filepath.Join(dir, "test.cer"), filepath.Join(dir, "test.key")
	if err = run(nil, "--install-cert", "-d", o.Domain, "--ecc", "--fullchain-file", cert, "--key-file", key, "--reloadcmd", ":"); err != nil {
		return nil, nil, err
	}
	return readPair(cert, key)
}
