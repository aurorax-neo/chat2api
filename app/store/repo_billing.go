package store

import (
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"
)

// ─── 订阅模型（对齐 sub2api 分组订阅制） ─────────────────────────────────────

type Subscription struct {
	ID                 int64     `json:"id"`
	UserID             int64     `json:"user_id"`
	Username           string    `json:"username,omitempty"`
	UserEmail          string    `json:"user_email,omitempty"`
	GroupID            int64     `json:"group_id"`
	GroupName          string    `json:"group_name,omitempty"`
	Status             string    `json:"status"`
	DailyUsageUSD      float64   `json:"daily_usage_usd"`
	WeeklyUsageUSD     float64   `json:"weekly_usage_usd"`
	MonthlyUsageUSD    float64   `json:"monthly_usage_usd"`
	DailyWindowStart   int64     `json:"daily_window_start"`
	WeeklyWindowStart  int64     `json:"weekly_window_start"`
	MonthlyWindowStart int64     `json:"monthly_window_start"`
	ExpiresAt          time.Time `json:"expires_at"`
	AssignedBy         int64     `json:"assigned_by,omitempty"`
	Notes              string    `json:"notes"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type SubscriptionAssignInput struct {
	UserID       int64  `json:"user_id"`
	GroupID      int64  `json:"group_id"`
	ValidityDays int    `json:"validity_days"`
	AssignedBy   int64  `json:"assigned_by,omitempty"`
	Notes        string `json:"notes"`
}

const subSelectCols = `s.id, s.user_id, COALESCE(u.username,''), COALESCE(u.email,''), s.group_id, COALESCE(g.name,''), s.status, s.daily_usage_usd, s.weekly_usage_usd, s.monthly_usage_usd, s.daily_window_start, s.weekly_window_start, s.monthly_window_start, s.expires_at, s.assigned_by, s.notes, s.created_at, s.updated_at`

func scanSubscription(scanner interface{ Scan(...any) error }) (*Subscription, error) {
	x := &Subscription{}
	var exp, created, updated int64
	if err := scanner.Scan(
		&x.ID, &x.UserID, &x.Username, &x.UserEmail, &x.GroupID, &x.GroupName, &x.Status,
		&x.DailyUsageUSD, &x.WeeklyUsageUSD, &x.MonthlyUsageUSD,
		&x.DailyWindowStart, &x.WeeklyWindowStart, &x.MonthlyWindowStart,
		&exp, &x.AssignedBy, &x.Notes, &created, &updated,
	); err != nil {
		return nil, err
	}
	x.ExpiresAt = fromUnix(exp)
	x.CreatedAt = fromUnix(created)
	x.UpdatedAt = fromUnix(updated)
	return x, nil
}

func currentWindowStarts(now time.Time) (dayStart, weekStart, monthStart int64) {
	loc := now.Location()
	y, m, d := now.Date()
	dayStart = time.Date(y, m, d, 0, 0, 0, 0, loc).Unix()
	weekday := int(now.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	weekStart = time.Date(y, m, d-(weekday-1), 0, 0, 0, 0, loc).Unix()
	monthStart = time.Date(y, m, 1, 0, 0, 0, 0, loc).Unix()
	return
}

func (s *Store) normalizeSubWindows(sub *Subscription) *Subscription {
	if sub == nil {
		return nil
	}
	now := time.Now()
	dayStart, weekStart, monthStart := currentWindowStarts(now)
	changed := false
	if sub.DailyWindowStart < dayStart {
		sub.DailyUsageUSD = 0
		sub.DailyWindowStart = dayStart
		changed = true
	}
	if sub.WeeklyWindowStart < weekStart {
		sub.WeeklyUsageUSD = 0
		sub.WeeklyWindowStart = weekStart
		changed = true
	}
	if sub.MonthlyWindowStart < monthStart {
		sub.MonthlyUsageUSD = 0
		sub.MonthlyWindowStart = monthStart
		changed = true
	}
	if sub.Status == StatusActive && !sub.ExpiresAt.IsZero() && now.After(sub.ExpiresAt) {
		sub.Status = "expired"
		changed = true
	}
	if changed {
		_, _ = s.db.Exec(
			`UPDATE subscriptions SET status=?, daily_usage_usd=?, weekly_usage_usd=?, monthly_usage_usd=?, daily_window_start=?, weekly_window_start=?, monthly_window_start=?, updated_at=? WHERE id=?`,
			sub.Status, sub.DailyUsageUSD, sub.WeeklyUsageUSD, sub.MonthlyUsageUSD,
			sub.DailyWindowStart, sub.WeeklyWindowStart, sub.MonthlyWindowStart, now.Unix(), sub.ID,
		)
	}
	return sub
}

func (s *Store) ListSubscriptionsPage(p PageParams) PageResult[*Subscription] {
	page, pageSize, offset := p.Normalize()
	var where []string
	var args []any
	if p.UserID > 0 {
		where = append(where, `s.user_id = ?`)
		args = append(args, p.UserID)
	}
	if p.GroupID > 0 {
		where = append(where, `s.group_id = ?`)
		args = append(args, p.GroupID)
	}
	if st := strings.ToLower(strings.TrimSpace(p.Status)); st != "" {
		where = append(where, `s.status = ?`)
		args = append(args, st)
	}
	if q := strings.TrimSpace(p.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, `(lower(COALESCE(u.email,'')) LIKE ? OR lower(COALESCE(g.name,'')) LIKE ? OR lower(s.notes) LIKE ?)`)
		args = append(args, like, like, like)
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	joinClause := ` FROM subscriptions s LEFT JOIN users u ON u.id = s.user_id LEFT JOIN groups g ON g.id = s.group_id`
	var total int64
	_ = s.db.QueryRow(`SELECT COUNT(*)`+joinClause+cond, args...).Scan(&total)

	rows, err := s.db.Query(`SELECT `+subSelectCols+joinClause+cond+` ORDER BY s.id DESC LIMIT ? OFFSET ?`, append(append([]any{}, args...), pageSize, offset)...)
	if err != nil {
		return NewPageResult([]*Subscription{}, total, page, pageSize)
	}
	items := make([]*Subscription, 0)
	for rows.Next() {
		if x, err := scanSubscription(rows); err == nil {
			items = append(items, x)
		}
	}
	_ = rows.Close()
	for i, x := range items {
		items[i] = s.normalizeSubWindows(x)
	}
	return NewPageResult(items, total, page, pageSize)
}

func (s *Store) ListUserSubscriptions(userID int64) []*Subscription {
	return s.ListSubscriptionsPage(PageParams{Page: 1, PageSize: 200, UserID: userID}).Items
}

func (s *Store) GetSubscription(id int64) *Subscription {
	row := s.db.QueryRow(`SELECT `+subSelectCols+` FROM subscriptions s LEFT JOIN users u ON u.id = s.user_id LEFT JOIN groups g ON g.id = s.group_id WHERE s.id = ?`, id)
	x, err := scanSubscription(row)
	if err != nil {
		return nil
	}
	return s.normalizeSubWindows(x)
}

func (s *Store) GetActiveUserGroupSubscription(userID, groupID int64) *Subscription {
	if userID <= 0 || groupID <= 0 {
		return nil
	}
	now := time.Now().Unix()
	row := s.db.QueryRow(
		`SELECT `+subSelectCols+` FROM subscriptions s LEFT JOIN users u ON u.id = s.user_id LEFT JOIN groups g ON g.id = s.group_id WHERE s.user_id = ? AND s.group_id = ? AND s.status = ? AND (s.expires_at = 0 OR s.expires_at > ?) ORDER BY s.expires_at DESC LIMIT 1`,
		userID, groupID, StatusActive, now,
	)
	x, err := scanSubscription(row)
	if err != nil {
		return nil
	}
	x = s.normalizeSubWindows(x)
	if x.Status != StatusActive {
		return nil
	}
	return x
}

func (s *Store) AssignSubscription(in SubscriptionAssignInput) (*Subscription, error) {
	if in.UserID <= 0 || s.GetUser(in.UserID) == nil {
		return nil, fmt.Errorf("%w: valid user_id is required", ErrInvalidInput)
	}
	if in.GroupID <= 0 || s.GetGroup(in.GroupID) == nil {
		return nil, fmt.Errorf("%w: valid group_id is required", ErrInvalidInput)
	}
	days := in.ValidityDays
	if days <= 0 {
		days = 30
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	nowUnix := now.Unix()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var existingID, existingExp int64
	err = tx.QueryRow(
		`SELECT id, expires_at FROM subscriptions WHERE user_id = ? AND group_id = ? AND status = ? AND (expires_at = 0 OR expires_at > ?) ORDER BY expires_at DESC LIMIT 1`,
		in.UserID, in.GroupID, StatusActive, nowUnix,
	).Scan(&existingID, &existingExp)

	var targetID int64
	if err == nil && existingID > 0 {
		base := fromUnix(existingExp)
		if existingExp <= 0 || base.Before(now) {
			base = now
		}
		newExp := base.AddDate(0, 0, days).Unix()
		if _, err := tx.Exec(`UPDATE subscriptions SET expires_at = ?, status = ?, updated_at = ? WHERE id = ?`, newExp, StatusActive, nowUnix, existingID); err != nil {
			return nil, err
		}
		targetID = existingID
	} else {
		dayStart, weekStart, monthStart := currentWindowStarts(now)
		exp := now.AddDate(0, 0, days).Unix()
		res, err := tx.Exec(
			`INSERT INTO subscriptions(user_id, group_id, status, daily_usage_usd, weekly_usage_usd, monthly_usage_usd, daily_window_start, weekly_window_start, monthly_window_start, expires_at, assigned_by, notes, created_at, updated_at)
			 VALUES(?, ?, ?, 0, 0, 0, ?, ?, ?, ?, ?, ?, ?, ?)`,
			in.UserID, in.GroupID, StatusActive, dayStart, weekStart, monthStart, exp, in.AssignedBy, strings.TrimSpace(in.Notes), nowUnix, nowUnix,
		)
		if err != nil {
			return nil, err
		}
		targetID, _ = res.LastInsertId()
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetSubscription(targetID), nil
}

func (s *Store) ExtendSubscription(id int64, days int) (*Subscription, error) {
	sub := s.GetSubscription(id)
	if sub == nil {
		return nil, fmt.Errorf("%w: subscription %d", ErrNotFound, id)
	}
	if days <= 0 {
		return nil, fmt.Errorf("%w: days must be > 0", ErrInvalidInput)
	}
	base := sub.ExpiresAt
	now := time.Now()
	if base.Before(now) {
		base = now
	}
	nextExp := base.AddDate(0, 0, days).Unix()
	if _, err := s.db.Exec(`UPDATE subscriptions SET expires_at = ?, status = ?, updated_at = ? WHERE id = ?`, nextExp, StatusActive, now.Unix(), id); err != nil {
		return nil, err
	}
	return s.GetSubscription(id), nil
}

func (s *Store) ResetSubscriptionQuota(id int64) (*Subscription, error) {
	if s.GetSubscription(id) == nil {
		return nil, fmt.Errorf("%w: subscription %d", ErrNotFound, id)
	}
	now := time.Now()
	dayStart, weekStart, monthStart := currentWindowStarts(now)
	if _, err := s.db.Exec(
		`UPDATE subscriptions SET daily_usage_usd=0, weekly_usage_usd=0, monthly_usage_usd=0, daily_window_start=?, weekly_window_start=?, monthly_window_start=?, updated_at=? WHERE id=?`,
		dayStart, weekStart, monthStart, now.Unix(), id,
	); err != nil {
		return nil, err
	}
	return s.GetSubscription(id), nil
}

func (s *Store) RevokeSubscription(id int64) (*Subscription, error) {
	if s.GetSubscription(id) == nil {
		return nil, fmt.Errorf("%w: subscription %d", ErrNotFound, id)
	}
	if _, err := s.db.Exec(`UPDATE subscriptions SET status = 'revoked', updated_at = ? WHERE id = ?`, time.Now().Unix(), id); err != nil {
		return nil, err
	}
	return s.GetSubscription(id), nil
}

func (s *Store) RestoreSubscription(id int64) (*Subscription, error) {
	sub := s.GetSubscription(id)
	if sub == nil {
		return nil, fmt.Errorf("%w: subscription %d", ErrNotFound, id)
	}
	if !sub.ExpiresAt.IsZero() && time.Now().After(sub.ExpiresAt) {
		return nil, fmt.Errorf("%w: subscription already expired", ErrConflict)
	}
	if _, err := s.db.Exec(`UPDATE subscriptions SET status = ?, updated_at = ? WHERE id = ?`, StatusActive, time.Now().Unix(), id); err != nil {
		return nil, err
	}
	return s.GetSubscription(id), nil
}

func (s *Store) CheckSubscriptionWindowQuota(sub *Subscription, group *Group) (bool, string) {
	if sub == nil || sub.Status != StatusActive {
		return false, "no active subscription for this group"
	}
	if !sub.ExpiresAt.IsZero() && time.Now().After(sub.ExpiresAt) {
		return false, "subscription has expired"
	}
	if group == nil {
		return true, ""
	}
	sub = s.normalizeSubWindows(sub)
	if group.DailyLimitUSD != nil && *group.DailyLimitUSD > 0 && sub.DailyUsageUSD >= *group.DailyLimitUSD {
		return false, fmt.Sprintf("subscription daily limit exceeded ($%.2f)", *group.DailyLimitUSD)
	}
	if group.WeeklyLimitUSD != nil && *group.WeeklyLimitUSD > 0 && sub.WeeklyUsageUSD >= *group.WeeklyLimitUSD {
		return false, fmt.Sprintf("subscription weekly limit exceeded ($%.2f)", *group.WeeklyLimitUSD)
	}
	if group.MonthlyLimitUSD != nil && *group.MonthlyLimitUSD > 0 && sub.MonthlyUsageUSD >= *group.MonthlyLimitUSD {
		return false, fmt.Sprintf("subscription monthly limit exceeded ($%.2f)", *group.MonthlyLimitUSD)
	}
	return true, ""
}

// ─── 兑换码（余额 / 并发 / 订阅 / 邀请码） ───────────────────────────────────

type RedeemCode struct {
	ID           int64      `json:"id"`
	Code         string     `json:"code"`
	Type         string     `json:"type"`
	Value        float64    `json:"value"`
	GroupID      int64      `json:"group_id,omitempty"`
	GroupName    string     `json:"group_name,omitempty"`
	ValidityDays int        `json:"validity_days"`
	Status       string     `json:"status"`
	UsedBy       int64      `json:"used_by,omitempty"`
	UsedByEmail  string     `json:"used_by_email,omitempty"`
	UsedAt       *time.Time `json:"used_at,omitempty"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	Notes        string     `json:"notes"`
	CreatedAt    time.Time  `json:"created_at"`
}

