package chatgpt_backend

import (
	"chat2api/app/common"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/aurorax-neo/tls_client_httpi"
	"github.com/aurorax-neo/tls_client_httpi/tls_client"
)

// ProbeAccount 用账号 access_token 请求 /backend-api/me 检查账号是否可用（不跑 sentinel 流程）。
func ProbeAccount(accessToken, baseURL, proxy string) (bool, error) {
	token := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(accessToken), "Bearer "))
	if token == "" {
		return false, fmt.Errorf("access token is empty")
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "https://chatgpt.com"
	}
	client := tls_client.NewClient(tls_client.NewClientOptions(20, common.GetClientProfile()))
	if client == nil {
		return false, fmt.Errorf("http client is nil")
	}
	if strings.TrimSpace(proxy) != "" {
		if err := client.SetProxy(strings.TrimSpace(proxy)); err != nil {
			return false, err
		}
	}
	url := baseURL + "/backend-api/me"
	headers := tls_client_httpi.Headers{}
	headers.Set("accept", "application/json")
	headers.Set("authorization", "Bearer "+token)
	headers.Set("user-agent", common.GetUa())
	headers.Set("oai-language", "zh-CN")
	headers.Set("origin", baseURL)
	headers.Set("referer", baseURL+"/")
	headers.Set("x-openai-target-path", "/backend-api/me")
	headers.Set("x-openai-target-route", "/backend-api/me")
	resp, err := client.Request(tls_client_httpi.GET, url, headers, nil, nil)
	if err != nil {
		return false, fmt.Errorf("probe request failed: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusOK {
		return true, nil
	}
	return false, fmt.Errorf("probe status=%d", resp.StatusCode)
}
