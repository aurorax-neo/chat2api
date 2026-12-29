package store

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"
)

var moderationRegexCache sync.Map

func cachedModerationRegexp(pattern string) (*regexp.Regexp, error) {
	if cached, ok := moderationRegexCache.Load(pattern); ok {
		return cached.(*regexp.Regexp), nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	moderationRegexCache.Store(pattern, re)
	return re, nil
}

// ─── 用量日志与仪表盘聚合 ─────────────────────────────────────────────────────

type UsageLog struct {
	ID              int64     `json:"id"`
	UserID          int64     `json:"user_id"`
	UserEmail       string    `json:"user_email,omitempty"`
	APIKeyID        int64     `json:"api_key_id"`
	APIKeyName      string    `json:"api_key_name,omitempty"`
	AccountID       int64     `json:"account_id"`
	GroupID         int64     `json:"group_id"`
	GroupName       string    `json:"group_name,omitempty"`
	Platform        string    `json:"platform"`
	Model           string    `json:"model"`
	RequestPath     string    `json:"request_path"`
	Stream          bool      `json:"stream"`
	InputTokens     int       `json:"input_tokens"`
	OutputTokens    int       `json:"output_tokens"`
	ReasoningTokens int       `json:"reasoning_tokens"`
	TotalTokens     int       `json:"total_tokens"`
	CostUSD         float64   `json:"cost_usd"`
	DurationMS      int64     `json:"duration_ms"`
	StatusCode      int       `json:"status_code"`
	CreatedAt       time.Time `json:"created_at"`
}

type UsageFilter struct {
	Page      int
	PageSize  int
	UserID    int64
	APIKeyID  int64
	GroupID   int64
	Model     string
	StartTime int64
	EndTime   int64
}

type UsageSummaryStats struct {
	TotalRequests int64   `json:"total_requests"`
	InputTokens   int64   `json:"input_tokens"`
	OutputTokens  int64   `json:"output_tokens"`
	TotalTokens   int64   `json:"total_tokens"`
	TotalCostUSD  float64 `json:"total_cost_usd"`
	TodayRequests int64   `json:"today_requests"`
	TodayTokens   int64   `json:"today_tokens"`
	TodayCostUSD  float64 `json:"today_cost_usd"`
}

type TrendPoint struct {
	Date     string  `json:"date"`
	Requests int64   `json:"requests"`
	Tokens   int64   `json:"tokens"`
	CostUSD  float64 `json:"cost_usd"`
}

type ModelStat struct {
	Model    string  `json:"model"`
	Requests int64   `json:"requests"`
	Tokens   int64   `json:"tokens"`
	CostUSD  float64 `json:"cost_usd"`
}

type GroupStat struct {
	GroupID   int64   `json:"group_id"`
	GroupName string  `json:"group_name"`
	Requests  int64   `json:"requests"`
	Tokens    int64   `json:"tokens"`
	CostUSD   float64 `json:"cost_usd"`
}

type AdminDashboardStats struct {
	TotalUsers          int64   `json:"total_users"`
	ActiveUsers         int64   `json:"active_users"`
	TotalGroups         int64   `json:"total_groups"`
	TotalAccounts       int64   `json:"total_accounts"`
	ActiveAccounts      int64   `json:"active_accounts"`
	HealthyAccounts     int64   `json:"healthy_accounts"`
	ErrorAccounts       int64   `json:"error_accounts"`
	RateLimitedAccounts int64   `json:"rate_limited_accounts"`
	InactiveAccounts    int64   `json:"inactive_accounts"`
	TotalProxies        int64   `json:"total_proxies"`
	ActiveProxies       int64   `json:"active_proxies"`
	TotalAPIKeys        int64   `json:"total_api_keys"`
	ActiveSubscriptions int64   `json:"active_subscriptions"`
	TotalRequests       int64   `json:"total_requests"`
	TotalTokens         int64   `json:"total_tokens"`
	TotalCostUSD        float64 `json:"total_cost_usd"`
	TodayRequests       int64   `json:"today_requests"`
	TodayTokens         int64   `json:"today_tokens"`
	TodayCostUSD        float64 `json:"today_cost_usd"`
}

type DashboardHealthBucket struct {
	BucketUnix int64 `json:"bucket_unix"`
	Success    int64 `json:"success"`
	Errors4xx  int64 `json:"errors_4xx"`
	Errors5xx  int64 `json:"errors_5xx"`
}

type DashboardHealthSummary struct {
	Hours        int                     `json:"hours"`
	TotalSuccess int64                   `json:"total_success"`
	Total4xx     int64                   `json:"total_4xx"`
	Total5xx     int64                   `json:"total_5xx"`
	SuccessRate  float64                 `json:"success_rate"`
	Buckets      []DashboardHealthBucket `json:"buckets"`
}

func (s *Store) ListUsageLogsPage(f UsageFilter) PageResult[*UsageLog] {
	p := PageParams{Page: f.Page, PageSize: f.PageSize}
	page, pageSize, offset := p.Normalize()
	var where []string
	var args []any
	if f.UserID > 0 {
		where = append(where, `l.user_id = ?`)
		args = append(args, f.UserID)
	}
	if f.APIKeyID > 0 {
		where = append(where, `l.api_key_id = ?`)
		args = append(args, f.APIKeyID)
	}
	if f.GroupID > 0 {
		where = append(where, `l.group_id = ?`)
		args = append(args, f.GroupID)
	}
	if m := strings.TrimSpace(f.Model); m != "" {
		where = append(where, `lower(l.model) LIKE ?`)
		args = append(args, "%"+strings.ToLower(m)+"%")
	}
	if f.StartTime > 0 {
		where = append(where, `l.created_at >= ?`)
		args = append(args, f.StartTime)
	}
	if f.EndTime > 0 {
		where = append(where, `l.created_at <= ?`)
		args = append(args, f.EndTime)
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	joinClause := ` FROM usage_logs l LEFT JOIN users u ON u.id = l.user_id LEFT JOIN api_keys k ON k.id = l.api_key_id LEFT JOIN groups g ON g.id = l.group_id`
	var total int64
	_ = s.db.QueryRow(`SELECT COUNT(*)`+joinClause+cond, args...).Scan(&total)

	query := `SELECT l.id, l.user_id, COALESCE(u.email,''), l.api_key_id, COALESCE(k.name,''), l.account_id, l.group_id, COALESCE(g.name,''), l.platform, l.model, l.request_path, l.stream, l.input_tokens, l.output_tokens, l.reasoning_tokens, l.total_tokens, l.cost_usd, l.duration_ms, l.status_code, l.created_at` + joinClause + cond + ` ORDER BY l.id DESC LIMIT ? OFFSET ?`
	rows, err := s.db.Query(query, append(append([]any{}, args...), pageSize, offset)...)
	if err != nil {
		return NewPageResult([]*UsageLog{}, total, page, pageSize)
	}
	defer rows.Close()
	items := make([]*UsageLog, 0)
	for rows.Next() {
		x := &UsageLog{}
		var streamInt int
		var ts int64
		if err := rows.Scan(
			&x.ID, &x.UserID, &x.UserEmail, &x.APIKeyID, &x.APIKeyName, &x.AccountID,
			&x.GroupID, &x.GroupName, &x.Platform, &x.Model, &x.RequestPath, &streamInt,
			&x.InputTokens, &x.OutputTokens, &x.ReasoningTokens, &x.TotalTokens,
			&x.CostUSD, &x.DurationMS, &x.StatusCode, &ts,
		); err == nil {
			x.Stream = streamInt != 0
			x.CreatedAt = fromUnix(ts)
			items = append(items, x)
		}
	}
	return NewPageResult(items, total, page, pageSize)
}

func (s *Store) UsageSummary(userID int64, days int) UsageSummaryStats {
	var out UsageSummaryStats
	now := time.Now()
	dayStart, _, _ := currentWindowStarts(now)
	var cond string
	var args []any
	if userID > 0 {
		cond = ` WHERE user_id = ?`
		args = append(args, userID)
	}
	if days > 0 {
		loc := now.Location()
		startDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -(days - 1))
		since := startDay.Unix()
		if cond == "" {
			cond = ` WHERE created_at >= ?`
		} else {
			cond += ` AND created_at >= ?`
		}
		args = append(args, since)
	}
	_ = s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(input_tokens),0), COALESCE(SUM(output_tokens),0), COALESCE(SUM(total_tokens),0), COALESCE(SUM(cost_usd),0) FROM usage_logs`+cond, args...).Scan(
		&out.TotalRequests, &out.InputTokens, &out.OutputTokens, &out.TotalTokens, &out.TotalCostUSD,
	)
	todayCond := ` WHERE created_at >= ?`
	todayArgs := []any{dayStart}
	if userID > 0 {
		todayCond += ` AND user_id = ?`
		todayArgs = append(todayArgs, userID)
	}
	_ = s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(total_tokens),0), COALESCE(SUM(cost_usd),0) FROM usage_logs`+todayCond, todayArgs...).Scan(
		&out.TodayRequests, &out.TodayTokens, &out.TodayCostUSD,
	)
	return out
}

