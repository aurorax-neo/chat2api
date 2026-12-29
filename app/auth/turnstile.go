package auth

import (
	"chat2api/app/common"
	"chat2api/app/conf"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var turnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

func VerifyTurnstile(ctx context.Context, secretKey, token, remoteIP string) error {
	secretKey = strings.TrimSpace(secretKey)
	token = strings.TrimSpace(token)
	if token == "" {
		return fmt.Errorf("turnstile verification token is required")
	}
	if secretKey == "" {
		return fmt.Errorf("turnstile secret key is not configured")
	}
	form := url.Values{}
	form.Set("secret", secretKey)
	form.Set("response", token)
	if strings.TrimSpace(remoteIP) != "" {
		form.Set("remoteip", strings.TrimSpace(remoteIP))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, turnstileVerifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tr := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		TLSHandshakeTimeout: 8 * time.Second,
	}
	if proxyURL := strings.TrimSpace(conf.GetApp().Proxy); proxyURL != "" {
		if err := common.ConfigureTransportProxy(tr, proxyURL); err != nil {
			return fmt.Errorf("invalid turnstile proxy configuration: %w", err)
		}
	}
	cli := &http.Client{Timeout: 8 * time.Second, Transport: tr}
	resp, err := cli.Do(req)
	if err != nil {
		return fmt.Errorf("turnstile verify request failed: %w", err)
	}
	defer resp.Body.Close()
	var parsed struct {
		Success    bool     `json:"success"`
		ErrorCodes []string `json:"error-codes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return fmt.Errorf("invalid turnstile verify response: %w", err)
	}
	if !parsed.Success {
		return fmt.Errorf("turnstile verification failed: %v", parsed.ErrorCodes)
	}
	return nil
}
