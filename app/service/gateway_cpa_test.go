package service

import (
	"bytes"
	"chat2api/app/platform"
	_ "chat2api/app/platform/chatgpt"
	"chat2api/app/store"
	_ "chat2api/app/translator/builtin"
	"chat2api/app/types/responses"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type mockChatGPTAdapter struct {
	lastRawReq []byte
	lastOpts   platform.ExecutionOptions
}

func (m *mockChatGPTAdapter) Kind() platform.Kind { return platform.ChatGPT }

func (m *mockChatGPTAdapter) Models(ctx context.Context, creds *platform.Credentials) ([]platform.Model, error) {
	return []platform.Model{{ID: "gpt-6", DisplayName: "GPT-6", SupportsReasoning: true}}, nil
}

func (m *mockChatGPTAdapter) ExecuteResponses(ctx context.Context, rawReq []byte, opts platform.ExecutionOptions, emit func(responses.Event) error) (*responses.Response, error) {
	m.lastRawReq = append([]byte(nil), rawReq...)
	m.lastOpts = opts

	var parsed struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
	}
	_ = json.Unmarshal(rawReq, &parsed)
	model := parsed.Model
	if model == "" {
		model = "gpt-6"
	}

	respID := "resp_mock_1"
	created := int64(1700000000)
	usage := &responses.ResponseUsage{InputTokens: 15, OutputTokens: 25, TotalTokens: 45}
	usage.OutputTokensDetails.ReasoningTokens = 5

	output := []responses.OutputItem{
		responses.ReasoningOutputItem("rs_1", "thinking", "completed"),
		responses.TextOutputItem("msg_1", "hello world", "completed"),
		responses.FunctionCallOutputItem("fc_1", "call_1", "get_time", `{"tz":"UTC"}`, "completed"),
	}
	completed := responses.CompletedEvent(respID, model, created, output).Response
	completed.Usage = usage
	completed.ConversationID = "conv-mock"
	completed.MessageID = "msg-mock"

	if parsed.Stream && emit != nil {
		events := []responses.Event{
			responses.CreatedEvent(respID, model, created),
			responses.InProgressEvent(respID, model, created),
			{EventID: responses.EventID(), Type: "response.reasoning_summary_text.delta", ResponseID: respID, ItemID: "rs_1", Delta: "thinking"},
			{EventID: responses.EventID(), Type: "response.output_text.delta", ResponseID: respID, ItemID: "msg_1", Delta: "hello world"},
			responses.OutputItemAddedEvent(respID, 2, &output[2]),
			{EventID: responses.EventID(), Type: "response.function_call_arguments.delta", ResponseID: respID, ItemID: "fc_1", OutputIndex: 2, Delta: `{"tz":"UTC"}`},
			{EventID: responses.EventID(), Type: "response.completed", Response: completed},
		}
		for _, ev := range events {
			if err := emit(ev); err != nil {
				return completed, err
			}
		}
	}
	return completed, nil
}

func TestPlatformRegistryOnlyChatGPTEnabled(t *testing.T) {
	if !platform.IsEnabled(platform.ChatGPT) {
		t.Fatalf("expected chatgpt enabled")
	}
	for _, k := range []platform.Kind{platform.OpenAI, platform.Anthropic, platform.Gemini} {
		if platform.IsEnabled(k) {
			t.Fatalf("expected platform %s disabled (reserved), got enabled", k)
		}
	}
}