func (s *Store) DashboardStats(userID int64) AdminDashboardStats {
	var st AdminDashboardStats
	nowUnix := time.Now().Unix()
	_ = s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN status='active' THEN 1 ELSE 0 END),0) FROM users`).Scan(&st.TotalUsers, &st.ActiveUsers)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM groups`).Scan(&st.TotalGroups)
	_ = s.db.QueryRow(`SELECT
		COUNT(*),
		COALESCE(SUM(CASE WHEN status='active' AND schedulable=1 THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN status='active' AND schedulable=1 AND rate_limited_until <= ? THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN status='error' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN status='active' AND schedulable=1 AND rate_limited_until > ? THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN status!='error' AND (status!='active' OR schedulable=0) THEN 1 ELSE 0 END),0)
	FROM accounts`, nowUnix, nowUnix).Scan(
		&st.TotalAccounts, &st.ActiveAccounts, &st.HealthyAccounts, &st.ErrorAccounts, &st.RateLimitedAccounts, &st.InactiveAccounts,
	)
	_ = s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN status='active' THEN 1 ELSE 0 END),0) FROM proxies`).Scan(&st.TotalProxies, &st.ActiveProxies)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM api_keys`).Scan(&st.TotalAPIKeys)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM subscriptions WHERE status='active' AND (expires_at=0 OR expires_at>?)`, nowUnix).Scan(&st.ActiveSubscriptions)
	usage := s.UsageSummary(userID, 0)
	st.TotalRequests = usage.TotalRequests
	st.TotalTokens = usage.TotalTokens
	st.TotalCostUSD = usage.TotalCostUSD
	st.TodayRequests = usage.TodayRequests
	st.TodayTokens = usage.TodayTokens
	st.TodayCostUSD = usage.TodayCostUSD
	return st
}

func (s *Store) DashboardHealth(hours int) DashboardHealthSummary {
	if hours <= 0 {
		hours = 24
	}
	if hours > 168 {
		hours = 168
	}
	endHour := (time.Now().Unix() / 3600) * 3600
	startHour := endHour - int64(hours-1)*3600
	byBucket := make(map[int64]DashboardHealthBucket, hours)

	rows, err := s.db.Query(
		`SELECT (created_at / 3600) * 3600 AS b,
		        COALESCE(SUM(CASE WHEN status_code < 400 THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN status_code >= 400 AND status_code < 500 THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN status_code >= 500 THEN 1 ELSE 0 END), 0)
		 FROM usage_logs
		 WHERE created_at >= ?
		 GROUP BY b
		 ORDER BY b ASC`,
		startHour,
	)
	if err == nil {
		for rows.Next() {
			var bk DashboardHealthBucket
			if rows.Scan(&bk.BucketUnix, &bk.Success, &bk.Errors4xx, &bk.Errors5xx) == nil {
				byBucket[bk.BucketUnix] = bk
			}
		}
		_ = rows.Close()
	}

	out := DashboardHealthSummary{
		Hours:   hours,
		Buckets: make([]DashboardHealthBucket, 0, hours),
	}
	for i := 0; i < hours; i++ {
		ts := startHour + int64(i)*3600
		if bk, ok := byBucket[ts]; ok {
			out.Buckets = append(out.Buckets, bk)
			out.TotalSuccess += bk.Success
			out.Total4xx += bk.Errors4xx
			out.Total5xx += bk.Errors5xx
		} else {
			out.Buckets = append(out.Buckets, DashboardHealthBucket{BucketUnix: ts})
		}
	}
	total := out.TotalSuccess + out.Total4xx + out.Total5xx
	if total > 0 {
		out.SuccessRate = math.Round(float64(out.TotalSuccess)*10000/float64(total)) / 100
	} else {
		out.SuccessRate = 100
	}
	return out
}

func (s *Store) DashboardTrend(userID int64, days int) []TrendPoint {
	if days <= 0 || days > 90 {
		days = 7
	}
	now := time.Now()
	loc := now.Location()
	startDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -(days - 1))
	byDate := map[string]TrendPoint{}

	query := `SELECT date(created_at, 'unixepoch', 'localtime') AS d, COUNT(*), COALESCE(SUM(total_tokens),0), COALESCE(SUM(cost_usd),0) FROM usage_logs WHERE created_at >= ?`
	args := []any{startDay.Unix()}
	if userID > 0 {
		query += ` AND user_id = ?`
		args = append(args, userID)
	}
	query += ` GROUP BY d ORDER BY d ASC`
	if rows, err := s.db.Query(query, args...); err == nil {
		for rows.Next() {
			var pt TrendPoint
			if rows.Scan(&pt.Date, &pt.Requests, &pt.Tokens, &pt.CostUSD) == nil {
				byDate[pt.Date] = pt
			}
		}
		_ = rows.Close()
	}

	out := make([]TrendPoint, 0, days)
	for i := 0; i < days; i++ {
		d := startDay.AddDate(0, 0, i).Format("2006-01-02")
		if pt, ok := byDate[d]; ok {
			out = append(out, pt)
		} else {
			out = append(out, TrendPoint{Date: d})
		}
	}
	return out
}

func (s *Store) DashboardModels(userID int64, days int) []ModelStat {
	if days <= 0 || days > 90 {
		days = 7
	}
	since := time.Now().AddDate(0, 0, -days).Unix()
	query := `SELECT COALESCE(NULLIF(model,''), 'unknown'), COUNT(*), COALESCE(SUM(total_tokens),0), COALESCE(SUM(cost_usd),0) FROM usage_logs WHERE created_at >= ?`
	args := []any{since}
	if userID > 0 {
		query += ` AND user_id = ?`
		args = append(args, userID)
	}
	query += ` GROUP BY 1 ORDER BY 3 DESC LIMIT 20`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return []ModelStat{}
	}
	defer rows.Close()
	out := make([]ModelStat, 0)
	for rows.Next() {
		var m ModelStat
		if rows.Scan(&m.Model, &m.Requests, &m.Tokens, &m.CostUSD) == nil {
			out = append(out, m)
		}
	}
	return out
}

func (s *Store) DashboardGroups(days int) []GroupStat {
	if days <= 0 || days > 90 {
		days = 7
	}
	since := time.Now().AddDate(0, 0, -days).Unix()
	rows, err := s.db.Query(
		`SELECT l.group_id, COALESCE(g.name, 'default'), COUNT(*), COALESCE(SUM(l.total_tokens),0), COALESCE(SUM(l.cost_usd),0)
		 FROM usage_logs l LEFT JOIN groups g ON g.id = l.group_id
		 WHERE l.created_at >= ? GROUP BY l.group_id ORDER BY 4 DESC LIMIT 20`,
		since,
	)
	if err != nil {
		return []GroupStat{}
	}
	defer rows.Close()
	out := make([]GroupStat, 0)
	for rows.Next() {
		var g GroupStat
		if rows.Scan(&g.GroupID, &g.GroupName, &g.Requests, &g.Tokens, &g.CostUSD) == nil {
			out = append(out, g)
		}
	}
	return out
}

// ─── 渠道监控 CRUD ───────────────────────────────────────────────────────────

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

type MonitorInput struct {
	Name        string `json:"name"`
	Platform    string `json:"platform"`
	GroupID     int64  `json:"group_id"`
	AccountID   int64  `json:"account_id"`
	IntervalSec int    `json:"interval_sec"`
	Status      string `json:"status"`
}

const defaultMonitorCheck = 300

func scanMonitor(scanner interface{ Scan(...any) error }) (*Monitor, error) {
	x := &Monitor{}
	var lastOK, created, updated int64
	if err := scanner.Scan(&x.ID, &x.Name, &x.Platform, &x.GroupID, &x.AccountID, &x.IntervalSec, &x.Status, &x.LastCheckedAt, &lastOK, &x.LastLatencyMS, &x.LastError, &created, &updated); err != nil {
		return nil, err
	}
	x.LastOK = lastOK != 0
	x.CreatedAt = fromUnix(created)
	x.UpdatedAt = fromUnix(updated)
	return x, nil
}

func (s *Store) ListMonitors() []*Monitor {
	rows, err := s.db.Query(`SELECT id,name,platform,group_id,account_id,interval_sec,status,last_checked_at,last_ok,last_latency_ms,last_error,created_at,updated_at FROM monitors ORDER BY id ASC`)
	if err != nil {
		return []*Monitor{}
	}
	defer rows.Close()
	out := make([]*Monitor, 0)
	for rows.Next() {
		if m, err := scanMonitor(rows); err == nil {
			out = append(out, m)
		}
	}
	return out
}

func (s *Store) GetMonitor(id int64) *Monitor {
	row := s.db.QueryRow(`SELECT id,name,platform,group_id,account_id,interval_sec,status,last_checked_at,last_ok,last_latency_ms,last_error,created_at,updated_at FROM monitors WHERE id = ?`, id)
	m, err := scanMonitor(row)
	if err != nil {
		return nil
	}
	return m
}

func (s *Store) CreateMonitor(in MonitorInput) (*Monitor, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: monitor name is required", ErrInvalidInput)
	}
	interval := in.IntervalSec
	if interval <= 0 {
		interval = defaultMonitorCheck
	}
	now := time.Now().Unix()
	res, err := s.db.Exec(
		`INSERT INTO monitors(name, platform, group_id, account_id, interval_sec, status, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		name, normalizePlatform(in.Platform), in.GroupID, in.AccountID, interval, normalizeStatus(in.Status, StatusActive), now, now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetMonitor(id), nil
}

