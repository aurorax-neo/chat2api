package conf

import (
	"chat2api/app/token_pool"
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

func makeTestJWT(t *testing.T, claims map[string]any) string {
	t.Helper()
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	bodyBytes, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal jwt claims: %v", err)
	}
	payload := base64.RawURLEncoding.EncodeToString(bodyBytes)
	sig := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	return hdr + "." + payload + "." + sig
}

func TestInitServerlessParsesChatGPTAccountsJSONAndB64(t *testing.T) {
	origApp := GetApp()
	t.Cleanup(func() {
		setApp(origApp)
		token_pool.GetAccessTokenPool().Reset()
	})

	exp := time.Now().Add(48 * time.Hour).Unix()
	personalJWT := makeTestJWT(t, map[string]any{
		"exp": exp,
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "acc-personal-1",
			"chatgpt_plan_type":  "plus",
		},
		"https://api.openai.com/profile": map[string]any{
			"email": "personal@example.com",
		},
	})
	teamJWT := makeTestJWT(t, map[string]any{
		"exp": exp,
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "ws-team-99",
			"chatgpt_plan_type":  "team",
		},
	})

	sessionPayload := `{
		"accessToken": "` + personalJWT + `",
		"sessionToken": "sess-cookie-abc",
		"account": {"id": "acc-personal-1", "planType": "plus", "structure": "personal"},
		"user": {"email": "personal@example.com"},
		"statsigContext": {"deviceId": "dev-12345", "locale": "zh-CN"}
	}`

	teamArray := `[{
		"tokens": {"access_token": "` + teamJWT + `", "refresh_token": "rt_team_1", "account_id": "ws-team-99"},
		"account": {"id": "ws-team-99", "planType": "team", "structure": "workspace"},
		"proxy": "http://127.0.0.1:7890",
		"puid": "puid-team-1"
	}]`

	t.Setenv("VERCEL_CONFIG_FILE", "")
	t.Setenv("AUTH_TOKENS", "sk-vercel-secret-1, sk-vercel-secret-2")
	t.Setenv("ACCESS_TOKENS", "")
	t.Setenv("ACCESS_TOKEN_PREFIX", "")
	t.Setenv("ACCESS_TOKEN_PREFIXES", "")
	t.Setenv("CHATGPT_ACCESS_TOKENS", "")
	t.Setenv("CHATGPT_ACCOUNTS_JSON", sessionPayload)
	t.Setenv("CHATGPT_ACCOUNTS_JSON_B64", base64.StdEncoding.EncodeToString([]byte(teamArray)))
	t.Setenv("ALLOW_DIRECT_JWT", "")

	cleanup := InitServerless(context.Background())
	defer cleanup(context.Background())

	cfg := GetApp()
	if len(cfg.Auth.AccessTokens) != 2 {
		t.Fatalf("expected 2 auth tokens, got %d", len(cfg.Auth.AccessTokens))
	}
	if cfg.EffectiveAllowDirectJWT() {
		t.Fatalf("expected AllowDirectJWT to default false on serverless")
	}
	if len(cfg.ChatGPTs) != 2 {
		t.Fatalf("expected 2 parsed chatgpt accounts, got %d", len(cfg.ChatGPTs))
	}

	pool := token_pool.GetAccessTokenPool()
	if pool.Size() != 2 {
		t.Fatalf("expected pool size 2, got %d", pool.Size())
	}

	tok0 := pool.FindByAccountIndex(0)
	if tok0 == nil {
		t.Fatalf("expected token at index 0")
	}
	if tok0.SessionToken != "sess-cookie-abc" {
		t.Fatalf("expected SessionToken propagated, got %q", tok0.SessionToken)
	}
	if tok0.DeviceID != "dev-12345" || tok0.Locale != "zh-CN" {
		t.Fatalf("expected DeviceID/Locale propagated, got device=%q locale=%q", tok0.DeviceID, tok0.Locale)
	}
	if tok0.TeamUserID != "" {
		t.Fatalf("personal account should not set TeamUserID, got %q", tok0.TeamUserID)
	}

	tok1 := pool.FindByAccountIndex(1)
	if tok1 == nil {
		t.Fatalf("expected token at index 1")
	}
	if tok1.RefreshToken != "rt_team_1" || tok1.TeamUserID != "ws-team-99" || tok1.Proxy != "http://127.0.0.1:7890" || tok1.PUID != "puid-team-1" {
		t.Fatalf("unexpected team token metadata: %+v", tok1)
	}
}

func TestHideServerlessIndexEnvFlag(t *testing.T) {
	t.Setenv("VERCEL_HIDE_INDEX", "")
	t.Setenv("CHAT2API_VERCEL_HIDE_INDEX", "")
	if HideServerlessIndex() {
		t.Fatalf("expected HideServerlessIndex=false by default")
	}

	t.Setenv("VERCEL_HIDE_INDEX", "true")
	if !HideServerlessIndex() {
		t.Fatalf("expected HideServerlessIndex=true when VERCEL_HIDE_INDEX=true")
	}

	t.Setenv("VERCEL_HIDE_INDEX", "")
	t.Setenv("CHAT2API_VERCEL_HIDE_INDEX", "1")
	if !HideServerlessIndex() {
		t.Fatalf("expected HideServerlessIndex=true when CHAT2API_VERCEL_HIDE_INDEX=1")
	}
}
