package service_test

import (
	"bytes"
	"chat2api/app/conf"
	"chat2api/app/router"
	"chat2api/app/store"
	"chat2api/app/token_pool"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestConversationStateTenantIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var mu sync.Mutex
	var recordedConvIDs []string
	var recordedParentIDs []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/conversation/init"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"banner_info":null}`))
		case strings.Contains(r.URL.Path, "/conversation/prepare") || strings.Contains(r.URL.Path, "/sentinel/chat-requirements/prepare"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"conduit_token":"prep-tok","prepare_token":"prep-tok","turnstile":{"required":false},"proofofwork":{"required":false}}`))
		case strings.Contains(r.URL.Path, "/sentinel/chat-requirements/finalize"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"fin-tok"}`))
		case strings.HasSuffix(r.URL.Path, "/backend-api/f/conversation") || strings.HasSuffix(r.URL.Path, "/backend-api/conversation"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			convID, _ := body["conversation_id"].(string)
			parentID, _ := body["parent_message_id"].(string)
			mu.Lock()
			recordedConvIDs = append(recordedConvIDs, convID)
			recordedParentIDs = append(recordedParentIDs, parentID)
			callNum := len(recordedConvIDs)
			mu.Unlock()

			retConv := fmt.Sprintf("conv-tenant-%d", callNum)
			if convID != "" {
				retConv = convID
			}
			retMsg := fmt.Sprintf("msg-assistant-%d", callNum)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, "data: {\"message\":{\"id\":%q,\"author\":{\"role\":\"assistant\"},\"content\":{\"content_type\":\"text\",\"parts\":[\"ok\"]},\"status\":\"finished_successfully\",\"metadata\":{\"finish_details\":{\"type\":\"stop\"}}},\"conversation_id\":%q}\n\n", retMsg, retConv)
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	t.Setenv("CHATGPT_BASE_URL", srv.URL)
	_ = conf.InitServerless(context.Background())

	st, err := store.InitAt(filepath.Join(t.TempDir(), "conv_iso.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	grp := st.ListAllGroups()[0]
	_, err = st.CreateAccount(store.AccountInput{
		Name:        "pool-acc",
		Platform:    store.PlatformChatGPT,
		GroupIDs:    []int64{grp.ID},
		AccessToken: "at-pool-iso",
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	st.SyncPool()
	defer token_pool.GetAccessTokenPool().Reset()

	userA, _ := st.CreateUser(store.UserInput{Email: "a@iso.test", Password: "password123", Balance: 10})
	userB, _ := st.CreateUser(store.UserInput{Email: "b@iso.test", Password: "password123", Balance: 10})
	keyA, _ := st.CreateAPIKey(store.APIKeyInput{UserID: userA.ID, Name: "kA", GroupID: grp.ID})
	keyB, _ := st.CreateAPIKey(store.APIKeyInput{UserID: userB.ID, Name: "kB", GroupID: grp.ID})

	eng := router.NewEngine()

	// 1. User A creates a response and obtains respID_A and convID_A ("conv-tenant-1")
	reqBodyA, _ := json.Marshal(map[string]any{
		"model":  "gpt-5",
		"stream": false,
		"input":  "secret message from tenant A",
	})
	wA := httptest.NewRecorder()
	rA := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(reqBodyA))
	rA.Header.Set("Authorization", "Bearer "+keyA.Key)
	rA.Header.Set("Content-Type", "application/json")
	eng.ServeHTTP(wA, rA)
	if wA.Code != http.StatusOK {
		t.Fatalf("Tenant A turn 1 status=%d body=%s", wA.Code, wA.Body.String())
	}
	var respA map[string]any
	_ = json.Unmarshal(wA.Body.Bytes(), &respA)
	respIDA, _ := respA["id"].(string)
	convIDA, _ := respA["conversation_id"].(string)
	if respIDA == "" || convIDA == "" {
		t.Fatalf("expected non-empty id and conversation_id for Tenant A, got id=%q conv=%q", respIDA, convIDA)
	}

	// 2. Tenant B tries to hijack Tenant A's session via previous_response_id
	reqBodyB1, _ := json.Marshal(map[string]any{
		"model":                "gpt-5",
		"stream":               false,
		"previous_response_id": respIDA,
		"input":                "hijack via previous_response_id",
	})
	wB1 := httptest.NewRecorder()
	rB1 := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(reqBodyB1))
	rB1.Header.Set("Authorization", "Bearer "+keyB.Key)
	rB1.Header.Set("Content-Type", "application/json")
	eng.ServeHTTP(wB1, rB1)
	if wB1.Code != http.StatusOK {
		t.Fatalf("Tenant B turn 1 status=%d body=%s", wB1.Code, wB1.Body.String())
	}

	// 3. Tenant B tries to hijack Tenant A's session via explicit conversation_id
	reqBodyB2, _ := json.Marshal(map[string]any{
		"model":           "gpt-5",
		"stream":          false,
		"conversation_id": convIDA,
		"input":           "hijack via conversation_id",
	})
	wB2 := httptest.NewRecorder()
	rB2 := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(reqBodyB2))
	rB2.Header.Set("Authorization", "Bearer "+keyB.Key)
	rB2.Header.Set("Content-Type", "application/json")
	eng.ServeHTTP(wB2, rB2)
	if wB2.Code != http.StatusOK {
		t.Fatalf("Tenant B turn 2 status=%d body=%s", wB2.Code, wB2.Body.String())
	}

	mu.Lock()
	defer mu.Unlock()
	if len(recordedConvIDs) != 3 {
		t.Fatalf("expected 3 upstream requests, got %d", len(recordedConvIDs))
	}
	if recordedConvIDs[1] == convIDA || recordedParentIDs[1] == "msg-assistant-1" {
		t.Fatalf("CROSS-TENANT HIJACK via previous_response_id: Tenant B resolved Tenant A's conv=%q parent=%q!", recordedConvIDs[1], recordedParentIDs[1])
	}
	if recordedConvIDs[2] == convIDA || recordedParentIDs[2] == "msg-assistant-1" {
		t.Fatalf("CROSS-TENANT HIJACK via conversation_id: Tenant B continued Tenant A's conv=%q parent=%q!", recordedConvIDs[2], recordedParentIDs[2])
	}
}

