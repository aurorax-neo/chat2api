package store

import (
	"chat2api/app/common"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// AuditLog 记录管理操作审计日志。
type AuditLog struct {
	ID     int64     `json:"id"`
	Time   time.Time `json:"time"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Target string    `json:"target,omitempty"`
	Detail string    `json:"detail,omitempty"`
}

// Store 是基于 SQLite 的管理存储。
type Store struct {
	mu            sync.Mutex
	path          string
	db            *sql.DB
	onSync        func()
	modRulesMu    sync.RWMutex
	modRulesCache []*ModerationRule
	modRulesValid bool
}

var (
	globalMu sync.RWMutex
	global   *Store
)

// Get 返回全局 Store（未初始化时返回 nil）。
func Get() *Store {
	globalMu.RLock()
	defer globalMu.RUnlock()
	return global
}

// SetPoolSyncHook 注册账号/代理变更后的回调。
func (s *Store) SetPoolSyncHook(fn func()) {
	s.mu.Lock()
	s.onSync = fn
	s.mu.Unlock()
}

func (s *Store) notifySync() {
	s.mu.Lock()
	fn := s.onSync
	s.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// Init 加载或创建管理 SQLite 数据库，并初始化默认管理员、默认分组与默认设置。
func Init(ctx context.Context) (*Store, error) {
	path := strings.TrimSpace(os.Getenv("CHAT2API_DATA_PATH"))
	if path == "" {
		wd, _ := os.Getwd()
		path = filepath.Join(wd, "conf", "management.db")
	}
	return InitAt(path)
}

func InitAt(path string) (*Store, error) {
	s := &Store{path: path}
	if err := s.openDB(); err != nil {
		return nil, err
	}
	if err := s.bootstrap(); err != nil {
		_ = s.Close()
		return nil, err
	}
	globalMu.Lock()
	global = s
	globalMu.Unlock()
	return s, nil
}

func (s *Store) Path() string { return s.path }

func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	globalMu.Lock()
	if global == s {
		global = nil
	}
	globalMu.Unlock()
	if s.db != nil {
		err := s.db.Close()
		s.db = nil
		return err
	}
	return nil
}

func (s *Store) bootstrap() error {
	now := time.Now().Unix()

	// 1) Seed default settings and JWT secret if absent.
	if err := s.ensureDefaultSettings(); err != nil {
		return err
	}

	// 2) Ensure at least one active admin user exists.
	var activeAdminCount int64
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE role = ? AND status = ?`, RoleAdmin, StatusActive).Scan(&activeAdminCount); err != nil {
		return err
	}
	if activeAdminCount == 0 {
		email := strings.ToLower(strings.TrimSpace(os.Getenv("CHAT2API_ADMIN_EMAIL")))
		if email == "" {
			email = "admin@chat2api.local"
		}
		if existing := s.FindUserByEmail(email); existing != nil {
			if _, err := s.db.Exec(`UPDATE users SET role = ?, status = ?, updated_at = ? WHERE id = ?`, RoleAdmin, StatusActive, now, existing.ID); err != nil {
				return fmt.Errorf("reactivate bootstrap admin: %w", err)
			}
		} else {
			password := strings.TrimSpace(os.Getenv("CHAT2API_ADMIN_PASSWORD"))
			generated := false
			if password == "" {
				password = RandomToken(8) // 16 hex chars
				generated = true
			}
			hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
			if err != nil {
				return err
			}
			username := emailPrefix(email)
			if username == "" {
				username = "admin"
			}
			if _, err := s.db.Exec(
				`INSERT INTO users(email, username, password_hash, role, status, balance, concurrency, allowed_groups, token_version, notes, created_at, updated_at)
				 VALUES(?, ?, ?, ?, ?, 0, 10, '[]', 1, 'bootstrap admin', ?, ?)`,
				email, username, string(hash), RoleAdmin, StatusActive, now, now,
			); err != nil {
				return fmt.Errorf("bootstrap admin user: %w", err)
			}
			if generated {
				credPath := s.bootstrapCredentialsPath()
				_ = os.WriteFile(credPath, []byte(fmt.Sprintf("email=%s\npassword=%s\n", email, password)), 0600)
				fmt.Printf("[chat2api] initialized admin user: email=%s (credentials saved to %s with mode 0600; change password after first login)\n", email, credPath)
			}
		}
	}

	// 3) Ensure default chatgpt group exists.
	var groupCount int64
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM groups`).Scan(&groupCount); err != nil {
		return err
	}
	if groupCount == 0 {
		if _, err := s.db.Exec(
			`INSERT INTO groups(name, description, platform, rate_multiplier, is_exclusive, subscription_type, model_allowlist, rpm_limit, status, sort_order, created_at, updated_at)
			 VALUES('default', 'Default ChatGPT Group', ?, 1.0, 0, ?, '[]', 0, ?, 0, ?, ?)`,
			PlatformChatGPT, SubTypeStandard, StatusActive, now, now,
		); err != nil {
			return fmt.Errorf("bootstrap default group: %w", err)
		}
	}

	// 4) Backfill legacy v1 api_keys (user_id=0 / group_id=0) and orphan accounts without account_groups bindings.
	// 仅回填与默认分组同平台（chatgpt）的历史孤儿账号，避免重启后将未分组外部插件账号误挂到 chatgpt 默认分组。
	var defaultGroupID, activeAdminID int64
	var defaultGroupPlatform string
	_ = s.db.QueryRow(`SELECT id, platform FROM groups ORDER BY sort_order ASC, id ASC LIMIT 1`).Scan(&defaultGroupID, &defaultGroupPlatform)
	_ = s.db.QueryRow(`SELECT id FROM users WHERE role = ? AND status = ? ORDER BY id ASC LIMIT 1`, RoleAdmin, StatusActive).Scan(&activeAdminID)
	if defaultGroupID > 0 {
		defaultGroupPlatform = normalizePlatform(defaultGroupPlatform)
		_, _ = s.db.Exec(`UPDATE api_keys SET group_id = ? WHERE group_id <= 0`, defaultGroupID)
		_, _ = s.db.Exec(
			`INSERT OR IGNORE INTO account_groups(account_id, group_id, priority, created_at)
			 SELECT a.id, ?, CASE WHEN a.priority > 0 THEN a.priority ELSE 50 END, ?
			 FROM accounts a
			 WHERE a.platform = ? AND NOT EXISTS (SELECT 1 FROM account_groups ag WHERE ag.account_id = a.id)`,
			defaultGroupID, now, defaultGroupPlatform,
		)
		_, _ = s.db.Exec(`UPDATE accounts SET group_id = ? WHERE group_id <= 0 AND platform = ?`, defaultGroupID, defaultGroupPlatform)
	}
	if activeAdminID > 0 {
		_, _ = s.db.Exec(`UPDATE api_keys SET user_id = ? WHERE user_id <= 0`, activeAdminID)
	}
	return nil
}

// ─── 通用工具 ────────────────────────────────────────────────────────────────

func (s *Store) bootstrapCredentialsPath() string {
	return filepath.Join(filepath.Dir(s.path), "admin.credentials.txt")
}

func (s *Store) removeBootstrapCredentialsFile() {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return
	}
	_ = os.Remove(s.bootstrapCredentialsPath())
}

func RandomToken(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func NewAPIKeyString() string {
	return "sk-" + RandomToken(24)
}

func ValidHex(s string) bool {
	_, err := hex.DecodeString(s)
	return err == nil
}

func normalizeStatus(status string, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case StatusActive:
		return StatusActive
	case StatusInactive:
		return StatusInactive
	case StatusDisabled, "banned":
		return StatusDisabled
	case StatusError:
		return StatusError
	default:
		return fallback
	}
}

func normalizePlatform(p string) string {
	p = strings.ToLower(strings.TrimSpace(p))
	if p == "" {
		return PlatformChatGPT
	}
	return p
}

func emailPrefix(email string) string {
	if idx := strings.IndexByte(email, '@'); idx > 0 {
		return strings.TrimSpace(email[:idx])
	}
	return strings.TrimSpace(email)
}

func normalizeModelAllowlist(items []string) []string {
	out := make([]string, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || seen[strings.ToLower(item)] {
			continue
		}
		seen[strings.ToLower(item)] = true
		out = append(out, item)
	}
	return out
}

func dedupeIDs(ids []int64) []int64 {
	out := make([]int64, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// jwtExpiry 从 JWT access_token 解析 exp（解析失败返回 0）。
func jwtExpiry(token string) int64 {
	parts := strings.Split(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(token), "Bearer ")), ".")
	if len(parts) < 2 {
		return 0
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return 0
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return 0
	}
	return claims.Exp
}

// ─── 统计 / 校验 / 兼容 helper ──────────────────────────────────────────────

type Stats struct {
	Users    int `json:"users"`
	Groups   int `json:"groups"`
	Accounts int `json:"accounts"`
	Proxies  int `json:"proxies"`
	APIKeys  int `json:"api_keys"`
}

func (s *Store) Stats() Stats {
	var st Stats
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&st.Users)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM groups`).Scan(&st.Groups)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM accounts`).Scan(&st.Accounts)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM proxies`).Scan(&st.Proxies)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM api_keys`).Scan(&st.APIKeys)
	return st
}

// ValidateAPIKey 校验 API key 基础可用性（状态、过期、Token 额度、USD 额度）。
func (s *Store) ValidateAPIKey(k *APIKey) (int, string) {
	if k == nil {
		return 401, "Invalid API key"
	}
	if k.Status != StatusActive {
		return 403, "API key is disabled"
	}
	if k.ExpiresAt != nil && time.Now().After(*k.ExpiresAt) {
		return 401, "API key has expired"
	}
	if k.QuotaTokens > 0 && k.UsedTokens >= k.QuotaTokens {
		return 429, "API key token quota exceeded"
	}
	if k.Quota > 0 && k.QuotaUsed >= k.Quota {
		return 429, "API key quota exceeded"
	}
	return 0, ""
}

// ─── 上下文注入（API Key） ──────────────────────────────────────────────────

type ctxKey string

const (
	apiKeyCtxKey             ctxKey = "chat2api.store.api_key"
	preferredAccountIDCtxKey ctxKey = "chat2api.store.preferred_account_id"
)

func WithAPIKey(ctx context.Context, k *APIKey) context.Context {
	return context.WithValue(ctx, apiKeyCtxKey, k)
}

func APIKeyFromContext(ctx context.Context) *APIKey {
	if ctx == nil {
		return nil
	}
	if k, ok := ctx.Value(apiKeyCtxKey).(*APIKey); ok {
		return k
	}
	return nil
}

func WithPreferredAccountID(ctx context.Context, accountID int64) context.Context {
	if ctx == nil || accountID <= 0 {
		return ctx
	}
	return context.WithValue(ctx, preferredAccountIDCtxKey, accountID)
}

func PreferredAccountIDFromContext(ctx context.Context) int64 {
	if ctx == nil {
		return 0
	}
	if id, ok := ctx.Value(preferredAccountIDCtxKey).(int64); ok {
		return id
	}
	return 0
}

func ProxyForAccount(s *Store, a *Account) string {
	if s == nil || a == nil || a.ProxyID == 0 {
		return ""
	}
	return s.ProxyURL(a.ProxyID)
}

func UniqueID() string { return common.RandomHexadecimalString() }
