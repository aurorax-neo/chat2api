package service

import (
	"chat2api/app/types/chat"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func testChatMessage(role, text string) chat.Message {
	return chat.Message{
		Id:      "m-" + role,
		Author:  chat.Author{Role: role},
		Content: chat.Content{ContentType: "text", Parts: []interface{}{text}},
	}
}

func TestIsUpstreamPayloadTooLarge(t *testing.T) {
	body := []byte(`{"detail":{"code":413,"msg":{"code":"message_length_exceeds_limit","message":"你提交的消息过长，请修改后重新提交。"},"error":null}}`)
	if !isUpstreamPayloadTooLargeBody(body) {
		t.Fatal("expected 413 message_length_exceeds_limit body detected")
	}
	if isUpstreamPayloadTooLargeBody([]byte(`{"detail":"other error"}`)) {
		t.Fatal("unrelated body should not match")
	}
	errText := `prepare conversation(sent) failed: status=413 body={"detail":{"code":413,"msg":{"code":"message_length_exceeds_limit","message":"你提交的消息过长"}}}`
	if !isUpstreamPayloadTooLargeText(errText) {
		t.Fatal("expected prepare error text detected")
	}
	if isUpstreamPayloadTooLargeText("prepare conversation(sent) failed: status=500 body=boom") {
		t.Fatal("unrelated error should not match")
	}
}

func TestCompactChatMessagesTruncatesOversized(t *testing.T) {
	huge := strings.Repeat("长文本内容，", 20000) // 约 12 万 token 量级的中文
	msgs := []chat.Message{
		testChatMessage("system", "你是助手"),
		testChatMessage("user", "历史问题"),
		testChatMessage("assistant", "历史回答"),
		testChatMessage("user", huge),
	}
	out, changed := compactChatMessages(msgs, 2000, 8000)
	if !changed {
		t.Fatal("expected compaction change")
	}
	last := out[len(out)-1]
	text := chatMessageText(last)
	if fastTextTokens(text) > 2200 {
		t.Fatalf("truncated last message still too large: %d tokens", fastTextTokens(text))
	}
	if !strings.Contains(text, "内容过长已自动截断") {
		t.Fatalf("missing truncation marker: %s", text[:minInt(200, len(text))])
	}
	if !strings.HasPrefix(text, "长文本内容") {
		t.Fatal("truncated text should keep head")
	}
	if !strings.HasSuffix(text, "长文本内容，") {
		t.Fatal("truncated text should keep tail")
	}
}

func TestCompactChatMessagesDropsOldTurns(t *testing.T) {
	msgs := []chat.Message{testChatMessage("system", "system prompt")}
	for i := 0; i < 40; i++ {
		msgs = append(msgs,
			testChatMessage("user", fmt.Sprintf("问题 %d: %s", i, strings.Repeat("问", 400))),
			testChatMessage("assistant", fmt.Sprintf("回答 %d: %s", i, strings.Repeat("答", 400))),
		)
	}
	msgs = append(msgs, testChatMessage("user", "最新问题：请继续"))
	out, changed := compactChatMessages(msgs, 12000, 4000)
	if !changed {
		t.Fatal("expected truncation")
	}
	total := 0
	for _, m := range out {
		total += chatMessageTokenSize(m)
	}
	if total > 4500 {
		t.Fatalf("compacted total tokens = %d, want <= ~4000", total)
	}
	if out[0].Author.Role != "system" || !strings.Contains(chatMessageText(out[0]), "system prompt") {
		t.Fatalf("system prompt should be preserved, got %+v", out[0])
	}
	last := out[len(out)-1]
	if !strings.Contains(chatMessageText(last), "最新问题：请继续") {
		t.Fatalf("newest user turn should be preserved, got %q", chatMessageText(last)[:minInt(60, len(chatMessageText(last)))])
	}
	// 压缩后应提示省略了早期消息
	foundNote := false
	for _, m := range out {
		if strings.Contains(chatMessageText(m), "已自动压缩上下文") {
			foundNote = true
			break
		}
	}
	if !foundNote {
		t.Fatal("expected omission note in compacted messages")
	}
}

func TestApplyChat413CompactionFreshConversationWithFallback(t *testing.T) {
	req := &chat.Request{
		ConversationId:  "conv-old",
		ParentMessageId: "msg-old",
		Model:           "gpt-6-t-mini",
		Messages:        []chat.Message{testChatMessage("user", strings.Repeat("新消息", 40000))},
		FallbackMessages: []chat.Message{
			testChatMessage("system", "tool prompt"),
			testChatMessage("user", "第一轮问题"),
			testChatMessage("assistant", "第一轮回答"),
			testChatMessage("user", "第二轮问题"),
			testChatMessage("assistant", "第二轮回答"),
			testChatMessage("user", "最新问题"),
		},
	}
	// level 0：仅压缩消息，保留上游会话
	if !applyChat413Compaction(req, 0) {
		t.Fatal("level 0 should change oversized messages")
	}
	if req.ConversationId != "conv-old" {
		t.Fatalf("level 0 must keep conversation, got %q", req.ConversationId)
	}
	// level 2：重建新会话，使用 FallbackMessages 压缩后的完整历史
	if !applyChat413Compaction(req, 2) {
		t.Fatal("level 2 should rebuild conversation")
	}
	if req.ConversationId != "" || req.ParentMessageId != "client-created-root" {
		t.Fatalf("level 2 should reset conversation: conv=%q parent=%q", req.ConversationId, req.ParentMessageId)
	}
	if len(req.Messages) == 0 || !strings.Contains(chatMessageText(req.Messages[len(req.Messages)-1]), "最新问题") {
		t.Fatalf("level 2 should use fallback history ending with latest question: %+v", req.Messages)
	}
	// 不能再保留旧的 system prompt 之外的私有物；确保总量受控
	total := 0
	for _, m := range req.Messages {
		total += chatMessageTokenSize(m)
	}
	if total > 25000 {
		t.Fatalf("level 2 compacted total too large: %d", total)
	}
}

func TestAdvanceChat413CompactionSkipsNoOpLevels(t *testing.T) {
	req := &chat.Request{
		ConversationId:  "conv-1",
		ParentMessageId: "msg-1",
		Messages:        []chat.Message{testChatMessage("user", "短消息")},
		FallbackMessages: []chat.Message{
			testChatMessage("user", "旧问题"),
			testChatMessage("assistant", "旧回答"),
			testChatMessage("user", "最新问题"),
		},
	}
	level := 0
	// level 0/1 短消息不触发变化（同会话压缩无变化），应自动跳到 level 2 触发重建新会话
	if !advanceChat413Compaction(req, &level) {
		t.Fatal("expected advance to find a changing level")
	}
	if level != 3 {
		t.Fatalf("expected level advanced past 2, got %d", level)
	}
	if req.ConversationId != "" {
		t.Fatalf("expected fresh conversation after fallback, got %q", req.ConversationId)
	}
	if !strings.Contains(chatMessageText(req.Messages[len(req.Messages)-1]), "最新问题") {
		t.Fatalf("fallback latest question missing: %+v", req.Messages)
	}
}

func TestSendChatRequestRecoveringFrom413(t *testing.T) {
	ginCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ginCtx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	body413 := `{"detail":{"code":413,"msg":{"code":"message_length_exceeds_limit","message":"你提交的消息过长，请修改后重新提交。"},"error":null}}`
	calls := 0
	var sentTokens []int
	req := &chat.Request{
		ConversationId:  "conv-existing",
		ParentMessageId: "msg-parent",
		Model:           "gpt-6-t-mini",
		Messages: []chat.Message{
			testChatMessage("user", "第一轮问题"),
			testChatMessage("assistant", "第一轮回答"),
			testChatMessage("user", strings.Repeat("超长内容", 30000)),
		},
	}
	resp, err := sendChatRequestRecoveringTooLargeWith(ginCtx, req, func(r *chat.Request) (*http.Response, error) {
		calls++
		total := 0
		for _, m := range r.Messages {
			total += fastTextTokens(chatMessageText(m))
		}
		sentTokens = append(sentTokens, total)
		if calls == 1 || calls == 2 {
			return &http.Response{StatusCode: http.StatusRequestEntityTooLarge, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body413))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("data: [DONE]\n\n"))}, nil
	})
	if err != nil {
		t.Fatalf("recovery failed: %v", err)
	}
	if resp == nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected recovered 200, got resp=%v", resp)
	}
	if calls != 3 {
		t.Fatalf("expected 3 attempts, got %d", calls)
	}
	// 每次重试的上下文都应严格变小
	if !(sentTokens[0] > sentTokens[1] && sentTokens[1] > sentTokens[2]) {
		t.Fatalf("expected shrinking context across attempts: %v", sentTokens)
	}
	if sentTokens[2] > 18000 {
		t.Fatalf("final compacted context too large: %d tokens", sentTokens[2])
	}
	// 第二次仍 413 后已压缩到很小仍不通过，切换到新会话重试（清空旧 conversation_id）
	if req.ConversationId != "" || req.ParentMessageId != "client-created-root" {
		t.Fatalf("expected fresh conversation after repeated 413, got conv=%q parent=%q", req.ConversationId, req.ParentMessageId)
	}
}

