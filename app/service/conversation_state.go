package service

import (
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	conversationStateTTL      = 24 * time.Hour
	conversationStateMaxItems = 5000
)

type conversationStateItem struct {
	conversationID string
	lastMessageID  string
	callNames      map[string]string
	updatedAt      time.Time
}

// conversationStateStore 缓存会话与响应之间的上下文映射：
//   - conversationID → 最近一条 assistant message id（客户端只传 conversation_id 时自动补齐 parent_message_id）
//   - responseID     → conversationID + message id（支持 Responses API 的 previous_response_id 续聊）
type conversationStateStore struct {
	mu        sync.Mutex
	byConv    map[string]conversationStateItem
	byResp    map[string]conversationStateItem
	maxItems  int
	ttl       time.Duration
	lastSweep time.Time
}

var convStates = &conversationStateStore{
	byConv:   make(map[string]conversationStateItem),
	byResp:   make(map[string]conversationStateItem),
	maxItems: conversationStateMaxItems,
	ttl:      conversationStateTTL,
}

// Note 记录会话最近一条 assistant message id。
func (s *conversationStateStore) Note(conversationID, lastMessageID string) {
	conversationID = strings.TrimSpace(conversationID)
	lastMessageID = strings.TrimSpace(lastMessageID)
	if s == nil || conversationID == "" || lastMessageID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()
	s.byConv[conversationID] = conversationStateItem{
		conversationID: conversationID,
		lastMessageID:  lastMessageID,
		updatedAt:      time.Now(),
	}
	s.trimLocked(s.byConv)
}

// LastMessageID 查询会话最近一条 assistant message id。
func (s *conversationStateStore) LastMessageID(conversationID string) string {
	conversationID = strings.TrimSpace(conversationID)
	if s == nil || conversationID == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.byConv[conversationID]
	if !ok {
		return ""
	}
	if time.Since(item.updatedAt) > s.ttl {
		delete(s.byConv, conversationID)
		return ""
	}
	return item.lastMessageID
}

// NoteResponse 记录 responses API 的 response_id 与会话的映射。
func (s *conversationStateStore) NoteResponse(responseID, conversationID, lastMessageID string) {
	responseID = strings.TrimSpace(responseID)
	conversationID = strings.TrimSpace(conversationID)
	lastMessageID = strings.TrimSpace(lastMessageID)
	if s == nil || responseID == "" || conversationID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()
	s.byResp[responseID] = conversationStateItem{
		conversationID: conversationID,
		lastMessageID:  lastMessageID,
		updatedAt:      time.Now(),
	}
	s.trimLocked(s.byResp)
}

// NoteResponseCallNames 记录 Responses API 一轮响应里 function_call 的 call_id → name 映射，
// 供客户端只回传 function_call_output（不带 function_call 项）时恢复工具名。
func (s *conversationStateStore) NoteResponseCallNames(responseID string, callNames map[string]string) {
	responseID = strings.TrimSpace(responseID)
	if s == nil || responseID == "" || len(callNames) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.byResp[responseID]
	if !ok {
		return
	}
	names := make(map[string]string, len(callNames))
	for k, v := range callNames {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			names[k] = v
		}
	}
	item.callNames = names
	item.updatedAt = time.Now()
	s.byResp[responseID] = item
}

// LookupCallNames 返回 previous_response_id 对应响应登记的 call_id → tool name 映射。
func (s *conversationStateStore) LookupCallNames(responseID string) map[string]string {
	responseID = strings.TrimSpace(responseID)
	if s == nil || responseID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.byResp[responseID]
	if !ok || len(item.callNames) == 0 {
		return nil
	}
	if time.Since(item.updatedAt) > s.ttl {
		delete(s.byResp, responseID)
		return nil
	}
	out := make(map[string]string, len(item.callNames))
	for k, v := range item.callNames {
		out[k] = v
	}
	return out
}

// LookupResponse 通过 previous_response_id 查询对应的会话状态。
func (s *conversationStateStore) LookupResponse(responseID string) (conversationID string, lastMessageID string) {
	responseID = strings.TrimSpace(responseID)
	if s == nil || responseID == "" {
		return "", ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.byResp[responseID]
	if !ok {
		return "", ""
	}
	if time.Since(item.updatedAt) > s.ttl {
		delete(s.byResp, responseID)
		return "", ""
	}
	return item.conversationID, item.lastMessageID
}

// Reset 仅用于测试清理状态。
func (s *conversationStateStore) Reset() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byConv = make(map[string]conversationStateItem)
	s.byResp = make(map[string]conversationStateItem)
	s.lastSweep = time.Time{}
}

func (s *conversationStateStore) sweepLocked() {
	now := time.Now()
	if now.Sub(s.lastSweep) < time.Minute {
		return
	}
	s.lastSweep = now
	for key, item := range s.byConv {
		if now.Sub(item.updatedAt) > s.ttl {
			delete(s.byConv, key)
		}
	}
	for key, item := range s.byResp {
		if now.Sub(item.updatedAt) > s.ttl {
			delete(s.byResp, key)
		}
	}
}

func (s *conversationStateStore) trimLocked(items map[string]conversationStateItem) {
	if len(items) <= s.maxItems {
		return
	}
	keys := make([]string, 0, len(items))
	for key := range items {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		return items[keys[i]].updatedAt.Before(items[keys[j]].updatedAt)
	})
	for _, key := range keys[:len(items)-s.maxItems] {
		delete(items, key)
	}
}
