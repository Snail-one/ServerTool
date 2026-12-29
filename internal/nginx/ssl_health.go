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
	"snail_tool/internal/storage"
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
	data, exists, err := storage.ReadRegularFile(path)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("证书文件缺失")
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
		return fmt.Errorf("目标返回的证书与证书库不一致")
	}
	return nil
}

func certificateHealth(v *ui.UI) error {
	enabled, exists, err := ssl.RenewalStatus()
	if err != nil {
		return err
	}
	certs, issues := ssl.ListAvailable()
	cron := cronHealth()
	draw := func() {
		ui.StartPage("Nginx", "SSL 证书管理", "证书健康检查")
		ui.PrintInfoCard("自动续签", sslRenewalField(enabled, exists), ui.CardField{Label: "cron 服务", Value: cron})
		if issues != nil {
			fmt.Println("证书库异常", issues)
		}
	}
	if len(certs) == 0 {
		draw()
		return fmt.Errorf("暂无可检查的正式证书")
	}
	var names []string
	for _, c := range certs {
		names = append(names, c.Domain)
	}
	index, err := common.PickGroupsPage(v, []common.MenuGroup{{Title: "选择正式证书", Items: names}}, draw)
	if err != nil {
		return err
	}
	c := certs[index]
	fmt.Println("续签状态", certificateRenewalLabel(c, enabled))
	if err := checkStoredChain(c); err != nil {
		fmt.Println("本地检查异常", err)
	}
	host := c.Domain
	if base, ok := strings.CutPrefix(host, "*."); ok {
		f := common.Form{V: v}
		host = strings.ToLower(strings.TrimSpace(f.Ask("要检查的实际子域名（留空跳过联网）", "")))
		if f.Err != nil {
			return f.Err
		}
		if host == "" {
			return nil
		}
		if !common.Domain(host) || !strings.HasSuffix(host, "."+base) {
			return fmt.Errorf("子域名无效")
		}
	}
	if err := common.Confirm(v, "从本机解析 "+host+" 并直连 80 和 443 端口，核对线上证书？"); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil {
		return err
	}
	fmt.Println("DNS 解析", strings.Join(ips, ", "))
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, "80"), 5*time.Second)
	if err != nil {
		fmt.Println("80 端口连接失败", err)
	} else {
		conn.Close()
		fmt.Println("80 端口可连接")
	}
	if err := verifyLocalTLS(c.Cert, host, net.JoinHostPort(host, "443")); err != nil {
		return err
	}
	fmt.Println("443 端口 TLS 握手成功，线上证书与证书库一致")
	return nil
}

func checkStoredChain(c ssl.Certificate) error {
	read := func(path string) ([]byte, error) {
		data, ok, err := storage.ReadRegularFile(path)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("文件缺失 %s", path)
		}
		return data, nil
	}
	cert, err := read(c.Cert)
	if err != nil {
		return err
	}
	key, err := read(c.Key)
	if err != nil {
		return err
	}
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return err
	}
	fmt.Println("私钥匹配 ·", common.ExpiryLabel(leaf.NotAfter, time.Now()))
	pool := x509.NewCertPool()
	for _, der := range pair.Certificate[1:] {
		ca, err := x509.ParseCertificate(der)
		if err != nil {
			return err
		}
		pool.AddCert(ca)
	}
	_, err = leaf.Verify(x509.VerifyOptions{DNSName: strings.Replace(c.Domain, "*.", "snail-check.", 1), Intermediates: pool})
	if err != nil {
		return fmt.Errorf("域名、有效期或系统信任链验证失败：%w", err)
	}
	fmt.Println("域名、有效期和系统信任链验证通过")
	return nil
}
