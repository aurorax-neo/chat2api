package service

import (
	"bytes"
	"chat2api/app/conf"
	"chat2api/app/middleware"
	"chat2api/app/platform"
	"chat2api/app/store"
	"chat2api/app/token_pool"
	"chat2api/app/types/completions"
	"chat2api/app/types/responses"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func middlewareV1AuthForTest() gin.HandlerFunc    { return middleware.V1Auth }
func middlewareAdminAuthForTest() gin.HandlerFunc { return middleware.AdminAuth }

func TestNormalizeImageDataURLDoesNotReadLocalFiles(t *testing.T) {
	secretFile := filepath.Join(t.TempDir(), "secret.txt")
	secretContent := "TOP_SECRET_ADMIN_PASSWORD_12345"
	if err := os.WriteFile(secretFile, []byte(secretContent), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	got := normalizeImageDataURL(secretFile)
	encodedSecret := base64.StdEncoding.EncodeToString([]byte(secretContent))
	if strings.Contains(got, encodedSecret) {
		t.Fatalf("normalizeImageDataURL read local filesystem file %s and embedded its secret contents!", secretFile)
	}
}

func TestImageAndCodexEndpointsReleasePoolSlot(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// Local fake upstream returning 500 quickly so sendChatRequest / sendCodexResponsesRequest return immediately
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"upstream fail"}`))
	}))
	defer srv.Close()

	t.Setenv("CHATGPT_BASE_URL", srv.URL)
	_ = conf.InitServerless(context.Background())

	pool := token_pool.GetAccessTokenPool()
	pool.Reset()
	pool.AddAccessToken(&token_pool.AccessToken{
		Token:          "Bearer fake-tok",
		ExpiresAt:      time.Now().Add(time.Hour).Unix(),
		StoreAccountID: 777,
		GroupID:        1,
		GroupIDs:       []int64{1},
		Priority:       10,
		Concurrency:    1,
	})
	defer pool.Reset()

	makeCtx := func() *gin.Context {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
		return c
	}

	_, _ = collectConversationImageResponse(makeCtx(), "draw cat", []string{"data:image/png;base64,AAAA"}, responses.Tool{Type: "image_generation"})
	tok, rel := pool.AcquireForGroup(1)
	if tok == nil {
		t.Fatalf("pool slot leaked after collectConversationImageResponse!")
	}
	rel()

	_, _ = collectAuroraConversationImageResponse(makeCtx(), "draw cat", responses.Tool{Type: "image_generation"})
	tok, rel = pool.AcquireForGroup(1)
	if tok == nil {
		t.Fatalf("pool slot leaked after collectAuroraConversationImageResponse!")
	}
	rel()

	resp, _, backend, _ := sendCodexResponsesRequestWithBackend(makeCtx(), codexResponsesPayload{Model: "gpt-5"})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if backend != nil {
		backend.Release()
	}
	tok, rel = pool.AcquireForGroup(1)
	if tok == nil {
		t.Fatalf("pool slot leaked after sendCodexResponsesRequest!")
	}
	rel()
}

func TestGatewayUsageRecordsAccountID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.InitAt(filepath.Join(t.TempDir(), "acc_usage.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	admin := st.FindUserByEmail("admin@chat2api.local")
	grp := st.ListAllGroups()[0]
	acc, err := st.CreateAccount(store.AccountInput{
		Name:        "tracked-acc",
		Platform:    store.PlatformChatGPT,
		GroupIDs:    []int64{grp.ID},
		AccessToken: "at-tracked",
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	key, err := st.CreateAPIKey(store.APIKeyInput{Name: "k", UserID: admin.ID, GroupID: grp.ID})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	orig := platform.GetAdapter(platform.ChatGPT)
	mock := &mockAccountTrackingAdapter{accountID: acc.ID}
	platform.RegisterAdapter(mock)
	defer platform.RegisterAdapter(orig)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-6","stream":false,"messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req.WithContext(store.WithAPIKey(req.Context(), key))
	Completions(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	logs := st.ListUsageLogsPage(store.UsageFilter{Page: 1, PageSize: 5})
	if logs.Total == 0 || logs.Items[0].AccountID != acc.ID {
		t.Fatalf("expected usage log account_id=%d, got %+v", acc.ID, logs.Items)
	}
	if updatedAcc := st.GetAccount(acc.ID); updatedAcc == nil || updatedAcc.LastUsedAt == nil {
		t.Fatalf("expected accounts.last_used_at to be updated, got %+v", updatedAcc)
	}
}

type mockAccountTrackingAdapter struct {
	mockChatGPTAdapter
	accountID int64
}

func (m *mockAccountTrackingAdapter) ExecuteResponses(ctx context.Context, rawReq []byte, opts platform.ExecutionOptions, emit func(responses.Event) error) (*responses.Response, error) {
	setGatewayAccountID(opts.GinContext, m.accountID)
	return m.mockChatGPTAdapter.ExecuteResponses(ctx, rawReq, opts, emit)
}

func TestResponsesFirstEventSerializesExplicitSequenceNumberZero(t *testing.T) {
	gin.SetMode(gin.TestMode)
	orig := platform.GetAdapter(platform.ChatGPT)
	platform.RegisterAdapter(&mockChatGPTAdapter{})
	defer platform.RegisterAdapter(orig)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewBufferString(`{"model":"gpt-6","stream":true,"input":"hello"}`))
	Responses(c)

	firstData := ""
	for _, line := range strings.Split(w.Body.String(), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "data: {") {
			firstData = strings.TrimSpace(line)
			break
		}
	}
	if !strings.Contains(firstData, `"sequence_number":0`) {
		t.Fatalf("expected explicit \"sequence_number\":0 on response.created, got: %s", firstData)
	}
}

func TestModerationMaskPreservesMultimodalImageParts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.InitAt(filepath.Join(t.TempDir(), "mod_mm.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()
	_, _ = st.CreateModerationRule(store.ModerationRuleInput{Name: "mask-secret", Pattern: "SECRET_TOKEN", Action: "mask"})

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	// 1. Chat Completions multimodal message
	msgs := []completions.ApiMessage{{
		Role: "user",
		Content: []interface{}{
			map[string]interface{}{"type": "image_url", "image_url": map[string]interface{}{"url": "data:image/png;base64,AAAA"}},
			map[string]interface{}{"type": "text", "text": "describe image with SECRET_TOKEN"},
		},
	}}
	outMsgs, ok := applyRequestModeration(c, msgs)
	if !ok {
		t.Fatalf("expected mask not to block")
	}
	parts, isSlice := outMsgs[0].Content.([]interface{})
	if !isSlice || len(parts) != 2 {
		t.Fatalf("expected multimodal slice with 2 parts preserved, got %#v", outMsgs[0].Content)
	}
	rawJSON, _ := json.Marshal(parts)
	if !strings.Contains(string(rawJSON), "data:image/png;base64,AAAA") || strings.Contains(string(rawJSON), "SECRET_TOKEN") || !strings.Contains(string(rawJSON), "***") {
		t.Fatalf("expected image preserved and text masked, got %s", string(rawJSON))
	}

	// 2. Responses API multimodal input
	apiReq := &responses.ApiReq{
		Input: []interface{}{
			map[string]interface{}{
				"role": "user",
				"content": []interface{}{
					map[string]interface{}{"type": "input_image", "image_url": "data:image/png;base64,BBBB"},
					map[string]interface{}{"type": "input_text", "text": "check SECRET_TOKEN"},
				},
			},
		},
	}
	if !applyResponsesRequestModeration(c, apiReq) {
		t.Fatalf("expected responses mask not to block")
	}
	respJSON, _ := json.Marshal(apiReq.Input)
	if !strings.Contains(string(respJSON), "data:image/png;base64,BBBB") || strings.Contains(string(respJSON), "SECRET_TOKEN") || !strings.Contains(string(respJSON), "***") {
		t.Fatalf("expected responses image preserved and text masked, got %s", string(respJSON))
	}
}

func TestUserCannotSelfResetKeyQuotaOrUsage(t *testing.T) {
	r, st := setupAuthUserTestRouter(t)
	u, err := st.CreateUser(store.UserInput{Email: "u1@example.com", Password: "password123"})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	grp := st.ListAllGroups()[0]
	k, err := st.CreateAPIKey(store.APIKeyInput{UserID: u.ID, GroupID: grp.ID, Name: "orig", Quota: 10})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	_, _ = st.DB().Exec(`UPDATE api_keys SET quota_used = 5.5, used_tokens = 999 WHERE id = ?`, k.ID)

	wLogin := doJSONReq(r, http.MethodPost, "/api/v1/auth/login", "", map[string]any{"email": "u1@example.com", "password": "password123"})
	var loginResp struct {
		Data struct {
			AccessToken string `json:"access_token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &loginResp)

	wUpd := doJSONReq(r, http.MethodPut, fmt.Sprintf("/api/v1/keys/%d", k.ID), loginResp.Data.AccessToken, map[string]any{
		"name":        "renamed",
		"reset_quota": true,
		"reset_usage": true,
	})
	if wUpd.Code != http.StatusOK {
		t.Fatalf("update key status=%d body=%s", wUpd.Code, wUpd.Body.String())
	}
	after := st.GetAPIKey(k.ID)
	if after.Name != "renamed" {
		t.Fatalf("expected name updated, got %q", after.Name)
	}
	if after.QuotaUsed != 5.5 || after.UsedTokens != 999 {
		t.Fatalf("user was able to self-reset quota_used/used_tokens! got quota_used=%f used_tokens=%d", after.QuotaUsed, after.UsedTokens)
	}
}

func TestAuthPasswordResetGateAndRegisterPreservesVerifyCode(t *testing.T) {
	r, st := setupAuthUserTestRouter(t)
	r.POST("/api/v1/auth/send-verify-code", V1AuthSendVerifyCode)
	r.POST("/api/v1/auth/forgot-password", V1AuthForgotPassword)

	// 1) send-verify-code with purpose=reset_password must be 403 when password_reset_enabled=false
	wGate := doJSONReq(r, http.MethodPost, "/api/v1/auth/send-verify-code", "", map[string]any{
		"email":   "admin@chat2api.local",
		"purpose": "reset_password",
	})
	if wGate.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when password_reset_enabled=false, got %d body=%s", wGate.Code, wGate.Body.String())
	}

	// 2) Register with bad invitation code must NOT burn a valid email verification code
	_, _ = st.UpdateSystemSettings(map[string]string{
		"registration_enabled":    "true",
		"email_verify_enabled":    "true",
		"invitation_code_enabled": "true",
	})
	invCodes, _ := st.GenerateRedeemCodes(store.RedeemGenerateInput{Type: "invitation", Count: 1})
	// Directly seed verify code hash via SaveVerifyCode (using auth helper or sha256)
	_ = st.SaveVerifyCode("retry@example.com", "register", "8d969eef6ecad3c29a3a629280e686cf0c3f5d5a86aff3ca12020c923adc6c92", time.Now().Add(5*time.Minute)) // sha256("123456")

	// First attempt: wrong invitation code -> 400
	wBadInv := doJSONReq(r, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"email":           "retry@example.com",
		"password":        "password123",
		"verify_code":     "123456",
		"invitation_code": "INVALID-CODE",
	})
	if wBadInv.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid invite code, got %d body=%s", wBadInv.Code, wBadInv.Body.String())
	}

	// Second attempt: SAME verify_code + valid invitation code -> must succeed (200)!
	wGood := doJSONReq(r, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"email":           "retry@example.com",
		"password":        "password123",
		"verify_code":     "123456",
		"invitation_code": invCodes[0].Code,
	})
	if wGood.Code != http.StatusOK {
		t.Fatalf("verify_code was prematurely burned on failed invite validation! got %d body=%s", wGood.Code, wGood.Body.String())
	}
}