type RedeemGenerateInput struct {
	Type         string     `json:"type"`
	Value        float64    `json:"value"`
	GroupID      int64      `json:"group_id"`
	ValidityDays int        `json:"validity_days"`
	Count        int        `json:"count"`
	Prefix       string     `json:"prefix"`
	ExpiresAt    *time.Time `json:"expires_at"`
	Notes        string     `json:"notes"`
}

type RedeemCodeSummary struct {
	Total      int64   `json:"total"`
	Unused     int64   `json:"unused"`
	Used       int64   `json:"used"`
	Expired    int64   `json:"expired"`
	TotalValue float64 `json:"total_value"`
}

type RedeemResult struct {
	Code         *RedeemCode   `json:"code"`
	Message      string        `json:"message"`
	BalanceAdded float64       `json:"balance_added,omitempty"`
	NewBalance   float64       `json:"new_balance,omitempty"`
	Subscription *Subscription `json:"subscription,omitempty"`
}

const redeemSelectCols = `r.id, r.code, r.type, r.value, r.group_id, COALESCE(g.name,''), r.validity_days, r.status, r.used_by, COALESCE(u.email,''), r.used_at, r.expires_at, r.notes, r.created_at`

func scanRedeemCode(scanner interface{ Scan(...any) error }) (*RedeemCode, error) {
	x := &RedeemCode{}
	var usedAt, exp, created int64
	if err := scanner.Scan(
		&x.ID, &x.Code, &x.Type, &x.Value, &x.GroupID, &x.GroupName, &x.ValidityDays,
		&x.Status, &x.UsedBy, &x.UsedByEmail, &usedAt, &exp, &x.Notes, &created,
	); err != nil {
		return nil, err
	}
	if usedAt > 0 {
		t := fromUnix(usedAt)
		x.UsedAt = &t
	}
	if exp > 0 {
		t := fromUnix(exp)
		x.ExpiresAt = &t
	}
	x.CreatedAt = fromUnix(created)
	return x, nil
}

