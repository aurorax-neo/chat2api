package service

import (
	"bytes"
	"chat2api/app/types/chat"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func gzipTestResponse(status int, body string) *http.Response {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write([]byte(body))
	_ = zw.Close()
	hdr := http.Header{}
	hdr.Set("Content-Encoding", "gzip")
	return &http.Response{
		StatusCode: status,
		Header:     hdr,
		Body:       io.NopCloser(&buf),
	}
}

func TestGzipUpstreamDecompressedForStreamRecoveryAndImages(t *testing.T) {
	firstSSE := `data: {"message":null,"conversation_id":"conv-old","error":"你提交的消息过长，请编辑后重新发送。","error_code":"message_length_exceeds_limit"}` + "\n\n"
	secondSSE := `data: {"v":{"message":{"id":"a1","author":{"role":"assistant"},"content":{"content_type":"text","parts":["压缩重试成功"]}}}}` + "\ndata: [DONE]\n\n"

	req := &chat.Request{
		Model:           "gpt-6",
		ConversationId:  "conv-old",
		ParentMessageId: "msg-old",
		Messages:        []chat.Message{testChatMessage("user", "hi")},
	}
	level := 0
	first := maybeDecompressGzipResponse(gzipTestResponse(200, firstSSE))
	send := func(r *chat.Request) (*http.Response, error) {
		return maybeDecompressGzipResponse(gzipTestResponse(200, secondSSE)), nil
	}
	out := wrapStreamTooLongRecovery(context.Background(), req, first, send, &level)
	raw, err := io.ReadAll(out.Body)
	if err != nil {
		t.Fatalf("read recovered gzipped stream: %v", err)
	}
	if !strings.Contains(string(raw), "压缩重试成功") {
		t.Fatalf("expected gzipped too-long error to recover, got %q", string(raw))
	}
}

func TestWrapStreamTooLongRecoveryBuffersPreContentThoughtsAndNoDoubleAdvance(t *testing.T) {
	firstSSE := strings.Join([]string{
		`data: {"v":{"message":{"id":"th1","author":{"role":"assistant"},"channel":"commentary","content":{"content_type":"thoughts","thoughts":[{"summary":"旧失败思考"}]}}}}`,
		`data: {"message":null,"conversation_id":"conv-old","error":"你提交的消息过长，请编辑后重新发送。","error_code":"message_length_exceeds_limit"}`,
		"",
	}, "\n") + "\n"
	secondSSE := `data: {"v":{"message":{"id":"a2","author":{"role":"assistant"},"content":{"content_type":"text","parts":["最终回复"]}}}}` + "\ndata: [DONE]\n\n"

	req := &chat.Request{
		Model:           "gpt-6",
		ConversationId:  "conv-old",
		ParentMessageId: "msg-old",
		Messages:        []chat.Message{testChatMessage("user", strings.Repeat("长文本测试内容", 3500))},
		FallbackMessages: []chat.Message{
			testChatMessage("user", strings.Repeat("历史第一轮消息", 3000)),
			testChatMessage("assistant", strings.Repeat("历史第一轮回复", 3000)),
			testChatMessage("user", strings.Repeat("长文本测试内容", 3500)),
		},
	}
	var seenLevels []int
	level := 0
	calls := 0
	send := func(r *chat.Request) (*http.Response, error) {
		calls++
		seenLevels = append(seenLevels, level)
		if calls == 1 {
			return &http.Response{
				StatusCode: http.StatusRequestEntityTooLarge,
				Header:     http.Header{},
				Body:       io.NopCloser(strings.NewReader(`{"detail":{"code":"message_length_exceeds_limit"}}`)),
			}, nil
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(secondSSE))}, nil
	}
	first := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(firstSSE))}
	out := wrapStreamTooLongRecovery(context.Background(), req, first, send, &level)
	raw, err := io.ReadAll(out.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(seenLevels) != 2 || seenLevels[1]-seenLevels[0] != 1 {
		t.Fatalf("expected sequential single-step compaction levels without double-advance, got %v", seenLevels)
	}
	if strings.Contains(string(raw), "旧失败思考") {
		t.Fatalf("pre-error thoughts frame leaked into spliced retry stream: %s", string(raw))
	}
	if !strings.Contains(string(raw), "最终回复") {
		t.Fatalf("missing final answer in recovered stream: %s", string(raw))
	}
}

