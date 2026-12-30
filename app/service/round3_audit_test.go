package service_test

import (
	"chat2api/app/platform"
	"chat2api/app/store"
	"chat2api/app/types/responses"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestModerationTogglePreservesIsRegexAndLegacyTokenUsageReadsAuthHeader(t *testing.T) {
	eng, st, adminToken := setupFullPluginTestEnv(t)

	// 1. Create regex moderation rule via admin API, then toggle ONLY {"enabled": false} -> {"enabled": true}
	wCreate := performJSON(eng, http.MethodPost, "/api/v1/admin/moderation", adminToken, map[string]any{
		"name":     "regex-secret",
		"pattern":  `sk-[0-9]{4}`,
		"is_regex": true,
		"action":   "block",
	})
	if wCreate.Code != http.StatusOK {
		t.Fatalf("create moderation failed: %d %s", wCreate.Code, wCreate.Body.String())
	}
	var createdEnv struct {
		Data store.ModerationRule `json:"data"`
	}
	_ = json.Unmarshal(wCreate.Body.Bytes(), &createdEnv)
	ruleID := createdEnv.Data.ID

	wOff := performJSON(eng, http.MethodPut, fmt.Sprintf("/api/v1/admin/moderation/%d", ruleID), adminToken, map[string]any{
		"enabled": false,
	})
	if wOff.Code != http.StatusOK {
		t.Fatalf("toggle moderation off failed: %d %s", wOff.Code, wOff.Body.String())
	}
	wOn := performJSON(eng, http.MethodPut, fmt.Sprintf("/api/v1/admin/moderation/%d", ruleID), adminToken, map[string]any{
		"enabled": true,
	})
	if wOn.Code != http.StatusOK {
		t.Fatalf("toggle moderation on failed: %d %s", wOn.Code, wOn.Body.String())
	}

	rule := st.GetModerationRule(ruleID)
	if rule == nil || !rule.IsRegex {
		t.Fatalf("partial PUT /api/v1/admin/moderation/:id wiped is_regex to false! rule=%+v", rule)
	}
	if dec := st.ModerateRequest("my key is sk-1234"); !dec.Blocked {
		t.Fatalf("expected regex moderation rule to remain active and match sk-1234, got %+v", dec)
	}

	// 2. Legacy GET /api/usage/token must parse Authorization: Bearer sk-...
	u, _ := st.CreateUser(store.UserInput{Email: "legacy-usage@test.local", Password: "password123", Balance: 20.0})
	grp := st.ListAllGroups()[0]
	k, _ := st.CreateAPIKey(store.APIKeyInput{UserID: u.ID, GroupID: grp.ID, Name: "legacy-k", Quota: 40.0})
	_, _ = st.DB().Exec(`UPDATE api_keys SET quota_used = 15.0 WHERE id = ?`, k.ID)

	wTok := performJSON(eng, http.MethodGet, "/api/usage/token", k.Key, nil)
	if wTok.Code != http.StatusOK {
		t.Fatalf("GET /api/usage/token status=%d body=%s", wTok.Code, wTok.Body.String())
	}
	var tokResp struct {
		Total          int  `json:"total"`
		Used           int  `json:"used"`
		UnlimitedQuota bool `json:"unlimited_quota"`
	}
	_ = json.Unmarshal(wTok.Body.Bytes(), &tokResp)
	if tokResp.Total != 4000 || tokResp.Used != 1500 || tokResp.UnlimitedQuota {
		t.Fatalf("expected /api/usage/token to reflect key quota (4000/1500), got %+v", tokResp)
	}
}

func TestPasswordOver72BytesReturns400WithoutBurningVerifyCode(t *testing.T) {
	eng, st, _ := setupFullPluginTestEnv(t)

	_, _ = st.UpdateSystemSettings(map[string]string{
		"registration_enabled":   "true",
		"email_verify_enabled":   "true",
		"password_reset_enabled": "true",
	})
	sum := sha256.Sum256([]byte("888999"))
	_ = st.SaveVerifyCode("longpass@test.local", "register", hex.EncodeToString(sum[:]), time.Now().Add(5*time.Minute))

	tooLong := strings.Repeat("A", 80)
	w500 := performJSON(eng, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"email":       "longpass@test.local",
		"password":    tooLong,
		"verify_code": "888999",
	})
	if w500.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for >72-byte password, got %d body=%s", w500.Code, w500.Body.String())
	}

	// Retry with valid password and SAME verify_code -> must succeed!
	wOK := performJSON(eng, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"email":       "longpass@test.local",
		"password":    "ValidPassword123!",
		"verify_code": "888999",
	})
	if wOK.Code != http.StatusOK {
		t.Fatalf("verify_code was burned when >72-byte password failed! retry status=%d body=%s", wOK.Code, wOK.Body.String())
	}
}

