package service_test

import (
	"bytes"
	"chat2api/app/platform"
	_ "chat2api/app/platform/chatgpt"
	"chat2api/app/pluginhost"
	"chat2api/app/router"
	"chat2api/app/store"
	"chat2api/app/types/responses"
	"chat2api/pkg/pluginsdk"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeExternalPluginAdapter struct {
	kind       platform.Kind
	mu         sync.Mutex
	onExecute  func(ctx context.Context, creds *platform.Credentials, req []byte, emit func(responses.Event) error) (*responses.Response, error)
	models     []platform.Model
	testRes    platform.TestResult
	testErr    error
	refreshRes *platform.RefreshResult
	refreshErr error
}

func (f *fakeExternalPluginAdapter) Kind() platform.Kind { return f.kind }

func (f *fakeExternalPluginAdapter) Models(_ context.Context, _ *platform.Credentials) ([]platform.Model, error) {
	return f.models, nil
}

func (f *fakeExternalPluginAdapter) TestAccount(_ context.Context, creds *platform.Credentials) (platform.TestResult, error) {
	if f.testErr != nil {
		return f.testRes, f.testErr
	}
	if creds == nil {
		return platform.TestResult{OK: false, Error: "missing creds"}, fmt.Errorf("missing creds")
	}
	res := f.testRes
	if !res.OK && res.Error == "" {
		res.OK = true
		res.LatencyMS = 12
	}
	return res, nil
}

func (f *fakeExternalPluginAdapter) RefreshAccount(_ context.Context, _ *platform.Credentials) (*platform.RefreshResult, error) {
	if f.refreshErr != nil {
		return nil, f.refreshErr
	}
	if f.refreshRes != nil {
		return f.refreshRes, nil
	}
	return &platform.RefreshResult{
		AccessToken:  "refreshed-access-tok",
		RefreshToken: "refreshed-refresh-tok",
		ExpiresAt:    time.Now().Add(2 * time.Hour).Unix(),
	}, nil
}

func (f *fakeExternalPluginAdapter) ExecuteResponses(ctx context.Context, rawReq []byte, opts platform.ExecutionOptions, emit func(responses.Event) error) (*responses.Response, error) {
	if f.onExecute != nil {
		return f.onExecute(ctx, opts.Credentials, rawReq, emit)
	}
	resp := &responses.Response{
		ID:        "resp_ext_ok",
		Object:    "response",
		CreatedAt: time.Now().Unix(),
		Status:    "completed",
		Model:     "relay-pro",
		Output: []responses.OutputItem{{
			ID:     "msg_1",
			Type:   "message",
			Status: "completed",
			Role:   "assistant",
			Content: []responses.ContentPart{{
				Type: "output_text",
				Text: "ok from external plugin",
			}},
		}},
		Usage: &responses.ResponseUsage{
			InputTokens:  10,
			OutputTokens: 5,
			TotalTokens:  15,
		},
	}
	if emit != nil {
		_ = emit(responses.CreatedEvent(resp.ID, resp.Model, resp.CreatedAt))
		comp := responses.CompletedEvent(resp.ID, resp.Model, resp.CreatedAt, resp.Output)
		comp.Response.Usage = resp.Usage
		_ = emit(comp)
	}
	return resp, nil
}

func setupFullPluginTestEnv(t *testing.T) (http.Handler, *store.Store, string) {
	t.Helper()
	t.Setenv("CHAT2API_ADMIN_EMAIL", "admin@chat2api.local")
	t.Setenv("CHAT2API_ADMIN_PASSWORD", "admin123456")
	dbPath := filepath.Join(t.TempDir(), "plugin_gateway.db")
	st, err := store.InitAt(dbPath)
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, cleanupHost, err := pluginhost.Init(context.Background(), st, "release-v1.0.8")
	if err != nil {
		t.Fatalf("pluginhost.Init: %v", err)
	}
	t.Cleanup(func() { cleanupHost(context.Background()) })

	eng := router.NewEngine()
	wLogin := performJSON(eng, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email":    "admin@chat2api.local",
		"password": "admin123456",
	})
	if wLogin.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", wLogin.Code, wLogin.Body.String())
	}
	var env struct {
		Data struct {
			AccessToken string `json:"access_token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &env)
	return eng, st, env.Data.AccessToken
}

func performJSON(h http.Handler, method, path, bearer string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestPluginSchedulerPriorityConcurrencyAndErrorSemantics(t *testing.T) {
	eng, st, _ := setupFullPluginTestEnv(t)

	kind := platform.Kind("test-relay")
	fake := &fakeExternalPluginAdapter{
		kind: kind,
		models: []platform.Model{
			{ID: "relay-pro", DisplayName: "Relay Pro", ContextWindow: 128000, SupportsReasoning: true},
			{ID: "relay-blocked", DisplayName: "Relay Blocked", ContextWindow: 64000},
		},
	}
	platform.RegisterPlugin(platform.Descriptor{
		ID:          "test-relay",
		Kind:        kind,
		DisplayName: "Test Relay",
		Version:     "1.0.0",
		Runtime:     "process",
		Enabled:     true,
		Status:      "active",
		Capabilities: pluginsdk.Capabilities{
			Responses: true,
			Streaming: true,
			Models:    true,
			Refresh:   true,
		},
	}, fake)
	t.Cleanup(func() { platform.UnregisterPlugin(kind) })

	grp, err := st.CreateGroup(store.GroupInput{
		Name:             "relay-group",
		Platform:         string(kind),
		SubscriptionType: "standard",
		ModelAllowlist:   []string{"relay-pro"},
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}

	accA, err := st.CreateAccount(store.AccountInput{
		Name:        "relay-acc-a",
		Platform:    string(kind),
		GroupIDs:    []int64{grp.ID},
		AccessToken: "sk-acc-a",
		BaseURL:     "https://relay-a.example/v1",
		Priority:    10,
		Concurrency: 1,
	})
	if err != nil {
		t.Fatalf("CreateAccount A: %v", err)
	}
	accB, err := st.CreateAccount(store.AccountInput{
		Name:        "relay-acc-b",
		Platform:    string(kind),
		GroupIDs:    []int64{grp.ID},
		AccessToken: "sk-acc-b",
		BaseURL:     "https://relay-b.example/v1",
		Priority:    20,
		Concurrency: 2,
	})
	if err != nil {
		t.Fatalf("CreateAccount B: %v", err)
	}

	conc5 := 5
	user, err := st.CreateUser(store.UserInput{
		Email:       "caller@test.local",
		Password:    "caller123456",
		Balance:     50,
		Concurrency: &conc5,
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	apiKey, err := st.CreateAPIKey(store.APIKeyInput{
		UserID:  user.ID,
		GroupID: grp.ID,
		Name:    "relay-caller-key",
	})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	// 1. Dynamic /v1/models & allowlist filtering (only relay-pro should appear, not relay-blocked)
	wModels := performJSON(eng, http.MethodGet, "/v1/models", apiKey.Key, nil)
	if wModels.Code != http.StatusOK {
		t.Fatalf("/v1/models status=%d body=%s", wModels.Code, wModels.Body.String())
	}
	if !strings.Contains(wModels.Body.String(), `"relay-pro"`) || strings.Contains(wModels.Body.String(), `"relay-blocked"`) {
		t.Fatalf("expected allowlisted plugin model relay-pro only, got %s", wModels.Body.String())
	}

	// 2. /v1/images/generations must return 501 for non-chatgpt plugin group
	wImg := performJSON(eng, http.MethodPost, "/v1/images/generations", apiKey.Key, map[string]any{
		"model":  "relay-pro",
		"prompt": "a cute gopher",
	})
	if wImg.Code != http.StatusNotImplemented {
		t.Fatalf("expected 501 for /v1/images/generations on external plugin group, got %d body=%s", wImg.Code, wImg.Body.String())
	}

	// 3. Concurrency overflow: occupy Account A (priority 10, concurrency 1), verify concurrent request overflows to Account B (priority 20)
	enteredA := make(chan struct{})
	releaseA := make(chan struct{})
	var seenAccountIDs []int64
	fake.onExecute = func(_ context.Context, creds *platform.Credentials, _ []byte, _ func(responses.Event) error) (*responses.Response, error) {
		if creds == nil {
			return nil, fmt.Errorf("nil credentials passed to plugin adapter")
		}
		fake.mu.Lock()
		seenAccountIDs = append(seenAccountIDs, creds.AccountID)
		fake.mu.Unlock()
		if creds.AccountID == accA.ID {
			select {
			case <-enteredA:
			default:
				close(enteredA)
			}
			<-releaseA
		}
		return &responses.Response{
			ID:     "resp_sched",
			Object: "response",
			Status: "completed",
			Model:  "relay-pro",
			Output: []responses.OutputItem{{
				ID: "msg_s", Type: "message", Status: "completed", Role: "assistant",
				Content: []responses.ContentPart{{Type: "output_text", Text: fmt.Sprintf("handled-by-%d", creds.AccountID)}},
			}},
			Usage: &responses.ResponseUsage{InputTokens: 8, OutputTokens: 4, TotalTokens: 12},
		}, nil
	}

	var wg sync.WaitGroup
	wg.Add(1)
	var wFirst *httptest.ResponseRecorder
	go func() {
		defer wg.Done()
		wFirst = performJSON(eng, http.MethodPost, "/v1/responses", apiKey.Key, map[string]any{
			"model": "relay-pro",
			"input": "first request",
		})
	}()
	<-enteredA
	wSecond := performJSON(eng, http.MethodPost, "/v1/responses", apiKey.Key, map[string]any{
		"model": "relay-pro",
		"input": "second overflow request",
	})
	close(releaseA)
	wg.Wait()

	if wFirst.Code != http.StatusOK || !strings.Contains(wFirst.Body.String(), fmt.Sprintf("handled-by-%d", accA.ID)) {
		t.Fatalf("first request expected accA (%d), got code=%d body=%s", accA.ID, wFirst.Code, wFirst.Body.String())
	}
	if wSecond.Code != http.StatusOK || !strings.Contains(wSecond.Body.String(), fmt.Sprintf("handled-by-%d", accB.ID)) {
		t.Fatalf("second concurrent request expected overflow to accB (%d), got code=%d body=%s", accB.ID, wSecond.Code, wSecond.Body.String())
	}

	// 4. 403 WITHOUT InvalidCredentials -> passes through 403 AND does NOT disable Account A!
	fake.onExecute = func(_ context.Context, creds *platform.Credentials, _ []byte, _ func(responses.Event) error) (*responses.Response, error) {
		return nil, &pluginsdk.UpstreamError{
			StatusCode:         http.StatusForbidden,
			Message:            "tier does not allow this parameter",
			Code:               "forbidden_feature",
			InvalidCredentials: false,
		}
	}
	w403 := performJSON(eng, http.MethodPost, "/v1/responses", apiKey.Key, map[string]any{
		"model": "relay-pro",
		"input": "trigger 403",
	})
	if w403.Code != http.StatusForbidden {
		t.Fatalf("expected 403 passthrough, got %d body=%s", w403.Code, w403.Body.String())
	}
	if after403 := st.GetAccount(accA.ID); after403 == nil || after403.Status != store.StatusActive {
		t.Fatalf("expected accA to stay active after 403 without InvalidCredentials, got %+v", after403)
	}

	// 5. 429 on Account A -> cools down Account A and fails over once pre-stream to Account B!
	fake.onExecute = func(_ context.Context, creds *platform.Credentials, _ []byte, _ func(responses.Event) error) (*responses.Response, error) {
		if creds.AccountID == accA.ID {
			return nil, &pluginsdk.UpstreamError{
				StatusCode:    http.StatusTooManyRequests,
				Message:       "upstream 429",
				RetryAfterSec: 120,
				Retryable:     true,
			}
		}
		return &responses.Response{
			ID: "resp_after_429", Object: "response", Status: "completed", Model: "relay-pro",
			Output: []responses.OutputItem{{
				ID: "m1", Type: "message", Status: "completed", Role: "assistant",
				Content: []responses.ContentPart{{Type: "output_text", Text: "failover-429-ok"}},
			}},
		}, nil
	}
	w429Failover := performJSON(eng, http.MethodPost, "/v1/responses", apiKey.Key, map[string]any{
		"model": "relay-pro",
		"input": "test 429 failover",
	})
	if w429Failover.Code != http.StatusOK || !strings.Contains(w429Failover.Body.String(), "failover-429-ok") {
		t.Fatalf("expected 200 failover after 429, got %d body=%s", w429Failover.Code, w429Failover.Body.String())
	}
	if cooled := st.GetAccount(accA.ID); cooled == nil || cooled.RateLimitedUntil <= time.Now().Unix() {
		t.Fatalf("expected accA RateLimitedUntil > now, got %+v", cooled)
	}
	_, _ = st.ClearAccountRateLimit(accA.ID)

	// 6. 401 on Account A -> marks Account A error and fails over once pre-stream to Account B!
	fake.onExecute = func(_ context.Context, creds *platform.Credentials, _ []byte, _ func(responses.Event) error) (*responses.Response, error) {
		if creds.AccountID == accA.ID {
			return nil, &pluginsdk.UpstreamError{
				StatusCode:         http.StatusUnauthorized,
				Message:            "invalid api key",
				InvalidCredentials: true,
			}
		}
		return &responses.Response{
			ID: "resp_after_401", Object: "response", Status: "completed", Model: "relay-pro",
			Output: []responses.OutputItem{{
				ID: "m2", Type: "message", Status: "completed", Role: "assistant",
				Content: []responses.ContentPart{{Type: "output_text", Text: "failover-401-ok"}},
			}},
		}, nil
	}
	w401Failover := performJSON(eng, http.MethodPost, "/v1/responses", apiKey.Key, map[string]any{
		"model": "relay-pro",
		"input": "test 401 failover",
	})
	if w401Failover.Code != http.StatusOK || !strings.Contains(w401Failover.Body.String(), "failover-401-ok") {
		t.Fatalf("expected 200 failover after 401, got %d body=%s", w401Failover.Code, w401Failover.Body.String())
	}
	if errored := st.GetAccount(accA.ID); errored == nil || errored.Status != store.StatusError {
		t.Fatalf("expected accA marked error after 401, got %+v", errored)
	}
}

func TestPluginCredentialSchemaMaskingAccountHooksAndAdminRoutes(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	eng, st, adminToken := setupFullPluginTestEnv(t)

	// Spin up an in-process remote plugin HTTP server using pluginsdk.NewHandler
	remoteManifest := pluginsdk.Manifest{
		SchemaVersion:  1,
		ID:             "aksk-plugin",
		Kind:           "aksk-plugin",
		DisplayName:    "Custom AK/SK Relay",
		Version:        "1.2.0",
		Runtime:        "remote",
		MinHostVersion: "1.0.0",
		Capabilities:   pluginsdk.Capabilities{Responses: true, Streaming: true, Models: true, Refresh: true},
		ConfigSchema: []pluginsdk.SchemaField{
			{Key: "default_region", Label: "Default Region", Type: "text", Default: "ap-east-1"},
			{Key: "master_secret", Label: "Master Secret", Type: "password", Secret: true},
		},
		CredentialSchema: []pluginsdk.SchemaField{
			{Key: "base_url", Label: "Endpoint URL", Type: "url", Required: true, Target: "base_url"},
			{Key: "api_secret", Label: "API Secret", Type: "password", Secret: true, Required: true, Target: "extra"},
			{Key: "region", Label: "Region", Type: "text", Target: "extra"},
		},
	}
	remoteSrv := httptest.NewServer(pluginsdk.NewHTTPHandler(&stubSDKPlugin{manifest: remoteManifest}, remoteManifest, "shared-tok"))
	defer remoteSrv.Close()

	// 1. Install remote plugin via POST /api/v1/admin/plugins/install/remote
	wInstall := performJSON(eng, http.MethodPost, "/api/v1/admin/plugins/install/remote", adminToken, map[string]any{
		"endpoint_url": remoteSrv.URL,
		"auth_token":   "shared-tok",
		"enable":       true,
	})
	if wInstall.Code != http.StatusOK {
		t.Fatalf("install remote plugin failed: %d body=%s", wInstall.Code, wInstall.Body.String())
	}

	// 2. GET /api/v1/admin/plugins includes builtin chatgpt + aksk-plugin
	wList := performJSON(eng, http.MethodGet, "/api/v1/admin/plugins", adminToken, nil)
	if wList.Code != http.StatusOK || !strings.Contains(wList.Body.String(), `"aksk-plugin"`) || !strings.Contains(wList.Body.String(), `"chatgpt"`) {
		t.Fatalf("list plugins unexpected: %d %s", wList.Code, wList.Body.String())
	}

	// 3. PUT /api/v1/admin/plugins/aksk-plugin/config & preserve secret on empty update
	wCfg1 := performJSON(eng, http.MethodPut, "/api/v1/admin/plugins/aksk-plugin/config", adminToken, map[string]any{
		"config": map[string]any{
			"default_region": "us-west-2",
			"master_secret":  "super-plugin-secret-999",
		},
	})
	if wCfg1.Code != http.StatusOK || strings.Contains(wCfg1.Body.String(), "super-plugin-secret-999") {
		t.Fatalf("update plugin config failed or leaked secret: %d %s", wCfg1.Code, wCfg1.Body.String())
	}

	// 4. Create group for aksk-plugin
	wGrp := performJSON(eng, http.MethodPost, "/api/v1/admin/groups", adminToken, map[string]any{
		"name":     "aksk-group",
		"platform": "aksk-plugin",
	})
	if wGrp.Code != http.StatusOK {
		t.Fatalf("create group for aksk-plugin failed: %d %s", wGrp.Code, wGrp.Body.String())
	}
	var grpEnv struct {
		Data store.Group `json:"data"`
	}
	_ = json.Unmarshal(wGrp.Body.Bytes(), &grpEnv)

	// 5. Missing required credential_schema field (extra.api_secret) -> 400
	wBadAcc := performJSON(eng, http.MethodPost, "/api/v1/admin/accounts", adminToken, map[string]any{
		"name":      "bad-aksk-acc",
		"platform":  "aksk-plugin",
		"group_ids": []int64{grpEnv.Data.ID},
		"base_url":  "https://aksk.example.com",
	})
	if wBadAcc.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when required credential_schema field api_secret is missing, got %d %s", wBadAcc.Code, wBadAcc.Body.String())
	}

	// 6. Valid account without access_token, using extra.api_secret -> 200 & masked in response!
	wGoodAcc := performJSON(eng, http.MethodPost, "/api/v1/admin/accounts", adminToken, map[string]any{
		"name":      "good-aksk-acc",
		"platform":  "aksk-plugin",
		"group_ids": []int64{grpEnv.Data.ID},
		"base_url":  "https://aksk.example.com",
		"extra": map[string]string{
			"api_secret": "aksk-very-secret-value",
			"region":     "eu-central-1",
		},
	})
	if wGoodAcc.Code != http.StatusOK {
		t.Fatalf("create aksk account failed: %d %s", wGoodAcc.Code, wGoodAcc.Body.String())
	}
	if strings.Contains(wGoodAcc.Body.String(), "aksk-very-secret-value") {
		t.Fatalf("secret extra field leaked in account response: %s", wGoodAcc.Body.String())
	}
	if !strings.Contains(wGoodAcc.Body.String(), `"secret_extra_configured":["api_secret"]`) {
		t.Fatalf("expected secret_extra_configured to list api_secret, got %s", wGoodAcc.Body.String())
	}
	var accEnv struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wGoodAcc.Body.Bytes(), &accEnv)

	// 7. Update account with empty extra.api_secret preserves stored secret!
	wUpdAcc := performJSON(eng, http.MethodPut, fmt.Sprintf("/api/v1/admin/accounts/%d", accEnv.Data.ID), adminToken, map[string]any{
		"extra": map[string]string{
			"api_secret": "",
			"region":     "ap-northeast-1",
		},
	})
	if wUpdAcc.Code != http.StatusOK {
		t.Fatalf("update aksk account failed: %d %s", wUpdAcc.Code, wUpdAcc.Body.String())
	}
	rawAcc := st.GetAccount(accEnv.Data.ID)
	if rawAcc.Extra["api_secret"] != "aksk-very-secret-value" || rawAcc.Extra["region"] != "ap-northeast-1" {
		t.Fatalf("expected secret extra preserved and region updated, got %+v", rawAcc.Extra)
	}

	// 8. Test & Refresh account dispatch to plugin
	wTest := performJSON(eng, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/test", accEnv.Data.ID), adminToken, nil)
	if wTest.Code != http.StatusOK || !strings.Contains(wTest.Body.String(), `"ok":true`) {
		t.Fatalf("plugin account test failed: %d %s", wTest.Code, wTest.Body.String())
	}
	wRefresh := performJSON(eng, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/refresh", accEnv.Data.ID), adminToken, nil)
	if wRefresh.Code != http.StatusOK {
		t.Fatalf("plugin account refresh failed: %d %s", wRefresh.Code, wRefresh.Body.String())
	}
	if refreshedAcc := st.GetAccount(accEnv.Data.ID); refreshedAcc.AccessToken != "sdk-refreshed-tok" {
		t.Fatalf("expected refreshed token sdk-refreshed-tok, got %q", refreshedAcc.AccessToken)
	}

	// 9. Monitor check dispatches to plugin AccountTester
	mon, err := st.CreateMonitor(store.MonitorInput{
		Name:      "aksk-mon",
		Platform:  "aksk-plugin",
		GroupID:   grpEnv.Data.ID,
		AccountID: accEnv.Data.ID,
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}
	wMon := performJSON(eng, http.MethodPost, fmt.Sprintf("/api/v1/admin/monitors/%d/check", mon.ID), adminToken, nil)
	if wMon.Code != http.StatusOK || !strings.Contains(wMon.Body.String(), `"last_ok":true`) {
		t.Fatalf("plugin monitor check failed: %d %s", wMon.Code, wMon.Body.String())
	}

	// 10. Uninstall while group & account bound -> 409 Conflict
	wDelConflict := performJSON(eng, http.MethodDelete, "/api/v1/admin/plugins/aksk-plugin", adminToken, nil)
	if wDelConflict.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict when uninstalling bound plugin, got %d %s", wDelConflict.Code, wDelConflict.Body.String())
	}

	// Delete account & group -> Uninstall succeeds (200)
	_ = st.DeleteAccount(accEnv.Data.ID)
	_ = st.DeleteGroup(grpEnv.Data.ID)
	wDelOK := performJSON(eng, http.MethodDelete, "/api/v1/admin/plugins/aksk-plugin", adminToken, nil)
	if wDelOK.Code != http.StatusOK {
		t.Fatalf("expected 200 on clean plugin uninstall, got %d %s", wDelOK.Code, wDelOK.Body.String())
	}
}

type stubSDKPlugin struct {
	manifest pluginsdk.Manifest
}

func (s *stubSDKPlugin) Manifest() pluginsdk.Manifest { return s.manifest }

func (s *stubSDKPlugin) Models(_ context.Context, _ pluginsdk.ModelsRequest) ([]pluginsdk.Model, error) {
	return []pluginsdk.Model{{ID: "aksk-v1", DisplayName: "AKSK V1"}}, nil
}

func (s *stubSDKPlugin) TestAccount(_ context.Context, req pluginsdk.TestRequest) (pluginsdk.TestResult, error) {
	if req.Credentials.Extra["api_secret"] == "" {
		return pluginsdk.TestResult{OK: false, Error: "missing api_secret"}, nil
	}
	return pluginsdk.TestResult{OK: true, LatencyMS: 5}, nil
}

func (s *stubSDKPlugin) RefreshAccount(_ context.Context, _ pluginsdk.RefreshRequest) (*pluginsdk.RefreshResult, error) {
	return &pluginsdk.RefreshResult{
		AccessToken: "sdk-refreshed-tok",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	}, nil
}

func (s *stubSDKPlugin) ExecuteResponses(_ context.Context, _ pluginsdk.ExecuteRequest, _ func(responses.Event) error) (*responses.Response, error) {
	return &responses.Response{ID: "resp_stub", Object: "response", Status: "completed"}, nil
}

func TestResponsesPreservesPassthroughFieldsWithoutNullToolsAndUnsupportedRefreshReturns400(t *testing.T) {
	eng, st, adminToken := setupFullPluginTestEnv(t)

	// 1. Register plugin without refresh capability and capture raw /v1/responses request bytes
	kind := platform.Kind("strict-openai")
	var capturedRaw []byte
	fake := &fakeExternalPluginAdapter{
		kind: kind,
		onExecute: func(_ context.Context, _ *platform.Credentials, req []byte, _ func(responses.Event) error) (*responses.Response, error) {
			capturedRaw = append([]byte(nil), req...)
			return &responses.Response{
				ID: "resp_strict", Object: "response", Status: "completed", Model: "gpt-4.1",
				Output: []responses.OutputItem{responses.TextOutputItem("m1", "ok", "completed")},
			}, nil
		},
	}
	platform.RegisterPlugin(platform.Descriptor{
		ID:          "strict-openai",
		Kind:        kind,
		DisplayName: "Strict OpenAI",
		Version:     "1.0.0",
		Runtime:     "process",
		Enabled:     true,
		Status:      "active",
		Capabilities: pluginsdk.Capabilities{
			Responses: true,
			Streaming: true,
			Refresh:   false,
		},
	}, fake)
	t.Cleanup(func() { platform.UnregisterPlugin(kind) })

	grp, err := st.CreateGroup(store.GroupInput{Name: "strict-grp", Platform: string(kind)})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	acc, err := st.CreateAccount(store.AccountInput{
		Name:        "strict-acc",
		Platform:    string(kind),
		GroupIDs:    []int64{grp.ID},
		AccessToken: "sk-strict",
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	conc := 5
	user, _ := st.CreateUser(store.UserInput{Email: "strict@test.local", Password: "password1234", Balance: 10, Concurrency: &conc})
	key, _ := st.CreateAPIKey(store.APIKeyInput{UserID: user.ID, GroupID: grp.ID, Name: "strict-k"})

	wResp := performJSON(eng, http.MethodPost, "/v1/responses", key.Key, map[string]any{
		"model":               "gpt-4.1",
		"input":               "hello",
		"parallel_tool_calls": true,
		"service_tier":        "flex",
	})
	if wResp.Code != http.StatusOK {
		t.Fatalf("/v1/responses failed: %d %s", wResp.Code, wResp.Body.String())
	}
	var forwarded map[string]any
	_ = json.Unmarshal(capturedRaw, &forwarded)
	if _, hasTools := forwarded["tools"]; hasTools {
		t.Fatalf("expected no null tools injected into raw plugin request, got %s", string(capturedRaw))
	}
	if _, hasTC := forwarded["tool_choice"]; hasTC {
		t.Fatalf("expected no null tool_choice injected into raw plugin request, got %s", string(capturedRaw))
	}
	if forwarded["parallel_tool_calls"] != true || forwarded["service_tier"] != "flex" {
		t.Fatalf("expected passthrough OpenAI Responses fields preserved, got %s", string(capturedRaw))
	}

	// 2. Refreshing account when plugin capabilities.refresh == false -> 400 Bad Request (not 502)
	wRefresh := performJSON(eng, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/refresh", acc.ID), adminToken, nil)
	if wRefresh.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request when plugin refresh capability is false, got %d %s", wRefresh.Code, wRefresh.Body.String())
	}
}
