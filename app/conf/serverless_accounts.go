package conf

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type serverlessAccountPayload struct {
	AccessToken  string `json:"accessToken"`
	AccessToken2 string `json:"access_token"`
	RefreshToken string `json:"refreshToken"`
	RefreshTok2  string `json:"refresh_token"`
	IDToken      string `json:"idToken"`
	IDToken2     string `json:"id_token"`
	SessionToken string `json:"sessionToken"`
	SessionTok2  string `json:"session_token"`
	AccountID    string `json:"account_id"`
	TeamUserID   string `json:"team_user_id"`
	PUID         string `json:"puid"`
	Proxy        string `json:"proxy"`
	DeviceID     string `json:"device_id"`
	Locale       string `json:"locale"`
	Email        string `json:"email"`
	Expires      string `json:"expires"`
	Account      *struct {
		ID        string `json:"id"`
		PlanType  string `json:"planType"`
		Structure string `json:"structure"`
	} `json:"account"`
	User *struct {
		Email string `json:"email"`
	} `json:"user"`
	StatsigContext *struct {
		Locale   string `json:"locale"`
		DeviceID string `json:"deviceId"`
	} `json:"statsigContext"`
	Tokens *struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		IDToken      string `json:"id_token"`
		AccountID    string `json:"account_id"`
	} `json:"tokens"`
}

// HideServerlessIndex 控制 Vercel 无状态模式下是否隐藏根路径状态页（返回 404）。
func HideServerlessIndex() bool {
	for _, key := range []string{"VERCEL_HIDE_INDEX", "CHAT2API_VERCEL_HIDE_INDEX"} {
		if raw := strings.ToLower(strings.TrimSpace(os.Getenv(key))); raw != "" {
			switch raw {
			case "1", "true", "yes", "on":
				return true
			}
		}
	}
	return false
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func decodeBase64Env(raw string) (string, error) {
	compact := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, raw)
	if compact == "" {
		return "", nil
	}
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	var lastErr error
	for _, enc := range encodings {
		if out, err := enc.DecodeString(compact); err == nil {
			return string(out), nil
		} else {
			lastErr = err
		}
	}
	return "", fmt.Errorf("invalid base64 payload: %w", lastErr)
}

func parseJWTAccountHints(rawToken string) (accountID, planType, email string) {
	tok := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rawToken), "Bearer "))
	parts := strings.Split(tok, ".")
	if len(parts) < 2 || parts[1] == "" {
		return "", "", ""
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return "", "", ""
	}
	var claims map[string]any
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return "", "", ""
	}
	if authClaim, ok := claims["https://api.openai.com/auth"].(map[string]any); ok {
		if v, ok := authClaim["chatgpt_account_id"].(string); ok {
			accountID = strings.TrimSpace(v)
		}
		if v, ok := authClaim["chatgpt_plan_type"].(string); ok {
			planType = strings.ToLower(strings.TrimSpace(v))
		}
	}
	if profClaim, ok := claims["https://api.openai.com/profile"].(map[string]any); ok {
		if v, ok := profClaim["email"].(string); ok {
			email = strings.TrimSpace(v)
		}
	}
	return accountID, planType, email
}

func convertServerlessAccountPayload(p serverlessAccountPayload) (chatgpt, error) {
	var tokAccess, tokRefresh, tokID, tokAccountID string
	if p.Tokens != nil {
		tokAccess = p.Tokens.AccessToken
		tokRefresh = p.Tokens.RefreshToken
		tokID = p.Tokens.IDToken
		tokAccountID = p.Tokens.AccountID
	}

	access := strings.TrimSpace(strings.TrimPrefix(firstNonEmptyString(p.AccessToken, p.AccessToken2, tokAccess), "Bearer "))
	if access == "" {
		return chatgpt{}, fmt.Errorf("missing accessToken/access_token")
	}
	refresh := firstNonEmptyString(p.RefreshToken, p.RefreshTok2, tokRefresh)
	idToken := firstNonEmptyString(p.IDToken, p.IDToken2, tokID)
	sessionToken := firstNonEmptyString(p.SessionToken, p.SessionTok2)

	jwtAccID, jwtPlanType, jwtEmail := parseJWTAccountHints(access)

	var accID, planType, structure string
	if p.Account != nil {
		accID = strings.TrimSpace(p.Account.ID)
		planType = strings.ToLower(strings.TrimSpace(p.Account.PlanType))
		structure = strings.ToLower(strings.TrimSpace(p.Account.Structure))
	}
	if planType == "" {
		planType = jwtPlanType
	}
	resolvedAccID := firstNonEmptyString(accID, p.AccountID, tokAccountID, jwtAccID)

	// 仅在显式提供 team_user_id 或确认为 workspace/team/enterprise/business 账号时注入 Chatgpt-Account-Id，
	// 避免把 personal 账号 UUID 误当作 Team workspace header 发送。
	teamUserID := strings.TrimSpace(p.TeamUserID)
	if teamUserID == "" && resolvedAccID != "" {
		isWorkspace := structure == "workspace" || planType == "team" || planType == "enterprise" || planType == "business"
		isCompactDirect := p.Account == nil && p.Tokens == nil && strings.TrimSpace(p.AccountID) != "" && structure != "personal"
		if isWorkspace || isCompactDirect {
			teamUserID = resolvedAccID
		}
	}

	var userEmail string
	if p.User != nil {
		userEmail = strings.TrimSpace(p.User.Email)
	}
	email := firstNonEmptyString(userEmail, p.Email, jwtEmail)

	var deviceID, locale string
	if p.StatsigContext != nil {
		deviceID = strings.TrimSpace(p.StatsigContext.DeviceID)
		locale = strings.TrimSpace(p.StatsigContext.Locale)
	}
	deviceID = firstNonEmptyString(p.DeviceID, deviceID)
	locale = firstNonEmptyString(p.Locale, locale)

	return chatgpt{
		IdToken:      idToken,
		AccessToken:  access,
		RefreshToken: refresh,
		SessionToken: sessionToken,
		TeamUserID:   teamUserID,
		PUID:         strings.TrimSpace(p.PUID),
		DeviceID:     deviceID,
		Locale:       locale,
		Email:        email,
		Expired:      strings.TrimSpace(p.Expires),
		Proxy:        strings.TrimSpace(p.Proxy),
	}, nil
}

// parseServerlessAccountsJSON 解析 CHATGPT_ACCOUNTS_JSON（支持单个 JSON 对象、JSON 数组或 NDJSON）。
func parseServerlessAccountsJSON(raw string) ([]chatgpt, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}

	var payloads []serverlessAccountPayload
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &payloads); err != nil {
			return nil, fmt.Errorf("invalid accounts JSON array: %w", err)
		}
	} else {
		var single serverlessAccountPayload
		if err := json.Unmarshal([]byte(trimmed), &single); err == nil {
			payloads = append(payloads, single)
		} else {
			for idx, line := range strings.Split(trimmed, "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				var item serverlessAccountPayload
				if lerr := json.Unmarshal([]byte(line), &item); lerr != nil {
					return nil, fmt.Errorf("invalid accounts JSON line %d: %w", idx+1, lerr)
				}
				payloads = append(payloads, item)
			}
		}
	}

	out := make([]chatgpt, 0, len(payloads))
	for idx, p := range payloads {
		acc, err := convertServerlessAccountPayload(p)
		if err != nil {
			return nil, fmt.Errorf("account[%d]: %w", idx, err)
		}
		out = append(out, acc)
	}
	return out, nil
}
