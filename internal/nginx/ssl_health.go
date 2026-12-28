package nginx

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/ui"
)

func cronHealth() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := os.Stat("/run/systemd/system"); err == nil {
		for _, unit := range []string{"cron.service", "crond.service", "cronie.service"} {
			data, err := exec.CommandContext(ctx, "systemctl", "show", unit, "-p", "LoadState", "-p", "ActiveState", "-p", "UnitFileState").Output()
			if err != nil {
				continue
			}
			fields := map[string]string{}
			for line := range strings.SplitSeq(string(data), "\n") {
				k, v, _ := strings.Cut(line, "=")
				fields[k] = v
			}
			if fields["LoadState"] == "not-found" || fields["LoadState"] == "" {
				continue
			}
			status := "未运行"
			if fields["ActiveState"] == "active" {
				status = "运行中"
			}
			switch fields["UnitFileState"] {
			case "enabled":
				return status + " · 已开机自启"
			case "disabled", "masked", "enabled-runtime":
				return status + " · 未开机自启"
			default:
				return status + " · 自启状态未知"
			}
		}
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return "运行状态未知"
	}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name()[0] < '0' || entry.Name()[0] > '9' {
			continue
		}
		data, err := os.ReadFile("/proc/" + entry.Name() + "/comm")
		if err == nil {
			switch strings.TrimSpace(string(data)) {
			case "cron", "crond":
				return "运行中 · 自启状态未知"
			}
		}
	}
	return "未检测到运行进程 · 自启状态未知"
}

func overdue(path string, last time.Time, limit time.Duration) bool {
	if info, err := os.Stat(path); err == nil && info.ModTime().After(last) {
		last = info.ModTime()
	}
	return !last.IsZero() && time.Since(last) > limit
}

func runSummary(run ssl.RenewalRun) string {
	result := "成功"
	if run.Error != "" {
		result = "失败 · " + run.Error
	}
	return time.Unix(run.Time, 0).Format("2006-01-02 15:04") + " · " + result
}

func showRenewals() error {
	runs, err := ssl.RenewalHistory()
	if err != nil {
		return err
	}
	ui.StartPage("Nginx", "SSL 证书管理", "更多配置", "自动续签配置", "续签检查记录")
	ui.MenuSection("最近 30 次检查 · 含手动和定时任务")
	if len(runs) == 0 {
		fmt.Println("暂无记录")
	}
	for _, run := range runs {
		fmt.Println(runSummary(run))
	}
	return nil
}

// Pin the stored leaf so private and imported certificates can be checked too.
func verifyLocalTLS(path, host, address string) error {
	if !common.Domain(host) {
		return fmt.Errorf("域名无效")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return fmt.Errorf("证书 PEM 无效")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return err
	}
	if err = leaf.VerifyHostname(host); err != nil {
		return err
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", address, &tls.Config{ServerName: host, RootCAs: roots})
	if err != nil {
		return fmt.Errorf("无法确认 %s 使用证书库中的证书：%w", host, err)
	}
	defer conn.Close()
	if !conn.ConnectionState().PeerCertificates[0].Equal(leaf) {
		return fmt.Errorf("本机返回的证书与证书库不一致")
	}
	return nil
}