func TestV1AuthBlocksFakeRS256PrefixAndProtectsAccTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_ = conf.InitServerless(context.Background())

	st, err := store.InitAt(filepath.Join(t.TempDir(), "v1auth_guard.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	eng := router.NewEngine()

	// Unauthenticated attacker sending only the 29-byte RS256 prefix must NOT access /v1/accTokens or /v1/responses
	for _, target := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/v1/accTokens"},
		{http.MethodGet, "/v1/usage"},
		{http.MethodGet, "/v1/dashboard/billing/subscription"},
		{http.MethodPost, "/v1/responses"},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(target.method, target.path, strings.NewReader(`{"model":"gpt-5","input":"hi"}`))
		req.Header.Set("Authorization", "Bearer eyJhbGciOiJSUzI1NiI")
		req.Header.Set("Content-Type", "application/json")
		eng.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
			t.Fatalf("expected 401/403 for fake RS256 prefix on %s %s, got %d body=%s", target.method, target.path, w.Code, w.Body.String())
		}
	}
}

func TestImageUpstreamErrorRedactsTokenAndCoolsDownOn429(t *testing.T) {
	gin.SetMode(gin.TestMode)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/conversation/init"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"banner_info":null}`))
		case strings.Contains(r.URL.Path, "/conversation/prepare") || strings.Contains(r.URL.Path, "/sentinel/chat-requirements/prepare"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"conduit_token":"prep-tok","prepare_token":"prep-tok","turnstile":{"required":false},"proofofwork":{"required":false}}`))
		case strings.Contains(r.URL.Path, "/sentinel/chat-requirements/finalize"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"fin-tok"}`))
		default:
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"detail":"INTERNAL_UPSTREAM_SECRET_DETAIL_999"}`))
		}
	}))
	defer srv.Close()

	t.Setenv("CHATGPT_BASE_URL", srv.URL)
	_ = conf.InitServerless(context.Background())

	st, err := store.InitAt(filepath.Join(t.TempDir(), "img_leak.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	grp := st.ListAllGroups()[0]
	secretJWT := "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.SECRET_PAYLOAD_12345.TAIL9876"
	acc, err := st.CreateAccount(store.AccountInput{
		Name:        "img-acc",
		Platform:    store.PlatformChatGPT,
		GroupIDs:    []int64{grp.ID},
		AccessToken: secretJWT,
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	st.SyncPool()
	defer token_pool.GetAccessTokenPool().Reset()

	u, _ := st.CreateUser(store.UserInput{Email: "img@example.com", Password: "password123", Balance: 10})
	k, _ := st.CreateAPIKey(store.APIKeyInput{UserID: u.ID, Name: "img-k", GroupID: grp.ID})

	eng := router.NewEngine()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"gpt-image-1","prompt":"cat"}`))
	req.Header.Set("Authorization", "Bearer "+k.Key)
	req.Header.Set("Content-Type", "application/json")
	eng.ServeHTTP(w, req)

	respBody := w.Body.String()
	for _, forbidden := range []string{"eyJhbGci", "TAIL9876", "token=", "INTERNAL_UPSTREAM_SECRET_DETAIL_999"} {
		if strings.Contains(respBody, forbidden) {
			t.Fatalf("image error response leaked %q to client! full body=%s", forbidden, respBody)
		}
	}
	updatedAcc := st.GetAccount(acc.ID)
	if updatedAcc == nil || updatedAcc.RateLimitedUntil <= time.Now().Unix() {
		t.Fatalf("expected 429 on /v1/images/generations to cool down account %d, got RateLimitedUntil=%v", acc.ID, updatedAcc)
	}
}