func TestIsStreamTooLongErrorLine(t *testing.T) {
	line := `data: {"message":null,"conversation_id":"6b320f7f-c2d8-83ea-97bc-d20f880820c4","error":"你提交的消息过长，请编辑后重新发送。","error_code":"message_length_exceeds_limit"}`
	if !isStreamTooLongErrorLine(line) {
		t.Fatal("expected stream too-long error line detected")
	}
	if isStreamTooLongErrorLine(`data: {"type":"delta","v":"hello"}`) {
		t.Fatal("normal line should not match")
	}
	if !isStreamVisibleContentLine(`data: {"v":{"message":{"author":{"role":"assistant"},"content":{"content_type":"text","parts":["hi"]}}}}`) {
		t.Fatal("assistant text message should mark visible content")
	}
	if isStreamVisibleContentLine(`data: {"v":{"message":{"author":{"role":"assistant"},"content":{"content_type":"thoughts","thoughts":[]}}}}`) {
		t.Fatal("thoughts should not mark visible content")
	}
	if isStreamVisibleContentLine(`data: {"v":{"message":{"author":{"role":"user"}}}}`) {
		t.Fatal("user message should not mark visible assistant content")
	}
}

func TestWrapStreamTooLongRecoverySplicesRetry(t *testing.T) {
	firstSSE := strings.Join([]string{
		`event: delta_encoding`,
		`data: "v1"`,
		`event: delta`,
		`data: {"p":"","o":"add","v":{"message":{"id":"u1","author":{"role":"user"},"content":{"content_type":"text","parts":["你好"]}}}}`,
		`data: {"message":null,"conversation_id":"conv-old","error":"你提交的消息过长，请编辑后重新发送。","error_code":"message_length_exceeds_limit"}`,
		"",
	}, "\n") + "\n"
	secondSSE := strings.Join([]string{
		`event: delta`,
		`data: {"p":"","o":"add","v":{"message":{"id":"a1","author":{"role":"assistant"},"content":{"content_type":"text","parts":["你好，我是助手"]}}}}`,
		`data: {"type":"server_ste_metadata","metadata":{"model_slug":"gpt-6-mini"},"conversation_id":"conv-new"}`,
		`data: [DONE]`,
		"",
	}, "\n") + "\n"

	req := &chat.Request{
		Model:           "gpt-6",
		ConversationId:  "conv-old",
		ParentMessageId: "msg-old",
		Messages:        []chat.Message{testChatMessage("user", "你好")},
	}
	calls := 0
	send := func(r *chat.Request) (*http.Response, error) {
		calls++
		if r.ConversationId != "" {
			t.Fatalf("retry should use fresh conversation, got %q", r.ConversationId)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(secondSSE))}, nil
	}
	level := 0
	first := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(firstSSE))}
	out := wrapStreamTooLongRecovery(context.Background(), req, first, send, &level)
	if out == nil {
		t.Fatal("nil response")
	}
	data, err := io.ReadAll(out.Body)
	if err != nil {
		t.Fatalf("read recovered stream: %v", err)
	}
	text := string(data)
	if calls != 1 {
		t.Fatalf("expected 1 recovery resend, calls=%d", calls)
	}
	if strings.Contains(text, "你提交的消息过长") {
		t.Fatalf("too-long error leaked: %s", text)
	}
	if !strings.Contains(text, "你好，我是助手") || !strings.Contains(text, "conv-new") {
		t.Fatalf("recovered stream missing retry content: %s", text)
	}
	if req.ConversationId != "" {
		t.Fatalf("conversation should be reset to fresh, got %q", req.ConversationId)
	}
}

func TestWrapStreamTooLongRecoveryNormalPassThrough(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"v":{"message":{"id":"a1","author":{"role":"assistant"},"content":{"content_type":"text","parts":["ok"]}}}}`,
		`data: [DONE]`,
		"",
	}, "\n") + "\n"
	req := &chat.Request{Model: "gpt-6", ConversationId: "conv-keep", Messages: []chat.Message{testChatMessage("user", "hi")}}
	called := 0
	send := func(r *chat.Request) (*http.Response, error) {
		called++
		return nil, context.Canceled
	}
	level := 0
	resp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(sse))}
	out := wrapStreamTooLongRecovery(context.Background(), req, resp, send, &level)
	data, err := io.ReadAll(out.Body)
	if err != nil {
		t.Fatal(err)
	}
	if called != 0 {
		t.Fatalf("normal stream should not trigger resend, called=%d", called)
	}
	if string(data) != sse {
		t.Fatalf("stream altered: %q", string(data))
	}
	time.Sleep(10 * time.Millisecond)
}
