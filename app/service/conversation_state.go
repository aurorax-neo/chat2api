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
	tenantScope    string
	conversationID string
	lastMessageID  string
	accountID      int64
	callNames      map[string]string
	updatedAt      time.Time
}

// conversationStateStore 缓存会话与响应之间的上下文映射：
//   - conversationID → 最近一条 assistant message id（客户端只传 conversation_id 时自动补齐 parent_message_id）
//   - responseID     → conversationID + message id（支持 Responses API 的 previous_response_id 续聊）
//   - convOwners     → conversationID → tenantScope（阻止其他租户通过显式传入他人 conversation_id 劫持会话）
type conversationStateStore struct {
	mu         sync.Mutex
	byConv     map[string]conversationStateItem
	byResp     map[string]conversationStateItem
	convOwners map[string]string
	maxItems   int
	ttl        time.Duration
	lastSweep  time.Time
}

var convStates = &conversationStateStore{
	byConv:     make(map[string]conversationStateItem),
	byResp:     make(map[string]conversationStateItem),
	convOwners: make(map[string]string),
	maxItems:   conversationStateMaxItems,
	ttl:        conversationStateTTL,
}

func scopedStateKey(tenantScope, id string) string {
	tenantScope = strings.TrimSpace(tenantScope)
	if tenantScope == "" {
		return id
	}
	return tenantScope + "|" + id
}

// Note 记录会话最近一条 assistant message id。
func (s *conversationStateStore) Note(conversationID, lastMessageID string) {
	s.NoteWithAccountScoped("", conversationID, lastMessageID, 0)
}

// NoteScoped 按租户作用域记录会话最近一条 assistant message id。
func (s *conversationStateStore) NoteScoped(tenantScope, conversationID, lastMessageID string) {
	s.NoteWithAccountScoped(tenantScope, conversationID, lastMessageID, 0)
}

// NoteWithAccount 记录会话最近一条 assistant message id 及所属上游账号 ID。
func (s *conversationStateStore) NoteWithAccount(conversationID, lastMessageID string, accountID int64) {
	s.NoteWithAccountScoped("", conversationID, lastMessageID, accountID)
}

// NoteWithAccountScoped 按租户作用域记录会话最近一条 assistant message id 及所属上游账号 ID。
func (s *conversationStateStore) NoteWithAccountScoped(tenantScope, conversationID, lastMessageID string, accountID int64) {
	tenantScope = strings.TrimSpace(tenantScope)
	conversationID = strings.TrimSpace(conversationID)
	lastMessageID = strings.TrimSpace(lastMessageID)
	if s == nil || conversationID == "" || lastMessageID == "" {
		return
	}
	key := scopedStateKey(tenantScope, conversationID)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()
	if accountID <= 0 {
		if prev, ok := s.byConv[key]; ok {
			accountID = prev.accountID
		}
	}
	s.byConv[key] = conversationStateItem{
		tenantScope:    tenantScope,
		conversationID: conversationID,
		lastMessageID:  lastMessageID,
		accountID:      accountID,
		updatedAt:      time.Now(),
	}
	if tenantScope != "" {
		if s.convOwners == nil {
			s.convOwners = make(map[string]string)
		}
		if existingOwner, exists := s.convOwners[conversationID]; !exists || existingOwner == "" {
			s.convOwners[conversationID] = tenantScope
		}
	}
	s.trimLocked(s.byConv)
}

// IsOwnedByOtherTenant 检查 conversationID 是否已被其他非空租户创建登记。
func (s *conversationStateStore) IsOwnedByOtherTenant(tenantScope, conversationID string) bool {
	tenantScope = strings.TrimSpace(tenantScope)
	conversationID = strings.TrimSpace(conversationID)
	if s == nil || conversationID == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	owner, ok := s.convOwners[conversationID]
	if !ok || owner == "" {
		return false
	}
	return owner != tenantScope
}

// ConversationAccountID 返回会话绑定的上游 StoreAccountID。
func (s *conversationStateStore) ConversationAccountID(conversationID string) int64 {
	return s.ConversationAccountIDScoped("", conversationID)
}

// ConversationAccountIDScoped 按租户作用域返回会话绑定的上游 StoreAccountID。
func (s *conversationStateStore) ConversationAccountIDScoped(tenantScope, conversationID string) int64 {
	conversationID = strings.TrimSpace(conversationID)
	if s == nil || conversationID == "" {
		return 0
	}
	key := scopedStateKey(tenantScope, conversationID)
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.byConv[key]
	if !ok || time.Since(item.updatedAt) > s.ttl {
		return 0
	}
	return item.accountID
}

