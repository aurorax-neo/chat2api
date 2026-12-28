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
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	RoleAdmin = "admin"
	RoleUser  = "user"

	StatusActive   = "active"
	StatusDisabled = "disabled"

	PlatformChatGPT = "chatgpt"
)

// ─── 数据模型 ────────────────────────────────────────────────────────────────

type User struct {
	ID            int64     `json:"id"`
	Username      string    `json:"username"`
	Email         string    `json:"email,omitempty"`
	PasswordHash  string    `json:"password_hash,omitempty"`
	Role          string    `json:"role"`
	Status        string    `json:"status"`
	Notes         string    `json:"notes,omitempty"`
	BalanceTokens int64     `json:"balance_tokens"`
	UsedTokens    int64     `json:"used_tokens"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type Session struct {
	Token     string    `json:"token"`
	UserID    int64     `json:"user_id"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

type Proxy struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	URL         string     `json:"url"`
	Status      string     `json:"status"`
	LastCheckAt *time.Time `json:"last_check_at,omitempty"`
	LastOK      bool       `json:"last_ok"`
	LatencyMS   int64      `json:"latency_ms,omitempty"`
	LastError   string     `json:"last_error,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type Group struct {
	ID             int64     `json:"id"`
	Name           string    `json:"name"`
	Platform       string    `json:"platform"`
	Description    string    `json:"description,omitempty"`
	Status         string    `json:"status"`
	ModelAllowlist []string  `json:"model_allowlist,omitempty"`
	RPM            int       `json:"rpm,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// AllowsModel 判断分组是否允许使用指定模型。空 allowlist / "*" 表示不限。
func (g *Group) AllowsModel(model string) bool {
	if g == nil || len(g.ModelAllowlist) == 0 {
		return true
	}
	model = strings.TrimSpace(model)
	for _, item := range g.ModelAllowlist {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if item == "*" || strings.EqualFold(item, model) {
			return true
		}
	}
	return false
}

type Account struct {
	ID               int64             `json:"id"`
	Name             string            `json:"name"`
	Platform         string            `json:"platform"`
	GroupID          int64             `json:"group_id"`
	AccessToken      string            `json:"access_token"`
	RefreshToken     string            `json:"refresh_token,omitempty"`
	IDToken          string            `json:"id_token,omitempty"`
	AccountID        string            `json:"account_id,omitempty"`
	TeamUserID       string            `json:"team_user_id,omitempty"`
	PUID             string            `json:"puid,omitempty"`
	Email            string            `json:"email,omitempty"`
	Type             string            `json:"type,omitempty"`
	BaseURL          string            `json:"base_url,omitempty"`
	Extra            map[string]string `json:"extra,omitempty"`
	ProxyID          int64             `json:"proxy_id,omitempty"`
	Priority         int               `json:"priority"`
	Status           string            `json:"status"`
	ExpiresAt        int64             `json:"expires_at,omitempty"`
	RateLimitedUntil int64             `json:"rate_limited_until,omitempty"`
	LastUsedAt       *time.Time        `json:"last_used_at,omitempty"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

type APIKey struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Key         string     `json:"key"`
	UserID      int64      `json:"user_id"`
	GroupID     int64      `json:"group_id"`
	Status      string     `json:"status"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	QuotaTokens int64      `json:"quota_tokens"`
	UsedTokens  int64      `json:"used_tokens"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type Data struct {
	Version         int               `json:"version"`
	NextID          int64             `json:"next_id"`
	Users           []*User           `json:"users"`
	Sessions        []*Session        `json:"sessions"`
	Proxies         []*Proxy          `json:"proxies"`
	Groups          []*Group          `json:"groups"`
	Accounts        []*Account        `json:"accounts"`
	APIKeys         []*APIKey         `json:"api_keys"`
	Audits          []*AuditLog       `json:"audits,omitempty"`
	Plans           []*Plan           `json:"plans,omitempty"`
	Subscriptions   []*Subscription   `json:"subscriptions,omitempty"`
	Orders          []*Order          `json:"orders,omitempty"`
	RedeemCodes     []*RedeemCode     `json:"redeem_codes,omitempty"`
	Monitors        []*Monitor        `json:"monitors,omitempty"`
	ModerationRules []*ModerationRule `json:"moderation_rules,omitempty"`
	UsageLogs       []*UsageLog       `json:"usage_logs,omitempty"`
	Settings        map[string]string `json:"settings,omitempty"`
}

type AuditLog struct {
	ID     int64     `json:"id"`
	Time   time.Time `json:"time"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Target string    `json:"target,omitempty"`
	Detail string    `json:"detail,omitempty"`
}

// Store 是进程内的管理数据库（JSON 文件持久化 + 内存索引）。
type Store struct {
	mu     sync.Mutex
	path   string
	data   *Data
	onSync func()
	db     *sql.DB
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

// SetPoolSyncHook 允许上层（例如 token_pool 同步逻辑）注册账号变更后的回调。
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

// Init 加载或创建管理数据文件，并初始化默认管理员 / 默认分组。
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
	if err := s.load(); err != nil {
		return nil, err
	}
	// 兼容迁移：旧版 management.json 存在且 SQLite 为空时导入。
	legacyPath := strings.TrimSuffix(path, filepath.Ext(path)) + ".json"
	if len(s.data.Users) == 0 && len(s.data.Groups) == 0 {
		if raw, err := os.ReadFile(legacyPath); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
			var legacy Data
			if json.Unmarshal(raw, &legacy) == nil && (len(legacy.Users) > 0 || len(legacy.Groups) > 0) {
				s.data = &legacy
				if s.data.Settings == nil {
					s.data.Settings = map[string]string{}
				}
				s.data.NextID = 0
				for _, u := range s.data.Users {
					if u.ID > s.data.NextID {
						s.data.NextID = u.ID
					}
				}
				for _, g := range s.data.Groups {
					if g.ID > s.data.NextID {
						s.data.NextID = g.ID
					}
				}
				for _, a := range s.data.Accounts {
					if a.ID > s.data.NextID {
						s.data.NextID = a.ID
					}
				}
				for _, k := range s.data.APIKeys {
					if k.ID > s.data.NextID {
						s.data.NextID = k.ID
					}
				}
				for _, p := range s.data.Proxies {
					if p.ID > s.data.NextID {
						s.data.NextID = p.ID
					}
				}
				if err := s.saveAll(); err != nil {
					return nil, err
				}
			}
		}
	}
	if err := s.bootstrap(); err != nil {
		return nil, err
	}
	globalMu.Lock()
	global = s
	globalMu.Unlock()
	return s, nil
}

