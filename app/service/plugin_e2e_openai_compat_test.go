package service_test

import (
	"archive/zip"
	"bytes"
	"chat2api/app/store"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func buildOpenAICompatPluginZip(t *testing.T) []byte {
	t.Helper()
	tmpDir := t.TempDir()
	binName := "openai-compat"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(tmpDir, binName)
	cmd := exec.Command("go", "build", "-o", binPath, "chat2api/plugins/openai-compat")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build openai-compat plugin failed: %v\n%s", err, string(out))
	}
	manifestBytes, err := os.ReadFile(filepath.Join("..", "..", "plugins", "openai-compat", "plugin.json"))
	if err != nil {
		t.Fatalf("read plugin.json: %v", err)
	}
	binBytes, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatalf("read built plugin binary: %v", err)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	addEntry := func(name string, mode os.FileMode, content []byte) {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		hdr.SetMode(mode)
		w, werr := zw.CreateHeader(hdr)
		if werr != nil {
			t.Fatalf("CreateHeader %s: %v", name, werr)
		}
		if _, werr := w.Write(content); werr != nil {
			t.Fatalf("Write %s: %v", name, werr)
		}
	}
	addEntry("plugin.json", 0644, manifestBytes)
	addEntry(binName, 0755, binBytes)
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestOpenAICompatPluginE2E(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	// 1. Start mock upstream supporting both /v1/models, /v1/chat/completions, and /v1/responses
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth != "Bearer sk-chat-mode" && auth != "Bearer sk-resp-mode" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"bad key"}}`))
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"gpt-4.1-mini","object":"model"}]}`))
		case "/v1/chat/completions":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			stream, _ := req["stream"].(bool)
			if !stream {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{
					"id":"chatcmpl-e2e",
					"object":"chat.completion",
					"model":"gpt-4.1-mini",
					"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"E2E via chat_completions"}}],
					"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30}
				}`))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, `data: {"id":"chatcmpl-e2e-s","choices":[{"index":0,"delta":{"role":"assistant","content":"Streamed "}}]}`+"\n\n")
			_, _ = fmt.Fprint(w, `data: {"id":"chatcmpl-e2e-s","choices":[{"index":0,"delta":{"content":"via plugin"}}],"usage":{"prompt_tokens":12,"completion_tokens":8,"total_tokens":20}}`+"\n\n")
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		case "/v1/responses":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"id":"resp_e2e_native",
				"object":"response",
				"status":"completed",
				"model":"gpt-4.1-mini",
				"output":[{"id":"msg_e2e","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"E2E via native responses","annotations":[]}]}],
				"usage":{"input_tokens":15,"output_tokens":5,"total_tokens":20}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	eng, st, adminToken := setupFullPluginTestEnv(t)

	// 2. Upload real compiled openai-compat .zip via POST /api/v1/admin/plugins/install/upload
	zipBytes := buildOpenAICompatPluginZip(t)
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, err := mw.CreateFormFile("file", "openai-compat_1.0.0.zip")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = io.Copy(fw, bytes.NewReader(zipBytes))
	_ = mw.WriteField("enable", "true")
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/plugins/install/upload", &mpBuf)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upReq.Header.Set("Authorization", "Bearer "+adminToken)
	wUpload := httptest.NewRecorder()
	eng.ServeHTTP(wUpload, upReq)
	if wUpload.Code != http.StatusOK {
		t.Fatalf("upload install failed: %d body=%s", wUpload.Code, wUpload.Body.String())
	}

	// 3. Configure default_base_url to mock upstream
	wCfg := performJSON(eng, http.MethodPut, "/api/v1/admin/plugins/openai-compat/config", adminToken, map[string]any{
		"config": map[string]any{
			"default_base_url":  upstream.URL + "/v1",
			"default_wire_mode": "chat_completions",
		},
	})
	if wCfg.Code != http.StatusOK {
		t.Fatalf("config plugin failed: %d %s", wCfg.Code, wCfg.Body.String())
	}

	// 4. Create openai-compat group, account, and user API key
	wGrp := performJSON(eng, http.MethodPost, "/api/v1/admin/groups", adminToken, map[string]any{
		"name":              "openai-relay",
		"platform":          "openai-compat",
		"subscription_type": "standard",
	})
	if wGrp.Code != http.StatusOK {
		t.Fatalf("create group failed: %d %s", wGrp.Code, wGrp.Body.String())
	}
	var grpEnv struct {
		Data store.Group `json:"data"`
	}
	_ = json.Unmarshal(wGrp.Body.Bytes(), &grpEnv)

	wAcc := performJSON(eng, http.MethodPost, "/api/v1/admin/accounts", adminToken, map[string]any{
		"name":         "openai-chat-acc",
		"platform":     "openai-compat",
		"group_ids":    []int64{grpEnv.Data.ID},
		"access_token": "sk-chat-mode",
	})
	if wAcc.Code != http.StatusOK {
		t.Fatalf("create account failed: %d %s", wAcc.Code, wAcc.Body.String())
	}
	var accEnv struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wAcc.Body.Bytes(), &accEnv)

	// 5. Test account via POST /api/v1/admin/accounts/:id/test
	wTest := performJSON(eng, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/test", accEnv.Data.ID), adminToken, nil)
	if wTest.Code != http.StatusOK || !strings.Contains(wTest.Body.String(), `"ok":true`) {
		t.Fatalf("test account failed: %d %s", wTest.Code, wTest.Body.String())
	}

	// 6. Configure non-zero token pricing & create user with balance and API key
	_, _ = st.UpdateSystemSettings(map[string]string{
		"default_input_price_per_1m":  "100",
		"default_output_price_per_1m": "200",
	})
	conc5 := 5
	user, err := st.CreateUser(store.UserInput{
		Email:       "e2e-user@test.local",
		Password:    "e2euser123456",
		Balance:     10.0,
		Concurrency: &conc5,
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	key, err := st.CreateAPIKey(store.APIKeyInput{
		UserID:  user.ID,
		GroupID: grpEnv.Data.ID,
		Name:    "e2e-openai-key",
	})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	// 7. GET /v1/models
	wModels := performJSON(eng, http.MethodGet, "/v1/models", key.Key, nil)
	if wModels.Code != http.StatusOK || !strings.Contains(wModels.Body.String(), `"gpt-4.1-mini"`) {
		t.Fatalf("GET /v1/models failed: %d %s", wModels.Code, wModels.Body.String())
	}

	// 8. POST /v1/responses (non-stream & stream)
	wRespNS := performJSON(eng, http.MethodPost, "/v1/responses", key.Key, map[string]any{
		"model": "gpt-4.1-mini",
		"input": "hello responses",
	})
	if wRespNS.Code != http.StatusOK || !strings.Contains(wRespNS.Body.String(), "E2E via chat_completions") {
		t.Fatalf("POST /v1/responses non-stream failed: %d %s", wRespNS.Code, wRespNS.Body.String())
	}

	wRespStream := performJSON(eng, http.MethodPost, "/v1/responses", key.Key, map[string]any{
		"model":  "gpt-4.1-mini",
		"input":  "hello stream",
		"stream": true,
	})
	if wRespStream.Code != http.StatusOK || !strings.Contains(wRespStream.Body.String(), "via plugin") {
		t.Fatalf("POST /v1/responses stream failed: %d %s", wRespStream.Code, wRespStream.Body.String())
	}

	// 9. POST /v1/chat/completions (non-stream & stream through CPA translator -> plugin -> CPA translator!)
	wChatNS := performJSON(eng, http.MethodPost, "/v1/chat/completions", key.Key, map[string]any{
		"model":    "gpt-4.1-mini",
		"messages": []map[string]any{{"role": "user", "content": "hello chat"}},
	})
	if wChatNS.Code != http.StatusOK || !strings.Contains(wChatNS.Body.String(), "E2E via chat_completions") {
		t.Fatalf("POST /v1/chat/completions non-stream failed: %d %s", wChatNS.Code, wChatNS.Body.String())
	}

	wChatStream := performJSON(eng, http.MethodPost, "/v1/chat/completions", key.Key, map[string]any{
		"model":    "gpt-4.1-mini",
		"stream":   true,
		"messages": []map[string]any{{"role": "user", "content": "hello chat stream"}},
	})
	if wChatStream.Code != http.StatusOK || !strings.Contains(wChatStream.Body.String(), "via plugin") || !strings.Contains(wChatStream.Body.String(), "data: [DONE]") {
		t.Fatalf("POST /v1/chat/completions stream failed: %d %s", wChatStream.Code, wChatStream.Body.String())
	}

	// 10. Per-account wire_mode="responses" override test
	_, _ = st.UpdateAccount(accEnv.Data.ID, store.AccountUpdate{
		AccessToken: strPtr("sk-resp-mode"),
		Extra:       map[string]string{"wire_mode": "responses"},
	})
	wNative := performJSON(eng, http.MethodPost, "/v1/responses", key.Key, map[string]any{
		"model": "gpt-4.1-mini",
		"input": "hello native responses",
	})
	if wNative.Code != http.StatusOK || !strings.Contains(wNative.Body.String(), "E2E via native responses") {
		t.Fatalf("per-account responses wire_mode failed: %d %s", wNative.Code, wNative.Body.String())
	}

	// 11. Verify usage logs and billing deduction recorded
	usagePage := st.ListUsageLogsPage(store.UsageFilter{Page: 1, PageSize: 20, UserID: user.ID})
	if usagePage.Total < 5 {
		t.Fatalf("expected >= 5 usage logs recorded, got %d", usagePage.Total)
	}
	updatedUser := st.GetUser(user.ID)
	if updatedUser.Balance >= 10.0 {
		t.Fatalf("expected user balance < 10.0 after billed calls, got %.6f", updatedUser.Balance)
	}

	// 12. Verify logs endpoint & 409 uninstall protection -> clean uninstall
	wLogs := performJSON(eng, http.MethodGet, "/api/v1/admin/plugins/openai-compat/logs", adminToken, nil)
	if wLogs.Code != http.StatusOK {
		t.Fatalf("plugin logs failed: %d %s", wLogs.Code, wLogs.Body.String())
	}
	wDel409 := performJSON(eng, http.MethodDelete, "/api/v1/admin/plugins/openai-compat", adminToken, nil)
	if wDel409.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict uninstalling bound plugin, got %d %s", wDel409.Code, wDel409.Body.String())
	}

	_ = st.DeleteAPIKey(key.ID)
	_ = st.DeleteAccount(accEnv.Data.ID)
	_ = st.DeleteGroup(grpEnv.Data.ID)

	wDel200 := performJSON(eng, http.MethodDelete, "/api/v1/admin/plugins/openai-compat", adminToken, nil)
	if wDel200.Code != http.StatusOK {
		t.Fatalf("expected 200 clean uninstall, got %d %s", wDel200.Code, wDel200.Body.String())
	}
}

func strPtr(s string) *string { return &s }
