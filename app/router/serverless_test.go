package router

import (
	"chat2api/app/conf"
	"chat2api/app/token_pool"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func setupServerlessEnv(t *testing.T, authTokens string) {
	t.Helper()
	t.Setenv("VERCEL_CONFIG_FILE", "")
	t.Setenv("AUTH_TOKENS", authTokens)
	t.Setenv("ACCESS_TOKENS", "")
	t.Setenv("ACCESS_TOKEN_PREFIX", "")
	t.Setenv("ACCESS_TOKEN_PREFIXES", "")
	t.Setenv("CHATGPT_ACCESS_TOKENS", "")
	t.Setenv("CHATGPT_ACCOUNTS_JSON", "")
	t.Setenv("CHATGPT_ACCOUNTS_JSON_B64", "")
	t.Setenv("ALLOW_DIRECT_JWT", "")
	t.Setenv("VERCEL_HIDE_INDEX", "")
	t.Setenv("CHAT2API_VERCEL_HIDE_INDEX", "")
	cleanup := conf.InitServerless(context.Background())
	t.Cleanup(func() {
		cleanup(context.Background())
		token_pool.GetAccessTokenPool().Reset()
	})
}

func TestServerlessEngineFailClosedWithoutAuthTokens(t *testing.T) {
	setupServerlessEnv(t, "")
	engine := NewServerlessEngine()

	// Unauthenticated and forged bearer tokens must all be rejected.
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	pay, _ := json.Marshal(map[string]any{"exp": time.Now().Add(time.Hour).Unix(), "sub": "auth0|test"})
	fakeRS256 := hdr + "." + base64.RawURLEncoding.EncodeToString(pay) + "." + base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))

	cases := []struct {
		name string
		auth string
		path string
	}{
		{"no auth", "", "/v1/accTokens"},
		{"random key", "Bearer sk-attacker", "/v1/accTokens"},
		{"direct RS256 blocked by default", "Bearer " + fakeRS256, "/v1/models"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s (%s): expected 401, got %d body=%s", tc.name, tc.path, w.Code, w.Body.String())
		}
	}
}

func TestServerlessEngineAllowsConfiguredAuthToken(t *testing.T) {
	setupServerlessEnv(t, "sk-vercel-only-secret")
	engine := NewServerlessEngine()

	req := httptest.NewRequest(http.MethodGet, "/v1/accTokens", nil)
	req.Header.Set("Authorization", "Bearer sk-vercel-only-secret")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid AUTH_TOKENS, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestServerlessEngineDisablesAdminAndLeaksNoSecrets(t *testing.T) {
	setupServerlessEnv(t, "sk-secret")
	engine := NewServerlessEngine()

	// Management endpoints must return 503 JSON, not mount SQLite admin or SPA.
	disabledPaths := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/auth/login"},
		{http.MethodGet, "/api/v1/settings/public"},
		{http.MethodGet, "/api/v1/admin/accounts"},
		{http.MethodGet, "/setup/status"},
		{http.MethodGet, "/api/usage/token"},
	}
	for _, tc := range disabledPaths {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s %s: expected 503, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
		if !strings.Contains(strings.ToLower(w.Header().Get("Content-Type")), "application/json") {
			t.Fatalf("%s %s: expected json response", tc.method, tc.path)
		}
	}

	// /health returns minimal status without sensitive counts/secrets.
	hReq := httptest.NewRequest(http.MethodGet, "/health", nil)
	hW := httptest.NewRecorder()
	engine.ServeHTTP(hW, hReq)
	if hW.Code != http.StatusOK {
		t.Fatalf("GET /health: expected 200, got %d", hW.Code)
	}
	if !strings.Contains(hW.Body.String(), `"vercel-serverless"`) {
		t.Fatalf("expected vercel-serverless mode in /health, got %s", hW.Body.String())
	}
	if strings.Contains(hW.Body.String(), "sk-secret") || strings.Contains(hW.Body.String(), "can_use_count") {
		t.Fatalf("/health must not leak secrets or pool counts: %s", hW.Body.String())
	}
	if got := hW.Header().Get("X-Robots-Tag"); !strings.Contains(got, "noindex") {
		t.Fatalf("expected X-Robots-Tag noindex header, got %q", got)
	}

	// /robots.txt disallows crawlers.
	rW := httptest.NewRecorder()
	engine.ServeHTTP(rW, httptest.NewRequest(http.MethodGet, "/robots.txt", nil))
	if rW.Code != http.StatusOK || !strings.Contains(rW.Body.String(), "Disallow: /") {
		t.Fatalf("expected Disallow: / in /robots.txt, got %d body=%s", rW.Code, rW.Body.String())
	}
}