func TestSendChatRequest413StopsWhenUnrecoverable(t *testing.T) {
	ginCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ginCtx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	body413 := `{"detail":{"code":413,"msg":{"code":"message_length_exceeds_limit","message":"你提交的消息过长，请修改后重新提交。"},"error":null}}`
	calls := 0
	req := &chat.Request{Messages: []chat.Message{testChatMessage("user", "hi")}}
	resp, err := sendChatRequestRecoveringTooLargeWith(ginCtx, req, func(r *chat.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusRequestEntityTooLarge, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body413))}, nil
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if resp == nil || resp.StatusCode != http.StatusRequestEntityTooLarge || calls != 1 {
		t.Fatalf("expected original 413 passthrough without pointless retries: calls=%d resp=%v", calls, resp)
	}
	// body 必须可再次读取（交给上层按原错误返回）
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "message_length_exceeds_limit") {
		t.Fatalf("body not restored: %s", string(b))
	}
}

func TestEffectiveBudgetRespectsModelContextWindow(t *testing.T) {
	req := &chat.Request{Model: "gpt-6"} // 34834 context
	maxMsg, total := effectiveChat413Budget(req, chat413Budgets[0])
	if total >= 34834 || total <= 0 {
		t.Fatalf("gpt-6 total budget = %d, want < 34834", total)
	}
	if total < 20000 {
		t.Fatalf("gpt-6 total budget too small: %d", total)
	}
	if maxMsg <= 0 || maxMsg > total {
		t.Fatalf("maxMessage=%d total=%d", maxMsg, total)
	}
	// thinking mini 有 262144 上下文，预算保持原值
	reqMini := &chat.Request{Model: "gpt-6-t-mini"}
	_, totalMini := effectiveChat413Budget(reqMini, chat413Budgets[0])
	if totalMini != chat413Budgets[0].totalTokens {
		t.Fatalf("gpt-6-t-mini total budget = %d, want %d", totalMini, chat413Budgets[0].totalTokens)
	}
}