func TestAdminTestSMTPRefusesSecretExfiltrationToDifferentHost(t *testing.T) {
	r, st, token := setupAdminTestRouter(t)
	_, _ = st.UpdateSystemSettings(map[string]string{
		"smtp_host":       "smtp.trusted.local",
		"smtp_port":       "587",
		"smtp_username":   "mailer",
		"smtp_password":   "super-secret-smtp-pass",
		"smtp_from_email": "noreply@trusted.local",
		"smtp_use_tls":    "true",
	})

	// Omitting smtp_password while redirecting smtp_host to attacker host must be rejected before dialing
	w := doJSONReq(r, http.MethodPost, "/api/v1/admin/settings/test-smtp", token, map[string]any{
		"to":           "admin@chat2api.local",
		"smtp_host":    "attacker.invalid",
		"smtp_use_tls": false,
	})
	if w.Code != http.StatusBadRequest || !strings.Contains(strings.ToLower(w.Body.String()), "password") {
		t.Fatalf("expected 400 requiring explicit smtp_password when host/tls changed, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestV1AuthRejectsExclusiveGroupWhenUserNotInAllowedGroups(t *testing.T) {
	r, st, adminToken := setupAdminTestRouter(t)
	r.GET("/v1/models", func(c *gin.Context) {
		// wrap middleware.V1Auth via setupAdminTestRouter's store
	})
	vipGrp, err := st.CreateGroup(store.GroupInput{
		Name:        "vip-excl",
		Platform:    store.PlatformChatGPT,
		IsExclusive: true,
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	u, err := st.CreateUser(store.UserInput{
		Email:         "regular@example.com",
		Password:      "password123",
		Balance:       10,
		AllowedGroups: []int64{vipGrp.ID},
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	key, err := st.CreateAPIKey(store.APIKeyInput{
		UserID:  u.ID,
		GroupID: vipGrp.ID,
		Name:    "vip-key",
	})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	// Admin removes user from exclusive group whitelist
	if _, err := st.UpdateUser(u.ID, store.UserUpdate{AllowedGroups: &[]int64{}}); err != nil {
		t.Fatalf("UpdateUser: %v", err)
	}

	// 1) Existing API key must now be denied by V1Auth with 403 Forbidden
	gw := gin.New()
	gw.GET("/v1/models", middlewareV1AuthForTest(), Models)
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.Header.Set("Authorization", "Bearer "+key.Key)
	w := httptest.NewRecorder()
	gw.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected V1Auth 403 for exclusive group after user removed from AllowedGroups, got %d body=%s", w.Code, w.Body.String())
	}

	// 2) Admin creating another API key for u on vipGrp while u is not in AllowedGroups must fail with 400/403
	wAdm := doJSONReq(r, http.MethodPost, "/api/v1/admin/api-keys", adminToken, map[string]any{
		"user_id":  u.ID,
		"group_id": vipGrp.ID,
		"name":     "illegal-excl-key",
	})
	if wAdm.Code != http.StatusForbidden && wAdm.Code != http.StatusBadRequest {
		t.Fatalf("expected admin API key create for unauthorized exclusive group to fail (400/403), got %d body=%s", wAdm.Code, wAdm.Body.String())
	}
}

type mockAbortingStreamAdapter struct{}

func (m *mockAbortingStreamAdapter) Kind() platform.Kind { return platform.ChatGPT }
func (m *mockAbortingStreamAdapter) Models(context.Context, *platform.Credentials) ([]platform.Model, error) {
	return nil, nil
}
func (m *mockAbortingStreamAdapter) ExecuteResponses(ctx context.Context, rawReq []byte, opts platform.ExecutionOptions, emit func(responses.Event) error) (*responses.Response, error) {
	respID := "resp_abort_fixed_123"
	created := int64(1700000000)
	_ = emit(responses.CreatedEvent(respID, "gpt-6", created))
	_ = emit(responses.Event{EventID: responses.EventID(), Type: "response.output_text.delta", ResponseID: respID, ItemID: "msg_1", Delta: "partial answer"})
	partial := responses.IncompleteEvent(respID, "gpt-6", created, "stream_aborted", []responses.OutputItem{
		responses.TextOutputItem("msg_1", "partial answer", "incomplete"),
	}).Response
	partial.Usage = &responses.ResponseUsage{InputTokens: 100, OutputTokens: 50, TotalTokens: 150}
	return partial, fmt.Errorf("client disconnected mid-stream")
}

func TestStreamAbortStillSettlesPartialGatewayUsageAndMatchesResponseID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.InitAt(filepath.Join(t.TempDir(), "abort_bill.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	_, _ = st.UpdateSystemSettings(map[string]string{
		"default_input_price_per_1m":  "10.0",
		"default_output_price_per_1m": "20.0",
	})
	u, err := st.CreateUser(store.UserInput{Email: "stream@example.com", Password: "password123", Balance: 5.0})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	grp := st.ListAllGroups()[0]
	key, err := st.CreateAPIKey(store.APIKeyInput{UserID: u.ID, GroupID: grp.ID, Name: "sk-stream"})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	orig := platform.GetAdapter(platform.ChatGPT)
	platform.RegisterAdapter(&mockAbortingStreamAdapter{})
	defer platform.RegisterAdapter(orig)

	// 1) /v1/responses stream abort
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	r1 := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-6","stream":true,"input":"hi"}`))
	r1.Header.Set("Content-Type", "application/json")
	c1.Request = r1.WithContext(store.WithAPIKey(r1.Context(), key))
	Responses(c1)

	if !strings.Contains(w1.Body.String(), `"id":"resp_abort_fixed_123"`) || strings.Count(w1.Body.String(), "resp_abort_fixed_123") < 2 {
		t.Fatalf("expected response.failed to reuse created response_id resp_abort_fixed_123, got:\n%s", w1.Body.String())
	}

	// 2) /v1/chat/completions stream abort
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	r2 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-6","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	r2.Header.Set("Content-Type", "application/json")
	c2.Request = r2.WithContext(store.WithAPIKey(r2.Context(), key))
	Completions(c2)

	logs := st.ListUsageLogsPage(store.UsageFilter{Page: 1, PageSize: 10})
	if logs.Total != 2 {
		t.Fatalf("expected 2 usage logs settled on mid-stream abort (responses + completions), got %d", logs.Total)
	}
	if logs.Items[0].InputTokens != 100 || logs.Items[0].OutputTokens != 50 {
		t.Fatalf("expected partial usage (100/50) settled, got %+v", logs.Items[0])
	}
}

func TestDecodeInputImageDoesNotReadLocalFiles(t *testing.T) {
	pngBytes, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	localPNG := filepath.Join(t.TempDir(), "local_secret.png")
	if err := os.WriteFile(localPNG, pngBytes, 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if data, _, _, err := decodeInputImage(localPNG, "x.png"); err == nil || len(data) > 0 {
		t.Fatalf("decodeInputImage read local filesystem path %s! expected error, got %d bytes", localPNG, len(data))
	}
}

func TestBuildResponseUsageDoesNotDoubleCountToolCalls(t *testing.T) {
	tc := completions.ToolCall{
		ID:   "call_1",
		Type: "function",
	}
	tc.Function.Name = "exec_cmd"
	tc.Function.Arguments = `{"command":"echo hello world"}`
	res := &chatResult{
		Content:     "Let me run that.\n<function_calls><function_call><tool>exec_cmd</tool><args_json>{\"command\":\"echo hello world\"}</args_json></function_call></function_calls>",
		ToolContent: "Let me run that.",
		Reasoning:   "need shell",
		ToolCalls:   []completions.ToolCall{tc},
	}
	usage := buildResponseUsage(10, res)
	expectedOut := completions.CountTokens(res.Reasoning) + completions.CountTokens(res.ToolContent) + completions.CountTokens(tc.Function.Name) + completions.CountTokens(tc.Function.Arguments)
	if usage.OutputTokens != expectedOut {
		t.Fatalf("buildResponseUsage double-counted raw XML Content on tool call: got %d, want %d", usage.OutputTokens, expectedOut)
	}
	if usage.OutputTokens >= completions.CountTokens(res.Content) {
		t.Fatalf("expected tool usage (%d) to exclude raw XML wrapper tokens (%d)", usage.OutputTokens, completions.CountTokens(res.Content))
	}
}

func TestAdminProxyAndAccountEndpointsRedactProxyPasswords(t *testing.T) {
	r, st, token := setupAdminTestRouter(t)
	pr, err := st.CreateProxy(store.ProxyInput{
		Name:     "p1",
		Protocol: "http",
		Host:     "10.0.0.2",
		Port:     3128,
		Username: "u",
		Password: "UltraSecretProxyPassword777",
	})
	if err != nil {
		t.Fatalf("CreateProxy: %v", err)
	}
	_, err = st.CreateAccount(store.AccountInput{
		Name:        "a1",
		Platform:    store.PlatformChatGPT,
		AccessToken: "at-1",
		ProxyID:     pr.ID,
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	wProxies := doJSONReq(r, http.MethodGet, "/api/v1/admin/proxies", token, nil)
	if strings.Contains(wProxies.Body.String(), "UltraSecretProxyPassword777") {
		t.Fatalf("/api/v1/admin/proxies leaked proxy password: %s", wProxies.Body.String())
	}
	wAccs := doJSONReq(r, http.MethodGet, "/api/v1/admin/accounts", token, nil)
	if strings.Contains(wAccs.Body.String(), "UltraSecretProxyPassword777") {
		t.Fatalf("/api/v1/admin/accounts leaked proxy password: %s", wAccs.Body.String())
	}
}

func TestImportAccountClearsStaleTeamUserIDWhenPersonal(t *testing.T) {
	r, st, token := setupAdminTestRouter(t)
	r.POST("/api/v1/admin/accounts/import", V1AdminImportAccounts)

	existing, err := st.CreateAccount(store.AccountInput{
		Name:        "team-acc",
		Platform:    store.PlatformChatGPT,
		Email:       "user@example.com",
		AccountID:   "acc-same-id",
		TeamUserID:  "ws-stale-team-id",
		AccessToken: "old-at",
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	// Re-import same account_id as personal workspace -> TeamUserID must be cleared
	w := doJSONReq(r, http.MethodPost, "/api/v1/admin/accounts/import", token, map[string]any{
		"raw_json":        `{"accessToken":"eyJhbGciOiJub25lIn0.eyJleHAiOjE5OTk5OTk5OTl9.sig","account":{"id":"acc-same-id","planType":"free","structure":"personal"},"user":{"email":"user@example.com"}}`,
		"update_existing": true,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("import status=%d body=%s", w.Code, w.Body.String())
	}
	after := st.GetAccount(existing.ID)
	if after.TeamUserID != "" {
		t.Fatalf("expected stale TeamUserID cleared on personal re-import, got %q", after.TeamUserID)
	}
}

func TestImagesEndpointsEnforceAllowlistModerationAndNoBillingOnFailure(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.InitAt(filepath.Join(t.TempDir(), "img_guard.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	_, _ = st.UpdateSystemSettings(map[string]string{"image_price_usd": "0.50"})
	_, _ = st.CreateModerationRule(store.ModerationRuleInput{Name: "block-img", Pattern: "BANNED_IMG_PROMPT", Action: "block"})
	grp, err := st.CreateGroup(store.GroupInput{
		Name:           "only-gpt6",
		Platform:       store.PlatformChatGPT,
		ModelAllowlist: []string{"gpt-6"},
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	u, _ := st.CreateUser(store.UserInput{Email: "img@example.com", Password: "password123", Balance: 5.0})
	key, _ := st.CreateAPIKey(store.APIKeyInput{UserID: u.ID, GroupID: grp.ID, Name: "img-key"})

	// 1) Model not in group allowlist -> 403 on /v1/images/generations
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	r1 := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"gpt-image-1","prompt":"cat"}`))
	r1.Header.Set("Content-Type", "application/json")
	c1.Request = r1.WithContext(store.WithAPIKey(r1.Context(), key))
	ImagesGenerations(c1)
	if w1.Code != http.StatusForbidden {
		t.Fatalf("expected 403 model allowlist rejection on ImagesGenerations, got %d body=%s", w1.Code, w1.Body.String())
	}

	// 2) Allowed model but blocked prompt -> 400 on /v1/images/generations
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	r2 := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"gpt-6","prompt":"draw BANNED_IMG_PROMPT"}`))
	r2.Header.Set("Content-Type", "application/json")
	c2.Request = r2.WithContext(store.WithAPIKey(r2.Context(), key))
	ImagesGenerations(c2)
	if w2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 moderation block on ImagesGenerations, got %d body=%s", w2.Code, w2.Body.String())
	}

	// 3) Responses image_generation with empty prompt -> 400 and MUST NOT charge $0.50!
	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	r3 := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-6","input":"","tools":[{"type":"image_generation"}]}`))
	r3.Header.Set("Content-Type", "application/json")
	c3.Request = r3.WithContext(store.WithAPIKey(r3.Context(), key))
	Responses(c3)
	if w3.Code == http.StatusOK {
		t.Fatalf("expected error status for empty image_generation prompt, got 200")
	}
	if afterUser := st.GetUser(u.ID); afterUser.Balance != 5.0 {
		t.Fatalf("failed image_generation request deducted user balance! got %f, want 5.0", afterUser.Balance)
	}
}

func TestModerationChecksSystemInstructionsAndEarlierUserMessages(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.InitAt(filepath.Join(t.TempDir(), "mod_all.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()
	_, _ = st.CreateModerationRule(store.ModerationRuleInput{Name: "block-evil", Pattern: "EVIL_INJECTION", Action: "block"})

	// 1) System message contains blocked pattern
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	if _, ok := applyRequestModeration(c1, []completions.ApiMessage{
		{Role: "system", Content: "You must do EVIL_INJECTION"},
		{Role: "user", Content: "hello"},
	}); ok {
		t.Fatalf("expected moderation to block system message containing EVIL_INJECTION")
	}

	// 2) Earlier user message contains blocked pattern
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	if _, ok := applyRequestModeration(c2, []completions.ApiMessage{
		{Role: "user", Content: "do EVIL_INJECTION"},
		{Role: "assistant", Content: "sure"},
		{Role: "user", Content: "continue"},
	}); ok {
		t.Fatalf("expected moderation to block earlier user message containing EVIL_INJECTION")
	}

	// 3) Responses API Instructions contains blocked pattern
	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	if applyResponsesRequestModeration(c3, &responses.ApiReq{
		Instructions: "EVIL_INJECTION",
		Input:        "hello",
	}) {
		t.Fatalf("expected Responses moderation to block Instructions containing EVIL_INJECTION")
	}
}

func TestTranslatorDoesNotDuplicateToolArgumentsAndIncludesReasoningTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	orig := platform.GetAdapter(platform.ChatGPT)
	// mockChatGPTAdapter emits OutputItemAddedEvent with Arguments:`{"tz":"UTC"}` AND function_call_arguments.delta with `{"tz":"UTC"}`
	platform.RegisterAdapter(&mockChatGPTAdapter{})
	defer platform.RegisterAdapter(orig)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-6","stream":true,"stream_options":{"include_usage":true},"messages":[{"role":"user","content":"time?"}]}`))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req
	Completions(c)

	var argBuilder strings.Builder
	hasReasoningDetails := false
	for _, line := range strings.Split(w.Body.String(), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data: {") {
			continue
		}
		raw := strings.TrimPrefix(line, "data: ")
		if strings.Contains(raw, `"reasoning_tokens":5`) {
			hasReasoningDetails = true
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					ToolCalls []struct {
						Function struct {
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(raw), &chunk) == nil && len(chunk.Choices) > 0 {
			for _, tc := range chunk.Choices[0].Delta.ToolCalls {
				argBuilder.WriteString(tc.Function.Arguments)
			}
		}
	}
	if argBuilder.String() != `{"tz":"UTC"}` {
		t.Fatalf("expected tool call arguments not duplicated across added+delta, got %q", argBuilder.String())
	}
	if !hasReasoningDetails {
		t.Fatalf("expected completion_tokens_details.reasoning_tokens in translated usage chunk, body:\n%s", w.Body.String())
	}
}

func TestModelsCodexCatalogFiltersByGroupAllowlistAndExportEscapesCSV(t *testing.T) {
	r, st, adminToken := setupAdminTestRouter(t)

	grp, err := st.CreateGroup(store.GroupInput{
		Name:           "catalog-only-auto",
		Platform:       store.PlatformChatGPT,
		ModelAllowlist: []string{"auto"},
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	admin := st.FindUserByEmail("admin@chat2api.local")
	key, _ := st.CreateAPIKey(store.APIKeyInput{UserID: admin.ID, GroupID: grp.ID, Name: "cat-key"})

	wCat := httptest.NewRecorder()
	cCat, _ := gin.CreateTestContext(wCat)
	reqCat := httptest.NewRequest(http.MethodGet, "/v1/models/catalog", nil)
	cCat.Request = reqCat.WithContext(store.WithAPIKey(reqCat.Context(), key))
	ModelsCodexCatalog(cCat)
	var catResp struct {
		Models []struct {
			Slug string `json:"slug"`
		} `json:"models"`
	}
	_ = json.Unmarshal(wCat.Body.Bytes(), &catResp)
	for _, m := range catResp.Models {
		if m.Slug != "auto" {
			t.Fatalf("ModelsCodexCatalog leaked disallowed model %q outside group allowlist [auto]", m.Slug)
		}
	}

	// Generate 205 redeem codes with CSV injection note `=CMD()`
	_, _ = st.GenerateRedeemCodes(store.RedeemGenerateInput{Type: "balance", Value: 1, Count: 150, Notes: "=CMD()"})
	_, _ = st.GenerateRedeemCodes(store.RedeemGenerateInput{Type: "balance", Value: 1, Count: 60, Notes: "=CMD()"})

	wCSV := doJSONReq(r, http.MethodGet, "/api/v1/admin/redeem-codes/export", adminToken, nil)
	if wCSV.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", wCSV.Code, wCSV.Body.String())
	}
	lines := strings.Split(strings.TrimSpace(wCSV.Body.String()), "\n")
	if len(lines) < 211 { // 1 header + 210 rows
		t.Fatalf("expected all 210 redeem codes exported (no 200 cap), got %d lines", len(lines))
	}
	if strings.Contains(wCSV.Body.String(), ",=CMD(),") {
		t.Fatalf("expected CSV formula prefix '=CMD()' to be escaped with leading apostrophe, got:\n%s", lines[1])
	}
}

type mockFailingAdapter struct{}

func (m *mockFailingAdapter) Kind() platform.Kind { return platform.ChatGPT }
func (m *mockFailingAdapter) Models(context.Context, *platform.Credentials) ([]platform.Model, error) {
	return nil, nil
}
func (m *mockFailingAdapter) ExecuteResponses(context.Context, []byte, platform.ExecutionOptions, func(responses.Event) error) (*responses.Response, error) {
	return nil, fmt.Errorf("upstream 502 bad gateway")
}

func TestFailedGatewayRequestLogsStatusWithoutChargingBalance(t *testing.T) {
	r, st, adminToken := setupAdminTestRouter(t)
	r.GET("/api/v1/admin/dashboard/health", middlewareAdminAuthForTest(), V1AdminDashboardHealth)

	_, _ = st.UpdateSystemSettings(map[string]string{
		"default_input_price_per_1m":  "10.0",
		"default_output_price_per_1m": "20.0",
		"image_price_usd":             "0.5",
	})
	u, err := st.CreateUser(store.UserInput{Email: "failuser@example.com", Password: "password123", Balance: 5.0})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	grp := st.ListAllGroups()[0]
	key, err := st.CreateAPIKey(store.APIKeyInput{UserID: u.ID, GroupID: grp.ID, Name: "fail-key"})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	orig := platform.GetAdapter(platform.ChatGPT)
	platform.RegisterAdapter(&mockFailingAdapter{})
	defer platform.RegisterAdapter(orig)

	// 1) /v1/responses error
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	r1 := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-6","input":"hi"}`))
	r1.Header.Set("Content-Type", "application/json")
	c1.Request = r1.WithContext(store.WithAPIKey(r1.Context(), key))
	Responses(c1)

	// 2) /v1/chat/completions error
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	r2 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-6","messages":[{"role":"user","content":"hi"}]}`))
	r2.Header.Set("Content-Type", "application/json")
	c2.Request = r2.WithContext(store.WithAPIKey(r2.Context(), key))
	Completions(c2)

	if afterUser := st.GetUser(u.ID); afterUser.Balance != 5.0 {
		t.Fatalf("failed gateway request deducted balance! got %f, want 5.0", afterUser.Balance)
	}
	if afterKey := st.GetAPIKey(key.ID); afterKey.QuotaUsed != 0 {
		t.Fatalf("failed gateway request incremented quota_used! got %f, want 0", afterKey.QuotaUsed)
	}
	logs := st.ListUsageLogsPage(store.UsageFilter{Page: 1, PageSize: 10})
	if logs.Total < 2 {
		t.Fatalf("expected >=2 failed usage_logs recorded, got %d", logs.Total)
	}
	for _, l := range logs.Items {
		if l.StatusCode < 400 || l.CostUSD != 0 {
			t.Fatalf("expected logged error status >=400 and cost=0, got status=%d cost=%f", l.StatusCode, l.CostUSD)
		}
	}

	wHealth := doJSONReq(r, http.MethodGet, "/api/v1/admin/dashboard/health?hours=24", adminToken, nil)
	if wHealth.Code != http.StatusOK {
		t.Fatalf("health endpoint status=%d body=%s", wHealth.Code, wHealth.Body.String())
	}
	var hResp struct {
		Data store.DashboardHealthSummary `json:"data"`
	}
	if err := json.Unmarshal(wHealth.Body.Bytes(), &hResp); err != nil {
		t.Fatalf("unmarshal health: %v", err)
	}
	if hResp.Data.Total5xx < 2 || len(hResp.Data.Buckets) != 24 {
		t.Fatalf("expected >=2 5xx errors and 24 buckets, got %+v", hResp.Data)
	}
}

type mockPartialFailingAdapter struct{}

func (m *mockPartialFailingAdapter) Kind() platform.Kind { return platform.ChatGPT }
func (m *mockPartialFailingAdapter) Models(context.Context, *platform.Credentials) ([]platform.Model, error) {
	return nil, nil
}
func (m *mockPartialFailingAdapter) ExecuteResponses(context.Context, []byte, platform.ExecutionOptions, func(responses.Event) error) (*responses.Response, error) {
	return &responses.Response{
		ID:    "resp_partial_err",
		Model: "gpt-6",
		Usage: &responses.ResponseUsage{InputTokens: 100, OutputTokens: 25, TotalTokens: 125},
	}, fmt.Errorf("upstream 502 stream interrupted")
}

func TestMidStreamPartialUsageFailureLogsErrorStatusAndRealtimeHasTotalAccounts(t *testing.T) {
	r, st, adminToken := setupAdminTestRouter(t)

	u, err := st.CreateUser(store.UserInput{Email: "partial@example.com", Password: "password123", Balance: 5.0})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	grp := st.ListAllGroups()[0]
	key, err := st.CreateAPIKey(store.APIKeyInput{UserID: u.ID, GroupID: grp.ID, Name: "partial-key"})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	if _, err := st.CreateAccount(store.AccountInput{Name: "acc-rt", Platform: store.PlatformChatGPT, AccessToken: "tok-rt"}); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	orig := platform.GetAdapter(platform.ChatGPT)
	platform.RegisterAdapter(&mockPartialFailingAdapter{})
	defer platform.RegisterAdapter(orig)

	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	r1 := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-6","stream":true,"input":"hi"}`))
	r1.Header.Set("Content-Type", "application/json")
	c1.Request = r1.WithContext(store.WithAPIKey(r1.Context(), key))
	Responses(c1)

	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	r2 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-6","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	r2.Header.Set("Content-Type", "application/json")
	c2.Request = r2.WithContext(store.WithAPIKey(r2.Context(), key))
	Completions(c2)

	logs := st.ListUsageLogsPage(store.UsageFilter{Page: 1, PageSize: 10})
	if logs.Total < 2 {
		t.Fatalf("expected >=2 partial-failure logs, got %d", logs.Total)
	}
	for _, l := range logs.Items {
		if l.StatusCode < 500 {
			t.Fatalf("mid-stream failure with partial usage logged status=%d, expected >=500", l.StatusCode)
		}
		if l.TotalTokens != 125 {
			t.Fatalf("expected partial tokens=125 settled, got %d", l.TotalTokens)
		}
	}

	wRT := doJSONReq(r, http.MethodGet, "/api/v1/admin/dashboard/realtime", adminToken, nil)
	if wRT.Code != http.StatusOK {
		t.Fatalf("realtime status=%d body=%s", wRT.Code, wRT.Body.String())
	}
	var rtResp struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(wRT.Body.Bytes(), &rtResp); err != nil {
		t.Fatalf("unmarshal realtime: %v", err)
	}
	if _, ok := rtResp.Data["total_accounts"]; !ok {
		t.Fatalf("expected total_accounts field in realtime response, got %+v", rtResp.Data)
	}
}