func TestServerlessIndexHTMLJSONAndStealthMode(t *testing.T) {
	setupServerlessEnv(t, "sk-secret")
	engine := NewServerlessEngine()

	// Default browser GET / renders lightweight status page (NOT Vue admin SPA).
	reqHTML := httptest.NewRequest(http.MethodGet, "/", nil)
	reqHTML.Header.Set("Accept", "text/html")
	wHTML := httptest.NewRecorder()
	engine.ServeHTTP(wHTML, reqHTML)
	if wHTML.Code != http.StatusOK {
		t.Fatalf("GET / HTML: expected 200, got %d", wHTML.Code)
	}
	if strings.Contains(wHTML.Body.String(), `id="app"`) {
		t.Fatalf("GET / must not serve Vue admin SPA in serverless mode")
	}
	if !strings.Contains(wHTML.Body.String(), "/v1/responses") {
		t.Fatalf("GET / status page should list /v1/responses endpoint")
	}

	// JSON client GET / returns structured status manifest.
	reqJSON := httptest.NewRequest(http.MethodGet, "/", nil)
	reqJSON.Header.Set("Accept", "application/json")
	wJSON := httptest.NewRecorder()
	engine.ServeHTTP(wJSON, reqJSON)
	if wJSON.Code != http.StatusOK {
		t.Fatalf("GET / JSON: expected 200, got %d", wJSON.Code)
	}
	if !strings.Contains(wJSON.Body.String(), `"admin_console":false`) {
		t.Fatalf("expected admin_console:false in JSON index, got %s", wJSON.Body.String())
	}

	// Stealth mode hides / behind 404.
	t.Setenv("VERCEL_HIDE_INDEX", "true")
	wStealth := httptest.NewRecorder()
	engine.ServeHTTP(wStealth, httptest.NewRequest(http.MethodGet, "/", nil))
	if wStealth.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when VERCEL_HIDE_INDEX=true, got %d body=%s", wStealth.Code, wStealth.Body.String())
	}
}

func TestNormalizeVercelRequest(t *testing.T) {
	cases := []struct {
		name      string
		rawURL    string
		wantPath  string
		wantQuery string
	}{
		{
			name:      "rewritten health path",
			rawURL:    "/api/index?__vercel_path=/health",
			wantPath:  "/health",
			wantQuery: "",
		},
		{
			name:      "rewritten v1 path preserves user query params",
			rawURL:    "/api/index.go?__vercel_path=/v1/models&limit=10&foo=bar",
			wantPath:  "/v1/models",
			wantQuery: "foo=bar&limit=10",
		},
		{
			name:      "rewritten root path",
			rawURL:    "/api/index?__vercel_path=/",
			wantPath:  "/",
			wantQuery: "",
		},
		{
			name:      "direct path passthrough strips internal param only",
			rawURL:    "/v1/responses?__vercel_path=/health&stream=true",
			wantPath:  "/v1/responses",
			wantQuery: "stream=true",
		},
		{
			name:      "direct api index without param falls back to root",
			rawURL:    "/api/index",
			wantPath:  "/",
			wantQuery: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.rawURL, nil)
			NormalizeVercelRequest(req)
			if req.URL.Path != tc.wantPath {
				t.Fatalf("path: want %q, got %q", tc.wantPath, req.URL.Path)
			}
			if req.URL.RawQuery != tc.wantQuery {
				t.Fatalf("rawQuery: want %q, got %q", tc.wantQuery, req.URL.RawQuery)
			}
		})
	}
}