func (s *Store) Path() string { return s.path }

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		err := s.db.Close()
		s.db = nil
		return err
	}
	return nil
}

func (s *Store) load() error {
	if err := s.openDB(); err != nil {
		return err
	}
	return s.loadAll()
}

func (s *Store) saveLocked() error {
	return s.saveAll()
}

func (s *Store) nextIDLocked() int64 {
	s.data.NextID++
	return s.data.NextID
}

func (s *Store) bootstrap() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false

	adminExists := false
	for _, u := range s.data.Users {
		if u.Role == RoleAdmin {
			adminExists = true
			break
		}
	}
	if !adminExists {
		password := strings.TrimSpace(os.Getenv("CHAT2API_ADMIN_PASSWORD"))
		generated := false
		if password == "" {
			password = RandomToken(12)
			generated = true
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		now := time.Now()
		admin := &User{
			ID:           s.nextIDLocked(),
			Username:     "admin",
			Role:         RoleAdmin,
			Status:       StatusActive,
			PasswordHash: string(hash),
			Notes:        "bootstrap admin",
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		s.data.Users = append(s.data.Users, admin)
		changed = true
		if generated {
			// 写入同级凭据文件（0600），并在控制台提示。
			credPath := filepath.Join(filepath.Dir(s.path), "admin.credentials.txt")
			_ = os.WriteFile(credPath, []byte("username=admin\npassword="+password+"\n"), 0600)
			fmt.Printf("[chat2api] initialized admin user: username=admin password=%s (saved to %s)\n", password, credPath)
		}
	}

	if len(s.data.Groups) == 0 {
		now := time.Now()
		s.data.Groups = append(s.data.Groups, &Group{
			ID:        s.nextIDLocked(),
			Name:      "default",
			Platform:  PlatformChatGPT,
			Status:    StatusActive,
			CreatedAt: now,
			UpdatedAt: now,
		})
		changed = true
	}
	if changed {
		if err := s.saveLocked(); err != nil {
			return err
		}
	}
	return nil
}

// ─── 通用工具 ────────────────────────────────────────────────────────────────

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
	case StatusDisabled, "inactive", "banned":
		return StatusDisabled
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

// ─── 用户管理 ───────────────────────────────────────────────────────────────

func (s *Store) ListUsers() []*User {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*User, 0, len(s.data.Users))
	for _, u := range s.data.Users {
		cp := *u
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Store) GetUser(id int64) *User {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.data.Users {
		if u.ID == id {
			cp := *u
			return &cp
		}
	}
	return nil
}

func (s *Store) FindUserByUsername(username string) *User {
	username = strings.ToLower(strings.TrimSpace(username))
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.data.Users {
		if strings.ToLower(strings.TrimSpace(u.Username)) == username {
			cp := *u
			return &cp
		}
	}
	return nil
}

func (s *Store) CreateUser(username, email, password, role, status, notes string) (*User, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return nil, fmt.Errorf("username is required")
	}
	if strings.TrimSpace(password) == "" {
		return nil, fmt.Errorf("password is required")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	role = strings.ToLower(strings.TrimSpace(role))
	if role != RoleAdmin {
		role = RoleUser
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.data.Users {
		if strings.EqualFold(u.Username, username) {
			return nil, fmt.Errorf("username already exists")
		}
	}
	now := time.Now()
	u := &User{ID: s.nextIDLocked(), Username: username, Email: strings.TrimSpace(email), PasswordHash: string(hash), Role: role, Status: normalizeStatus(status, StatusActive), Notes: strings.TrimSpace(notes), CreatedAt: now, UpdatedAt: now}
	s.data.Users = append(s.data.Users, u)
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *u
	return &cp, nil
}

type UserUpdate struct {
	Email    *string `json:"email"`
	Password *string `json:"password"`
	Role     *string `json:"role"`
	Status   *string `json:"status"`
	Notes    *string `json:"notes"`
}

func (s *Store) UpdateUser(id int64, upd UserUpdate) (*User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var target *User
	for _, u := range s.data.Users {
		if u.ID == id {
			target = u
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("user %d not found", id)
	}
	if upd.Email != nil {
		target.Email = strings.TrimSpace(*upd.Email)
	}
	if upd.Password != nil && *upd.Password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(*upd.Password), bcrypt.DefaultCost)
		if err != nil {
			return nil, err
		}
		target.PasswordHash = string(hash)
	}
	if upd.Role != nil {
		role := strings.ToLower(strings.TrimSpace(*upd.Role))
		if role == RoleAdmin || role == RoleUser {
			target.Role = role
		}
	}
	if upd.Status != nil {
		target.Status = normalizeStatus(*upd.Status, target.Status)
	}
	if upd.Notes != nil {
		target.Notes = strings.TrimSpace(*upd.Notes)
	}
	target.UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *target
	return &cp, nil
}

func (s *Store) DeleteUser(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, u := range s.data.Users {
		if u.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("user %d not found", id)
	}
	s.data.Users = append(s.data.Users[:idx], s.data.Users[idx+1:]...)
	// 清理会话与该用户名下 API key
	sessions := s.data.Sessions[:0]
	for _, sess := range s.data.Sessions {
		if sess.UserID != id {
			sessions = append(sessions, sess)
		}
	}
	s.data.Sessions = sessions
	keys := s.data.APIKeys[:0]
	for _, k := range s.data.APIKeys {
		if k.UserID != id {
			keys = append(keys, k)
		}
	}
	s.data.APIKeys = keys
	return s.saveLocked()
}

func (s *Store) Authenticate(username, password string) (*User, error) {
	u := s.FindUserByUsername(username)
	if u == nil {
		return nil, fmt.Errorf("invalid username or password")
	}
	if u.Status != StatusActive {
		return nil, fmt.Errorf("user is disabled")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		return nil, fmt.Errorf("invalid username or password")
	}
	return u, nil
}

// ─── 会话 ───────────────────────────────────────────────────────────────────

func (s *Store) CreateSession(userID int64, ttl time.Duration) (*Session, error) {
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	sess := &Session{Token: "uc_" + RandomToken(24), UserID: userID, ExpiresAt: now.Add(ttl), CreatedAt: now}
	s.data.Sessions = append(s.data.Sessions, sess)
	// 清理过期会话
	kept := s.data.Sessions[:0]
	for _, item := range s.data.Sessions {
		if item.ExpiresAt.After(now) {
			kept = append(kept, item)
		}
	}
	s.data.Sessions = kept
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *sess
	return &cp, nil
}

func (s *Store) GetSession(token string) (*Session, *User) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sess := range s.data.Sessions {
		if sess.Token == token {
			if time.Now().After(sess.ExpiresAt) {
				return nil, nil
			}
			for _, u := range s.data.Users {
				if u.ID == sess.UserID && u.Status == StatusActive {
					cpSession := *sess
					cpUser := *u
					return &cpSession, &cpUser
				}
			}
			return nil, nil
		}
	}
	return nil, nil
}

