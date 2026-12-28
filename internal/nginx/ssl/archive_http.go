package ssl

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"

	"snail_tool/internal/log"
)

var errProxyRejected = errors.New("代理拒绝建立连接")

func retryHTTPStatus(code int) bool {
	return code == http.StatusRequestTimeout || code >= 500 && code < 600
}

// Select the route independently for every GET. A failed API proxy must
// never change how the subsequent archive download starts.
func (p UpdateProxy) getAcmeSource(ctx context.Context, operation, address string, limit int64) ([]byte, error) {
	proxy, err := p.resolve()
	if err != nil {
		return nil, err
	}
	client, err := acmeUpdateHTTPClient(proxy)
	if err != nil {
		return nil, err
	}
	if p.Direct {
		client = directClient(client)
	}
	data, retry, err := readAcmeSource(ctx, client, address, limit)
	if err == nil {
		return data, nil
	}
	if proxy == "" || client == acmeHTTPClient || !retry || ctx.Err() != nil {
		return nil, fmt.Errorf("%s失败：%w", operation, err)
	}
	if p.DisableFallback || FallbackBlocked() {
		return nil, fmt.Errorf("%s失败，已禁用直连重试：%w", operation, err)
	}
	log.Warn(operation + "代理请求失败，本次请求将直连重试一次")
	direct := directClient(client)
	data, _, directErr := readAcmeSource(ctx, direct, address, limit)
	if directErr != nil {
		return nil, fmt.Errorf("%s失败，代理请求：%w，直连重试：%w", operation, err, directErr)
	}
	log.Info(operation + "直连重试成功")
	return data, nil
}

func readAcmeSource(ctx context.Context, client *http.Client, address string, limit int64) (data []byte, retry bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, false, err
	}
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		var verification *tls.CertificateVerificationError
		return nil, resp == nil && !errors.As(err, &verification) && !errors.Is(err, errProxyRejected), err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		code := resp.StatusCode
		return nil, retryHTTPStatus(code), fmt.Errorf("HTTP %s", resp.Status)
	}
	if resp.ContentLength > limit {
		return nil, false, fmt.Errorf("响应超过大小限制")
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, true, err
	}
	if int64(len(data)) > limit {
		return nil, false, fmt.Errorf("响应超过大小限制")
	}
	return data, false, nil
}

func directClient(client *http.Client) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &http.Client{Timeout: client.Timeout, Transport: transport}
}
