package nginx

import (
	"os"
	"path/filepath"
	"testing"

	"snail_tool/internal/nginx/ssl"
)

func TestSSLInfoFieldsShowAcmeAndRenewalStatus(t *testing.T) {
	previousHome := ssl.AcmeHome
	ssl.AcmeHome = t.TempDir()
	t.Cleanup(func() { ssl.AcmeHome = previousHome })
	t.Setenv("PATH", t.TempDir())

	fields := sslInfoFields(nil, false, false, false)
	if len(fields) != 5 || fields[0].Label != "证书数量" || fields[0].Value != "0 张" {
		t.Fatalf("unexpected fields: %+v", fields)
	}
	if fields[1].Label != "acme.sh" || fields[1].Value != "未安装" || fields[1].Detail != "按 i 从官方仓库安装" {
		t.Fatalf("unexpected acme field: %+v", fields[1])
	}
	if fields[2].Label != "自动续签" || fields[2].Value != "未启用" {
		t.Fatalf("unexpected renewal field: %+v", fields[2])
	}
	if fields[3].Label != "cron" || fields[3].Value != "未安装" || fields[3].Detail != "按 c 安装 cron 自动续签依赖" {
		t.Fatalf("unexpected cron field: %+v", fields[3])
	}

	path := filepath.Join(ssl.AcmeHome, "acme.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	fields = sslInfoFields(nil, true, true, true)
	if fields[1].Value != "已安装" || fields[1].Detail == "" {
		t.Fatalf("unexpected installed acme field: %+v", fields[1])
	}
	if fields[2].Value != "已启用" {
		t.Fatalf("unexpected enabled renewal field: %+v", fields[2])
	}
	if fields[3].Value != "已安装" {
		t.Fatalf("unexpected installed cron field: %+v", fields[3])
	}
}