func (s *Store) DeleteSession(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sessions := s.data.Sessions[:0]
	for _, sess := range s.data.Sessions {
		if sess.Token != token {
			sessions = append(sessions, sess)
		}
	}
	s.data.Sessions = sessions
	_ = s.saveLocked()
}

// ─── 代理管理 ───────────────────────────────────────────────────────────────

func (s *Store) ListProxies() []*Proxy {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Proxy, 0, len(s.data.Proxies))
	for _, p := range s.data.Proxies {
		cp := *p
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Store) GetProxy(id int64) *Proxy {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.data.Proxies {
		if p.ID == id {
			cp := *p
			return &cp
		}
	}
	return nil
}

func (s *Store) ProxyURL(id int64) string {
	p := s.GetProxy(id)
	if p == nil {
		return ""
	}
	return p.URL
}

func (s *Store) CreateProxy(name, rawURL string) (*Proxy, error) {
	name = strings.TrimSpace(name)
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, fmt.Errorf("proxy url is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if name == "" {
		name = rawURL
	}
	p := &Proxy{ID: s.nextIDLocked(), Name: name, URL: rawURL, Status: StatusActive, CreatedAt: now, UpdatedAt: now}
	s.data.Proxies = append(s.data.Proxies, p)
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *p
	return &cp, nil
}