func (s *Store) UpdateMonitor(id int64, in MonitorInput) (*Monitor, error) {
	m := s.GetMonitor(id)
	if m == nil {
		return nil, fmt.Errorf("%w: monitor %d", ErrNotFound, id)
	}
	if v := strings.TrimSpace(in.Name); v != "" {
		m.Name = v
	}
	if v := strings.TrimSpace(in.Platform); v != "" {
		m.Platform = normalizePlatform(v)
	}
	if in.GroupID > 0 {
		m.GroupID = in.GroupID
	}
	if in.AccountID >= 0 {
		m.AccountID = in.AccountID
	}
	if in.IntervalSec > 0 {
		m.IntervalSec = in.IntervalSec
	}
	if v := strings.TrimSpace(in.Status); v != "" {
		m.Status = normalizeStatus(v, m.Status)
	}
	if _, err := s.db.Exec(
		`UPDATE monitors SET name=?, platform=?, group_id=?, account_id=?, interval_sec=?, status=?, updated_at=? WHERE id=?`,
		m.Name, m.Platform, m.GroupID, m.AccountID, m.IntervalSec, m.Status, time.Now().Unix(), id,
	); err != nil {
		return nil, err
	}
	return s.GetMonitor(id), nil
}

func (s *Store) DeleteMonitor(id int64) error {
	res, err := s.db.Exec(`DELETE FROM monitors WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("%w: monitor %d", ErrNotFound, id)
	}
	return nil
}

func (s *Store) RecordMonitorResult(id int64, ok bool, latencyMS int64, errMsg string) *Monitor {
	okInt := 0
	if ok {
		okInt = 1
		errMsg = ""
	}
	now := time.Now().Unix()
	_, _ = s.db.Exec(
		`UPDATE monitors SET last_checked_at=?, last_ok=?, last_latency_ms=?, last_error=?, updated_at=? WHERE id=?`,
		now, okInt, latencyMS, errMsg, now, id,
	)
	return s.GetMonitor(id)
}

// ─── 内容审核规则（收敛为请求侧 scope="request"） ─────────────────────────────

type ModerationRule struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Pattern   string    `json:"pattern"`
	IsRegex   bool      `json:"is_regex"`
	Action    string    `json:"action"` // block | mask | flag
	Scope     string    `json:"scope"`  // always "request"
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type ModerationRuleInput struct {
	Name    string `json:"name"`
	Pattern string `json:"pattern"`
	IsRegex bool   `json:"is_regex"`
	Action  string `json:"action"`
	Scope   string `json:"scope"`
	Enabled *bool  `json:"enabled"`
}

type ModerationRuleUpdate struct {
	Name    *string `json:"name"`
	Pattern *string `json:"pattern"`
	IsRegex *bool   `json:"is_regex"`
	Action  *string `json:"action"`
	Enabled *bool   `json:"enabled"`
}

func (s *Store) invalidateModerationCache() {
	s.modRulesMu.Lock()
	s.modRulesCache = nil
	s.modRulesValid = false
	s.modRulesMu.Unlock()
}

func (s *Store) cachedModerationRules() []*ModerationRule {
	s.modRulesMu.RLock()
	if s.modRulesValid {
		cp := s.modRulesCache
		s.modRulesMu.RUnlock()
		return cp
	}
	s.modRulesMu.RUnlock()

	rules := s.ListModerationRules()
	s.modRulesMu.Lock()
	s.modRulesCache = rules
	s.modRulesValid = true
	s.modRulesMu.Unlock()
	return rules
}

type ModerationDecision struct {
	Blocked bool   `json:"blocked"`
	Action  string `json:"action,omitempty"`
	Rule    string `json:"rule,omitempty"`
	Text    string `json:"text,omitempty"`
}

func normalizeModerationAction(action string) string {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "mask", "flag":
		return strings.ToLower(strings.TrimSpace(action))
	default:
		return "block"
	}
}

func validateModerationPattern(pattern string, isRegex bool) error {
	if strings.TrimSpace(pattern) == "" {
		return fmt.Errorf("%w: pattern is required", ErrInvalidInput)
	}
	if isRegex {
		if _, err := regexp.Compile(pattern); err != nil {
			return fmt.Errorf("%w: invalid regex pattern: %v", ErrInvalidInput, err)
		}
	}
	return nil
}

func scanModerationRule(scanner interface{ Scan(...any) error }) (*ModerationRule, error) {
	x := &ModerationRule{}
	var isRegex, enabled, created, updated int64
	if err := scanner.Scan(&x.ID, &x.Name, &x.Pattern, &isRegex, &x.Action, &x.Scope, &enabled, &created, &updated); err != nil {
		return nil, err
	}
	x.IsRegex = isRegex != 0
	x.Enabled = enabled != 0
	x.Scope = "request"
	x.CreatedAt = fromUnix(created)
	x.UpdatedAt = fromUnix(updated)
	return x, nil
}

func (s *Store) ListModerationRules() []*ModerationRule {
	rows, err := s.db.Query(`SELECT id,name,pattern,is_regex,action,scope,enabled,created_at,updated_at FROM moderation_rules ORDER BY id ASC`)
	if err != nil {
		return []*ModerationRule{}
	}
	defer rows.Close()
	out := make([]*ModerationRule, 0)
	for rows.Next() {
		if r, err := scanModerationRule(rows); err == nil {
			out = append(out, r)
		}
	}
	return out
}

func (s *Store) GetModerationRule(id int64) *ModerationRule {
	row := s.db.QueryRow(`SELECT id,name,pattern,is_regex,action,scope,enabled,created_at,updated_at FROM moderation_rules WHERE id = ?`, id)
	r, err := scanModerationRule(row)
	if err != nil {
		return nil
	}
	return r
}

func (s *Store) CreateModerationRule(in ModerationRuleInput) (*ModerationRule, error) {
	if err := validateModerationPattern(in.Pattern, in.IsRegex); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = in.Pattern
	}
	isRegex := 0
	if in.IsRegex {
		isRegex = 1
	}
	enabled := 1
	if in.Enabled != nil && !*in.Enabled {
		enabled = 0
	}
	now := time.Now().Unix()
	res, err := s.db.Exec(
		`INSERT INTO moderation_rules(name, pattern, is_regex, action, scope, enabled, created_at, updated_at) VALUES(?, ?, ?, ?, 'request', ?, ?, ?)`,
		name, in.Pattern, isRegex, normalizeModerationAction(in.Action), enabled, now, now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	s.invalidateModerationCache()
	return s.GetModerationRule(id), nil
}

func (s *Store) UpdateModerationRule(id int64, in ModerationRuleInput) (*ModerationRule, error) {
	p := in.IsRegex
	upd := ModerationRuleUpdate{
		IsRegex: &p,
		Enabled: in.Enabled,
	}
	if strings.TrimSpace(in.Name) != "" {
		n := in.Name
		upd.Name = &n
	}
	if in.Pattern != "" {
		pat := in.Pattern
		upd.Pattern = &pat
	}
	if strings.TrimSpace(in.Action) != "" {
		act := in.Action
		upd.Action = &act
	}
	return s.UpdateModerationRulePatch(id, upd)
}

func (s *Store) UpdateModerationRulePatch(id int64, upd ModerationRuleUpdate) (*ModerationRule, error) {
	r := s.GetModerationRule(id)
	if r == nil {
		return nil, fmt.Errorf("%w: moderation rule %d", ErrNotFound, id)
	}
	if upd.Pattern != nil && strings.TrimSpace(*upd.Pattern) != "" {
		r.Pattern = *upd.Pattern
	}
	if upd.IsRegex != nil {
		r.IsRegex = *upd.IsRegex
	}
	if err := validateModerationPattern(r.Pattern, r.IsRegex); err != nil {
		return nil, err
	}
	if upd.Name != nil && strings.TrimSpace(*upd.Name) != "" {
		r.Name = strings.TrimSpace(*upd.Name)
	}
	if upd.Action != nil && strings.TrimSpace(*upd.Action) != "" {
		r.Action = normalizeModerationAction(*upd.Action)
	}
	if upd.Enabled != nil {
		r.Enabled = *upd.Enabled
	}
	isRegex, enabled := 0, 0
	if r.IsRegex {
		isRegex = 1
	}
	if r.Enabled {
		enabled = 1
	}
	if _, err := s.db.Exec(
		`UPDATE moderation_rules SET name=?, pattern=?, is_regex=?, action=?, scope='request', enabled=?, updated_at=? WHERE id=?`,
		r.Name, r.Pattern, isRegex, r.Action, enabled, time.Now().Unix(), id,
	); err != nil {
		return nil, err
	}
	s.invalidateModerationCache()
	return s.GetModerationRule(id), nil
}

func (s *Store) DeleteModerationRule(id int64) error {
	res, err := s.db.Exec(`DELETE FROM moderation_rules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("%w: moderation rule %d", ErrNotFound, id)
	}
	s.invalidateModerationCache()
	return nil
}

