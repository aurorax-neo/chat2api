package service

import (
	"chat2api/app/types/completions"
	"testing"
	"time"
)

func userMsg(text string) completions.ApiMessage {
	return completions.ApiMessage{Role: "user", Content: text}
}

func assistantMsg(text string) completions.ApiMessage {
	return completions.ApiMessage{Role: "assistant", Content: text}
}

func TestConversationAffinityLookupAndSave(t *testing.T) {
	store := newConversationAffinityStore()
	turn1 := []completions.ApiMessage{userMsg("我叫小码，请记住我的名字")}
	store.Save("chat", turn1, "conv-1", "msg-1")

	// 客户端第二轮回传完整历史：首条 user 相同 + 历史前缀一致 → 命中，tail 指向新 user 消息
	turn2 := []completions.ApiMessage{userMsg("我叫小码，请记住我的名字"), assistantMsg("收到"), userMsg("我叫什么名字？")}
	rec, tail, ok := store.Lookup("chat", turn2)
	if !ok {
		t.Fatal("expected affinity hit")
	}
	if rec.conversationID != "conv-1" || rec.lastMessageID != "msg-1" {
		t.Fatalf("rec=%+v", rec)
	}
	if tail != 2 || turn2[tail].Content != "我叫什么名字？" {
		t.Fatalf("tail=%d msg=%+v", tail, turn2[tail])
	}

	store.Save("chat", turn2, "conv-1", "msg-2")
	turn3 := append(append([]completions.ApiMessage{}, turn2...), assistantMsg("小码"), userMsg("还有呢？"))
	rec, tail, ok = store.Lookup("chat", turn3)
	if !ok || rec.lastMessageID != "msg-2" || tail != 4 {
		t.Fatalf("turn3 lookup ok=%v rec=%+v tail=%d", ok, rec, tail)
	}
}

func TestConversationAffinityRejectsEditedHistory(t *testing.T) {
	store := newConversationAffinityStore()
	store.Save("chat", []completions.ApiMessage{userMsg("原始问题")}, "conv-1", "msg-1")
	edited := []completions.ApiMessage{userMsg("被编辑过的问题"), assistantMsg("回答"), userMsg("继续")}
	if _, _, ok := store.Lookup("chat", edited); ok {
		t.Fatal("edited history should not match affinity")
	}
	// 请求没有新增消息（只是同一个 turn1 重发）也不应命中
	if _, _, ok := store.Lookup("chat", []completions.ApiMessage{userMsg("原始问题")}); ok {
		t.Fatal("same turn should not hit affinity")
	}
}

func TestConversationAffinitySkipsToolCallAssistant(t *testing.T) {
	store := newConversationAffinityStore()
	store.Save("chat", []completions.ApiMessage{userMsg("查天气")}, "conv-1", "msg-1")
	toolFollowup := []completions.ApiMessage{
		userMsg("查天气"),
		{
			Role:    "assistant",
			Content: nil,
			ToolCalls: []completions.ToolCall{{
				ID:       "call_1",
				Type:     "function",
				Function: completions.ToolCallFunction{Name: "get_weather", Arguments: `{"city":"杭州"}`},
			}},
		},
		{Role: "tool", ToolCallID: "call_1", Content: "杭州晴"},
	}
	rec, tail, ok := store.Lookup("chat", toolFollowup)
	if !ok || rec.conversationID != "conv-1" {
		t.Fatalf("tool followup not matched: ok=%v rec=%+v", ok, rec)
	}
	if tail != 1 {
		t.Fatalf("tool followup tail=%d, want 1 (assistant tool_calls message must stay in tail)", tail)
	}
}

func TestConversationAffinityTTL(t *testing.T) {
	store := newConversationAffinityStore()
	store.ttl = time.Second
	store.Save("chat", []completions.ApiMessage{userMsg("hi")}, "conv-1", "msg-1")
	store.items[autoConversationKey("chat", []completions.ApiMessage{userMsg("hi")})] = conversationAffinityRecord{
		key:            "k",
		conversationID: "conv-1",
		lastMessageID:  "msg-1",
		rawCount:       1,
		rawDigest:      messagesDigest([]completions.ApiMessage{userMsg("hi")}),
		updatedAt:      time.Now().Add(-2 * time.Second),
	}
	next := []completions.ApiMessage{userMsg("hi"), assistantMsg("hello"), userMsg("again")}
	if _, _, ok := store.Lookup("chat", next); ok {
		t.Fatal("expired record should not match")
	}
}

func TestAutoConversationKeyPromptCacheKeyScope(t *testing.T) {
	store := newConversationAffinityStore()
	// Codex 场景：首条 user 消息是合成的 <environment_context>，线程靠 prompt_cache_key 区分
	turn1 := []completions.ApiMessage{
		{Role: "developer", Content: "codex dev prompt"},
		userMsg("<environment_context>\n  <cwd>/tmp/work</cwd>\n</environment_context>"),
		userMsg("创建文件 hello.txt"),
	}
	scopeA := "responses:pc:thread-A"
	store.Save(scopeA, turn1, "conv-A", "msg-A1")

	turn2 := append(append([]completions.ApiMessage{}, turn1...),
		completions.ApiMessage{Role: "assistant", Content: "hello"}, userMsg("继续"))
	rec, tail, ok := store.Lookup(scopeA, turn2)
	if !ok || rec.conversationID != "conv-A" || tail != len(turn1)+1 {
		t.Fatalf("codex thread lookup failed: ok=%v rec=%+v tail=%d", ok, rec, tail)
	}
	// 另一个线程 scope 不串话
	if _, _, ok := store.Lookup("responses:pc:thread-B", turn2); ok {
		t.Fatal("different prompt_cache_key must not share conversation")
	}
}

func TestAutoConversationKeySkipsEnvironmentContext(t *testing.T) {
	key := autoConversationKey("responses", []completions.ApiMessage{
		userMsg("<environment_context>\n  <cwd>/tmp/a</cwd>\n</environment_context>"),
		userMsg("真正的第一条用户消息"),
	})
	key2 := autoConversationKey("responses", []completions.ApiMessage{
		userMsg("真正的第一条用户消息"),
	})
	if key != key2 {
		t.Fatal("synthetic environment_context should be skipped in affinity key")
	}
}