type ProxyUpdate struct {
	Name   *string `json:"name"`
	URL    *string `json:"url"`
	Status *string `json:"status"`
}

func (s *Store) UpdateProxy(id int64, upd ProxyUpdate) (*Proxy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var target *Proxy
	for _, p := range s.data.Proxies {
		if p.ID == id {
			target = p
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("proxy %d not found", id)
	}
	if upd.Name != nil && strings.TrimSpace(*upd.Name) != "" {
		target.Name = strings.TrimSpace(*upd.Name)
	}
	if upd.URL != nil && strings.TrimSpace(*upd.URL) != "" {
		target.URL = strings.TrimSpace(*upd.URL)
	}
	if upd.Status != nil {
		target.Status = normalizeStatus(*upd.Status, target.Status)
	}
	target.UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *target
	go s.notifySync()
	return &cp, nil
}

func (s *Store) DeleteProxy(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, p := range s.data.Proxies {
		if p.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("proxy %d not found", id)
	}
	s.data.Proxies = append(s.data.Proxies[:idx], s.data.Proxies[idx+1:]...)
	for _, a := range s.data.Accounts {
		if a.ProxyID == id {
			a.ProxyID = 0
			a.UpdatedAt = time.Now()
		}
	}
	err := s.saveLocked()
	// 代理变更影响池配置
	go s.notifySync()
	return err
}

func (s *Store) RecordProxyTest(id int64, ok bool, latencyMS int64, errMsg string) *Proxy {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.data.Proxies {
		if p.ID == id {
			now := time.Now()
			p.LastCheckAt = &now
			p.LastOK = ok
			p.LatencyMS = latencyMS
			p.LastError = errMsg
			_ = s.saveLocked()
			cp := *p
			return &cp
		}
	}
	return nil
}

// ─── 账号分组 ───────────────────────────────────────────────────────────────

func (s *Store) ListGroups() []*Group {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Group, 0, len(s.data.Groups))
	for _, g := range s.data.Groups {
		cp := *g
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Store) GetGroup(id int64) *Group {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range s.data.Groups {
		if g.ID == id {
			cp := *g
			return &cp
		}
	}
	return nil
}

func (s *Store) CreateGroup(name, platform, description, status string, modelAllowlist []string, rpm int) (*Group, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("group name is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range s.data.Groups {
		if strings.EqualFold(g.Name, name) {
			return nil, fmt.Errorf("group name already exists")
		}
	}
	now := time.Now()
	g := &Group{ID: s.nextIDLocked(), Name: name, Platform: normalizePlatform(platform), Description: strings.TrimSpace(description), Status: normalizeStatus(status, StatusActive), ModelAllowlist: normalizeModelAllowlist(modelAllowlist), RPM: rpm, CreatedAt: now, UpdatedAt: now}
	s.data.Groups = append(s.data.Groups, g)
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *g
	return &cp, nil
}

type GroupUpdate struct {
	Name           *string   `json:"name"`
	Platform       *string   `json:"platform"`
	Description    *string   `json:"description"`
	Status         *string   `json:"status"`
	ModelAllowlist *[]string `json:"model_allowlist"`
	RPM            *int      `json:"rpm"`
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

func (s *Store) UpdateGroup(id int64, upd GroupUpdate) (*Group, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var target *Group
	for _, g := range s.data.Groups {
		if g.ID == id {
			target = g
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("group %d not found", id)
	}
	if upd.Name != nil && strings.TrimSpace(*upd.Name) != "" {
		target.Name = strings.TrimSpace(*upd.Name)
	}
	if upd.Platform != nil && strings.TrimSpace(*upd.Platform) != "" {
		target.Platform = normalizePlatform(*upd.Platform)
	}
	if upd.Description != nil {
		target.Description = strings.TrimSpace(*upd.Description)
	}
	if upd.Status != nil {
		target.Status = normalizeStatus(*upd.Status, target.Status)
	}
	if upd.ModelAllowlist != nil {
		target.ModelAllowlist = normalizeModelAllowlist(*upd.ModelAllowlist)
	}
	if upd.RPM != nil {
		rpm := *upd.RPM
		if rpm < 0 {
			rpm = 0
		}
		target.RPM = rpm
	}
	target.UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *target
	return &cp, nil
}

func (s *Store) DeleteGroup(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, g := range s.data.Groups {
		if g.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("group %d not found", id)
	}
	if len(s.data.Groups) <= 1 {
		return fmt.Errorf("at least one group is required")
	}
	s.data.Groups = append(s.data.Groups[:idx], s.data.Groups[idx+1:]...)
	// 解除账号与该分组的绑定（设为第一个分组）
	fallbackID := s.data.Groups[0].ID
	for _, a := range s.data.Accounts {
		if a.GroupID == id {
			a.GroupID = fallbackID
			a.UpdatedAt = time.Now()
		}
	}
	for _, k := range s.data.APIKeys {
		if k.GroupID == id {
			k.GroupID = fallbackID
			k.UpdatedAt = time.Now()
		}
	}
	err := s.saveLocked()
	go s.notifySync()
	return err
}

// ─── 上游账号管理 ───────────────────────────────────────────────────────────

func (s *Store) ListAccounts() []*Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Account, 0, len(s.data.Accounts))
	for _, a := range s.data.Accounts {
		cp := *a
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *Store) GetAccount(id int64) *Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.data.Accounts {
		if a.ID == id {
			cp := *a
			return &cp
		}
	}
	return nil
}

type AccountInput struct {
	Name         string            `json:"name"`
	Platform     string            `json:"platform"`
	GroupID      int64             `json:"group_id"`
	AccessToken  string            `json:"access_token"`
	RefreshToken string            `json:"refresh_token"`
	IDToken      string            `json:"id_token"`
	AccountID    string            `json:"account_id"`
	TeamUserID   string            `json:"team_user_id"`
	PUID         string            `json:"puid"`
	Email        string            `json:"email"`
	Type         string            `json:"type"`
	BaseURL      string            `json:"base_url"`
	Extra        map[string]string `json:"extra"`
	ProxyID      int64             `json:"proxy_id"`
	Priority     int               `json:"priority"`
	Status       string            `json:"status"`
	ExpiresAt    int64             `json:"expires_at"`
}

func (s *Store) CreateAccount(in AccountInput) (*Account, error) {
	access := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(in.AccessToken), "Bearer "))
	if access == "" {
		return nil, fmt.Errorf("access_token is required")
	}
	platform := normalizePlatform(in.Platform)
	s.mu.Lock()
	defer s.mu.Unlock()
	groupID := in.GroupID
	if groupID == 0 && len(s.data.Groups) > 0 {
		groupID = s.data.Groups[0].ID
	}
	if groupID != 0 && !s.groupExistsLocked(groupID) {
		return nil, fmt.Errorf("group %d not found", groupID)
	}
	if in.ProxyID != 0 && !s.proxyExistsLocked(in.ProxyID) {
		return nil, fmt.Errorf("proxy %d not found", in.ProxyID)
	}
	now := time.Now()
	expiresAt := in.ExpiresAt
	if expiresAt <= 0 {
		expiresAt = jwtExpiry(access)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = fmt.Sprintf("%s-%d", platform, len(s.data.Accounts)+1)
	}
	a := &Account{
		ID:           s.nextIDLocked(),
		Name:         name,
		Platform:     platform,
		GroupID:      groupID,
		AccessToken:  access,
		RefreshToken: strings.TrimSpace(in.RefreshToken),
		IDToken:      strings.TrimSpace(in.IDToken),
		AccountID:    strings.TrimSpace(in.AccountID),
		TeamUserID:   strings.TrimSpace(in.TeamUserID),
		PUID:         strings.TrimSpace(in.PUID),
		Email:        strings.TrimSpace(in.Email),
		Type:         strings.TrimSpace(in.Type),
		BaseURL:      strings.TrimSpace(in.BaseURL),
		Extra:        in.Extra,
		ProxyID:      in.ProxyID,
		Priority:     in.Priority,
		Status:       normalizeStatus(in.Status, StatusActive),
		ExpiresAt:    expiresAt,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	s.data.Accounts = append(s.data.Accounts, a)
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	go s.notifySync()
	cp := *a
	return &cp, nil
}