func (s *Store) ListRedeemCodesPage(p PageParams) PageResult[*RedeemCode] {
	page, pageSize, offset := p.Normalize()
	var where []string
	var args []any
	if st := strings.ToLower(strings.TrimSpace(p.Status)); st != "" {
		where = append(where, `r.status = ?`)
		args = append(args, st)
	}
	if typ := strings.ToLower(strings.TrimSpace(p.Type)); typ != "" {
		where = append(where, `r.type = ?`)
		args = append(args, typ)
	}
	if q := strings.TrimSpace(p.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, `(lower(r.code) LIKE ? OR lower(r.notes) LIKE ? OR lower(COALESCE(u.email,'')) LIKE ?)`)
		args = append(args, like, like, like)
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	joinClause := ` FROM redeem_codes r LEFT JOIN groups g ON g.id = r.group_id LEFT JOIN users u ON u.id = r.used_by`
	var total int64
	_ = s.db.QueryRow(`SELECT COUNT(*)`+joinClause+cond, args...).Scan(&total)

	rows, err := s.db.Query(`SELECT `+redeemSelectCols+joinClause+cond+` ORDER BY r.id DESC LIMIT ? OFFSET ?`, append(append([]any{}, args...), pageSize, offset)...)
	if err != nil {
		return NewPageResult([]*RedeemCode{}, total, page, pageSize)
	}
	defer rows.Close()
	items := make([]*RedeemCode, 0)
	for rows.Next() {
		if x, err := scanRedeemCode(rows); err == nil {
			items = append(items, x)
		}
	}
	return NewPageResult(items, total, page, pageSize)
}

