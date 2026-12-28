package store

import (
	"chat2api/app/common"
	"fmt"
	"io"
	"time"

	"github.com/aurorax-neo/tls_client_httpi"
	"github.com/aurorax-neo/tls_client_httpi/tls_client"
)

// CheckProxy 通过代理访问 chatgpt.com/cdn-cgi/trace 测试连通性与延迟。
func CheckProxy(rawURL string) (ok bool, latencyMS int64, errMsg string) {
	start := time.Now()
	client := tls_client.NewClient(tls_client.NewClientOptions(15, common.GetClientProfile()))
	if client == nil {
		return false, 0, "http client is nil"
	}
	if err := client.SetProxy(rawURL); err != nil {
		return false, 0, err.Error()
	}
	headers := tls_client_httpi.Headers{}
	headers.Set("accept", "*/*")
	headers.Set("user-agent", common.GetUa())
	resp, err := client.Request(tls_client_httpi.GET, "https://chatgpt.com/cdn-cgi/trace", headers, nil, nil)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return false, latency, err.Error()
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		return true, latency, ""
	}
	return false, latency, fmt.Sprintf("status=%d", resp.StatusCode)
}
