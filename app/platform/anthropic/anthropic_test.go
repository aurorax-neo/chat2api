package anthropic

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

func TestAnthropicNonStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Fatalf("path=%s", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "ak-test" {
			t.Fatalf("x-api-key=%q", r.Header.Get("x-api-key"))
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"msg_1","model":"claude-mock","content":[{"type":"text","text":"claude-ok"}],"stop_reason":"end_turn","usage":{"input_tokens":7,"output_tokens":2}}`)
	}))
	defer srv.Close()
	a := &Adapter{}
	creds := &platform.Credentials{AccessToken: "ak-test", BaseURL: srv.URL}
	resp, err := a.Responses(context.Background(), &responses.ApiReq{Model: "claude-mock", Input: "hi"}, creds, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Output) != 1 || resp.Output[0].Content[0].Text != "claude-ok" {
		t.Fatalf("resp=%+v", resp)
	}
	if resp.Usage == nil || resp.Usage.InputTokens != 7 {
		t.Fatalf("usage=%+v", resp.Usage)
	}
}

func TestAnthropicStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":5}}}\n\n")
		fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
		fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hel\"}}\n\n")
		fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"lo\"}}\n\n")
		fmt.Fprint(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":2}}\n\n")
		fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer srv.Close()
	a := &Adapter{}
	creds := &platform.Credentials{AccessToken: "ak-test", BaseURL: srv.URL}
	var deltas strings.Builder
	var sawCompleted bool
	resp, err := a.Responses(context.Background(), &responses.ApiReq{Model: "claude-mock", Input: "hi"}, creds, true, func(ev responses.Event) error {
		if ev.Type == "response.output_text.delta" {
			deltas.WriteString(ev.Delta)
		}
		if ev.Type == "response.completed" {
			sawCompleted = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if deltas.String() != "hello" || !sawCompleted || resp == nil || len(resp.Output) != 1 || resp.Output[0].Content[0].Text != "hello" {
		t.Fatalf("deltas=%q completed=%v resp=%+v", deltas.String(), sawCompleted, resp)
	}
}
