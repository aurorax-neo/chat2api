package service

import (
	"chat2api/app/types/completions"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	conversationAffinityTTL      = 24 * time.Hour
	conversationAffinityMaxItems = 2000
)

// conversationAffinityRecord 记录“无 conversation_id 的标准 OpenAI 客户端”与上游会话的绑定关系。
// 客户端只回传完整 messages 历史时，靠首条用户消息 + 历史前缀指纹识别出这是同一会话的下一轮，
// 从而复用上游 conversation_id / last message_id，而不是每轮都新建一个 ChatGPT 会话。
type conversationAffinityRecord struct {
	key            string
	conversationID string
	lastMessageID  string
	rawCount       int
	rawDigest      string
	updatedAt      time.Time
}

type conversationAffinityStore struct {
	mu    sync.Mutex
	items map[string]conversationAffinityRecord
	max   int
	ttl   time.Duration
}

var convAffinity = newConversationAffinityStore()

func newConversationAffinityStore() *conversationAffinityStore {
	return &conversationAffinityStore{
		items: make(map[string]conversationAffinityRecord),
		max:   conversationAffinityMaxItems,
		ttl:   conversationAffinityTTL,
	}
}

func messageFingerprint(m completions.ApiMessage) string {
	content, _ := json.Marshal(m.Content)
	role := strings.TrimSpace(m.Role)
	extra := ""
	if len(m.ToolCalls) > 0 {
		calls, _ := json.Marshal(m.ToolCalls)
		extra = "|" + string(calls)
	}
	if strings.TrimSpace(m.ToolCallID) != "" {
		extra += "|" + strings.TrimSpace(m.ToolCallID)
	}
	return role + "|" + string(content) + extra
}

func messagesDigest(messages []completions.ApiMessage) string {
	h := sha256.New()
	for _, m := range messages {
		h.Write([]byte(messageFingerprint(m)))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func sha256String(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// autoConversationKey 用「接口类型 + 首条真实 user 消息」作为会话亲和键，避免两类接口串话。
// scope 形如 "responses:pc:<prompt_cache_key>"（Codex 等客户端自带线程级缓存键）时直接以 scope 为键，
// 避免 Codex 的 <environment_context> 这类合成消息在不同会话之间碰撞。
func autoConversationKey(scope string, messages []completions.ApiMessage) string {
	if strings.HasPrefix(scope, "responses:pc:") {
		return sha256String(scope)
	}
	for _, m := range messages {
		if strings.TrimSpace(m.Role) != "user" {
			continue
		}
		if looksLikeSyntheticUserMessage(m) {
			continue
		}
		return sha256String(scope + "|" + messageFingerprint(m))
	}
	for _, m := range messages {
		if strings.TrimSpace(m.Role) == "user" {
			return sha256String(scope + "|" + messageFingerprint(m))
		}
	}
	if len(messages) > 0 {
		return sha256String(scope + "|" + messageFingerprint(messages[0]))
	}
	return ""
}

// looksLikeSyntheticUserMessage 跳过 Codex/客户端注入的环境上下文类“伪 user 消息”。
func looksLikeSyntheticUserMessage(m completions.ApiMessage) bool {
	text := strings.TrimSpace(apiMessageText(m.Content))
	return strings.HasPrefix(text, "<environment_context>") ||
		strings.HasPrefix(text, "<skills_instructions>") ||
		strings.HasPrefix(text, "<user_instructions>")
}

func apiMessageText(content interface{}) string {
	switch v := content.(type) {
	case nil:
		return ""
	case string:
		return v
	case []interface{}:
		parts := make([]string, 0, len(v))
		for _, item := range v {
			parts = append(parts, apiMessageText(item))
		}
		return strings.Join(parts, "")
	case map[string]interface{}:
		if text, ok := v["text"].(string); ok {
			return text
		}
		if text, ok := v["content"].(string); ok {
			return text
		}
	}
	return ""
}

// Lookup 判断本次请求是否是同一会话的后续轮次。
// 命中时返回已有会话记录和本轮“新增消息”的起始下标（跳过客户端回传的上一条 assistant 回复）。
func (s *conversationAffinityStore) Lookup(scope string, messages []completions.ApiMessage) (conversationAffinityRecord, int, bool) {
	if s == nil || len(messages) == 0 {
		return conversationAffinityRecord{}, 0, false
	}
	key := autoConversationKey(scope, messages)
	if key == "" {
		return conversationAffinityRecord{}, 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.items[key]
	if !ok {
		return conversationAffinityRecord{}, 0, false
	}
	if time.Since(rec.updatedAt) > s.ttl {
		delete(s.items, key)
		return conversationAffinityRecord{}, 0, false
	}
	if len(messages) <= rec.rawCount {
		return conversationAffinityRecord{}, 0, false
	}
	if messagesDigest(messages[:rec.rawCount]) != rec.rawDigest {
		// 客户端修改/分叉了历史（编辑早期消息等），按新会话处理。
		return conversationAffinityRecord{}, 0, false
	}
	// 客户端下一轮通常会在历史后面带上上一条 assistant 回复，再跟新消息。
	// 仅当它是纯文本回复时才跳过（带 tool_calls 的 assistant 需要保留，供工具结果预处理）。
	tail := rec.rawCount
	if tail < len(messages) {
		next := messages[tail]
		if strings.TrimSpace(next.Role) == "assistant" && len(next.ToolCalls) == 0 && next.FunctionCall == nil {
			tail++
		}
	}
	for tail < len(messages) && strings.TrimSpace(messages[tail].Role) == "system" {
		tail++
	}
	if tail >= len(messages) {
		return conversationAffinityRecord{}, 0, false
	}
	return rec, tail, true
}

// Save 在完成一轮对话后记录绑定关系：rawMessages 是客户端本轮发送的完整消息列表。
func (s *conversationAffinityStore) Save(scope string, rawMessages []completions.ApiMessage, conversationID, lastMessageID string) {
	conversationID = strings.TrimSpace(conversationID)
	lastMessageID = strings.TrimSpace(lastMessageID)
	if s == nil || len(rawMessages) == 0 || conversationID == "" || lastMessageID == "" {
		return
	}
	key := autoConversationKey(scope, rawMessages)
	if key == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, item := range s.items {
		if now.Sub(item.updatedAt) > s.ttl {
			delete(s.items, k)
		}
	}
	s.items[key] = conversationAffinityRecord{
		key:            key,
		conversationID: conversationID,
		lastMessageID:  lastMessageID,
		rawCount:       len(rawMessages),
		rawDigest:      messagesDigest(rawMessages),
		updatedAt:      now,
	}
	if len(s.items) > s.max {
		keys := make([]string, 0, len(s.items))
		for k := range s.items {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			return s.items[keys[i]].updatedAt.Before(s.items[keys[j]].updatedAt)
		})
		for _, k := range keys[:len(keys)-s.max] {
			delete(s.items, k)
		}
	}
}

// Reset 仅用于测试清理状态。
func (s *conversationAffinityStore) Reset() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = make(map[string]conversationAffinityRecord)
}
