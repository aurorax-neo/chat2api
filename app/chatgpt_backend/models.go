package chatgpt_backend

import (
	"chat2api/app/common"
	"chat2api/app/conf"
	"chat2api/app/token_pool"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/aurorax-neo/tls_client_httpi"
	"github.com/aurorax-neo/tls_client_httpi/tls_client"
)

// UpstreamModel 是 chatgpt.com /backend-api/models 返回的网页模型条目（只保留常用字段）。
type UpstreamModel struct {
	Slug                       string              `json:"slug"`
	Title                      string              `json:"title"`
	Description                string              `json:"description"`
	MaxTokens                  int                 `json:"max_tokens"`
	ReasoningType              string              `json:"reasoning_type"`
	ConfigurableThinkingEffort bool                `json:"configurable_thinking_effort"`
	ThinkingEfforts            []ThinkingEffortDef `json:"thinking_efforts"`
	Tags                       []string            `json:"tags"`
	IsWorkModeModel            bool                `json:"is_work_mode_model"`
	EnableInfer                bool                `json:"enable_infer"`
}

type ThinkingEffortDef struct {
	ThinkingEffort string `json:"thinking_effort"`
	ShortLabel     string `json:"short_label"`
	Description    string `json:"description"`
}

// FetchUpstreamModels 使用账号池中的 access token 请求 /backend-api/models（无需 sentinel 流程）。
func FetchUpstreamModels() ([]UpstreamModel, error) {
	return FetchUpstreamModelsWithContext(context.Background())
}

// FetchUpstreamModelsWithContext 按请求上下文中的分组（GroupID）从账号池选号拉取 /backend-api/models。
func FetchUpstreamModelsWithContext(ctx context.Context) ([]UpstreamModel, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	token, err := resolvePoolToken(ctx)
	if err != nil {
		return nil, err
	}
	if token == nil || strings.TrimSpace(token.Token) == "" {
		return nil, fmt.Errorf("access token pool is empty")
	}
	return fetchUpstreamModelsWithAuth(token.Token, strings.TrimSpace(token.Proxy), token)
}

// FetchUpstreamModelsWithToken 使用调用方直传的 access token 请求 /backend-api/models，绝不借用服务端账号池凭证。
func FetchUpstreamModelsWithToken(bearerToken string) ([]UpstreamModel, error) {
	if strings.TrimSpace(bearerToken) == "" {
		return nil, fmt.Errorf("missing bearer token")
	}
	return fetchUpstreamModelsWithAuth(bearerToken, "", nil)
}

func fetchUpstreamModelsWithAuth(rawToken string, accountProxy string, meta *token_pool.AccessToken) ([]UpstreamModel, error) {
	appConf := conf.GetApp()
	baseURL := strings.TrimRight(strings.TrimSpace(appConf.ChatGPTBaseUrl), "/")
	if baseURL == "" {
		baseURL = "https://chatgpt.com"
	}
	proxy := strings.TrimSpace(accountProxy)
	if proxy == "" {
		proxy = strings.TrimSpace(appConf.Proxy)
	}
	httpClient := tls_client.NewClient(tls_client.NewClientOptions(30, common.GetClientProfile()))
	if httpClient == nil {
		return nil, fmt.Errorf("http client is nil")
	}
	if proxy != "" {
		if err := httpClient.SetProxy(proxy); err != nil {
			return nil, err
		}
	}
	authHeader := strings.TrimSpace(rawToken)
	if !strings.HasPrefix(authHeader, "Bearer ") {
		authHeader = "Bearer " + authHeader
	}
	deviceID, sessionID := resolveIdentity(authHeader)
	c := &Client{
		HTTP:      httpClient,
		Auth:      &chatRequirements{},
		BaseURL:   baseURL,
		ProxyURL:  proxy,
		UserAgent: common.GetUa(),
		DeviceID:  deviceID,
		SessionID: sessionID,
		AccAuth:   authHeader,
	}
	if meta != nil {
		applyAccountMeta(c, meta)
	}
	c.HTTP = trackHTTPClientForOrigin(c.HTTP, cookieBucketKey(c.StoreAccountID, c.DeviceID, c.ProxyURL), baseURL)

	path := "/backend-api/models"
	query := url.Values{}
	query.Set("iim", "false")
	query.Set("include_icons", "false")
	query.Set("is_gizmo", "false")
	targetURL := baseURL + path + "?" + query.Encode()
	headers, cookies := c.Headers(targetURL)
	delete(headers, "origin")
	headers.Set("accept", "*/*")
	headers.Set("x-openai-target-path", path)
	headers.Set("x-openai-target-route", path)
	resp, err := c.HTTP.Request(tls_client_httpi.GET, targetURL, headers, cookies, nil)
	if err != nil {
		return nil, fmt.Errorf("fetch models failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch models failed: status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(body))[:min(len(strings.TrimSpace(string(body))), 300)])
	}
	var result struct {
		Models []UpstreamModel `json:"models"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	if result.Models == nil {
		return nil, fmt.Errorf("invalid models response")
	}
	return result.Models, nil
}