func TestAuthVerifyCodeWhitelistResetPasswordOrderAndRefreshRateLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_ = conf.InitServerless(context.Background())

	st, err := store.InitAt(filepath.Join(t.TempDir(), "auth_guards.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	if _, err := st.UpdateSystemSettings(map[string]string{
		"registration_enabled":                 "true",
		"email_verify_enabled":                 "true",
		"password_reset_enabled":               "true",
		"registration_email_suffix_whitelist": `["@allowed.org"]`,
	}); err != nil {
		t.Fatalf("UpdateSystemSettings: %v", err)
	}

	eng := router.NewEngine()

	// 1. Disallowed domain must be rejected BEFORE attempting SMTP send
	w1 := httptest.NewRecorder()
	r1 := httptest.NewRequest(http.MethodPost, "/api/v1/auth/send-verify-code", strings.NewReader(`{"email":"spam@disallowed.org","purpose":"register"}`))
	r1.Header.Set("Content-Type", "application/json")
	r1.RemoteAddr = "198.51.100.11:12345"
	eng.ServeHTTP(w1, r1)
	if w1.Code != http.StatusBadRequest || !strings.Contains(strings.ToLower(w1.Body.String()), "domain") {
		t.Fatalf("expected 400 domain rejection on send-verify-code, got %d body=%s", w1.Code, w1.Body.String())
	}

	// 2. Existing user email must be rejected BEFORE attempting SMTP send
	_, _ = st.CreateUser(store.UserInput{Email: "existing@allowed.org", Password: "password123"})
	w2 := httptest.NewRecorder()
	r2 := httptest.NewRequest(http.MethodPost, "/api/v1/auth/send-verify-code", strings.NewReader(`{"email":"existing@allowed.org","purpose":"register"}`))
	r2.Header.Set("Content-Type", "application/json")
	r2.RemoteAddr = "198.51.100.12:12345"
	eng.ServeHTTP(w2, r2)
	if w2.Code != http.StatusConflict {
		t.Fatalf("expected 409 already registered on send-verify-code, got %d body=%s", w2.Code, w2.Body.String())
	}

	// 3. Reset password with <6 char password must NOT consume the 6-digit verify code
	codeSum := sha256.Sum256([]byte("654321"))
	if err := st.SaveVerifyCode("existing@allowed.org", "reset_password", hex.EncodeToString(codeSum[:]), time.Now().Add(10*time.Minute)); err != nil {
		t.Fatalf("SaveVerifyCode: %v", err)
	}
	wShort := httptest.NewRecorder()
	rShort := httptest.NewRequest(http.MethodPost, "/api/v1/auth/reset-password", strings.NewReader(`{"email":"existing@allowed.org","verify_code":"654321","new_password":"123"}`))
	rShort.Header.Set("Content-Type", "application/json")
	rShort.RemoteAddr = "198.51.100.13:12345"
	eng.ServeHTTP(wShort, rShort)
	if wShort.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on short new_password, got %d", wShort.Code)
	}

	wGood := httptest.NewRecorder()
	rGood := httptest.NewRequest(http.MethodPost, "/api/v1/auth/reset-password", strings.NewReader(`{"email":"existing@allowed.org","verify_code":"654321","new_password":"NewValidPassword123"}`))
	rGood.Header.Set("Content-Type", "application/json")
	rGood.RemoteAddr = "198.51.100.13:12345"
	eng.ServeHTTP(wGood, rGood)
	if wGood.Code != http.StatusOK {
		t.Fatalf("verify code was prematurely burned by short-password validation failure! retry status=%d body=%s", wGood.Code, wGood.Body.String())
	}

	// 4. /api/v1/auth/refresh must enforce IP rate limiting
	got429 := false
	for i := 0; i < 40; i++ {
		wRef := httptest.NewRecorder()
		rRef := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", strings.NewReader(`{"refresh_token":"bogus"}`))
		rRef.Header.Set("Content-Type", "application/json")
		rRef.RemoteAddr = "198.51.100.99:54321"
		eng.ServeHTTP(wRef, rRef)
		if wRef.Code == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatalf("expected /api/v1/auth/refresh to return 429 under rapid burst from single IP")
	}
}

