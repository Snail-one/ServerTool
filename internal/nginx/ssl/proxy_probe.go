package ssl

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

const (
	CertificateProbeURL = "https://acme-staging-v02.api.letsencrypt.org/directory"
	UpdateProbeURL      = "https://api.github.com/repos/acmesh-official/acme.sh"
)

// ProbeProxy uses only the selected proxy. Never retry directly, follow
// redirects, or return transport errors that may contain proxy credentials.
func ProbeProxy(update bool) error {
	if update {
		p, err := ReadUpdateProxy()
		if err != nil {
			return err
		}
		return probeProxy(p.resolve(), UpdateProbeURL)
	}
	proxy, err := CertificateProxy()
	if err != nil {
		return err
	}
	return probeProxy(proxy, CertificateProbeURL)
}

func probeProxy(address, target string) error {
	if address == "" {
		return errors.New("未配置可用代理，未发起请求")
	}
	client, err := explicitProxyClient(address)
	if err != nil {
		return errors.New("代理地址无效")
	}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return errors.New("代理连接超时")
		}
		return errors.New("代理请求失败，请检查代理地址、认证和 TLS 连接")
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("代理请求返回 HTTP %d", resp.StatusCode)
	}
	return nil
}
