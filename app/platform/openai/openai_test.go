package openai

import (
	"chat2api/app/platform"
	"chat2api/app/types/responses"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResponsesViaChatCompletionsNonStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"chatcmpl-1","object":"chat.completion","created":1798189000,"model":"gpt-mock","choices":[{"index":0,"message":{"role":"assistant","content":"mock-ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`)
	}))
	defer srv.Close()
	adapter := &Adapter{}
	creds := &platform.Credentials{AccessToken: "sk-test", BaseURL: srv.URL + "/v1", Extra: map[string]string{"wire_api": "chat_completions"}}
	resp, err := adapter.Responses(context.Background(), &responses.ApiReq{Model: "gpt-mock", Input: "hi"}, creds, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Output) != 1 || resp.Output[0].Content[0].Text != "mock-ok" {
		t.Fatalf("resp=%+v", resp)
	}
}

func TestResponsesViaChatCompletionsStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		fmt.Fprint(w, "data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hel\"},\"finish_reason\":null}]}\n\n")
		fmt.Fprint(w, "data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"lo\"},\"finish_reason\":null}]}\n\n")
		fmt.Fprint(w, "data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	adapter := &Adapter{}
	creds := &platform.Credentials{AccessToken: "sk-test", BaseURL: srv.URL + "/v1", Extra: map[string]string{"wire_api": "chat_completions"}}
	var types []string
	var deltas strings.Builder
	resp, err := adapter.Responses(context.Background(), &responses.ApiReq{Model: "gpt-mock", Input: "hi"}, creds, true, func(ev responses.Event) error {
		types = append(types, ev.Type)
		if ev.Type == "response.output_text.delta" {
			deltas.WriteString(ev.Delta)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if deltas.String() != "hello" {
		t.Fatalf("deltas=%q", deltas.String())
	}
	if resp == nil || len(resp.Output) != 1 || resp.Output[0].Content[0].Text != "hello" {
		t.Fatalf("resp=%+v", resp)
	}
	if len(types) == 0 || types[0] != "response.created" {
		t.Fatalf("event types=%v", types)
	}
}

func TestResponsesNativePassthrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		if auth := r.Header.Get("Authorization"); auth != "Bearer sk-test" {
			t.Fatalf("auth=%q", auth)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"resp_1","object":"response","status":"completed","model":"gpt-mock","output":[{"id":"msg_1","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"native-ok","annotations":[]}]}],"parallel_tool_calls":false}`)
	}))
	defer srv.Close()
	adapter := &Adapter{}
	creds := &platform.Credentials{AccessToken: "sk-test", BaseURL: srv.URL + "/v1"}
	resp, err := adapter.Responses(context.Background(), &responses.ApiReq{Model: "gpt-mock", Input: "hi"}, creds, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != "completed" || len(resp.Output) != 1 || resp.Output[0].Content[0].Text != "native-ok" {
		t.Fatalf("resp=%+v", resp)
	}
}
