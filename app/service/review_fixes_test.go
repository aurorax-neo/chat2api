package service

import (
	"bytes"
	"chat2api/app/conf"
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
