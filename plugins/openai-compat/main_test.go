package main

import (
	"chat2api/app/types/responses"
	"chat2api/pkg/pluginsdk"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

func TestOpenAICompatZeroExternalDependencies(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "chat2api/plugins/openai-compat").CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps failed: %v\n%s", err, string(out))
	}
	deps := string(out)
	for _, forbidden := range []string{
		"github.com/gin-gonic/gin",
		"modernc.org/sqlite",
		"chat2api/app/service",
		"chat2api/app/store",
		"chat2api/app/pluginhost",
	} {
		if strings.Contains(deps, forbidden) {
			t.Fatalf("plugins/openai-compat must not depend on %q; deps:\n%s", forbidden, deps)
		}
	}
}

func TestOpenAICompatChatCompletionsAndResponsesModes(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-upstream-valid" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid api key","code":"invalid_api_key"}}`))
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"gpt-4.1","object":"model"},{"id":"o4-mini","object":"model"}]}`))
		case "/v1/chat/completions":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			stream, _ := body["stream"].(bool)
			if !stream {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{
					"id":"chatcmpl-1",
					"object":"chat.completion",
					"model":"gpt-4.1",
					"choices":[{
						"index":0,
						"finish_reason":"tool_calls",
						"message":{
							"role":"assistant",
							"reasoning_content":"checking weather tool",
							"content":"Calling tool now.",
							"tool_calls":[{
								"id":"call_w1",
								"type":"function",
								"function":{"name":"get_weather","arguments":"{\"city\":\"Tokyo\"}"}
							}]
						}
					}],
					"usage":{"prompt_tokens":18,"completion_tokens":12,"total_tokens":30,"completion_tokens_details":{"reasoning_tokens":5}}
				}`))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			chunks := []string{
				`{"id":"chatcmpl-s1","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"Think..."}}]}`,
				`{"id":"chatcmpl-s1","choices":[{"index":0,"delta":{"content":"Hello "}}]}`,
				`{"id":"chatcmpl-s1","choices":[{"index":0,"delta":{"content":"world!"}}]}`,
				`{"id":"chatcmpl-s1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":6,"total_tokens":16}}`,
			}
			for _, ch := range chunks {
				_, _ = fmt.Fprintf(w, "data: %s\n\n", ch)
				if fl != nil {
					fl.Flush()
				}
			}
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		case "/v1/responses":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			stream, _ := body["stream"].(bool)
			if !stream {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{
					"id":"resp_native_1",
					"object":"response",
					"status":"completed",
					"model":"o4-mini",
					"output":[{"id":"msg_n1","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"native responses ok","annotations":[]}]}],
					"usage":{"input_tokens":7,"output_tokens":4,"total_tokens":11}
				}`))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_ns\",\"object\":\"response\",\"status\":\"in_progress\",\"model\":\"o4-mini\",\"output\":[]}}\n\n")
			_, _ = fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"response_id\":\"resp_ns\",\"delta\":\"stream-native\"}\n\n")
			_, _ = fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_ns\",\"object\":\"response\",\"status\":\"completed\",\"model\":\"o4-mini\",\"output\":[{\"id\":\"m1\",\"type\":\"message\",\"status\":\"completed\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"stream-native\",\"annotations\":[]}]}],\"usage\":{\"input_tokens\":5,\"output_tokens\":2,\"total_tokens\":7}}}\n\n")
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	plug := NewPlugin()
	m := plug.Manifest()
	if m.ID != "openai-compat" || m.Kind != "openai-compat" || m.MinHostVersion != "1.0.0" {
		t.Fatalf("unexpected manifest: %+v", m)
	}

	creds := pluginsdk.Credentials{
		AccessToken: "sk-upstream-valid",
		BaseURL:     upstream.URL + "/v1",
	}

	// 1. Models & TestAccount
	models, err := plug.Models(context.Background(), pluginsdk.ModelsRequest{Credentials: creds})
	if err != nil || len(models) != 2 {
		t.Fatalf("Models err=%v models=%+v", err, models)
	}
	tr, err := plug.TestAccount(context.Background(), pluginsdk.TestRequest{Credentials: creds})
	if err != nil || !tr.OK {
		t.Fatalf("TestAccount err=%v res=%+v", err, tr)
	}

	// 2. chat_completions non-stream with reasoning + text + tool_call
	nsResp, err := plug.ExecuteResponses(context.Background(), pluginsdk.ExecuteRequest{
		Credentials: creds,
		Config:      map[string]any{"default_wire_mode": "chat_completions"},
		Request:     json.RawMessage(`{"model":"gpt-4.1","instructions":"Be helpful","input":"Weather in Tokyo?","tools":[{"type":"function","name":"get_weather","parameters":{"type":"object"}}]}`),
		Stream:      false,
	}, nil)
	if err != nil {
		t.Fatalf("chat_completions non-stream err: %v", err)
	}
	if nsResp.Usage == nil || nsResp.Usage.TotalTokens != 30 || nsResp.Usage.OutputTokensDetails.ReasoningTokens != 5 {
		t.Fatalf("unexpected usage: %+v", nsResp.Usage)
	}
	sawFunctionCall := false
	for _, it := range nsResp.Output {
		if it.Type == "function_call" && it.Name == "get_weather" && it.CallID == "call_w1" {
			sawFunctionCall = true
		}
	}
	if !sawFunctionCall {
		t.Fatalf("expected function_call output item, got %+v", nsResp.Output)
	}

	// 3. chat_completions stream
	var deltas []string
	var reasoningDeltas []string
	stResp, err := plug.ExecuteResponses(context.Background(), pluginsdk.ExecuteRequest{
		Credentials: creds,
		Config:      map[string]any{"default_wire_mode": "chat_completions"},
		Request:     json.RawMessage(`{"model":"gpt-4.1","input":"Say hello","stream":true}`),
		Stream:      true,
	}, func(ev responses.Event) error {
		if ev.Type == "response.output_text.delta" {
			deltas = append(deltas, ev.Delta)
		}
		if ev.Type == "response.reasoning_summary_text.delta" {
			reasoningDeltas = append(reasoningDeltas, ev.Delta)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("chat_completions stream err: %v", err)
	}
	if strings.Join(deltas, "") != "Hello world!" || strings.Join(reasoningDeltas, "") != "Think..." {
		t.Fatalf("unexpected stream deltas=%v reasoning=%v", deltas, reasoningDeltas)
	}
	if stResp == nil || stResp.Usage == nil || stResp.Usage.TotalTokens != 16 {
		t.Fatalf("unexpected stream final response: %+v", stResp)
	}

	// 4. Per-account wire_mode="responses" override
	credsResponses := creds
	credsResponses.Extra = map[string]string{"wire_mode": "responses"}
	nativeResp, err := plug.ExecuteResponses(context.Background(), pluginsdk.ExecuteRequest{
		Credentials: credsResponses,
		Config:      map[string]any{"default_wire_mode": "chat_completions"},
		Request:     json.RawMessage(`{"model":"o4-mini","input":"ping"}`),
		Stream:      false,
	}, nil)
	if err != nil || nativeResp.ID != "resp_native_1" {
		t.Fatalf("expected responses wire_mode override, err=%v resp=%+v", err, nativeResp)
	}
}

func TestOpenAICompatReasoningMaxCompletionTokensAndCleanNativeResponsesBody(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	// 1. o4-mini with max_output_tokens -> max_completion_tokens (not max_tokens)
	chatPayload, _, err := buildChatCompletionsPayload([]byte(`{"model":"o4-mini","input":"solve","max_output_tokens":512}`), false)
	if err != nil {
		t.Fatalf("buildChatCompletionsPayload: %v", err)
	}
	var parsedChat map[string]any
	_ = json.Unmarshal(chatPayload, &parsedChat)
	if _, hasMaxTokens := parsedChat["max_tokens"]; hasMaxTokens {
		t.Fatalf("reasoning model o4-mini must NOT send max_tokens, got %s", string(chatPayload))
	}
	if parsedChat["max_completion_tokens"] != float64(512) {
		t.Fatalf("expected max_completion_tokens=512, got %s", string(chatPayload))
	}

	// 2. wire_mode=responses strips null tools/tool_choice, empty instructions, and chat2api-only fields while preserving parallel_tool_calls
	var receivedNative map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&receivedNative)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"resp_clean","object":"response","status":"completed","model":"o4-mini","output":[]}`))
	}))
	defer srv.Close()

	plug := NewPlugin()
	_, err = plug.ExecuteResponses(context.Background(), pluginsdk.ExecuteRequest{
		Credentials: pluginsdk.Credentials{
			AccessToken: "sk-test",
			BaseURL:     srv.URL + "/v1",
			Extra:       map[string]string{"wire_mode": "responses"},
		},
		Request: json.RawMessage(`{"model":"o4-mini","input":"hi","instructions":"","tools":null,"tool_choice":null,"parent_message_id":"pm_1","client_metadata":{"ide":"codex"},"parallel_tool_calls":true}`),
		Stream:  false,
	}, nil)
	if err != nil {
		t.Fatalf("ExecuteResponses native: %v", err)
	}
	for _, banned := range []string{"tools", "tool_choice", "instructions", "parent_message_id", "client_metadata"} {
		if _, exists := receivedNative[banned]; exists {
			t.Fatalf("expected %q stripped from native /responses upstream payload, got %#v", banned, receivedNative)
		}
	}
	if receivedNative["parallel_tool_calls"] != true {
		t.Fatalf("expected parallel_tool_calls=true preserved, got %#v", receivedNative)
	}
}