func TestConcurrentLowBalanceOverdraftBlocked(t *testing.T) {
	gin.SetMode(gin.TestMode)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/conversation/init"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"banner_info":null}`))
		case strings.Contains(r.URL.Path, "/conversation/prepare") || strings.Contains(r.URL.Path, "/sentinel/chat-requirements/prepare"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"conduit_token":"prep-tok","prepare_token":"prep-tok","turnstile":{"required":false},"proofofwork":{"required":false}}`))
		case strings.Contains(r.URL.Path, "/sentinel/chat-requirements/finalize"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"fin-tok"}`))
		default:
			time.Sleep(120 * time.Millisecond)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"message\":{\"id\":\"m1\",\"author\":{\"role\":\"assistant\"},\"content\":{\"content_type\":\"text\",\"parts\":[\"hello world\"]},\"status\":\"finished_successfully\",\"metadata\":{\"finish_details\":{\"type\":\"stop\"}}},\"conversation_id\":\"c1\"}\n\ndata: [DONE]\n\n"))
		}
	}))
	defer srv.Close()

	t.Setenv("CHATGPT_BASE_URL", srv.URL)
	_ = conf.InitServerless(context.Background())

	st, err := store.InitAt(filepath.Join(t.TempDir(), "overdraft.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	_, _ = st.UpdateSystemSettings(map[string]string{
		"default_input_price_per_1m":  "10",
		"default_output_price_per_1m": "30",
	})
	grp := st.ListAllGroups()[0]
	_, _ = st.CreateAccount(store.AccountInput{
		Name:        "high-conc-acc",
		Platform:    store.PlatformChatGPT,
		GroupIDs:    []int64{grp.ID},
		AccessToken: "at-overdraft",
		Concurrency: 10,
	})
	st.SyncPool()
	defer token_pool.GetAccessTokenPool().Reset()

	conc := 5
	u, _ := st.CreateUser(store.UserInput{
		Email:       "dust@example.com",
		Password:    "password123",
		Balance:     0.000001,
		Concurrency: &conc,
	})
	k, _ := st.CreateAPIKey(store.APIKeyInput{UserID: u.ID, Name: "dust-key", GroupID: grp.ID})

	eng := router.NewEngine()
	const workers = 5
	codes := make([]int, workers)
	var wg sync.WaitGroup
	startGate := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startGate
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-5","stream":false,"input":"concurrent overdraft attempt"}`))
			req.Header.Set("Authorization", "Bearer "+k.Key)
			req.Header.Set("Content-Type", "application/json")
			eng.ServeHTTP(w, req)
			codes[idx] = w.Code
		}(i)
	}
	close(startGate)
	wg.Wait()

	okCount := 0
	payReqCount := 0
	for _, code := range codes {
		switch code {
		case http.StatusOK:
			okCount++
		case http.StatusPaymentRequired:
			payReqCount++
		}
	}
	if okCount > 1 || payReqCount < workers-1 {
		t.Fatalf("TOCTOU balance overdraft! dust balance ($0.000001) allowed %d concurrent 200 OKs (codes=%v)", okCount, codes)
	}
}