func (s *Store) groupExistsLocked(id int64) bool {
	for _, g := range s.data.Groups {
		if g.ID == id {
			return true
		}
	}
	return false
}

func (s *Store) proxyExistsLocked(id int64) bool {
	for _, p := range s.data.Proxies {
		if p.ID == id {
			return true
		}
	}
	return false
}

type AccountUpdate struct {
	Name         *string           `json:"name"`
	Platform     *string           `json:"platform"`
	GroupID      *int64            `json:"group_id"`
	AccessToken  *string           `json:"access_token"`
	RefreshToken *string           `json:"refresh_token"`
	IDToken      *string           `json:"id_token"`
	AccountID    *string           `json:"account_id"`
	TeamUserID   *string           `json:"team_user_id"`
	PUID         *string           `json:"puid"`
	Email        *string           `json:"email"`
	Type         *string           `json:"type"`
	BaseURL      *string           `json:"base_url"`
	Extra        map[string]string `json:"extra"`
	ProxyID      *int64            `json:"proxy_id"`
	Priority     *int              `json:"priority"`
	Status       *string           `json:"status"`
	ExpiresAt    *int64            `json:"expires_at"`
}

func (s *Store) UpdateAccount(id int64, upd AccountUpdate) (*Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var target *Account
	for _, a := range s.data.Accounts {
		if a.ID == id {
			target = a
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("account %d not found", id)
	}
	if upd.Name != nil && strings.TrimSpace(*upd.Name) != "" {
		target.Name = strings.TrimSpace(*upd.Name)
	}
	if upd.Platform != nil && strings.TrimSpace(*upd.Platform) != "" {
		target.Platform = normalizePlatform(*upd.Platform)
	}
	if upd.GroupID != nil {
		if *upd.GroupID != 0 && !s.groupExistsLocked(*upd.GroupID) {
			return nil, fmt.Errorf("group %d not found", *upd.GroupID)
		}
		target.GroupID = *upd.GroupID
	}
	if upd.ProxyID != nil {
		if *upd.ProxyID != 0 && !s.proxyExistsLocked(*upd.ProxyID) {
			return nil, fmt.Errorf("proxy %d not found", *upd.ProxyID)
		}
		target.ProxyID = *upd.ProxyID
	}
	if upd.AccessToken != nil && strings.TrimSpace(*upd.AccessToken) != "" {
		target.AccessToken = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(*upd.AccessToken), "Bearer "))
		if upd.ExpiresAt == nil {
			if exp := jwtExpiry(target.AccessToken); exp > 0 {
				target.ExpiresAt = exp
			}
		}
	}
	if upd.RefreshToken != nil {
		target.RefreshToken = strings.TrimSpace(*upd.RefreshToken)
	}
	if upd.IDToken != nil {
		target.IDToken = strings.TrimSpace(*upd.IDToken)
	}
	if upd.AccountID != nil {
		target.AccountID = strings.TrimSpace(*upd.AccountID)
	}
	if upd.TeamUserID != nil {
		target.TeamUserID = strings.TrimSpace(*upd.TeamUserID)
	}
	if upd.PUID != nil {
		target.PUID = strings.TrimSpace(*upd.PUID)
	}
	if upd.Email != nil {
		target.Email = strings.TrimSpace(*upd.Email)
	}
	if upd.Type != nil {
		target.Type = strings.TrimSpace(*upd.Type)
	}
	if upd.BaseURL != nil {
		target.BaseURL = strings.TrimSpace(*upd.BaseURL)
	}
	if upd.Extra != nil {
		target.Extra = upd.Extra
	}
	if upd.Priority != nil {
		target.Priority = *upd.Priority
	}
	if upd.Status != nil {
		target.Status = normalizeStatus(*upd.Status, target.Status)
		if target.Status == StatusActive {
			target.RateLimitedUntil = 0
		}
	}
	if upd.ExpiresAt != nil {
		target.ExpiresAt = *upd.ExpiresAt
	}
	target.UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	go s.notifySync()
	cp := *target
	return &cp, nil
}

