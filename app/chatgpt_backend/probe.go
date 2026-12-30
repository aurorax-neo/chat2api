package chatgpt_backend

import (
	"chat2api/app/browserfp"
	"chat2api/app/common"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/aurorax-neo/tls_client_httpi"
	"github.com/aurorax-neo/tls_client_httpi/tls_client"
)

// ProbeOptions 描述测活请求的可选浏览器身份上下文，避免裸请求触发风控/会话吊销。
type ProbeOptions struct {
	BaseURL      string
	Proxy        string
	DeviceID     string
	TeamUserID   string
	PUID         string
	Locale       string
	SessionToken string
}

// ProbeError 表示上游测活返回非 200 状态时的结构化错误。
type ProbeError struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *ProbeError) Error() string {
	if e == nil {
		return ""
	}
	if e.Code != "" && e.Message != "" {
		return fmt.Sprintf("probe status=%d (%s): %s", e.StatusCode, e.Code, e.Message)
	}
	if e.Code != "" {
		return fmt.Sprintf("probe status=%d (%s)", e.StatusCode, e.Code)
	}
	if e.Message != "" {
		return fmt.Sprintf("probe status=%d: %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("probe status=%d", e.StatusCode)
}

func (e *ProbeError) IsAuthError() bool {
	return e != nil && e.StatusCode == http.StatusUnauthorized
}

func (e *ProbeError) IsRevoked() bool {
	if e == nil {
		return false
	}
	code := strings.ToLower(strings.TrimSpace(e.Code))
	msg := strings.ToLower(strings.TrimSpace(e.Message))
	return code == "token_revoked" || code == "token_invalidated" || strings.Contains(msg, "invalidated oauth token")
}

func parseProbeErrorBody(status int, body []byte) *ProbeError {
	pe := &ProbeError{StatusCode: status}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return pe
	}
	var nested struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		Detail any `json:"detail"`
	}
	if json.Unmarshal(body, &nested) == nil {
		pe.Code = strings.TrimSpace(nested.Error.Code)
		pe.Message = strings.TrimSpace(nested.Error.Message)
		if pe.Message == "" {
			switch d := nested.Detail.(type) {
			case string:
				pe.Message = strings.TrimSpace(d)
			case map[string]any:
				if c, ok := d["code"].(string); ok && pe.Code == "" {
					pe.Code = strings.TrimSpace(c)
				}
				if m, ok := d["message"].(string); ok {
					pe.Message = strings.TrimSpace(m)
				}
			}
		}
	}
	if pe.Code == "" && pe.Message == "" {
		if len(trimmed) > 200 {
			trimmed = trimmed[:200]
		}
		pe.Message = trimmed
	}
	return pe
}

// ProbeAccount 用账号 access_token 以浏览器一致请求头检查账号是否可用（不跑 sentinel 流程）。
func ProbeAccount(accessToken, baseURL, proxy string) (bool, error) {
	return ProbeAccountWithOptions(accessToken, ProbeOptions{
		BaseURL: baseURL,
		Proxy:   proxy,
	})
}

