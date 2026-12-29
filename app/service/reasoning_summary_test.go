package service

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestReasoningSummaryFromThoughts(t *testing.T) {
	message := map[string]interface{}{
		"id": "thought-1",
		"content": map[string]interface{}{
			"content_type": "thoughts",
			"thoughts": []interface{}{
				map[string]interface{}{"summary": "检查并改进现有网页文件", "content": ""},
				map[string]interface{}{"summary": "", "content": "比对渲染结果"},
			},
		},
	}
	got, ok := reasoningSummaryFromAssistantMessage(message)
	if !ok || got != "检查并改进现有网页文件\n比对渲染结果" {
		t.Fatalf("summary = %q ok=%v", got, ok)
	}
	// reasoning_recap（仅“思考了几秒”）不当作 reasoning 正文
	recap := map[string]interface{}{
		"content": map[string]interface{}{"content_type": "reasoning_recap", "content": "思考了几秒"},
	}
	if _, ok := reasoningSummaryFromAssistantMessage(recap); ok {
		t.Fatalf("reasoning_recap should not be treated as reasoning summary")
	}
	// 普通文本消息不走摘要通道
	text := map[string]interface{}{
		"content": map[string]interface{}{"content_type": "text", "parts": []interface{}{"hello"}},
	}
	if _, ok := reasoningSummaryFromAssistantMessage(text); ok {
		t.Fatalf("text message should not be treated as reasoning summary")
	}
}

func TestCaptureUpstreamModelMeta(t *testing.T) {
	res := &chatResult{}
	msg := map[string]interface{}{
		"metadata": map[string]interface{}{
			"model_slug":        "gpt-6-t-mini",
			"model_adjustments": []interface{}{"auto:smaller_model:reached_message_cap"},
		},
	}
	captureUpstreamModelMeta(res, msg)
	captureUpstreamModelMeta(res, msg)
	if res.UpstreamModel != "gpt-6-t-mini" {
		t.Fatalf("UpstreamModel = %q", res.UpstreamModel)
	}
	if len(res.ModelAdjustments) != 1 || res.ModelAdjustments[0] != "auto:smaller_model:reached_message_cap" {
		t.Fatalf("ModelAdjustments = %v", res.ModelAdjustments)
	}
}

func TestCombineReasoning(t *testing.T) {
	if got := combineReasoning("", "summary"); got != "summary" {
		t.Fatalf("got %q", got)
	}
	if got := combineReasoning("analysis", "summary"); got != "analysis\nsummary" {
		t.Fatalf("got %q", got)
	}
	if got := combineReasoning("analysis", ""); got != "analysis" {
		t.Fatalf("got %q", got)
	}
}

func TestHandleChatStreamEmitsThoughtsSummary(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"v":{"message":{"id":"m1","author":{"role":"assistant"},"content":{"content_type":"thoughts","thoughts":[{"summary":"检查并改进现有网页文件","content":""}]},"metadata":{"model_slug":"gpt-6-t-mini-mini","model_adjustments":["auto:smaller_model:reached_message_cap"]}}},"c":3}`,
		`data: {"type":"message_marker","message_id":"m2","marker":"final_channel_token"}`,
		`data: {"v":{"message":{"id":"m2","author":{"role":"assistant"},"content":{"content_type":"text","parts":["done"]}}},"c":4}`,
		`data: [DONE]`,
	}, "\n\n") + "\n\n"
	resp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(sse))}
	var reasoningDeltas []string
	var textDeltas []string
	res, err := handleChatStream(resp, func(ev chatStreamEvent) error {
		if ev.IsReasoning {
			reasoningDeltas = append(reasoningDeltas, ev.ReasoningDelta)
		} else if ev.Delta != "" {
			textDeltas = append(textDeltas, ev.Delta)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(reasoningDeltas) != 1 || reasoningDeltas[0] != "检查并改进现有网页文件" {
		t.Fatalf("reasoning deltas = %v", reasoningDeltas)
	}
	if strings.Join(textDeltas, "") != "done" || res.Content != "done" {
		t.Fatalf("text deltas=%v content=%q", textDeltas, res.Content)
	}
	if res.UpstreamModel != "gpt-6-t-mini-mini" || len(res.ModelAdjustments) != 1 {
		t.Fatalf("upstream model meta: %q %v", res.UpstreamModel, res.ModelAdjustments)
	}
}

func TestIsInternalToolMessage(t *testing.T) {
	if !isInternalToolMessage("tool", map[string]interface{}{}) {
		t.Fatal("role tool should be internal tool")
	}
	codeMsg := map[string]interface{}{"content": map[string]interface{}{"content_type": "code", "text": "ls"}}
	if !isInternalToolMessage("assistant", codeMsg) {
		t.Fatal("assistant code content should be internal tool")
	}
	textMsg := map[string]interface{}{"content": map[string]interface{}{"content_type": "text", "parts": []interface{}{"hi"}}}
	if isInternalToolMessage("assistant", textMsg) {
		t.Fatal("plain text should not be internal tool")
	}
	thoughtsMsg := map[string]interface{}{"content": map[string]interface{}{"content_type": "thoughts"}}
	if isInternalToolMessage("assistant", thoughtsMsg) {
		t.Fatal("thoughts should not be internal tool")
	}
}

func TestLooksLikePlaceholderReply(t *testing.T) {
	for _, s := range []string{"hello", "Hello!", " ok ", "pong", "收到", "你好。"} {
		if !looksLikePlaceholderReply(s) {
			t.Fatalf("%q should be treated as placeholder reply", s)
		}
	}
	for _, s := range []string{"hello, here is the HTML file: ...", "OK. I created the file.", "你好，我可以帮你创建动画。"} {
		if looksLikePlaceholderReply(s) {
			t.Fatalf("%q should NOT be treated as placeholder reply", s)
		}
	}
}

func TestExtractThoughtsPatchText(t *testing.T) {
	batch := map[string]interface{}{
		"v": []interface{}{
			map[string]interface{}{"p": "/message/content/thoughts", "o": "append", "v": map[string]interface{}{"summary": "检查项目结构", "content": ""}},
			map[string]interface{}{"p": "/message/content/parts/0", "o": "append", "v": "普通正文"},
		},
	}
	if got := extractThoughtsPatchText(batch); got != "检查项目结构" {
		t.Fatalf("batch thoughts = %q", got)
	}
	single := map[string]interface{}{"p": "/message/content/thoughts/0/summary", "o": "replace", "v": "整理文件操作"}
	if got := extractThoughtsPatchText(single); got != "整理文件操作" {
		t.Fatalf("single thoughts = %q", got)
	}
	plain := map[string]interface{}{"p": "/message/content/parts/0", "o": "append", "v": "正文"}
	if got := extractThoughtsPatchText(plain); got != "" {
		t.Fatalf("plain text patch should yield empty thoughts, got %q", got)
	}
}

func TestIsThinkingPreambleMessage(t *testing.T) {
	if !isThinkingPreambleMessage(map[string]interface{}{"channel": "commentary"}) {
		t.Fatal("commentary channel should be filtered from text")
	}
	if !isThinkingPreambleMessage(map[string]interface{}{"metadata": map[string]interface{}{"is_thinking_preamble_message": true}}) {
		t.Fatal("is_thinking_preamble_message should be filtered from text")
	}
	if isThinkingPreambleMessage(map[string]interface{}{"channel": "final"}) {
		t.Fatal("final channel must not be filtered")
	}
}