func TestProactiveContextCompaction(t *testing.T) {
	huge := strings.Repeat("长文本内容", 6000) // ~48k tokens
	req := &chat.Request{
		Model:    "gpt-6",
		Messages: []chat.Message{testChatMessage("system", "system prompt"), testChatMessage("user", "历史"), testChatMessage("user", huge)},
	}
	if !proactiveContextCompaction(req) {
		t.Fatal("expected proactive compaction to trim gpt-6 oversized context")
	}
	total := outboundMessagesTokens(req.Messages)
	if total > 34834*compactionContextPercent/100 {
		t.Fatalf("proactively compacted total = %d, want <= %d", total, 34834*compactionContextPercent/100)
	}
	// 小请求不应被改动
	small := &chat.Request{Model: "gpt-6", Messages: []chat.Message{testChatMessage("user", "hi")}}
	if proactiveContextCompaction(small) {
		t.Fatal("small request should not be compacted")
	}
}

func TestSendChatRequestRecoversFrom403UnusualActivity(t *testing.T) {
	ginCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ginCtx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	body403 := `{"detail":"Unusual activity has been detected from your device. Try again later. (752a0fe5-5fd2-4874-bcf8-a18b35294aea)"}`
	calls := 0
	req := &chat.Request{
		Model:           "gpt-6",
		ConversationId:  "conv-old",
		ParentMessageId: "msg-old",
		Messages:        []chat.Message{testChatMessage("user", strings.Repeat("数据", 30000))},
		FallbackMessages: []chat.Message{
			testChatMessage("system", "tool prompt"),
			testChatMessage("user", "第一轮问题"),
			testChatMessage("assistant", "第一轮回答"),
			testChatMessage("user", "最新问题"),
		},
	}
	resp, err := sendChatRequestRecoveringTooLargeWith(ginCtx, req, func(r *chat.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return &http.Response{StatusCode: http.StatusForbidden, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body403))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("data: [DONE]\n\n"))}, nil
	})
	if err != nil {
		t.Fatalf("recovery failed: %v", err)
	}
	if resp == nil || resp.StatusCode != http.StatusOK || calls != 2 {
		t.Fatalf("expected recovered 200 after fresh retry, calls=%d resp=%v", calls, resp)
	}
	if req.ConversationId != "" || req.ParentMessageId != "client-created-root" {
		t.Fatalf("expected fresh conversation after 403, got conv=%q parent=%q", req.ConversationId, req.ParentMessageId)
	}
	if !strings.Contains(chatMessageText(req.Messages[len(req.Messages)-1]), "最新问题") {
		t.Fatalf("expected fallback history on fresh conversation, got %+v", req.Messages)
	}
}