// ProbeAccountWithOptions 使用与真实浏览器一致的 GET 请求头和设备 Cookie 请求 /backend-api/models 验证账号有效性。
// 相比裸请求 /backend-api/me（携带非法 GET Origin、缺少 sec-ch-ua / sec-fetch / oai-did 等），可避免触发 OpenAI 会话防盗吊销。
func ProbeAccountWithOptions(accessToken string, opts ProbeOptions) (bool, error) {
	token := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(accessToken), "Bearer "))
	if token == "" {
		return false, fmt.Errorf("access token is empty")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://chatgpt.com"
	}
	if _, err := common.ValidateURLForSSRF(context.Background(), baseURL); err != nil {
		return false, err
	}
	proxyRaw := strings.TrimSpace(opts.Proxy)
	if proxyRaw != "" {
		if _, err := common.ValidateProxyURL(context.Background(), proxyRaw); err != nil {
			return false, err
		}
	}
	rawClient := tls_client.NewClient(tls_client.NewClientOptions(20, common.GetClientProfile()))
	if rawClient == nil {
		return false, fmt.Errorf("http client is nil")
	}
	if proxyRaw != "" {
		if err := rawClient.SetProxy(proxyRaw); err != nil {
			return false, err
		}
	}

	authHeader := "Bearer " + token
	deviceID, _ := resolveIdentity(authHeader)
	if customDev := strings.TrimSpace(opts.DeviceID); customDev != "" {
		deviceID = customDev
	}
	var client tls_client_httpi.TCHI = trackHTTPClientForOrigin(rawClient, cookieBucketKey(0, deviceID, proxyRaw), baseURL)
	locale := strings.TrimSpace(opts.Locale)
	if locale == "" {
		locale = "zh-CN"
	}

	path := "/backend-api/models"
	q := url.Values{}
	q.Set("iim", "false")
	q.Set("include_icons", "false")
	q.Set("is_gizmo", "false")
	targetURL := baseURL + path + "?" + q.Encode()

	headers := tls_client_httpi.Headers{}
	headers.Set("accept", "*/*")
	headers.Set("accept-language", acceptLanguageForLocale(locale))
	headers.Set("oai-language", locale)
	headers.Set("referer", baseURL+"/")
	headers.Set("priority", "u=1, i")
	headers.Set("sec-ch-ua", `"Chromium";v="158", "Not.A/Brand";v="24", "Google Chrome";v="158"`)
	headers.Set("sec-ch-ua-mobile", "?0")
	headers.Set("sec-ch-ua-platform", `"Windows"`)
	headers.Set("sec-fetch-dest", "empty")
	headers.Set("sec-fetch-mode", "cors")
	headers.Set("sec-fetch-site", "same-origin")
	headers.Set("user-agent", common.GetUa())
	headers.Set("originator", "Codex Browser")
	headers.Set("x-openai-web-frontend", "codex_webview")
	headers.Set("x-openai-codex-window-type", "browser")
	headers.Set("x-openai-rate-limit-join-workspace", "1")
	headers.Set("x-openai-rejoin-pro-cta", "1")
	headers.Set("oai-device-id", deviceID)
	headers.Set("oai-did", deviceID)
	headers.Set("oai-client-session", browserfp.ClientSessionHeaderValue())
	headers.Set("authorization", authHeader)
	if teamID := strings.TrimSpace(opts.TeamUserID); teamID != "" {
		headers.Set("chatgpt-account-id", teamID)
	}

	var cookies tls_client_httpi.Cookies
	if deviceID != "" {
		cookies = cookies.Append(&http.Cookie{Name: "oai-did", Value: deviceID})
	}
	if puid := strings.TrimSpace(opts.PUID); puid != "" {
		cookies = cookies.Append(&http.Cookie{Name: "_puid", Value: puid})
	}
	if sess := strings.TrimSpace(opts.SessionToken); sess != "" {
		cookies = append(cookies, sessionCookies(sess)...)
	}

	resp, err := client.Request(tls_client_httpi.GET, targetURL, headers, cookies, nil)
	if err != nil {
		return false, fmt.Errorf("probe request failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusOK {
		return true, nil
	}
	return false, parseProbeErrorBody(resp.StatusCode, body)
}

// SessionRefreshResult 封装 /api/auth/session 刷新结果。
type SessionRefreshResult struct {
	AccessToken  string
	SessionToken string
	ExpiresRaw   string
}