func (s *Store) ModerateRequest(text string) ModerationDecision {
	rules := s.cachedModerationRules()
	out := text
	masked := false
	for _, r := range rules {
		if r == nil || !r.Enabled {
			continue
		}
		next, matched := applyModerationRule(*r, out)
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
	re, err := cachedModerationRegexp(rule.Pattern)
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

// ─── 审计日志 ────────────────────────────────────────────────────────────────

func (s *Store) AppendAudit(actor, action, target, detail string) {
	if s == nil || strings.TrimSpace(action) == "" {
		return
	}
	_, _ = s.db.Exec(
		`INSERT INTO audit_logs(time, actor, action, target, detail) VALUES(?, ?, ?, ?, ?)`,
		time.Now().Unix(), strings.TrimSpace(actor), strings.TrimSpace(action), strings.TrimSpace(target), strings.TrimSpace(detail),
	)
}

func (s *Store) ListAuditsPage(p PageParams) PageResult[*AuditLog] {
	page, pageSize, offset := p.Normalize()
	var where []string
	var args []any
	if q := strings.TrimSpace(p.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, `(lower(actor) LIKE ? OR lower(action) LIKE ? OR lower(target) LIKE ? OR lower(detail) LIKE ?)`)
		args = append(args, like, like, like, like)
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	var total int64
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM audit_logs`+cond, args...).Scan(&total)
	rows, err := s.db.Query(`SELECT id, time, actor, action, target, detail FROM audit_logs`+cond+` ORDER BY id DESC LIMIT ? OFFSET ?`, append(append([]any{}, args...), pageSize, offset)...)
	if err != nil {
		return NewPageResult([]*AuditLog{}, total, page, pageSize)
	}
	defer rows.Close()
	items := make([]*AuditLog, 0)
	for rows.Next() {
		a := &AuditLog{}
		var ts int64
		if rows.Scan(&a.ID, &ts, &a.Actor, &a.Action, &a.Target, &a.Detail) == nil {
			a.Time = fromUnix(ts)
			items = append(items, a)
		}
	}
	return NewPageResult(items, total, page, pageSize)
}
