package gemini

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

func TestGeminiNonStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/v1beta/models/gemini-mock:generateContent") {
			t.Fatalf("path=%s", r.URL.Path)
		}
		if r.Header.Get("x-goog-api-key") != "gk-test" {
			t.Fatalf("key=%q", r.Header.Get("x-goog-api-key"))
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"gemini-ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":2,"totalTokenCount":6}}`)
	}))
	defer srv.Close()
	a := &Adapter{}
	creds := &platform.Credentials{AccessToken: "gk-test", BaseURL: srv.URL}
	resp, err := a.Responses(context.Background(), &responses.ApiReq{Model: "gemini-mock", Input: "hi"}, creds, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Output) != 1 || resp.Output[0].Content[0].Text != "gemini-ok" {
		t.Fatalf("resp=%+v", resp)
	}
}

func TestGeminiStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, ":streamGenerateContent") {
			t.Fatalf("path=%s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"hel\"}]}}]}\n\n")
		fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"lo\"}]}}],\"usageMetadata\":{\"promptTokenCount\":3,\"candidatesTokenCount\":2,\"totalTokenCount\":5}}\n\n")
	}))
	defer srv.Close()
	a := &Adapter{}
	creds := &platform.Credentials{AccessToken: "gk-test", BaseURL: srv.URL}
	var deltas strings.Builder
	var sawCompleted bool
	resp, err := a.Responses(context.Background(), &responses.ApiReq{Model: "gemini-mock", Input: "hi"}, creds, true, func(ev responses.Event) error {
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
	if deltas.String() != "hello" || !sawCompleted || resp == nil || resp.Output[0].Content[0].Text != "hello" {
		t.Fatalf("deltas=%q completed=%v resp=%+v", deltas.String(), sawCompleted, resp)
	}
}