// RefreshAccessTokenViaSession 使用 __Secure-next-auth.session-token 请求 /api/auth/session 刷新 accessToken。
// forceRefresh=true 时附带 ?refresh=true，促使 NextAuth 向 OpenAI OAuth 换取新 token，并显式检测 RefreshAccessTokenError。
func RefreshAccessTokenViaSession(sessionToken, deviceID, baseURL, proxy string, forceRefresh bool) (*SessionRefreshResult, error) {
	sess := strings.TrimSpace(sessionToken)
	if sess == "" {
		return nil, fmt.Errorf("account has no session_token configured")
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "https://chatgpt.com"
	}
	if _, err := common.ValidateURLForSSRF(context.Background(), baseURL); err != nil {
		return nil, err
	}
	proxyRaw := strings.TrimSpace(proxy)
	if proxyRaw != "" {
		if _, err := common.ValidateProxyURL(context.Background(), proxyRaw); err != nil {
			return nil, fmt.Errorf("invalid proxy: %w", err)
		}
	}
	rawClient := tls_client.NewClient(tls_client.NewClientOptions(20, common.GetClientProfile()))
	if rawClient == nil {
		return nil, fmt.Errorf("http client init failed")
	}
	if proxyRaw != "" {
		if err := rawClient.SetProxy(proxyRaw); err != nil {
			return nil, fmt.Errorf("invalid proxy: %w", err)
		}
	}
	var client tls_client_httpi.TCHI = rawClient
	if dev := strings.TrimSpace(deviceID); dev != "" {
		client = trackHTTPClientForOrigin(rawClient, cookieBucketKey(0, dev, proxyRaw), baseURL)
	}

	endpoint := baseURL + "/api/auth/session"
	if forceRefresh {
		endpoint += "?refresh=true"
	}

	headers := tls_client_httpi.Headers{}
	headers.Set("accept", "*/*")
	headers.Set("accept-language", "zh-CN,zh;q=0.9,en-US;q=0.8,en;q=0.7")
	headers.Set("referer", baseURL+"/")
	if dev := strings.TrimSpace(deviceID); dev != "" {
		headers.Set("oai-device-id", dev)
		headers.Set("oai-did", dev)
	}
	headers.Set("priority", "u=1, i")
	headers.Set("sec-ch-ua", `"Chromium";v="158", "Not.A/Brand";v="24", "Google Chrome";v="158"`)
	headers.Set("sec-ch-ua-mobile", "?0")
	headers.Set("sec-ch-ua-platform", `"Windows"`)
	headers.Set("sec-fetch-dest", "empty")
	headers.Set("sec-fetch-mode", "cors")
	headers.Set("sec-fetch-site", "same-origin")
	headers.Set("user-agent", common.GetUa())
	// 对齐线上前端会话查询请求（bundle dzDf）：带 target path/route 头。
	headers.Set("x-openai-target-path", "/api/auth/session")
	headers.Set("x-openai-target-route", "/api/auth/session")

	cookies := sessionCookies(sess)
	if dev := strings.TrimSpace(deviceID); dev != "" {
		cookies = cookies.Append(&http.Cookie{Name: "oai-did", Value: dev})
	}

	resp, err := client.Request(tls_client_httpi.GET, endpoint, headers, cookies, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("session refresh returned HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		AccessToken  string `json:"accessToken"`
		AccessToken2 string `json:"access_token"`
		SessionToken string `json:"sessionToken"`
		SessionTok2  string `json:"session_token"`
		Expires      string `json:"expires"`
		Error        string `json:"error"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return nil, fmt.Errorf("invalid session refresh response: %w", err)
	}
	if errCode := strings.TrimSpace(parsed.Error); errCode != "" {
		return nil, fmt.Errorf("session refresh error=%s (会话已被吊销或失效，请重新登录并导出新的 session JSON)", errCode)
	}
	access := strings.TrimSpace(parsed.AccessToken)
	if access == "" {
		access = strings.TrimSpace(parsed.AccessToken2)
	}
	access = strings.TrimPrefix(access, "Bearer ")
	if access == "" {
		return nil, fmt.Errorf("session expired or missing accessToken")
	}
	nextSession := strings.TrimSpace(parsed.SessionToken)
	if nextSession == "" {
		nextSession = strings.TrimSpace(parsed.SessionTok2)
	}
	if nextSession == "" {
		nextSession = extractSessionCookieFromResponse(resp)
	}
	if nextSession == "" {
		nextSession = sess
	}
	return &SessionRefreshResult{
		AccessToken:  access,
		SessionToken: nextSession,
		ExpiresRaw:   strings.TrimSpace(parsed.Expires),
	}, nil
}

// extractSessionCookieFromResponse 兼容 NextAuth 未分片与 .0/.1 分片的 __Secure-next-auth.session-token Set-Cookie。
func extractSessionCookieFromResponse(resp *http.Response) string {
	if resp == nil {
		return ""
	}
	const baseName = "__Secure-next-auth.session-token"
	var single string
	chunks := map[int]string{}
	for _, sc := range resp.Cookies() {
		if sc == nil || sc.MaxAge < 0 || sc.Value == "" {
			continue
		}
		if sc.Name == baseName {
			single = sc.Value
		} else if strings.HasPrefix(sc.Name, baseName+".") {
			suffix := strings.TrimPrefix(sc.Name, baseName+".")
			idx := 0
			if _, err := fmt.Sscanf(suffix, "%d", &idx); err == nil {
				chunks[idx] = sc.Value
			}
		}
	}
	if len(chunks) > 0 {
		keys := make([]int, 0, len(chunks))
		for k := range chunks {
			keys = append(keys, k)
		}
		sort.Ints(keys)
		var sb strings.Builder
		for _, k := range keys {
			sb.WriteString(chunks[k])
		}
		if sb.Len() > 0 {
			return sb.String()
		}
	}
	return single
}