func TestGatewayCompletionsRoutesThroughCPATranslator(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.InitAt(filepath.Join(t.TempDir(), "gw.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	admin := st.FindUserByEmail("admin@chat2api.local")
	grp := st.ListAllGroups()[0]
	key, err := st.CreateAPIKey(store.APIKeyInput{Name: "gw-key", UserID: admin.ID, GroupID: grp.ID})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	orig := platform.GetAdapter(platform.ChatGPT)
	mock := &mockChatGPTAdapter{}
	platform.RegisterAdapter(mock)
	defer platform.RegisterAdapter(orig)

	// 1) Streaming /v1/chat/completions
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	body := `{"model":"gpt-6","stream":true,"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req.WithContext(store.WithAPIKey(req.Context(), key))
	Completions(c)

	if w.Code != http.StatusOK {
		t.Fatalf("stream completions status=%d body=%s", w.Code, w.Body.String())
	}
	if mock.lastOpts.ToolStreamMode != platform.ToolStreamIncremental {
		t.Fatalf("expected ToolStreamIncremental, got %q", mock.lastOpts.ToolStreamMode)
	}
	out := w.Body.String()
	if !strings.Contains(out, `"reasoning_content":"thinking"`) || !strings.Contains(out, `"content":"hello world"`) || !strings.Contains(out, `"get_time"`) || !strings.Contains(out, "data: [DONE]") {
		t.Fatalf("unexpected stream chat completions output: %s", out)
	}

	// 2) Non-streaming /v1/chat/completions
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	body2 := `{"model":"gpt-6","stream":false,"messages":[{"role":"user","content":"hi"}]}`
	req2 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body2))
	req2.Header.Set("Content-Type", "application/json")
	c2.Request = req2.WithContext(store.WithAPIKey(req2.Context(), key))
	Completions(c2)

	if w2.Code != http.StatusOK {
		t.Fatalf("non-stream completions status=%d body=%s", w2.Code, w2.Body.String())
	}
	var parsed map[string]any
	if err := json.Unmarshal(w2.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if parsed["object"] != "chat.completion" {
		t.Fatalf("expected chat.completion object, got %v", parsed["object"])
	}

	logs := st.ListUsageLogsPage(store.UsageFilter{Page: 1, PageSize: 10})
	if logs.Total < 2 || logs.Items[0].InputTokens != 15 || logs.Items[0].OutputTokens != 25 || logs.Items[0].ReasoningTokens != 5 {
		t.Fatalf("expected settled usage logs (15/25/5), got %+v", logs.Items)
	}
}

func TestGatewayResponsesEmitsMonotonicSequenceNumbers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	orig := platform.GetAdapter(platform.ChatGPT)
	mock := &mockChatGPTAdapter{}
	platform.RegisterAdapter(mock)
	defer platform.RegisterAdapter(orig)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewBufferString(`{"model":"gpt-6","stream":true,"input":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req
	Responses(c)

	if w.Code != http.StatusOK {
		t.Fatalf("responses status=%d body=%s", w.Code, w.Body.String())
	}
	if mock.lastOpts.ToolStreamMode != platform.ToolStreamBufferAndRetry {
		t.Fatalf("expected ToolStreamBufferAndRetry, got %q", mock.lastOpts.ToolStreamMode)
	}

	var seqs []int
	for _, line := range strings.Split(w.Body.String(), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data: {") {
			continue
		}
		var ev struct {
			SequenceNumber int    `json:"sequence_number"`
			Type           string `json:"type"`
		}
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err == nil && ev.Type != "" {
			seqs = append(seqs, ev.SequenceNumber)
		}
	}
	if len(seqs) < 5 {
		t.Fatalf("expected >=5 responses SSE events, got %d (%v)", len(seqs), seqs)
	}
	for i := 1; i < len(seqs); i++ {
		if seqs[i] != seqs[i-1]+1 {
			t.Fatalf("expected strictly monotonic sequence_number, got %v", seqs)
		}
	}
}

func TestGatewayModerationBlocksAndMasks(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.InitAt(filepath.Join(t.TempDir(), "modgw.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()
	_, _ = st.CreateModerationRule(store.ModerationRuleInput{Name: "block-secret", Pattern: "BANNED_WORD", Action: "block"})
	_, _ = st.CreateModerationRule(store.ModerationRuleInput{Name: "mask-phone", Pattern: "13800001111", Action: "mask"})

	orig := platform.GetAdapter(platform.ChatGPT)
	mock := &mockChatGPTAdapter{}
	platform.RegisterAdapter(mock)
	defer platform.RegisterAdapter(orig)

	// Block on /v1/responses
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	c1.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-6","input":"please BANNED_WORD now"}`))
	Responses(c1)
	if w1.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 blocked on /v1/responses, got %d", w1.Code)
	}

	// Block on /v1/chat/completions
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-6","messages":[{"role":"user","content":"BANNED_WORD"}]}`))
	Completions(c2)
	if w2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 blocked on /v1/chat/completions, got %d", w2.Code)
	}

	// Mask on /v1/chat/completions
	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	c3.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-6","messages":[{"role":"user","content":"call 13800001111"}]}`))
	Completions(c3)
	if w3.Code != http.StatusOK {
		t.Fatalf("expected 200 masked on /v1/chat/completions, got %d body=%s", w3.Code, w3.Body.String())
	}
	if strings.Contains(string(mock.lastRawReq), "13800001111") || !strings.Contains(string(mock.lastRawReq), "***") {
		t.Fatalf("expected masked phone in translated request, got %s", string(mock.lastRawReq))
	}
	_ = time.Second
}
