package service

import (
	"chat2api/app/store"
	"chat2api/app/types/completions"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	conversationAffinityTTL        = 24 * time.Hour
	conversationAffinityMaxItems   = 2000
	conversationAffinityPruneEvery = int64(15 * 60)
)

// conversationAffinityRecord 记录“无 conversation_id 的标准 OpenAI 客户端”与上游会话及归属账号的绑定关系。
type conversationAffinityRecord struct {
	key            string
	conversationID string
	lastMessageID  string
	accountID      int64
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

var (
	convAffinity            = newConversationAffinityStore()
	lastAffinityPruneAtUnix atomic.Int64
)

func newConversationAffinityStore() *conversationAffinityStore {
	return &conversationAffinityStore{
		items: make(map[string]conversationAffinityRecord),
		max:   conversationAffinityMaxItems,
		ttl:   conversationAffinityTTL,
	}
}

// tenantAffinityScope 为会话亲和 scope 附加调用方租户与分组前缀，防止不同用户或不同 API Key 之间串会话。
func tenantAffinityScope(c *gin.Context, baseScope string) string {
	if c == nil || c.Request == nil {
		return baseScope
	}
	if k := store.APIKeyFromContext(c.Request.Context()); k != nil {
		return fmt.Sprintf("u:%d:k:%d:g:%d|%s", k.UserID, k.ID, k.GroupID, baseScope)
	}
	if auth := strings.TrimSpace(c.Request.Header.Get("Authorization")); auth != "" {
		return "tok:" + sha256String(auth)[:16] + "|" + baseScope
	}
	return "ip:" + sha256String(c.ClientIP())[:16] + "|" + baseScope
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

// autoConversationKey 用「租户隔离 scope + 首条真实 user 消息」作为会话亲和键。
// 当包含 "responses:pc:<prompt_cache_key>" 时直接以带租户前缀的 scope 为键。
func autoConversationKey(scope string, messages []completions.ApiMessage) string {
	if strings.Contains(scope, "responses:pc:") {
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

// Lookup 判断本次请求是否是同一租户同一会话的后续轮次。
func (s *conversationAffinityStore) Lookup(scope string, messages []completions.ApiMessage) (conversationAffinityRecord, int, bool) {
	if s == nil || len(messages) == 0 {
		return conversationAffinityRecord{}, 0, false
	}
	key := autoConversationKey(scope, messages)
	if key == "" {
		return conversationAffinityRecord{}, 0, false
	}
	s.mu.Lock()
	rec, ok := s.items[key]
	s.mu.Unlock()
	if !ok {
		if loaded, okLoad := loadPersistedConversationAffinity(key); okLoad {
			rec, ok = loaded, true
			s.mu.Lock()
			if _, exists := s.items[key]; !exists {
				s.items[key] = loaded
			}
			s.mu.Unlock()
		}
	}
	if !ok {
		return conversationAffinityRecord{}, 0, false
	}
	if time.Since(rec.updatedAt) > s.ttl {
		s.mu.Lock()
		delete(s.items, key)
		s.mu.Unlock()
		if st := store.Get(); st != nil {
			_ = st.DeleteConversationAffinity(key)
		}
		return conversationAffinityRecord{}, 0, false
	}
	if len(messages) <= rec.rawCount {
		return conversationAffinityRecord{}, 0, false
	}
	if messagesDigest(messages[:rec.rawCount]) != rec.rawDigest {
		return conversationAffinityRecord{}, 0, false
	}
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

// Save 在完成一轮对话后记录绑定关系（兼容无 accountID 调用）。
func (s *conversationAffinityStore) Save(scope string, rawMessages []completions.ApiMessage, conversationID, lastMessageID string) {
	s.SaveWithAccount(scope, rawMessages, conversationID, lastMessageID, 0)
}

// SaveWithAccount 在完成一轮对话后记录会话绑定关系及创建该会话的上游 StoreAccountID。
func (s *conversationAffinityStore) SaveWithAccount(scope string, rawMessages []completions.ApiMessage, conversationID, lastMessageID string, accountID int64) {
	conversationID = strings.TrimSpace(conversationID)
	lastMessageID = strings.TrimSpace(lastMessageID)
	if s == nil || len(rawMessages) == 0 || conversationID == "" || lastMessageID == "" {
		return
	}
	key := autoConversationKey(scope, rawMessages)
	if key == "" {
		return
	}
	now := time.Now()
	rec := conversationAffinityRecord{
		key:            key,
		conversationID: conversationID,
		lastMessageID:  lastMessageID,
		accountID:      accountID,
		rawCount:       len(rawMessages),
		rawDigest:      messagesDigest(rawMessages),
		updatedAt:      now,
	}
	s.mu.Lock()
	for k, item := range s.items {
		if now.Sub(item.updatedAt) > s.ttl {
			delete(s.items, k)
		}
	}
	s.items[key] = rec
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
	s.mu.Unlock()
	persistConversationAffinity(rec)
}

func loadPersistedConversationAffinity(key string) (conversationAffinityRecord, bool) {
	st := store.Get()
	if st == nil || key == "" {
		return conversationAffinityRecord{}, false
	}
	rec, ok := st.GetConversationAffinity(key)
	if !ok || strings.TrimSpace(rec.ConversationID) == "" || strings.TrimSpace(rec.LastMessageID) == "" || rec.RawCount <= 0 {
		return conversationAffinityRecord{}, false
	}
	return conversationAffinityRecord{
		key:            key,
		conversationID: rec.ConversationID,
		lastMessageID:  rec.LastMessageID,
		accountID:      rec.AccountID,
		rawCount:       rec.RawCount,
		rawDigest:      rec.RawDigest,
		updatedAt:      time.Unix(rec.UpdatedAt, 0),
	}, true
}

func persistConversationAffinity(rec conversationAffinityRecord) {
	st := store.Get()
	if st == nil || rec.key == "" {
		return
	}
	nowUnix := rec.updatedAt.Unix()
	_ = st.SaveConversationAffinity(store.ConversationAffinity{
		Key:            rec.key,
		ConversationID: rec.conversationID,
		LastMessageID:  rec.lastMessageID,
		AccountID:      rec.accountID,
		RawCount:       rec.rawCount,
		RawDigest:      rec.rawDigest,
		UpdatedAt:      nowUnix,
	})
	prev := lastAffinityPruneAtUnix.Load()
	if nowUnix-prev >= conversationAffinityPruneEvery && lastAffinityPruneAtUnix.CompareAndSwap(prev, nowUnix) {
		_ = st.PruneConversationAffinity(rec.updatedAt.Add(-conversationAffinityTTL).Unix())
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