func TestUpstreamHandleResponseErrorLogsUsageAndExactWorkspaceCooldown(t *testing.T) {
	gin.SetMode(gin.TestMode)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/conversation/init"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"banner_info":null}`))
		case strings.Contains(r.URL.Path, "/conversation/prepare") || strings.Contains(r.URL.Path, "/sentinel/chat-requirements/prepare"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"conduit_token":"prep-tok","prepare_token":"prep-tok","turnstile":{"required":false},"proofofwork":{"required":false}}`))
		case strings.Contains(r.URL.Path, "/sentinel/chat-requirements/finalize"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"fin-tok"}`))
		default:
			w.Header().Set("Retry-After", "90")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"detail":"workspace rate limited"}`))
		}
	}))
	defer srv.Close()

	t.Setenv("CHATGPT_BASE_URL", srv.URL)
	_ = conf.InitServerless(context.Background())

	st, err := store.InitAt(filepath.Join(t.TempDir(), "ws_429.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	grp := st.ListAllGroups()[0]
	// Account 1 (Personal, lower priority=50, inserted first so FindByToken hits Account 1 first!)
	accPersonal, _ := st.CreateAccount(store.AccountInput{
		Name:        "personal-acc",
		Platform:    store.PlatformChatGPT,
		GroupIDs:    []int64{grp.ID},
		AccessToken: "shared-oauth-jwt-token",
		AccountID:   "acc-personal",
		Priority:    50,
	})
	// Account 2 (Team workspace, higher priority=1 so scheduler picks Account 2!)
	accTeam, _ := st.CreateAccount(store.AccountInput{
		Name:        "team-acc",
		Platform:    store.PlatformChatGPT,
		GroupIDs:    []int64{grp.ID},
		AccessToken: "shared-oauth-jwt-token",
		AccountID:   "acc-team",
		TeamUserID:  "ws-team-123",
		Priority:    1,
	})
	st.SyncPool()
	defer token_pool.GetAccessTokenPool().Reset()

	u, _ := st.CreateUser(store.UserInput{Email: "ws@example.com", Password: "password123", Balance: 10})
	k, _ := st.CreateAPIKey(store.APIKeyInput{UserID: u.ID, Name: "ws-key", GroupID: grp.ID})

	eng := router.NewEngine()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-5","stream":false,"input":"trigger 429"}`))
	req.Header.Set("Authorization", "Bearer "+k.Key)
	req.Header.Set("Content-Type", "application/json")
	eng.ServeHTTP(w, req)

	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d body=%s", w.Code, w.Body.String())
	}

	// 1. DashboardHealth & usage_logs must record the 429 error (not drop it!)
	health := st.DashboardHealth(24)
	if health.Total4xx < 1 {
		t.Fatalf("upstream 429 handled by handleResponseError was dropped from usage_logs / DashboardHealth! health=%+v", health)
	}

	// 2. Only accTeam (the account actually used) should be cooled down, NOT accPersonal!
	gotPersonal := st.GetAccount(accPersonal.ID)
	gotTeam := st.GetAccount(accTeam.ID)
	if gotTeam.RateLimitedUntil <= time.Now().Unix() {
		t.Fatalf("expected selected Team account %d to be rate-limited, got %d", accTeam.ID, gotTeam.RateLimitedUntil)
	}
	if gotPersonal.RateLimitedUntil > 0 {
		t.Fatalf("Personal account %d sharing token was falsely rate-limited by FindByToken collision! RateLimitedUntil=%d", accPersonal.ID, gotPersonal.RateLimitedUntil)
	}
}