func (s *Store) ListUserRedeemHistory(userID int64) []*RedeemCode {
	rows, err := s.db.Query(`SELECT `+redeemSelectCols+` FROM redeem_codes r LEFT JOIN groups g ON g.id = r.group_id LEFT JOIN users u ON u.id = r.used_by WHERE r.used_by = ? ORDER BY r.used_at DESC LIMIT 100`, userID)
	if err != nil {
		return []*RedeemCode{}
	}
	defer rows.Close()
	items := make([]*RedeemCode, 0)
	for rows.Next() {
		if x, err := scanRedeemCode(rows); err == nil {
			items = append(items, x)
		}
	}
	return items
}

func (s *Store) RedeemCodeStats() RedeemCodeSummary {
	var st RedeemCodeSummary
	_ = s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN status='unused' THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN status='used' THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN status='expired' THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN type='balance' THEN value ELSE 0 END),0) FROM redeem_codes`).Scan(
		&st.Total, &st.Unused, &st.Used, &st.Expired, &st.TotalValue,
	)
	return st
}

func (s *Store) GenerateRedeemCodes(in RedeemGenerateInput) ([]*RedeemCode, error) {
	count := in.Count
	if count <= 0 {
		count = 1
	}
	if count > 200 {
		return nil, fmt.Errorf("%w: count must be <= 200", ErrInvalidInput)
	}
	typ := strings.ToLower(strings.TrimSpace(in.Type))
	switch typ {
	case "balance", "concurrency", "subscription", "invitation":
	default:
		typ = "balance"
	}
	if !IsFiniteFloat(in.Value) {
		return nil, fmt.Errorf("%w: value must be a finite number", ErrInvalidInput)
	}
	if (typ == "balance" || typ == "concurrency") && in.Value <= 0 {
		return nil, fmt.Errorf("%w: value must be > 0", ErrInvalidInput)
	}
	if typ == "subscription" {
		if in.GroupID <= 0 || s.GetGroup(in.GroupID) == nil {
			return nil, fmt.Errorf("%w: valid group_id is required for subscription code", ErrInvalidInput)
		}
	}
	days := in.ValidityDays
	if days <= 0 {
		days = 30
	}
	prefix := strings.ToUpper(strings.TrimSpace(in.Prefix))
	if prefix == "" {
		switch typ {
		case "invitation":
			prefix = "INV"
		case "subscription":
			prefix = "SUB"
		default:
			prefix = "RC"
		}
	}
	var exp int64
	if in.ExpiresAt != nil {
		exp = in.ExpiresAt.Unix()
	}
	now := time.Now().Unix()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	ids := make([]int64, 0, count)
	for i := 0; i < count; i++ {
		code := prefix + "-" + strings.ToUpper(RandomToken(6))
		res, err := tx.Exec(
			`INSERT INTO redeem_codes(code, type, value, group_id, validity_days, status, used_by, used_at, expires_at, notes, created_at, updated_at)
			 VALUES(?, ?, ?, ?, ?, 'unused', 0, 0, ?, ?, ?, ?)`,
			code, typ, in.Value, in.GroupID, days, exp, strings.TrimSpace(in.Notes), now, now,
		)
		if err != nil {
			return nil, err
		}
		id, _ := res.LastInsertId()
		ids = append(ids, id)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	out := make([]*RedeemCode, 0, len(ids))
	for _, id := range ids {
		if rc := s.GetRedeemCode(id); rc != nil {
			out = append(out, rc)
		}
	}
	return out, nil
}

func (s *Store) GetRedeemCode(id int64) *RedeemCode {
	row := s.db.QueryRow(`SELECT `+redeemSelectCols+` FROM redeem_codes r LEFT JOIN groups g ON g.id = r.group_id LEFT JOIN users u ON u.id = r.used_by WHERE r.id = ?`, id)
	x, err := scanRedeemCode(row)
	if err != nil {
		return nil
	}
	return x
}

func (s *Store) ExpireRedeemCode(id int64) (*RedeemCode, error) {
	if s.GetRedeemCode(id) == nil {
		return nil, fmt.Errorf("%w: redeem code %d", ErrNotFound, id)
	}
	if _, err := s.db.Exec(`UPDATE redeem_codes SET status = 'expired', updated_at = ? WHERE id = ? AND status = 'unused'`, time.Now().Unix(), id); err != nil {
		return nil, err
	}
	return s.GetRedeemCode(id), nil
}

func (s *Store) DeleteRedeemCode(id int64) error {
	res, err := s.db.Exec(`DELETE FROM redeem_codes WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("%w: redeem code %d", ErrNotFound, id)
	}
	return nil
}

