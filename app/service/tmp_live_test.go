package service

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"

	"chat2api/app/conf"
	"chat2api/app/chatgpt_backend"
	"chat2api/app/types/chat"
	"chat2api/app/types/completions"

	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
)

func TestLiveWireHeaders(t *testing.T) {
	if os.Getenv("LIVE_PROBE") == "" {
		t.Skip("set LIVE_PROBE=1")
	}
	if err := os.Chdir("../.."); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_ = conf.Init(ctx)

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer sk-29bd64acec030571b6afb255a82 76c3c4feb23212e4df49e")
	req.Header.Set("Authorization", "Bearer sk-29bd64acec030571b6afb255a8276c3c4feb23212e4df49e")
	c.Request = req

	apiReq := &completions.ApiReq{
		Model:    "auto",
		Messages: []completions.ApiMessage{{Role: "user", Content: "Reply with exactly: ok"}},
		Stream:   true,
	}
	if err := prepareFunctionCallingRequest(apiReq); err != nil {
		t.Fatal(err)
	}
	chatReq := completions.BuildChatRequest(apiReq)

	backend, err := chatgpt_backend.NewWithContext(c.Request.Context(), "Bearer sk-29bd64acec030571b6afb255a8276c3c4feb23212e4df49e", 1)
	if err != nil {
		t.Fatalf("backend: %v", err)
	}
	applyChatTargetDefaults(backend, chatReq)
	t.Logf("headers UA=%q", backend.UserAgent)
	resp, err := sendChatRequestWithBackend(backend, chatReq)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	defer resp.Body.Close()
	t.Logf("status=%d content-encoding=%q x-...=%v", resp.StatusCode, resp.Header.Get("Content-Encoding"), resp.Header)
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1500))
	t.Logf("body head: %q", string(body)[:min(len(body), 600)])

	// Variant: clear turnstile token to see if its presence causes 403.
	b3, err := chatgpt_backend.NewWithContext(c.Request.Context(), "Bearer sk-29bd64acec030571b6afb255a8276c3c4feb23212e4df49e", 1)
	if err != nil {
		t.Fatalf("backend3: %v", err)
	}
	t.Logf("auth prep=%q proof=%q ts_len=%d", trunc(b3.Auth.PrepareToken), trunc(b3.Auth.ProofWork.Ospt), len(b3.Auth.TurnstileToken))
	b3.Auth.TurnstileToken = ""
	chatReq3 := completions.BuildChatRequest(apiReq)
	applyChatTargetDefaults(b3, chatReq3)
	resp3, err := sendChatRequestWithBackend(b3, chatReq3)
	if err != nil {
		t.Fatalf("send3: %v", err)
	}
	defer resp3.Body.Close()
	t.Logf("variant3 status=%d", resp3.StatusCode)
	body3, _ := io.ReadAll(io.LimitReader(resp3.Body, 600))
	t.Logf("variant3 body: %q", string(body3)[:min(len(body3), 300)])

	// Test with gzip SSE compression header.
	b2, err := chatgpt_backend.NewWithContext(c.Request.Context(), "Bearer sk-29bd64acec030571b6afb255a8276c3c4feb23212e4df49e", 1)
	if err != nil {
		t.Fatalf("backend2: %v", err)
	}
	chatReq2 := completions.BuildChatRequest(apiReq)
	applyChatTargetDefaults(b2, chatReq2)
	chatReq2.ConversationId = ""
	traceID := "11111111-2222-4333-8444-555555555555"
	b2.Headers("https://chatgpt.com/backend-api/f/conversation")
	// use manual request with extra header via copying path is complex; skip
	_ = traceID

	_ = chat.Request{}
	_ = http.MethodPost
}

func trunc(s string) string {
	if len(s) > 24 {
		return s[:24] + "..."
	}
	return s
}

func TestLiveStreamDump(t *testing.T) {
	if os.Getenv("LIVE_DUMP") == "" {
		t.Skip("set LIVE_DUMP=1")
	}
	if err := os.Chdir("../.."); err != nil {
		t.Fatal(err)
	}
	_ = conf.Init(context.Background())
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer sk-29bd64acec030571b6afb255a8276c3c4feb23212e4df49e")
	c.Request = req
	apiReq := &completions.ApiReq{
		Model:    "auto",
		Messages: []completions.ApiMessage{{Role: "user", Content: "今天的新闻有什么？请引用来源回答。"}},
		Stream:   true,
	}
	if err := prepareFunctionCallingRequest(apiReq); err != nil {
		t.Fatal(err)
	}
	chatReq := completions.BuildChatRequest(apiReq)
	backend, err := chatgpt_backend.NewWithContext(c.Request.Context(), "Bearer sk-29bd64acec030571b6afb255a8276c3c4feb23212e4df49e", 1)
	if err != nil {
		t.Fatalf("backend: %v", err)
	}
	applyChatTargetDefaults(backend, chatReq)
	resp, err := sendChatRequestWithBackend(backend, chatReq)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	_ = os.WriteFile("/tmp/live_sse.txt", body, 0644)
	t.Logf("status=%d len=%d", resp.StatusCode, len(body))
}
