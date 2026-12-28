// Package oauth 封装 OpenAI OAuth token 刷新接口。
//
// 浏览器逆向结论：chatgpt.com 的 access_token 有效期 10 天，过期后
// POST https://auth.openai.com/oauth/token（grant_type=refresh_token）
// 可换取新的 access_token / id_token / refresh_token。
// 移动端（iOS 客户端）与 Web 端使用不同的 client_id 与 redirect_uri，
// 两者均可刷新同一个 refresh_token。
package oauth

import (
	"bytes"
	"chat2api/app/common"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/aurorax-neo/tls_client_httpi"
	"github.com/aurorax-neo/tls_client_httpi/tls_client"
)

// TokenEndpoint 为 OpenAI OAuth token 端点。声明为变量便于测试替换。
var TokenEndpoint = "https://auth.openai.com/oauth/token"

const (
	mobileClientID    = "pdlLIX2Y72MIl2rhLhTE9VV9bN905kBh"
	mobileRedirectURI = "com.openai.chat://auth.openai.com/ios/com.openai.chat/callback"
	webClientID       = "app_WXrF1LSkiTtfYqiL6XtjygvX"
	webRedirectURI    = "https://chatgpt.com/api/auth/callback/openai"
)

type TokenResponse struct {
	AccessToken       string `json:"access_token"`
	TokenType         string `json:"token_type"`
	ExpiresIn         int64  `json:"expires_in"`
	Scope             string `json:"scope"`
	IDToken           string `json:"id_token"`
	EarliestRefreshAt int64  `json:"earliest_refresh_at"`
	RefreshToken      string `json:"refresh_token"`
}

type OAuthError struct {
	Status      int
	Code        string `json:"error"`
	Description string `json:"error_description"`
}

func (e *OAuthError) Error() string {
	if e.Description != "" {
		return fmt.Sprintf("oauth refresh failed: status=%d error=%s description=%s", e.Status, e.Code, e.Description)
	}
	return fmt.Sprintf("oauth refresh failed: status=%d error=%s", e.Status, e.Code)
}

type clientConfig struct {
	id       string
	redirect string
}

var refreshClients = []clientConfig{
	{id: mobileClientID, redirect: mobileRedirectURI},
	{id: webClientID, redirect: webRedirectURI},
}

// RefreshAccessToken 用 refresh_token 换取新的 access_token。
// proxy 为空时直连。移动端 client 失败且为客户端配置错误时会回退 Web client。
func RefreshAccessToken(refreshToken string, proxy string) (*TokenResponse, error) {
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" {
		return nil, fmt.Errorf("refresh token is empty")
	}
	var lastErr error
	for i, cfg := range refreshClients {
		resp, err := requestRefresh(refreshToken, cfg, proxy)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		if i == len(refreshClients)-1 {
			break
		}
		// 仅在客户端配置类错误时回退下一种 client；网络错误直接返回。
		oauthErr, ok := err.(*OAuthError)
		if !ok || oauthErr.Code == "invalid_grant" {
			break
		}
	}
	return nil, lastErr
}

func requestRefresh(refreshToken string, cfg clientConfig, proxy string) (*TokenResponse, error) {
	payload, err := json.Marshal(map[string]string{
		"redirect_uri":  cfg.redirect,
		"grant_type":    "refresh_token",
		"client_id":     cfg.id,
		"refresh_token": refreshToken,
	})
	if err != nil {
		return nil, err
	}

	client := tls_client.NewClient(tls_client.NewClientOptions(60, common.GetClientProfile()))
	if client == nil {
		return nil, fmt.Errorf("oauth http client is nil")
	}
	if strings.TrimSpace(proxy) != "" {
		if err := client.SetProxy(strings.TrimSpace(proxy)); err != nil {
			return nil, err
		}
	}

	headers := tls_client_httpi.Headers{}
	headers.Set("accept", "application/json")
	headers.Set("accept-language", "en-US,en;q=0.9")
	headers.Set("content-type", "application/json")
	headers.Set("origin", "https://chatgpt.com")
	headers.Set("referer", "https://chatgpt.com/")
	headers.Set("user-agent", common.GetUa())

	resp, err := client.Request(tls_client_httpi.POST, TokenEndpoint, headers, nil, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("oauth refresh request failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		oauthErr := &OAuthError{Status: resp.StatusCode}
		_ = json.Unmarshal(body, oauthErr)
		if oauthErr.Code == "" {
			oauthErr.Description = strings.TrimSpace(string(body))
		}
		return nil, oauthErr
	}
	var result TokenResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	if strings.TrimSpace(result.AccessToken) == "" {
		return nil, fmt.Errorf("oauth refresh response missing access_token")
	}
	return &result, nil
}
