package service

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func sseResponse(events ...string) *http.Response {
	var b strings.Builder
	for _, ev := range events {
		b.WriteString("event: delta\n")
		b.WriteString("data: " + ev + "\n\n")
	}
	b.WriteString("data: [DONE]\n\n")
	return &http.Response{Body: io.NopCloser(strings.NewReader(b.String()))}
}

func TestHandleChatStreamSimpleChannel(t *testing.T) {
	resp := sseResponse(
		`{"v":{"message":{"id":"m1","author":{"role":"assistant"},"content":{"content_type":"text","parts":["你"]}}},"c":5}`,
		`{"o":"patch","v":[{"p":"/message/content/parts/0","o":"append","v":"好"}],"c":5}`,
		`{"v":[{"p":"/message/content/parts/0","o":"append","v":"世界"}],"c":5}`,
		`{"v":[{"p":"/message/status","o":"replace","v":"finished_successfully"},{"p":"/message/metadata","o":"append","v":{"finish_details":{"type":"stop"}}}],"c":5}`,
	)
	var deltas []string
	result, err := handleChatStream(resp, func(event chatStreamEvent) error {
		deltas = append(deltas, event.Delta)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Content != "你好世界" {
		t.Fatalf("content=%q", result.Content)
	}
	if strings.Join(deltas, "") != "你好世界" {
		t.Fatalf("deltas=%q", deltas)
	}
	if result.FinishReason != "stop" {
		t.Fatalf("finish=%q", result.FinishReason)
	}
}

func TestHandleChatStreamMergedAndFragmentChannels(t *testing.T) {
	resp := sseResponse(
		`{"v":{"message":{"id":"f1","author":{"role":"assistant"},"content":{"content_type":"text","parts":["我"]},"metadata":{"is_message_fragment":true}}},"c":15}`,
		`{"type":"message_marker","conversation_id":"conv-1","message_id":"m1","marker":"user_visible_token","event":"first"}`,
		`{"v":{"message":{"id":"m1","author":{"role":"assistant"},"content":{"content_type":"text","parts":["我"]},"metadata":{"is_merged_message":true}}},"c":16}`,
		`{"p":"/message/content/parts/0","o":"append","v":"很","c":15}`,
		`{"v":[{"p":"/message/content/parts/0","o":"append","v":"很"}],"c":16}`,
		`{"p":"/message/content/parts/0","o":"append","v":"好","c":15}`,
		`{"v":[{"p":"/message/content/parts/0","o":"append","v":"好"}],"c":16}`,
		`{"v":{"message":{"id":"f2","author":{"role":"assistant"},"content":{"content_type":"text","parts":["<"]},"metadata":{"is_message_fragment":true}}},"c":18}`,
		`{"v":[{"p":"/message/content/parts/0","o":"append","v":"<"}],"c":16}`,
		`{"v":[{"p":"/message/content/parts/0","o":"append","v":"Function"}],"c":18}`,
		`{"v":[{"p":"/message/content/parts/0","o":"append","v":"Function"}],"c":16}`,
		`{"p":"/message/content/parts/0","o":"append","v":"_chat2api_Start/>","c":18}`,
		`{"v":[{"p":"/message/content/parts/0","o":"append","v":"_chat2api_Start/>"}],"c":16}`,
		`{"type":"message_marker","conversation_id":"conv-1","message_id":"m1","marker":"last_token","event":"last"}`,
	)
	var deltas []string
	var lastText string
	result, err := handleChatStream(resp, func(event chatStreamEvent) error {
		if event.Delta != "" {
			deltas = append(deltas, event.Delta)
		}
		lastText = event.Text
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "我很好<Function_chat2api_Start/>"
	if result.Content != want {
		t.Fatalf("content=%q want=%q", result.Content, want)
	}
	if strings.Join(deltas, "") != want {
		t.Fatalf("deltas joined=%q want=%q", strings.Join(deltas, ""), want)
	}
	if lastText != want {
		t.Fatalf("last event text=%q", lastText)
	}
	if result.ConversationId != "conv-1" {
		t.Fatalf("conv=%q", result.ConversationId)
	}
	if result.MessageId != "m1" {
		t.Fatalf("message id=%q", result.MessageId)
	}
}

func TestHandleChatStreamInternalCodeMessageNotText(t *testing.T) {
	resp := sseResponse(
		`{"v":{"message":{"id":"code1","author":{"role":"assistant"},"recipient":"api_tool.call_tool","content":{"content_type":"code","text":"{\"path\":\"/files/search\"}"}},"c":9}`,
		`{"v":{"message":{"id":"m2","author":{"role":"assistant"},"content":{"content_type":"text","parts":["最终回答"]}}},"c":10}`,
	)
	result, err := handleChatStream(resp, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Content != "最终回答" {
		t.Fatalf("content=%q", result.Content)
	}
}