func (s *Store) BatchDeleteRedeemCodes(ids []int64) (int64, error) {
	var n int64
	for _, id := range dedupeIDs(ids) {
		if err := s.DeleteRedeemCode(id); err == nil {
			n++
		}
	}
	return n, nil
}

func (s *Store) ValidateInvitationCode(code string) (*RedeemCode, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, fmt.Errorf("%w: invitation code is required", ErrInvalidInput)
	}
	row := s.db.QueryRow(`SELECT `+redeemSelectCols+` FROM redeem_codes r LEFT JOIN groups g ON g.id = r.group_id LEFT JOIN users u ON u.id = r.used_by WHERE upper(r.code) = upper(?) AND r.type = 'invitation'`, code)
	rc, err := scanRedeemCode(row)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid invitation code", ErrNotFound)
	}
	if rc.Status != "unused" {
		return nil, fmt.Errorf("%w: invitation code is %s", ErrConflict, rc.Status)
	}
	if rc.ExpiresAt != nil && time.Now().After(*rc.ExpiresAt) {
		return nil, fmt.Errorf("%w: invitation code has expired", ErrConflict)
	}
	return rc, nil
}

func (s *Store) ConsumeInvitationCodeTx(tx *sql.Tx, code string, userID int64) error {
	code = strings.TrimSpace(code)
	if code == "" {
		return fmt.Errorf("%w: invitation code is required", ErrInvalidInput)
	}
	now := time.Now().Unix()
	res, err := tx.Exec(
		`UPDATE redeem_codes SET status = 'used', used_by = ?, used_by_user_id = ?, used_at = ?, updated_at = ?
		 WHERE upper(code) = upper(?) AND type = 'invitation' AND status = 'unused' AND (expires_at = 0 OR expires_at > ?)`,
		userID, userID, now, now, code, now,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return fmt.Errorf("%w: invalid or already used invitation code", ErrConflict)
	}
	return nil
}