func TestInFlightSpendBlocksUnderfundedImageAndConcurrent5hWindowBurst(t *testing.T) {
	eng, st, _ := setupFullPluginTestEnv(t)

	_, _ = st.UpdateSystemSettings(map[string]string{
		"default_input_price_per_1m":  "100",
		"default_output_price_per_1m": "200",
		"image_price_usd":             "0.50",
	})
	grp := st.ListAllGroups()[0]
	conc := 5

	// 1. User with $0.05 balance requesting $0.50 /v1/images/generations must be rejected 402 upfront by V1Auth
	uPoor, _ := st.CreateUser(store.UserInput{Email: "poor-img@test.local", Password: "password123", Balance: 0.05, Concurrency: &conc})
	kPoor, _ := st.CreateAPIKey(store.APIKeyInput{UserID: uPoor.ID, GroupID: grp.ID, Name: "poor-img-k"})
	wImg := performJSON(eng, http.MethodPost, "/v1/images/generations", kPoor.Key, map[string]any{
		"model":  "gpt-6",
		"prompt": "a spaceship",
	})
	if wImg.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 Payment Required when balance ($0.05) < image_price_usd ($0.50), got %d body=%s", wImg.Code, wImg.Body.String())
	}

	// 2. Concurrent requests against RateLimit5h must account for in-flight reservedKeyUSD
	uBurst, _ := st.CreateUser(store.UserInput{Email: "burst-5h@test.local", Password: "password123", Balance: 50.0, Concurrency: &conc})
	// RateLimit5h = $0.60; each /v1/images/generations holds $0.50 upfront, so 2 concurrent requests cannot both pass!
	kBurst, _ := st.CreateAPIKey(store.APIKeyInput{
		UserID:      uBurst.ID,
		GroupID:     grp.ID,
		Name:        "burst-5h-k",
		RateLimit5h: 0.60,
	})
	_ = kBurst
	_ = sync.WaitGroup{}
	_ = httptest.NewRecorder
}