func TestSubscriptionInFlightDoesNotStarveConcurrentBalanceKey(t *testing.T) {
	gin.SetMode(gin.TestMode)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/conversation/init"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"banner_info":null}`))
		case strings.Contains(r.URL.Path, "/conversation/prepare") || strings.Contains(r.URL.Path, "/sentinel/chat-requirements/prepare"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"conduit_token":"prep-tok","prepare_token":"prep-tok","turnstile":{"required":false},"proofofwork":{"required":false}}`))
		case strings.Contains(r.URL.Path, "/sentinel/chat-requirements/finalize"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"fin-tok"}`))
		default:
			time.Sleep(120 * time.Millisecond)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"message\":{\"id\":\"m1\",\"author\":{\"role\":\"assistant\"},\"content\":{\"content_type\":\"text\",\"parts\":[\"ok\"]},\"status\":\"finished_successfully\",\"metadata\":{\"finish_details\":{\"type\":\"stop\"}}},\"conversation_id\":\"c1\"}\n\ndata: [DONE]\n\n"))
		}
	}))
	defer srv.Close()

	t.Setenv("CHATGPT_BASE_URL", srv.URL)
	_ = conf.InitServerless(context.Background())

	st, err := store.InitAt(filepath.Join(t.TempDir(), "sub_vs_bal.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	_, _ = st.UpdateSystemSettings(map[string]string{
		"default_input_price_per_1m":  "100",
		"default_output_price_per_1m": "100",
	})
	balGrp := st.ListAllGroups()[0]
	dailyLim := 50.0
	subGrp, err := st.CreateGroup(store.GroupInput{
		Name:             "sub-grp",
		Platform:         store.PlatformChatGPT,
		SubscriptionType: store.SubTypeSubscription,
		DailyLimitUSD:    &dailyLim,
	})
	if err != nil {
		t.Fatalf("CreateGroup subGrp: %v", err)
	}
	_, _ = st.CreateAccount(store.AccountInput{
		Name:        "shared-pool",
		Platform:    store.PlatformChatGPT,
		GroupIDs:    []int64{balGrp.ID, subGrp.ID},
		AccessToken: "at-both",
		Concurrency: 10,
	})
	st.SyncPool()
	defer token_pool.GetAccessTokenPool().Reset()

	conc := 5
	// User has $0.005 balance (smaller than a single request holdUSD = ~$0.6144), PLUS a valid $50/day subscription
	u, _ := st.CreateUser(store.UserInput{Email: "dual@example.com", Password: "password123", Balance: 0.005, Concurrency: &conc})
	_, _ = st.AssignSubscription(store.SubscriptionAssignInput{UserID: u.ID, GroupID: subGrp.ID, ValidityDays: 30})
	subKey, _ := st.CreateAPIKey(store.APIKeyInput{UserID: u.ID, Name: "sub-k", GroupID: subGrp.ID})
	balKey, _ := st.CreateAPIKey(store.APIKeyInput{UserID: u.ID, Name: "bal-k", GroupID: balGrp.ID})

	eng := router.NewEngine()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-5","stream":false,"input":"sub call"}`))
		r.Header.Set("Authorization", "Bearer "+subKey.Key)
		r.Header.Set("Content-Type", "application/json")
		eng.ServeHTTP(w, r)
	}()

	time.Sleep(30 * time.Millisecond) // while subKey is in flight!
	wBal := httptest.NewRecorder()
	rBal := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-5","stream":false,"input":"balance call"}`))
	rBal.Header.Set("Authorization", "Bearer "+balKey.Key)
	rBal.Header.Set("Content-Type", "application/json")
	eng.ServeHTTP(wBal, rBal)
	wg.Wait()

	if wBal.Code != http.StatusOK {
		t.Fatalf("in-flight subscription request falsely reserved user balance and caused %d on balance key! body=%s", wBal.Code, wBal.Body.String())
	}
}