// RedeemCodeForUser 原子兑换余额/并发/订阅码，防并发双花。
func (s *Store) RedeemCodeForUser(userID int64, code string) (*RedeemResult, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, fmt.Errorf("%w: code is required", ErrInvalidInput)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	nowUnix := now.Unix()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var id, groupID, exp int64
	var typ, status string
	var val float64
	var days int
	err = tx.QueryRow(
		`SELECT id, type, value, group_id, validity_days, status, expires_at FROM redeem_codes WHERE upper(code) = upper(?)`,
		code,
	).Scan(&id, &typ, &val, &groupID, &days, &status, &exp)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("%w: invalid redeem code", ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	if typ == "invitation" {
		return nil, fmt.Errorf("%w: invitation codes can only be used during registration", ErrInvalidInput)
	}
	if status != "unused" {
		return nil, fmt.Errorf("%w: redeem code is %s", ErrConflict, status)
	}
	if exp > 0 && exp <= nowUnix {
		return nil, fmt.Errorf("%w: redeem code has expired", ErrConflict)
	}
	if typ == "subscription" {
		var grpExists int64
		if err := tx.QueryRow(`SELECT id FROM groups WHERE id = ?`, groupID).Scan(&grpExists); err != nil || grpExists <= 0 {
			return nil, fmt.Errorf("%w: target subscription group no longer exists", ErrNotFound)
		}
	}

	res, err := tx.Exec(
		`UPDATE redeem_codes SET status='used', used_by=?, used_by_user_id=?, used_at=?, updated_at=? WHERE id=? AND status='unused'`,
		userID, userID, nowUnix, nowUnix, id,
	)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return nil, fmt.Errorf("%w: redeem code already used", ErrConflict)
	}

	out := &RedeemResult{}
	switch typ {
	case "balance":
		if _, err := tx.Exec(`UPDATE users SET balance = balance + ?, updated_at = ? WHERE id = ?`, val, nowUnix, userID); err != nil {
			return nil, err
		}
		out.BalanceAdded = val
		out.Message = fmt.Sprintf("成功充值 $%.2f", val)
	case "concurrency":
		inc := int(math.Round(val))
		if inc < 1 {
			inc = 1
		}
		if _, err := tx.Exec(`UPDATE users SET concurrency = concurrency + ?, updated_at = ? WHERE id = ?`, inc, nowUnix, userID); err != nil {
			return nil, err
		}
		out.Message = fmt.Sprintf("成功增加并发数 +%d", inc)
	case "subscription":
		if days <= 0 {
			days = 30
		}
		dayStart, weekStart, monthStart := currentWindowStarts(now)
		subExp := now.AddDate(0, 0, days).Unix()
		var existID, existExp int64
		errSub := tx.QueryRow(`SELECT id, expires_at FROM subscriptions WHERE user_id=? AND group_id=? AND status=? AND (expires_at=0 OR expires_at>?) LIMIT 1`, userID, groupID, StatusActive, nowUnix).Scan(&existID, &existExp)
		if errSub == nil && existID > 0 {
			base := fromUnix(existExp)
			if base.Before(now) {
				base = now
			}
			_, err = tx.Exec(`UPDATE subscriptions SET expires_at=?, updated_at=? WHERE id=?`, base.AddDate(0, 0, days).Unix(), nowUnix, existID)
		} else {
			_, err = tx.Exec(
				`INSERT INTO subscriptions(user_id, group_id, status, daily_usage_usd, weekly_usage_usd, monthly_usage_usd, daily_window_start, weekly_window_start, monthly_window_start, expires_at, assigned_by, notes, created_at, updated_at)
				 VALUES(?, ?, ?, 0, 0, 0, ?, ?, ?, ?, 0, 'redeem', ?, ?)`,
				userID, groupID, StatusActive, dayStart, weekStart, monthStart, subExp, nowUnix, nowUnix,
			)
		}
		if err != nil {
			return nil, err
		}
		out.Message = fmt.Sprintf("成功兑换 %d 天分组订阅", days)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	out.Code = s.GetRedeemCode(id)
	if u := s.GetUser(userID); u != nil {
		out.NewBalance = u.Balance
	}
	if typ == "subscription" {
		out.Subscription = s.GetActiveUserGroupSubscription(userID, groupID)
	}
	return out, nil
}

// ─── 注册优惠码（Promo Codes） ────────────────────────────────────────────────

type PromoCode struct {
	ID          int64      `json:"id"`
	Code        string     `json:"code"`
	BonusAmount float64    `json:"bonus_amount"`
	MaxUses     int        `json:"max_uses"`
	UsedCount   int        `json:"used_count"`
	Status      string     `json:"status"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	Notes       string     `json:"notes"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type PromoCodeInput struct {
	Code        string     `json:"code"`
	BonusAmount float64    `json:"bonus_amount"`
	MaxUses     int        `json:"max_uses"`
	Status      string     `json:"status"`
	ExpiresAt   *time.Time `json:"expires_at"`
	Notes       string     `json:"notes"`
}

type PromoCodeUpdate struct {
	BonusAmount *float64   `json:"bonus_amount"`
	MaxUses     *int       `json:"max_uses"`
	Status      *string    `json:"status"`
	ExpiresAt   *time.Time `json:"expires_at"`
	ClearExpiry bool       `json:"clear_expiry,omitempty"`
	Notes       *string    `json:"notes"`
}

func scanPromoCode(scanner interface{ Scan(...any) error }) (*PromoCode, error) {
	x := &PromoCode{}
	var exp, created, updated int64
	if err := scanner.Scan(&x.ID, &x.Code, &x.BonusAmount, &x.MaxUses, &x.UsedCount, &x.Status, &exp, &x.Notes, &created, &updated); err != nil {
		return nil, err
	}
	if exp > 0 {
		t := fromUnix(exp)
		x.ExpiresAt = &t
	}
	x.CreatedAt = fromUnix(created)
	x.UpdatedAt = fromUnix(updated)
	return x, nil
}

func (s *Store) ListPromoCodesPage(p PageParams) PageResult[*PromoCode] {
	page, pageSize, offset := p.Normalize()
	var where []string
	var args []any
	if st := strings.ToLower(strings.TrimSpace(p.Status)); st != "" {
		where = append(where, `status = ?`)
		args = append(args, st)
	}
	if q := strings.TrimSpace(p.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, `(lower(code) LIKE ? OR lower(notes) LIKE ?)`)
		args = append(args, like, like)
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	var total int64
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM promo_codes`+cond, args...).Scan(&total)
	rows, err := s.db.Query(`SELECT id, code, bonus_amount, max_uses, used_count, status, expires_at, notes, created_at, updated_at FROM promo_codes`+cond+` ORDER BY id DESC LIMIT ? OFFSET ?`, append(append([]any{}, args...), pageSize, offset)...)
	if err != nil {
		return NewPageResult([]*PromoCode{}, total, page, pageSize)
	}
	defer rows.Close()
	items := make([]*PromoCode, 0)
	for rows.Next() {
		if x, err := scanPromoCode(rows); err == nil {
			items = append(items, x)
		}
	}
	return NewPageResult(items, total, page, pageSize)
}

func (s *Store) GetPromoCode(id int64) *PromoCode {
	row := s.db.QueryRow(`SELECT id, code, bonus_amount, max_uses, used_count, status, expires_at, notes, created_at, updated_at FROM promo_codes WHERE id = ?`, id)
	x, err := scanPromoCode(row)
	if err != nil {
		return nil
	}
	return x
}

func (s *Store) CreatePromoCode(in PromoCodeInput) (*PromoCode, error) {
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if code == "" {
		code = "PROMO-" + strings.ToUpper(RandomToken(4))
	}
	if !IsFiniteFloat(in.BonusAmount) || in.BonusAmount < 0 {
		return nil, fmt.Errorf("%w: bonus_amount must be a finite number >= 0", ErrInvalidInput)
	}
	st := normalizeStatus(in.Status, StatusActive)
	if st == StatusInactive {
		st = StatusDisabled
	}
	var exp int64
	if in.ExpiresAt != nil {
		exp = in.ExpiresAt.Unix()
	}
	now := time.Now().Unix()
	res, err := s.db.Exec(
		`INSERT INTO promo_codes(code, bonus_amount, max_uses, used_count, status, expires_at, notes, created_at, updated_at) VALUES(?, ?, ?, 0, ?, ?, ?, ?, ?)`,
		code, in.BonusAmount, maxInt0(in.MaxUses), st, exp, strings.TrimSpace(in.Notes), now, now,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("%w: promo code already exists", ErrConflict)
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetPromoCode(id), nil
}

func (s *Store) UpdatePromoCode(id int64, upd PromoCodeUpdate) (*PromoCode, error) {
	p := s.GetPromoCode(id)
	if p == nil {
		return nil, fmt.Errorf("%w: promo code %d", ErrNotFound, id)
	}
	if upd.BonusAmount != nil {
		if !IsFiniteFloat(*upd.BonusAmount) || *upd.BonusAmount < 0 {
			return nil, fmt.Errorf("%w: bonus_amount must be a finite number >= 0", ErrInvalidInput)
		}
		p.BonusAmount = *upd.BonusAmount
	}
	if upd.MaxUses != nil && *upd.MaxUses >= 0 {
		p.MaxUses = *upd.MaxUses
	}
	if upd.Status != nil {
		st := normalizeStatus(*upd.Status, p.Status)
		if st == StatusInactive {
			st = StatusDisabled
		}
		p.Status = st
	}
	if upd.ClearExpiry {
		p.ExpiresAt = nil
	} else if upd.ExpiresAt != nil {
		p.ExpiresAt = upd.ExpiresAt
	}
	if upd.Notes != nil {
		p.Notes = strings.TrimSpace(*upd.Notes)
	}
	var exp int64
	if p.ExpiresAt != nil {
		exp = p.ExpiresAt.Unix()
	}
	if _, err := s.db.Exec(
		`UPDATE promo_codes SET bonus_amount=?, max_uses=?, status=?, expires_at=?, notes=?, updated_at=? WHERE id=?`,
		p.BonusAmount, p.MaxUses, p.Status, exp, p.Notes, time.Now().Unix(), id,
	); err != nil {
		return nil, err
	}
	return s.GetPromoCode(id), nil
}

func (s *Store) DeletePromoCode(id int64) error {
	res, err := s.db.Exec(`DELETE FROM promo_codes WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("%w: promo code %d", ErrNotFound, id)
	}
	return nil
}

func (s *Store) ValidatePromoCode(code string) (*PromoCode, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, fmt.Errorf("%w: promo code is required", ErrInvalidInput)
	}
	row := s.db.QueryRow(`SELECT id, code, bonus_amount, max_uses, used_count, status, expires_at, notes, created_at, updated_at FROM promo_codes WHERE upper(code) = upper(?)`, code)
	p, err := scanPromoCode(row)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid promo code", ErrNotFound)
	}
	if p.Status != StatusActive {
		return nil, fmt.Errorf("%w: promo code is disabled", ErrConflict)
	}
	if p.ExpiresAt != nil && time.Now().After(*p.ExpiresAt) {
		return nil, fmt.Errorf("%w: promo code has expired", ErrConflict)
	}
	if p.MaxUses > 0 && p.UsedCount >= p.MaxUses {
		return nil, fmt.Errorf("%w: promo code usage limit reached", ErrConflict)
	}
	return p, nil
}