func (s *Store) DeleteAccount(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, a := range s.data.Accounts {
		if a.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("account %d not found", id)
	}
	s.data.Accounts = append(s.data.Accounts[:idx], s.data.Accounts[idx+1:]...)
	err := s.saveLocked()
	go s.notifySync()
	return err
}

func (s *Store) UpdateAccountTokens(id int64, accessToken, refreshToken, idToken string, expiresAt int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.data.Accounts {
		if a.ID == id {
			if strings.TrimSpace(accessToken) != "" {
				a.AccessToken = strings.TrimPrefix(strings.TrimSpace(accessToken), "Bearer ")
			}
			if strings.TrimSpace(refreshToken) != "" {
				a.RefreshToken = strings.TrimSpace(refreshToken)
			}
			if strings.TrimSpace(idToken) != "" {
				a.IDToken = strings.TrimSpace(idToken)
			}
			if expiresAt > 0 {
				a.ExpiresAt = expiresAt
			}
			a.UpdatedAt = time.Now()
			return s.saveLocked()
		}
	}
	return fmt.Errorf("account %d not found", id)
}

func (s *Store) SetAccountRateLimit(id int64, until int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.data.Accounts {
		if a.ID == id {
			a.RateLimitedUntil = until
			a.UpdatedAt = time.Now()
			_ = s.saveLocked()
			return
		}
	}
}

