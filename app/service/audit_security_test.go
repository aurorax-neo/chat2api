package service_test

import (
	"bytes"
	"chat2api/app/conf"
	"chat2api/app/router"
	"chat2api/app/store"
	"chat2api/app/token_pool"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func makeForgedRS256JWT(sub string) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	payloadJSON := fmt.Sprintf(`{"sub":%q,"iss":"https://auth.openai.com","exp":%d}`, sub, time.Now().Add(time.Hour).Unix())
	payload := base64.RawURLEncoding.EncodeToString([]byte(payloadJSON))
	sig := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte("A"), 48))
	return hdr + "." + payload + "." + sig
}

func TestForgedRS256JWTRejectedByDefaultAndDirectModelsDoesNotBorrowPool(t *testing.T) {
	t.Setenv("ALLOW_DIRECT_JWT", "")
	_ = conf.InitServerless(context.Background())
	t.Cleanup(func() {
		t.Setenv("ALLOW_DIRECT_JWT", "")
		t.Setenv("CHATGPT_BASE_URL", "")
		_ = conf.InitServerless(context.Background())
	})

	eng, _, _ := setupFullPluginTestEnv(t)

	forged := makeForgedRS256JWT("auth0|attacker")

	// 1. By default (ALLOW_DIRECT_JWT unset/false), forged RS256 JWT MUST be rejected with 401
	wModels := performJSON(eng, http.MethodGet, "/v1/models", forged, nil)
	if wModels.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for forged RS256 JWT on /v1/models when ALLOW_DIRECT_JWT is disabled, got %d body=%s", wModels.Code, wModels.Body.String())
	}

	wResp := performJSON(eng, http.MethodPost, "/v1/responses", forged, map[string]any{
		"model": "gpt-6",
		"input": "hello",
	})
	if wResp.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for forged RS256 JWT on /v1/responses when ALLOW_DIRECT_JWT is disabled, got %d body=%s", wResp.Code, wResp.Body.String())
	}

	// 2. When ALLOW_DIRECT_JWT=true, /v1/models with direct JWT MUST NOT borrow server token_pool credentials
	var sawPoolToken atomic.Bool
	var sawCallerToken atomic.Bool
	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHdr := r.Header.Get("Authorization")
		if strings.Contains(authHdr, "SERVER_POOL_SECRET_TOK") {
			sawPoolToken.Store(true)
		}
		if authHdr == "Bearer "+forged {
			sawCallerToken.Store(true)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[{"slug":"gpt-6","title":"GPT-6"}]}`))
	}))
	defer mockUpstream.Close()

	t.Setenv("ALLOW_DIRECT_JWT", "true")
	t.Setenv("CHATGPT_BASE_URL", mockUpstream.URL)
	_ = conf.InitServerless(context.Background())

	pool := token_pool.GetAccessTokenPool()
	pool.Reset()
	pool.AddAccessToken(&token_pool.AccessToken{
		Token:     "Bearer SERVER_POOL_SECRET_TOK",
		ExpiresAt: time.Now().Add(time.Hour).Unix(),
	})
	defer pool.Reset()

	wDirect := performJSON(eng, http.MethodGet, "/v1/models", forged, nil)
	if wDirect.Code != http.StatusOK {
		t.Fatalf("expected 200 on /v1/models with ALLOW_DIRECT_JWT=true, got %d body=%s", wDirect.Code, wDirect.Body.String())
	}
	if sawPoolToken.Load() {
		t.Fatalf("/v1/models borrowed server token_pool credential for a direct JWT caller!")
	}
	if !sawCallerToken.Load() {
		t.Fatalf("/v1/models did not forward caller's own Bearer JWT to upstream!")
	}
}

func TestCORSRejectsUntrustedOriginOnAdminAPIAndNeverSendsCredentialsWithWildcard(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", "")
	_ = conf.InitServerless(context.Background())
	t.Cleanup(func() {
		t.Setenv("CORS_ALLOWED_ORIGINS", "")
		_ = conf.InitServerless(context.Background())
	})
	eng := router.NewEngine()

	// 1. Untrusted Origin on /api/v1/* must NOT be reflected and must NOT send Allow-Credentials: true
	req1 := httptest.NewRequest(http.MethodGet, "http://api.chat2api.local/api/v1/settings/public", nil)
	req1.Header.Set("Origin", "https://evil.example.com")
	w1 := httptest.NewRecorder()
	eng.ServeHTTP(w1, req1)
	if acao := w1.Header().Get("Access-Control-Allow-Origin"); acao != "" {
		t.Fatalf("untrusted origin reflected on /api/v1/*: Access-Control-Allow-Origin=%q", acao)
	}
	if acac := w1.Header().Get("Access-Control-Allow-Credentials"); acac != "" {
		t.Fatalf("unexpected Access-Control-Allow-Credentials=%q on untrusted /api/v1/* request", acac)
	}

	// 2. Explicitly whitelisted Origin via CORS_ALLOWED_ORIGINS is allowed without Allow-Credentials: true
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://console.example.com")
	_ = conf.InitServerless(context.Background())
	req2 := httptest.NewRequest(http.MethodOptions, "http://api.chat2api.local/api/v1/auth/login", nil)
	req2.Header.Set("Origin", "https://console.example.com")
	w2 := httptest.NewRecorder()
	eng.ServeHTTP(w2, req2)
	if acao := w2.Header().Get("Access-Control-Allow-Origin"); acao != "https://console.example.com" {
		t.Fatalf("expected whitelisted origin reflected, got %q", acao)
	}
	if acac := w2.Header().Get("Access-Control-Allow-Credentials"); acac == "true" {
		t.Fatalf("expected no Access-Control-Allow-Credentials: true, got %q", acac)
	}

	// 3. /v1/* public AI gateway uses "*" without Allow-Credentials: true even when Origin header is sent
	req3 := httptest.NewRequest(http.MethodOptions, "http://api.chat2api.local/v1/chat/completions", nil)
	req3.Header.Set("Origin", "https://any-sdk-app.example.com")
	w3 := httptest.NewRecorder()
	eng.ServeHTTP(w3, req3)
	if acao := w3.Header().Get("Access-Control-Allow-Origin"); acao != "*" {
		t.Fatalf("expected Access-Control-Allow-Origin=* on /v1/*, got %q", acao)
	}
	if acac := w3.Header().Get("Access-Control-Allow-Credentials"); acac != "" {
		t.Fatalf("expected empty Access-Control-Allow-Credentials on /v1/*, got %q", acac)
	}
}

func TestResetPasswordRequiresTurnstileWhenEnabled(t *testing.T) {
	eng, st, _ := setupFullPluginTestEnv(t)

	_, err := st.UpdateSystemSettings(map[string]string{
		"password_reset_enabled": "true",
		"turnstile_enabled":      "true",
		"turnstile_secret_key":   "ts-secret-key",
	})
	if err != nil {
		t.Fatalf("UpdateSystemSettings: %v", err)
	}
	_, err = st.CreateUser(store.UserInput{
		Email:    "reset-target@example.com",
		Password: "oldPassword123",
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	sum := sha256.Sum256([]byte("654321"))
	if err := st.SaveVerifyCode("reset-target@example.com", "reset_password", hex.EncodeToString(sum[:]), time.Now().Add(5*time.Minute)); err != nil {
		t.Fatalf("SaveVerifyCode: %v", err)
	}

	w := performJSON(eng, http.MethodPost, "/api/v1/auth/reset-password", "", map[string]any{
		"email":        "reset-target@example.com",
		"verify_code":  "654321",
		"new_password": "hackedPassword999",
	})
	if w.Code != http.StatusBadRequest || !strings.Contains(strings.ToLower(w.Body.String()), "turnstile") {
		t.Fatalf("expected 400 turnstile error on /api/v1/auth/reset-password without token, got %d body=%s", w.Code, w.Body.String())
	}
	// Password must remain unchanged
	if _, authErr := st.AuthenticateEmail("reset-target@example.com", "oldPassword123"); authErr != nil {
		t.Fatalf("password was modified despite missing turnstile token: %v", authErr)
	}
}

func TestAdminInstallPluginURLRedactsQueryTokenInAuditLog(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	eng, st, adminToken := setupFullPluginTestEnv(t)

	// Serve a minimal valid zip from local test server, requested with a secret query token
	zipBytes := buildOpenAICompatPluginZip(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	secretURL := srv.URL + "/openai-compat.zip?X-Amz-Signature=ULTRA_SECRET_SIG_999&token=LEAK_ME_NOT"
	w := performJSON(eng, http.MethodPost, "/api/v1/admin/plugins/install/url", adminToken, map[string]any{
		"url":    secretURL,
		"enable": false,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("install from url failed: %d body=%s", w.Code, w.Body.String())
	}

	logs := st.ListAuditsPage(store.PageParams{Page: 1, PageSize: 20}).Items
	found := false
	for _, l := range logs {
		if l.Action == "plugin.install_url" {
			found = true
			if strings.Contains(l.Detail, "ULTRA_SECRET_SIG_999") || strings.Contains(l.Detail, "LEAK_ME_NOT") {
				t.Fatalf("audit log leaked signed query parameters from install URL: %s", l.Detail)
			}
		}
	}
	if !found {
		t.Fatalf("expected plugin.install_url audit entry, got %+v", logs)
	}
}

// Keep unused imports check happy if filepath/json needed later
var (
	_ = filepath.Join
	_ = json.Marshal
)