func (s *Store) ConsumePromoCodeTx(tx *sql.Tx, code string) (float64, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return 0, nil
	}
	now := time.Now().Unix()
	var id int64
	var bonus float64
	err := tx.QueryRow(
		`SELECT id, bonus_amount FROM promo_codes WHERE upper(code) = upper(?) AND status = ? AND (expires_at = 0 OR expires_at > ?) AND (max_uses = 0 OR used_count < max_uses)`,
		code, StatusActive, now,
	).Scan(&id, &bonus)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid or exhausted promo code", ErrConflict)
	}
	res, err := tx.Exec(
		`UPDATE promo_codes SET used_count = used_count + 1, updated_at = ? WHERE id = ? AND (max_uses = 0 OR used_count < max_uses)`,
		now, id,
	)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return 0, fmt.Errorf("%w: promo code usage limit reached", ErrConflict)
	}
	return bonus, nil
}

// ─── 用量结算与窗口开销 ──────────────────────────────────────────────────────

type UsageSettlementInput struct {
	UserID          int64
	APIKeyID        int64
	AccountID       int64
	GroupID         int64
	Platform        string
	Model           string
	RequestPath     string
	Stream          bool
	InputTokens     int
	OutputTokens    int
	ReasoningTokens int
	ImageCount      int
	DurationMS      int64
	StatusCode      int
}