func TestSendChat413SmallTailJumpsToFreshConversation(t *testing.T) {
	ginCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ginCtx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	body413 := `{"detail":{"code":413,"msg":{"code":"message_length_exceeds_limit","message":"你提交的消息过长，请修改后重新提交。"},"error":null}}`
	calls := 0
	var firstConv string
	req := &chat.Request{
		Model:           "gpt-6",
		ConversationId:  "conv-full",
		ParentMessageId: "msg-full",
		Messages:        []chat.Message{testChatMessage("user", "继续")}, // tail 很小，问题在旧会话本身已满
		FallbackMessages: []chat.Message{
			testChatMessage("system", "tool prompt"),
			testChatMessage("user", "历史问题一"),
			testChatMessage("assistant", "历史回答一"),
			testChatMessage("user", "最新问题"),
		},
	}
	resp, err := sendChatRequestRecoveringTooLargeWith(ginCtx, req, func(r *chat.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			firstConv = r.ConversationId
			return &http.Response{StatusCode: http.StatusRequestEntityTooLarge, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body413))}, nil
		}
		if r.ConversationId != "" {
			t.Fatalf("retry should use fresh conversation when old conversation is full, got %q", r.ConversationId)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("data: [DONE]\n\n"))}, nil
	})
	if err != nil {
		t.Fatalf("recovery failed: %v", err)
	}
	if resp == nil || resp.StatusCode != http.StatusOK || calls != 2 || firstConv != "conv-full" {
		t.Fatalf("unexpected recovery: calls=%d firstConv=%q resp=%v", calls, firstConv, resp)
	}
}
