package store

import (
	"database/sql"
	"errors"
)

// ConversationAffinity 持久化“客户端会话键 → 上游 ChatGPT conversation_id / last_message_id / account_id”绑定。
// 进程重启后仍能按租户隔离续用所属上游账号的会话，而不是把整段历史当新会话重发。
type ConversationAffinity struct {
	Key            string `json:"key"`
	ConversationID string `json:"conversation_id"`
	LastMessageID  string `json:"last_message_id"`
	AccountID      int64  `json:"account_id"`
	RawCount       int    `json:"raw_count"`
	RawDigest      string `json:"raw_digest"`
	UpdatedAt      int64  `json:"updated_at"`
}

// GetConversationAffinity 按 key 读取会话亲和记录。
func (s *Store) GetConversationAffinity(key string) (ConversationAffinity, bool) {
	if s == nil || s.db == nil || key == "" {
		return ConversationAffinity{}, false
	}
	row := s.db.QueryRow(`SELECT key, conversation_id, last_message_id, account_id, raw_count, raw_digest, updated_at FROM conversation_affinity WHERE key = ?`, key)
	var rec ConversationAffinity
	if err := row.Scan(&rec.Key, &rec.ConversationID, &rec.LastMessageID, &rec.AccountID, &rec.RawCount, &rec.RawDigest, &rec.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ConversationAffinity{}, false
		}
		return ConversationAffinity{}, false
	}
	return rec, true
}

// SaveConversationAffinity 写入/更新会话亲和记录。
func (s *Store) SaveConversationAffinity(rec ConversationAffinity) error {
	if s == nil || s.db == nil || rec.Key == "" {
		return nil
	}
	_, err := s.db.Exec(`INSERT INTO conversation_affinity(key, conversation_id, last_message_id, account_id, raw_count, raw_digest, updated_at)
VALUES(?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(key) DO UPDATE SET
  conversation_id = excluded.conversation_id,
  last_message_id = excluded.last_message_id,
  account_id = excluded.account_id,
  raw_count = excluded.raw_count,
  raw_digest = excluded.raw_digest,
  updated_at = excluded.updated_at`,
		rec.Key, rec.ConversationID, rec.LastMessageID, rec.AccountID, rec.RawCount, rec.RawDigest, rec.UpdatedAt)
	return err
}

// DeleteConversationAffinity 删除会话亲和记录。
func (s *Store) DeleteConversationAffinity(key string) error {
	if s == nil || s.db == nil || key == "" {
		return nil
	}
	_, err := s.db.Exec(`DELETE FROM conversation_affinity WHERE key = ?`, key)
	return err
}

// PruneConversationAffinity 删除超过 beforeUnix 的过期记录。
func (s *Store) PruneConversationAffinity(beforeUnix int64) error {
	if s == nil || s.db == nil {
		return nil
	}
	_, err := s.db.Exec(`DELETE FROM conversation_affinity WHERE updated_at < ?`, beforeUnix)
	return err
}