func (s *Store) SettleRequestUsage(in UsageSettlementInput) (*UsageLog, error) {
	if in.InputTokens < 0 {
		in.InputTokens = 0
	}
	if in.OutputTokens < 0 {
		in.OutputTokens = 0
	}
	if in.ReasoningTokens < 0 {
		in.ReasoningTokens = 0
	}
	if in.ImageCount < 0 {
		in.ImageCount = 0
	}
	cfg := s.GetSystemSettings()
	group := s.GetGroup(in.GroupID)
	rate := 1.0
	subType := SubTypeStandard
	if group != nil {
		if group.RateMultiplier > 0 {
			rate = group.RateMultiplier
		}
		subType = group.SubscriptionType
	}
	var costUSD float64
	if in.ImageCount > 0 && cfg.ImagePriceUSD > 0 {
		costUSD += float64(in.ImageCount) * cfg.ImagePriceUSD * rate
	}
	// 按 OpenAI Responses API 语义，OutputTokens 已包含 ReasoningTokens，不得重复计费。
	effectiveOut := in.OutputTokens
	if effectiveOut < in.ReasoningTokens {
		effectiveOut = in.ReasoningTokens
	}
	if cfg.DefaultInputPricePer1M > 0 || cfg.DefaultOutputPricePer1M > 0 {
		tokenCost := (float64(in.InputTokens)*cfg.DefaultInputPricePer1M + float64(effectiveOut)*cfg.DefaultOutputPricePer1M) / 1_000_000.0
		costUSD += tokenCost * rate
	}
	if !IsFiniteFloat(costUSD) || costUSD < 0 {
		costUSD = 0
	}
	rawPositive := costUSD > 0
	costUSD = math.Round(costUSD*1_000_000) / 1_000_000
	if rawPositive && costUSD == 0 {
		costUSD = 0.000001
	}
	totalTokens := in.InputTokens + effectiveOut
	if totalTokens < 0 {
		totalTokens = 0
	}
	plat := normalizePlatform(in.Platform)
	statusCode := in.StatusCode
	if statusCode == 0 {
		statusCode = 200
	}
	streamInt := 0
	if in.Stream {
		streamInt = 1
	}
	now := time.Now()
	nowUnix := now.Unix()

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.Exec(
		`INSERT INTO usage_logs(time, user_id, api_key_id, account_id, group_id, platform, model, path, request_path, stream, prompt_tokens, completion_tokens, input_tokens, output_tokens, reasoning_tokens, total_tokens, cost_usd, duration_ms, status_code, created_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		nowUnix, in.UserID, in.APIKeyID, in.AccountID, in.GroupID, plat, strings.TrimSpace(in.Model),
		in.RequestPath, in.RequestPath, streamInt,
		in.InputTokens, in.OutputTokens, in.InputTokens, in.OutputTokens, in.ReasoningTokens, totalTokens,
		costUSD, in.DurationMS, statusCode, nowUnix,
	)
	if err != nil {
		return nil, err
	}
	logID, _ := res.LastInsertId()

	if in.APIKeyID > 0 {
		if _, err := tx.Exec(
			`UPDATE api_keys SET used_tokens = used_tokens + ?, quota_used = quota_used + ?, last_used_at = ?, updated_at = ? WHERE id = ?`,
			totalTokens, costUSD, nowUnix, nowUnix, in.APIKeyID,
		); err != nil {
			return nil, err
		}
	}
	if in.AccountID > 0 {
		if _, err := tx.Exec(`UPDATE accounts SET last_used_at = ? WHERE id = ?`, nowUnix, in.AccountID); err != nil {
			return nil, err
		}
	}
	if in.UserID > 0 {
		if _, err := tx.Exec(`UPDATE users SET used_tokens = used_tokens + ?, updated_at = ? WHERE id = ?`, totalTokens, nowUnix, in.UserID); err != nil {
			return nil, err
		}
		if costUSD > 0 {
			if subType == SubTypeSubscription {
				dayStart, weekStart, monthStart := currentWindowStarts(now)
				var subID, dStart, wStart, mStart int64
				var dUse, wUse, mUse float64
				errSub := tx.QueryRow(
					`SELECT id, daily_usage_usd, weekly_usage_usd, monthly_usage_usd, daily_window_start, weekly_window_start, monthly_window_start
					 FROM subscriptions WHERE user_id = ? AND group_id = ? AND status = ? AND (expires_at = 0 OR expires_at > ?) ORDER BY expires_at DESC LIMIT 1`,
					in.UserID, in.GroupID, StatusActive, nowUnix,
				).Scan(&subID, &dUse, &wUse, &mUse, &dStart, &wStart, &mStart)
				if errSub == nil && subID > 0 {
					if dStart < dayStart {
						dUse = 0
						dStart = dayStart
					}
					if wStart < weekStart {
						wUse = 0
						wStart = weekStart
					}
					if mStart < monthStart {
						mUse = 0
						mStart = monthStart
					}
					if _, err := tx.Exec(
						`UPDATE subscriptions SET daily_usage_usd=?, weekly_usage_usd=?, monthly_usage_usd=?, daily_window_start=?, weekly_window_start=?, monthly_window_start=?, updated_at=? WHERE id=?`,
						dUse+costUSD, wUse+costUSD, mUse+costUSD, dStart, wStart, mStart, nowUnix, subID,
					); err != nil {
						return nil, err
					}
				}
			} else {
				var role string
				_ = tx.QueryRow(`SELECT role FROM users WHERE id = ?`, in.UserID).Scan(&role)
				if role != RoleAdmin {
					if _, err := tx.Exec(`UPDATE users SET balance = MAX(0, balance - ?), updated_at = ? WHERE id = ?`, costUSD, nowUnix, in.UserID); err != nil {
						return nil, err
					}
				}
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &UsageLog{
		ID:              logID,
		UserID:          in.UserID,
		APIKeyID:        in.APIKeyID,
		AccountID:       in.AccountID,
		GroupID:         in.GroupID,
		Platform:        plat,
		Model:           in.Model,
		RequestPath:     in.RequestPath,
		Stream:          in.Stream,
		InputTokens:     in.InputTokens,
		OutputTokens:    in.OutputTokens,
		ReasoningTokens: in.ReasoningTokens,
		TotalTokens:     totalTokens,
		CostUSD:         costUSD,
		DurationMS:      in.DurationMS,
		StatusCode:      statusCode,
		CreatedAt:       now,
	}, nil
}

func (s *Store) APIKeyWindowSpend(apiKeyID int64) (spend5h, spend1d, spend7d float64) {
	if apiKeyID <= 0 {
		return 0, 0, 0
	}
	now := time.Now().Unix()
	t5h := now - 5*3600
	t1d := now - 24*3600
	t7d := now - 7*24*3600
	_ = s.db.QueryRow(
		`SELECT
			COALESCE(SUM(CASE WHEN created_at >= ? THEN cost_usd ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN created_at >= ? THEN cost_usd ELSE 0 END), 0),
			COALESCE(SUM(cost_usd), 0)
		 FROM usage_logs
		 WHERE api_key_id = ? AND created_at >= ?`,
		t5h, t1d, apiKeyID, t7d,
	).Scan(&spend5h, &spend1d, &spend7d)
	return
}

func maxInt0(v int) int {
	if v < 0 {
		return 0
	}
	return v
}