// LastMessageID 查询会话最近一条 assistant message id。
func (s *conversationStateStore) LastMessageID(conversationID string) string {
	return s.LastMessageIDScoped("", conversationID)
}

// LastMessageIDScoped 按租户作用域查询会话最近一条 assistant message id。
func (s *conversationStateStore) LastMessageIDScoped(tenantScope, conversationID string) string {
	conversationID = strings.TrimSpace(conversationID)
	if s == nil || conversationID == "" {
		return ""
	}
	key := scopedStateKey(tenantScope, conversationID)
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.byConv[key]
	if !ok {
		return ""
	}
	if time.Since(item.updatedAt) > s.ttl {
		delete(s.byConv, key)
		return ""
	}
	return item.lastMessageID
}

// NoteResponse 记录 responses API 的 response_id 与会话的映射。
func (s *conversationStateStore) NoteResponse(responseID, conversationID, lastMessageID string) {
	s.NoteResponseScoped("", responseID, conversationID, lastMessageID)
}

// NoteResponseScoped 按租户作用域记录 responses API 的 response_id 与会话的映射。
func (s *conversationStateStore) NoteResponseScoped(tenantScope, responseID, conversationID, lastMessageID string) {
	tenantScope = strings.TrimSpace(tenantScope)
	responseID = strings.TrimSpace(responseID)
	conversationID = strings.TrimSpace(conversationID)
	lastMessageID = strings.TrimSpace(lastMessageID)
	if s == nil || responseID == "" || conversationID == "" {
		return
	}
	key := scopedStateKey(tenantScope, responseID)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()
	s.byResp[key] = conversationStateItem{
		tenantScope:    tenantScope,
		conversationID: conversationID,
		lastMessageID:  lastMessageID,
		updatedAt:      time.Now(),
	}
	s.trimLocked(s.byResp)
}

// NoteResponseCallNames 记录 Responses API 一轮响应里 function_call 的 call_id → name 映射，
// 供客户端只回传 function_call_output（不带 function_call 项）时恢复工具名。
func (s *conversationStateStore) NoteResponseCallNames(responseID string, callNames map[string]string) {
	s.NoteResponseCallNamesScoped("", responseID, callNames)
}

// NoteResponseCallNamesScoped 按租户作用域记录 function_call 的 call_id → name 映射。
func (s *conversationStateStore) NoteResponseCallNamesScoped(tenantScope, responseID string, callNames map[string]string) {
	responseID = strings.TrimSpace(responseID)
	if s == nil || responseID == "" || len(callNames) == 0 {
		return
	}
	key := scopedStateKey(tenantScope, responseID)
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.byResp[key]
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
	s.byResp[key] = item
}

// LookupCallNames 返回 previous_response_id 对应响应登记的 call_id → tool name 映射。
func (s *conversationStateStore) LookupCallNames(responseID string) map[string]string {
	return s.LookupCallNamesScoped("", responseID)
}

// LookupCallNamesScoped 按租户作用域返回 previous_response_id 对应响应登记的 call_id → tool name 映射。
func (s *conversationStateStore) LookupCallNamesScoped(tenantScope, responseID string) map[string]string {
	responseID = strings.TrimSpace(responseID)
	if s == nil || responseID == "" {
		return nil
	}
	key := scopedStateKey(tenantScope, responseID)
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.byResp[key]
	if !ok || len(item.callNames) == 0 {
		return nil
	}
	if time.Since(item.updatedAt) > s.ttl {
		delete(s.byResp, key)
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
	return s.LookupResponseScoped("", responseID)
}

// LookupResponseScoped 按租户作用域通过 previous_response_id 查询对应的会话状态。
func (s *conversationStateStore) LookupResponseScoped(tenantScope, responseID string) (conversationID string, lastMessageID string) {
	responseID = strings.TrimSpace(responseID)
	if s == nil || responseID == "" {
		return "", ""
	}
	key := scopedStateKey(tenantScope, responseID)
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.byResp[key]
	if !ok {
		return "", ""
	}
	if time.Since(item.updatedAt) > s.ttl {
		delete(s.byResp, key)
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
	s.convOwners = make(map[string]string)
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
			if item.conversationID != "" && s.convOwners[item.conversationID] == item.tenantScope {
				delete(s.convOwners, item.conversationID)
			}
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
		item, ok := items[key]
		delete(items, key)
		if ok && item.conversationID != "" && s.convOwners[item.conversationID] == item.tenantScope {
			if _, stillLive := s.byConv[scopedStateKey(item.tenantScope, item.conversationID)]; !stillLive {
				delete(s.convOwners, item.conversationID)
			}
		}
	}
}