func TestOpenAICompatProxyFailClosedAndBoundedTransports(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	upstreamHit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHit = true
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[]}`))
	}))
	defer srv.Close()

	plug := NewPlugin()

	// 1. Malformed or unsupported proxy must fail closed without touching upstream
	for _, badProxy := range []string{"://not-a-url", "ftp://127.0.0.1:2121", "http://"} {
		_, err := plug.Models(context.Background(), pluginsdk.ModelsRequest{
			Credentials: pluginsdk.Credentials{
				AccessToken: "sk-test",
				BaseURL:     srv.URL + "/v1",
				ProxyURL:    badProxy,
			},
		})
		if err == nil {
			t.Fatalf("expected error for invalid proxy %q, got nil", badProxy)
		}
		if upstreamHit {
			t.Fatalf("invalid proxy %q fell back to direct upstream connection!", badProxy)
		}
	}

	// 2. Transport cache must stay bounded (<= 128)
	for i := 0; i < 160; i++ {
		_, err := plug.httpClient(fmt.Sprintf("http://127.0.0.1:%d", 20000+i), 0)
		if err != nil {
			t.Fatalf("httpClient valid proxy %d: %v", i, err)
		}
	}
	plug.transportMu.Lock()
	n := len(plug.transports)
	plug.transportMu.Unlock()
	if n > 128 {
		t.Fatalf("expected bounded transports cache (<= 128), got %d", n)
	}
}

func TestOpenAICompatBlocksSSRFMetadataNAT64AndLoopbackByDefault(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "")
	plug := NewPlugin()

	for _, blockedBase := range []string{
		"http://169.254.169.254/v1",
		"http://127.0.0.1:9999/v1",
		"http://[64:ff9b::a9fe:a9fe]/v1",
	} {
		_, err := plug.Models(context.Background(), pluginsdk.ModelsRequest{
			Credentials: pluginsdk.Credentials{
				AccessToken: "sk-test",
				BaseURL:     blockedBase,
			},
		})
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "blocked") {
			t.Fatalf("expected SSRF block for base_url %q, got %v", blockedBase, err)
		}
	}
}