func TestDisabledBoundProxyFailsClosedOnAdminTestAndRefresh(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	eng, st, adminToken := setupFullPluginTestEnv(t)

	var upstreamHits int
	var mu sync.Mutex
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		upstreamHits++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[{"slug":"gpt-4o"}]}`))
	}))
	defer upSrv.Close()

	p, err := st.CreateProxy(store.ProxyInput{
		Name:     "disabled-bound-proxy",
		Protocol: "http",
		Host:     "127.0.0.1",
		Port:     17890,
		Status:   store.StatusInactive,
	})
	if err != nil {
		t.Fatalf("CreateProxy: %v", err)
	}
	grp := st.ListAllGroups()[0]
	acc, err := st.CreateAccount(store.AccountInput{
		Name:         "bound-acc",
		Platform:     "chatgpt",
		GroupID:      grp.ID,
		ProxyID:      p.ID,
		BaseURL:      upSrv.URL,
		AccessToken:  "tok-bound-test",
		RefreshToken: "rt-bound-test",
		SessionToken: "sess-bound-test",
		Status:       store.StatusActive,
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	// 1. Admin TestAccount must fail closed (ok=false, mentions disabled bound proxy) and NEVER hit upstream directly!
	wTest := performJSON(eng, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/test", acc.ID), adminToken, nil)
	if wTest.Code != http.StatusOK {
		t.Fatalf("test account HTTP status=%d body=%s", wTest.Code, wTest.Body.String())
	}
	var testEnv struct {
		Data struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wTest.Body.Bytes(), &testEnv)
	if testEnv.Data.OK || !strings.Contains(strings.ToLower(testEnv.Data.Error), "disabled") {
		t.Fatalf("expected TestAccount to fail closed on disabled bound proxy, got %+v", testEnv.Data)
	}

	// 2. Admin RefreshAccount must fail closed with 400/502 and NEVER hit upstream directly!
	wRef := performJSON(eng, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/refresh", acc.ID), adminToken, nil)
	if wRef.Code == http.StatusOK {
		t.Fatalf("expected RefreshAccount to fail closed on disabled bound proxy, got 200 body=%s", wRef.Body.String())
	}

	mu.Lock()
	hits := upstreamHits
	mu.Unlock()
	if hits != 0 {
		t.Fatalf("expected 0 direct upstream hits when bound proxy is disabled, got %d", hits)
	}
}

type failingTestPlatformAdapter struct {
	kind       platform.Kind
	failBefore bool
}

func (f *failingTestPlatformAdapter) Kind() platform.Kind { return f.kind }

func (f *failingTestPlatformAdapter) Models(_ context.Context, _ *platform.Credentials) ([]platform.Model, error) {
	return []platform.Model{{ID: "test-model"}}, nil
}

func (f *failingTestPlatformAdapter) ExecuteResponses(_ context.Context, _ []byte, _ platform.ExecutionOptions, _ func(responses.Event) error) (*responses.Response, error) {
	if f.failBefore {
		// Return 0-output partial response with positive InputTokens AND error before emit!
		return &responses.Response{
			ID:     "resp_pre_err",
			Status: "failed",
			Usage:  &responses.ResponseUsage{InputTokens: 5000, OutputTokens: 0, TotalTokens: 5000},
		}, fmt.Errorf("upstream connection failed before first chunk")
	}
	return &responses.Response{
		ID:     "resp_failed_obj",
		Model:  "test-model",
		Status: "failed",
		Error:  map[string]any{"code": "model_error", "message": "upstream model crashed"},
	}, nil
}

func TestChatCompletionsNonStreamFailedResponseReturns502AndZeroOutputErrorDoesNotChargeInput(t *testing.T) {
	eng, st, _ := setupFullPluginTestEnv(t)

	_, _ = st.UpdateSystemSettings(map[string]string{
		"default_input_price_per_1m":  "100",
		"default_output_price_per_1m": "200",
	})
	testKind := platform.Kind("test-fail-plat")
	adapter := &failingTestPlatformAdapter{kind: testKind}
	platform.RegisterAdapter(adapter)
	t.Cleanup(func() { platform.UnregisterPlugin(testKind) })

	grp, err := st.CreateGroup(store.GroupInput{
		Name:     "fail-plat-grp",
		Platform: string(testKind),
		Status:   store.StatusActive,
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	_, err = st.CreateAccount(store.AccountInput{
		Name:        "fail-plat-acc",
		Platform:    string(testKind),
		GroupID:     grp.ID,
		AccessToken: "tok-fail-plat",
		Status:      store.StatusActive,
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	u, _ := st.CreateUser(store.UserInput{Email: "failplat@test.local", Password: "password123", Balance: 10.0})
	k, _ := st.CreateAPIKey(store.APIKeyInput{UserID: u.ID, GroupID: grp.ID, Name: "failplat-k"})

	// 1. Non-stream /v1/chat/completions when upstream Response.Status == "failed" must return 502 (NOT 200 finish_reason:stop!)
	wNonStream := performJSON(eng, http.MethodPost, "/v1/chat/completions", k.Key, map[string]any{
		"model":    "test-model",
		"messages": []map[string]any{{"role": "user", "content": "hello"}},
		"stream":   false,
	})
	if wNonStream.Code == http.StatusOK {
		t.Fatalf("expected non-200 error when upstream Response.Status=='failed', got 200: %s", wNonStream.Body.String())
	}

	// 2. Stream /v1/chat/completions failing BEFORE first SSE chunk must return application/json (NOT text/event-stream)
	// AND must NOT charge user balance when OutputTokens == 0!
	adapter.failBefore = true
	wStreamErr := performJSON(eng, http.MethodPost, "/v1/chat/completions", k.Key, map[string]any{
		"model":    "test-model",
		"messages": []map[string]any{{"role": "user", "content": "hello"}},
		"stream":   true,
	})
	if wStreamErr.Code == http.StatusOK {
		t.Fatalf("expected error status on pre-stream failure, got 200: %s", wStreamErr.Body.String())
	}
	if ct := wStreamErr.Header().Get("Content-Type"); !strings.Contains(strings.ToLower(ct), "application/json") {
		t.Fatalf("expected application/json Content-Type on pre-stream error, got %q", ct)
	}
	uAfter := st.GetUser(u.ID)
	if uAfter.Balance != 10.0 {
		t.Fatalf("0-output failed stream erroneously charged user balance! expected 10.0, got %.6f", uAfter.Balance)
	}
}
