package store

import (
	"chat2api/app/common"
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/aurorax-neo/tls_client_httpi"
	"github.com/aurorax-neo/tls_client_httpi/tls_client"
)

// parseCloudflareTrace 解析 /cdn-cgi/trace 响应中的 ip 和 loc 字段。
func parseCloudflareTrace(body string) (exitIP, exitCountry string) {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ip=") {
			exitIP = strings.TrimSpace(strings.TrimPrefix(line, "ip="))
		} else if strings.HasPrefix(line, "loc=") {
			exitCountry = strings.TrimSpace(strings.TrimPrefix(line, "loc="))
		}
	}
	return
}

// CheckProxy 通过代理访问 chatgpt.com/cdn-cgi/trace 测试连通性、延迟及出口 IP/地区。
func CheckProxy(rawURL string) ProxyCheckResult {
	start := time.Now()
	if _, err := common.ValidateProxyURL(context.Background(), rawURL); err != nil {
		return ProxyCheckResult{OK: false, Error: err.Error()}
	}
	client := tls_client.NewClient(tls_client.NewClientOptions(15, common.GetClientProfile()))
	if client == nil {
		return ProxyCheckResult{OK: false, Error: "http client is nil"}
	}
	if err := client.SetProxy(rawURL); err != nil {
		return ProxyCheckResult{OK: false, Error: err.Error()}
	}
	headers := tls_client_httpi.Headers{}
	headers.Set("accept", "*/*")
	headers.Set("user-agent", common.GetUa())
	resp, err := client.Request(tls_client_httpi.GET, "https://chatgpt.com/cdn-cgi/trace", headers, nil, nil)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return ProxyCheckResult{OK: false, LatencyMS: latency, Error: err.Error()}
	}
	defer resp.Body.Close()
	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		ip, loc := parseCloudflareTrace(string(rawBody))
		return ProxyCheckResult{
			OK:          true,
			LatencyMS:   latency,
			ExitIP:      ip,
			ExitCountry: loc,
		}
	}
	return ProxyCheckResult{
		OK:        false,
		LatencyMS: latency,
		Error:     fmt.Sprintf("status=%d", resp.StatusCode),
	}
}