// ─── API Key 管理 ───────────────────────────────────────────────────────────

func (s *Store) ListAPIKeys() []*APIKey {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*APIKey, 0, len(s.data.APIKeys))
	for _, k := range s.data.APIKeys {
		cp := *k
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Store) ListAPIKeysByUser(userID int64) []*APIKey {
	all := s.ListAPIKeys()
	out := make([]*APIKey, 0)
	for _, k := range all {
		if k.UserID == userID {
			out = append(out, k)
		}
	}
	return out
}

func (s *Store) GetAPIKey(id int64) *APIKey {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range s.data.APIKeys {
		if k.ID == id {
			cp := *k
			return &cp
		}
	}
	return nil
}

func (s *Store) FindAPIKey(key string) *APIKey {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range s.data.APIKeys {
		if k.Key == key {
			cp := *k
			return &cp
		}
	}
	return nil
}

type APIKeyInput struct {
	Name        string     `json:"name"`
	UserID      int64      `json:"user_id"`
	GroupID     int64      `json:"group_id"`
	Status      string     `json:"status"`
	ExpiresAt   *time.Time `json:"expires_at"`
	QuotaTokens int64      `json:"quota_tokens"`
}

func (s *Store) CreateAPIKey(in APIKeyInput) (*APIKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.UserID != 0 {
		found := false
		for _, u := range s.data.Users {
			if u.ID == in.UserID {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("user %d not found", in.UserID)
		}
	}
	groupID := in.GroupID
	if groupID == 0 && len(s.data.Groups) > 0 {
		groupID = s.data.Groups[0].ID
	}
	if groupID != 0 && !s.groupExistsLocked(groupID) {
		return nil, fmt.Errorf("group %d not found", groupID)
	}
	now := time.Now()
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "key-" + RandomToken(3)
	}
	k := &APIKey{
		ID:          s.nextIDLocked(),
		Name:        name,
		Key:         NewAPIKeyString(),
		UserID:      in.UserID,
		GroupID:     groupID,
		Status:      normalizeStatus(in.Status, StatusActive),
		ExpiresAt:   in.ExpiresAt,
		QuotaTokens: in.QuotaTokens,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	s.data.APIKeys = append(s.data.APIKeys, k)
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *k
	return &cp, nil
}

type APIKeyUpdate struct {
	Name        *string    `json:"name"`
	GroupID     *int64     `json:"group_id"`
	Status      *string    `json:"status"`
	ExpiresAt   *time.Time `json:"expires_at"`
	ClearExpiry *bool      `json:"clear_expiry"`
	QuotaTokens *int64     `json:"quota_tokens"`
	ResetUsage  *bool      `json:"reset_usage"`
}

func (s *Store) UpdateAPIKey(id int64, upd APIKeyUpdate) (*APIKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var target *APIKey
	for _, k := range s.data.APIKeys {
		if k.ID == id {
			target = k
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("api key %d not found", id)
	}
	if upd.Name != nil && strings.TrimSpace(*upd.Name) != "" {
		target.Name = strings.TrimSpace(*upd.Name)
	}
	if upd.GroupID != nil {
		if *upd.GroupID != 0 && !s.groupExistsLocked(*upd.GroupID) {
			return nil, fmt.Errorf("group %d not found", *upd.GroupID)
		}
		target.GroupID = *upd.GroupID
	}
	if upd.Status != nil {
		target.Status = normalizeStatus(*upd.Status, target.Status)
	}
	if upd.ExpiresAt != nil {
		target.ExpiresAt = upd.ExpiresAt
	}
	if upd.ClearExpiry != nil && *upd.ClearExpiry {
		target.ExpiresAt = nil
	}
	if upd.QuotaTokens != nil {
		target.QuotaTokens = *upd.QuotaTokens
	}
	if upd.ResetUsage != nil && *upd.ResetUsage {
		target.UsedTokens = 0
	}
	target.UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *target
	return &cp, nil
}

func (s *Store) ResetAPIKeyValue(id int64) (*APIKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range s.data.APIKeys {
		if k.ID == id {
			k.Key = NewAPIKeyString()
			k.UpdatedAt = time.Now()
			if err := s.saveLocked(); err != nil {
				return nil, err
			}
			cp := *k
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("api key %d not found", id)
}

func (s *Store) DeleteAPIKey(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, k := range s.data.APIKeys {
		if k.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("api key %d not found", id)
	}
	s.data.APIKeys = append(s.data.APIKeys[:idx], s.data.APIKeys[idx+1:]...)
	return s.saveLocked()
}

func (s *Store) AddAPIKeyUsage(id int64, tokens int64) {
	if id <= 0 || tokens <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range s.data.APIKeys {
		if k.ID == id {
			k.UsedTokens += tokens
			now := time.Now()
			k.LastUsedAt = &now
			_ = s.saveLocked()
			return
		}
	}
}

// ─── 审计日志 ───────────────────────────────────────────────────────────────

const maxAuditLogs = 2000

// AppendAudit 追加一条管理操作审计日志（内存 + 文件，最多保留 2000 条）。
func (s *Store) AppendAudit(actor, action, target, detail string) {
	if s == nil || strings.TrimSpace(action) == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := &AuditLog{
		ID: s.nextIDLocked(), Time: time.Now(),
		Actor: strings.TrimSpace(actor), Action: strings.TrimSpace(action),
		Target: strings.TrimSpace(target), Detail: strings.TrimSpace(detail),
	}
	s.data.Audits = append(s.data.Audits, entry)
	if len(s.data.Audits) > maxAuditLogs {
		s.data.Audits = s.data.Audits[len(s.data.Audits)-maxAuditLogs:]
	}
	_ = s.saveLocked()
}

// ListAudits 返回最近的审计日志（新→旧）。
func (s *Store) ListAudits(limit int) []*AuditLog {
	if limit <= 0 || limit > maxAuditLogs {
		limit = 200
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.data.Audits)
	if n > limit {
		n = limit
	}
	out := make([]*AuditLog, 0, n)
	for i := len(s.data.Audits) - 1; i >= 0 && len(out) < n; i-- {
		cp := *s.data.Audits[i]
		out = append(out, &cp)
	}
	return out
}

// ChangeOwnPassword 用户自助修改密码（校验旧密码）。
func (s *Store) ChangeOwnPassword(userID int64, oldPassword, newPassword string) error {
	if strings.TrimSpace(newPassword) == "" {
		return fmt.Errorf("new password is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.data.Users {
		if u.ID == userID {
			if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(oldPassword)) != nil {
				return fmt.Errorf("old password is incorrect")
			}
			hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
			if err != nil {
				return err
			}
			u.PasswordHash = string(hash)
			u.UpdatedAt = time.Now()
			return s.saveLocked()
		}
	}
	return fmt.Errorf("user not found")
}

// ─── 统计 / 校验 ────────────────────────────────────────────────────────────

type Stats struct {
	Users    int `json:"users"`
	Groups   int `json:"groups"`
	Accounts int `json:"accounts"`
	Proxies  int `json:"proxies"`
	APIKeys  int `json:"api_keys"`
}

func (s *Store) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Stats{Users: len(s.data.Users), Groups: len(s.data.Groups), Accounts: len(s.data.Accounts), Proxies: len(s.data.Proxies), APIKeys: len(s.data.APIKeys)}
}

// APIKeyUsable 校验 API key 是否可用，返回错误信息（403/401/429）。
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
		return 429, "API key quota exceeded"
	}
	return 0, ""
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

// ─── 上下文注入（API Key） ──────────────────────────────────────────────────

type ctxKey string

const apiKeyCtxKey ctxKey = "chat2api.store.api_key"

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

// helper for tests / scanning proxies
func ProxyForAccount(s *Store, a *Account) string {
	if s == nil || a == nil || a.ProxyID == 0 {
		return ""
	}
	return s.ProxyURL(a.ProxyID)
}

// UniqueID 生成唯一标识（供测试/占位使用）。
func UniqueID() string { return common.RandomHexadecimalString() }
