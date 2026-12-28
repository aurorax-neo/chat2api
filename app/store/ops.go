package store

import (
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ─── 运维模型：渠道监控 / 内容审核 / 用量日志 ────────────────────────────────

type Monitor struct {
	ID            int64     `json:"id"`
	Name          string    `json:"name"`
	Platform      string    `json:"platform"`
	GroupID       int64     `json:"group_id"`
	AccountID     int64     `json:"account_id,omitempty"`
	IntervalSec   int       `json:"interval_sec"`
	Status        string    `json:"status"`
	LastCheckedAt int64     `json:"last_checked_at,omitempty"`
	LastOK        bool      `json:"last_ok"`
	LastLatencyMS int64     `json:"last_latency_ms,omitempty"`
	LastError     string    `json:"last_error,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type ModerationRule struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Pattern   string    `json:"pattern"`
	IsRegex   bool      `json:"is_regex"`
	Action    string    `json:"action"` // block | mask | flag
	Scope     string    `json:"scope"`  // request | response | both
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type UsageLog struct {
	ID               int64  `json:"id"`
	Time             int64  `json:"time"`
	UserID           int64  `json:"user_id"`
	APIKeyID         int64  `json:"api_key_id"`
	Model            string `json:"model"`
	Path             string `json:"path"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	TotalTokens      int    `json:"total_tokens"`
}

const (
	maxUsageLogs        = 5000
	defaultMonitorCheck = 300
)

func (s *Store) loadOps() error {
	if err := s.queryRows(`SELECT id,name,platform,group_id,account_id,interval_sec,status,last_checked_at,last_ok,last_latency_ms,last_error,created_at,updated_at FROM monitors`, func(rows *sql.Rows) error {
		x := &Monitor{}
		var lastOK, created, updated int64
		if err := rows.Scan(&x.ID, &x.Name, &x.Platform, &x.GroupID, &x.AccountID, &x.IntervalSec, &x.Status, &x.LastCheckedAt, &lastOK, &x.LastLatencyMS, &x.LastError, &created, &updated); err != nil {
			return err
		}
		x.LastOK = lastOK != 0
		x.CreatedAt, x.UpdatedAt = fromUnix(created), fromUnix(updated)
		s.data.Monitors = append(s.data.Monitors, x)
		return nil
	}); err != nil {
		return err
	}
	if err := s.queryRows(`SELECT id,name,pattern,is_regex,action,scope,enabled,created_at,updated_at FROM moderation_rules`, func(rows *sql.Rows) error {
		x := &ModerationRule{}
		var isRegex, enabled, created, updated int64
		if err := rows.Scan(&x.ID, &x.Name, &x.Pattern, &isRegex, &x.Action, &x.Scope, &enabled, &created, &updated); err != nil {
			return err
		}
		x.IsRegex = isRegex != 0
		x.Enabled = enabled != 0
		x.CreatedAt, x.UpdatedAt = fromUnix(created), fromUnix(updated)
		s.data.ModerationRules = append(s.data.ModerationRules, x)
		return nil
	}); err != nil {
		return err
	}
	return s.queryRows(`SELECT id,time,user_id,api_key_id,model,path,prompt_tokens,completion_tokens,total_tokens FROM usage_logs ORDER BY id`, func(rows *sql.Rows) error {
		x := &UsageLog{}
		if err := rows.Scan(&x.ID, &x.Time, &x.UserID, &x.APIKeyID, &x.Model, &x.Path, &x.PromptTokens, &x.CompletionTokens, &x.TotalTokens); err != nil {
			return err
		}
		s.data.UsageLogs = append(s.data.UsageLogs, x)
		if len(s.data.UsageLogs) > maxUsageLogs {
			s.data.UsageLogs = s.data.UsageLogs[len(s.data.UsageLogs)-maxUsageLogs:]
		}
		return nil
	})
}

func saveOpsTx(tx *sql.Tx, d *Data) error {
	if _, err := tx.Exec(`DELETE FROM monitors`); err != nil {
		return err
	}
	for _, x := range d.Monitors {
		lastOK := int64(0)
		if x.LastOK {
			lastOK = 1
		}
		if _, err := tx.Exec(`INSERT INTO monitors(id,name,platform,group_id,account_id,interval_sec,status,last_checked_at,last_ok,last_latency_ms,last_error,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			x.ID, x.Name, x.Platform, x.GroupID, x.AccountID, x.IntervalSec, x.Status, x.LastCheckedAt, lastOK, x.LastLatencyMS, x.LastError, unix(x.CreatedAt), unix(x.UpdatedAt)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM moderation_rules`); err != nil {
		return err
	}
	for _, x := range d.ModerationRules {
		isRegex, enabled := int64(0), int64(0)
		if x.IsRegex {
			isRegex = 1
		}
		if x.Enabled {
			enabled = 1
		}
		if _, err := tx.Exec(`INSERT INTO moderation_rules(id,name,pattern,is_regex,action,scope,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
			x.ID, x.Name, x.Pattern, isRegex, x.Action, x.Scope, enabled, unix(x.CreatedAt), unix(x.UpdatedAt)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM usage_logs`); err != nil {
		return err
	}
	for _, x := range d.UsageLogs {
		if _, err := tx.Exec(`INSERT INTO usage_logs(id,time,user_id,api_key_id,model,path,prompt_tokens,completion_tokens,total_tokens) VALUES(?,?,?,?,?,?,?,?,?)`,
			x.ID, x.Time, x.UserID, x.APIKeyID, x.Model, x.Path, x.PromptTokens, x.CompletionTokens, x.TotalTokens); err != nil {
			return err
		}
	}
	return nil
}

// ─── 渠道监控 CRUD ──────────────────────────────────────────────────────────

func (s *Store) ListMonitors() []*Monitor {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Monitor, 0, len(s.data.Monitors))
	for _, x := range s.data.Monitors {
		cp := *x
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Store) GetMonitor(id int64) *Monitor {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.data.Monitors {
		if x.ID == id {
			cp := *x
			return &cp
		}
	}
	return nil
}

type MonitorInput struct {
	Name        string `json:"name"`
	Platform    string `json:"platform"`
	GroupID     int64  `json:"group_id"`
	AccountID   int64  `json:"account_id"`
	IntervalSec int    `json:"interval_sec"`
	Status      string `json:"status"`
}

func (s *Store) CreateMonitor(in MonitorInput) (*Monitor, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, fmt.Errorf("monitor name is required")
	}
	if in.IntervalSec <= 0 {
		in.IntervalSec = defaultMonitorCheck
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.GroupID != 0 && !s.groupExistsLocked(in.GroupID) {
		return nil, fmt.Errorf("group %d not found", in.GroupID)
	}
	now := time.Now()
	x := &Monitor{ID: s.nextIDLocked(), Name: in.Name, Platform: normalizePlatform(in.Platform), GroupID: in.GroupID, AccountID: in.AccountID, IntervalSec: in.IntervalSec, Status: normalizeStatus(in.Status, StatusActive), CreatedAt: now, UpdatedAt: now}
	s.data.Monitors = append(s.data.Monitors, x)
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *x
	return &cp, nil
}

func (s *Store) UpdateMonitor(id int64, in MonitorInput) (*Monitor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var target *Monitor
	for _, x := range s.data.Monitors {
		if x.ID == id {
			target = x
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("monitor %d not found", id)
	}
	if strings.TrimSpace(in.Name) != "" {
		target.Name = strings.TrimSpace(in.Name)
	}
	if strings.TrimSpace(in.Platform) != "" {
		target.Platform = normalizePlatform(in.Platform)
	}
	if in.GroupID != 0 {
		target.GroupID = in.GroupID
	}
	if in.AccountID != 0 {
		target.AccountID = in.AccountID
	}
	if in.IntervalSec > 0 {
		target.IntervalSec = in.IntervalSec
	}
	if strings.TrimSpace(in.Status) != "" {
		target.Status = normalizeStatus(in.Status, target.Status)
	}
	target.UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *target
	return &cp, nil
}

func (s *Store) DeleteMonitor(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, x := range s.data.Monitors {
		if x.ID == id {
			s.data.Monitors = append(s.data.Monitors[:i], s.data.Monitors[i+1:]...)
			return s.saveLocked()
		}
	}
	return fmt.Errorf("monitor %d not found", id)
}

func (s *Store) RecordMonitorResult(id int64, ok bool, latencyMS int64, errMsg string) *Monitor {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.data.Monitors {
		if x.ID == id {
			x.LastCheckedAt = time.Now().Unix()
			x.LastOK = ok
			x.LastLatencyMS = latencyMS
			if ok {
				x.LastError = ""
			} else {
				x.LastError = errMsg
			}
			_ = s.saveLocked()
			cp := *x
			return &cp
		}
	}
	return nil
}

// ─── 内容审核规则 CRUD ──────────────────────────────────────────────────────

func (s *Store) ListModerationRules() []*ModerationRule {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*ModerationRule, 0, len(s.data.ModerationRules))
	for _, x := range s.data.ModerationRules {
		cp := *x
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Store) GetModerationRule(id int64) *ModerationRule {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.data.ModerationRules {
		if x.ID == id {
			cp := *x
			return &cp
		}
	}
	return nil
}

type ModerationRuleInput struct {
	Name    string `json:"name"`
	Pattern string `json:"pattern"`
	IsRegex bool   `json:"is_regex"`
	Action  string `json:"action"`
	Scope   string `json:"scope"`
	Enabled *bool  `json:"enabled"`
}

func normalizeModerationAction(action string) string {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "mask", "flag":
		return strings.ToLower(strings.TrimSpace(action))
	default:
		return "block"
	}
}

func normalizeModerationScope(scope string) string {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "response", "both":
		return strings.ToLower(strings.TrimSpace(scope))
	default:
		return "request"
	}
}

func validateModerationPattern(pattern string, isRegex bool) error {
	if strings.TrimSpace(pattern) == "" {
		return fmt.Errorf("pattern is required")
	}
	if isRegex {
		if _, err := regexp.Compile(pattern); err != nil {
			return fmt.Errorf("invalid regex pattern: %w", err)
		}
	}
	return nil
}

func (s *Store) CreateModerationRule(in ModerationRuleInput) (*ModerationRule, error) {
	if err := validateModerationPattern(in.Pattern, in.IsRegex); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = in.Pattern
	}
	x := &ModerationRule{ID: s.nextIDLocked(), Name: name, Pattern: in.Pattern, IsRegex: in.IsRegex, Action: normalizeModerationAction(in.Action), Scope: normalizeModerationScope(in.Scope), Enabled: enabled, CreatedAt: now, UpdatedAt: now}
	s.data.ModerationRules = append(s.data.ModerationRules, x)
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *x
	return &cp, nil
}

func (s *Store) UpdateModerationRule(id int64, in ModerationRuleInput) (*ModerationRule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var target *ModerationRule
	for _, x := range s.data.ModerationRules {
		if x.ID == id {
			target = x
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("moderation rule %d not found", id)
	}
	if in.Pattern != "" {
		if err := validateModerationPattern(in.Pattern, in.IsRegex); err != nil {
			return nil, err
		}
		target.Pattern = in.Pattern
		target.IsRegex = in.IsRegex
	}
	if strings.TrimSpace(in.Name) != "" {
		target.Name = strings.TrimSpace(in.Name)
	}
	if strings.TrimSpace(in.Action) != "" {
		target.Action = normalizeModerationAction(in.Action)
	}
	if strings.TrimSpace(in.Scope) != "" {
		target.Scope = normalizeModerationScope(in.Scope)
	}
	if in.Enabled != nil {
		target.Enabled = *in.Enabled
	}
	target.UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *target
	return &cp, nil
}

func (s *Store) DeleteModerationRule(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, x := range s.data.ModerationRules {
		if x.ID == id {
			s.data.ModerationRules = append(s.data.ModerationRules[:i], s.data.ModerationRules[i+1:]...)
			return s.saveLocked()
		}
	}
	return fmt.Errorf("moderation rule %d not found", id)
}

// ModerationDecision 是内容审核结果：Blocked 为 true 时拒绝请求。
type ModerationDecision struct {
	Blocked bool   `json:"blocked"`
	Action  string `json:"action,omitempty"`
	Rule    string `json:"rule,omitempty"`
	Text    string `json:"text,omitempty"` // mask/flag 处理后的文本
}

// ModerateRequest 按启用的规则处理输入文本（scope=request|both）。
// 多条规则按 ID 顺序依次应用：block 立即拒绝；mask 替换原文；flag 仅记录但不改写。
func (s *Store) ModerateRequest(text string) ModerationDecision {
	s.mu.Lock()
	// 复制启用的规则，避免持锁做正则匹配
	rules := make([]ModerationRule, 0, len(s.data.ModerationRules))
	for _, r := range s.data.ModerationRules {
		if r == nil || !r.Enabled {
			continue
		}
		if r.Scope != "request" && r.Scope != "both" && r.Scope != "" {
			continue
		}
		rules = append(rules, *r)
	}
	s.mu.Unlock()
	sort.Slice(rules, func(i, j int) bool { return rules[i].ID < rules[j].ID })
	out := text
	masked := false
	for _, r := range rules {
		next, matched := applyModerationRule(r, out)
		if !matched {
			continue
		}
		switch r.Action {
		case "block":
			return ModerationDecision{Blocked: true, Action: "block", Rule: r.Name, Text: out}
		case "mask":
			if next != out {
				masked = true
			}
			out = next
		case "flag":
			// 仅标记，不改写
		}
	}
	if masked {
		return ModerationDecision{Action: "mask", Text: out}
	}
	return ModerationDecision{Action: "", Text: out}
}

func applyModerationRule(rule ModerationRule, text string) (string, bool) {
	if rule.Pattern == "" {
		return text, false
	}
	if !rule.IsRegex {
		if !strings.Contains(text, rule.Pattern) {
			return text, false
		}
		if rule.Action == "mask" {
			return strings.ReplaceAll(text, rule.Pattern, "***"), true
		}
		return text, true
	}
	re, err := regexp.Compile(rule.Pattern)
	if err != nil {
		return text, false
	}
	if !re.MatchString(text) {
		return text, false
	}
	if rule.Action == "mask" {
		return re.ReplaceAllString(text, "***"), true
	}
	return text, true
}

// ─── 用量日志 ───────────────────────────────────────────────────────────────

func (s *Store) RecordUsage(userID, apiKeyID int64, model, path string, promptTokens, completionTokens int) {
	if s == nil {
		return
	}
	total := promptTokens + completionTokens
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.UsageLogs = append(s.data.UsageLogs, &UsageLog{
		ID: s.nextIDLocked(), Time: time.Now().Unix(), UserID: userID, APIKeyID: apiKeyID,
		Model: model, Path: path, PromptTokens: promptTokens, CompletionTokens: completionTokens, TotalTokens: total,
	})
	trimmed := false
	if len(s.data.UsageLogs) > maxUsageLogs {
		s.data.UsageLogs = s.data.UsageLogs[len(s.data.UsageLogs)-maxUsageLogs:]
		trimmed = true
	}
	// 写穿 SQLite 但避免全量快照的极端开销：仍用事务快照保证一致性（用量写入频率低）。
	_ = trimmed
	_ = s.saveLocked()
}

// ListUsageLogs 返回用量日志（新→旧）；userID>0 时仅该用户。
func (s *Store) ListUsageLogs(userID int64, limit int) []*UsageLog {
	if limit <= 0 || limit > maxUsageLogs {
		limit = 200
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*UsageLog, 0, limit)
	for i := len(s.data.UsageLogs) - 1; i >= 0 && len(out) < limit; i-- {
		x := s.data.UsageLogs[i]
		if x == nil || (userID > 0 && x.UserID != userID) {
			continue
		}
		cp := *x
		out = append(out, &cp)
	}
	return out
}
