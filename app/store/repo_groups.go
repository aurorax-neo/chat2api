package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const groupSelectCols = `g.id, g.name, g.description, g.platform, g.rate_multiplier, g.is_exclusive, g.subscription_type, g.daily_limit_usd, g.weekly_limit_usd, g.monthly_limit_usd, g.model_allowlist, g.rpm_limit, g.status, g.sort_order, g.created_at, g.updated_at`

func scanGroup(scanner interface{ Scan(...any) error }) (*Group, error) {
	g := &Group{}
	var isExcl int
	var daily, weekly, monthly sql.NullFloat64
	var allowJSON string
	var created, updated int64
	if err := scanner.Scan(
		&g.ID, &g.Name, &g.Description, &g.Platform, &g.RateMultiplier, &isExcl,
		&g.SubscriptionType, &daily, &weekly, &monthly, &allowJSON, &g.RPMLimit,
		&g.Status, &g.SortOrder, &created, &updated,
	); err != nil {
		return nil, err
	}
	g.IsExclusive = isExcl != 0
	if daily.Valid {
		v := daily.Float64
		g.DailyLimitUSD = &v
	}
	if weekly.Valid {
		v := weekly.Float64
		g.WeeklyLimitUSD = &v
	}
	if monthly.Valid {
		v := monthly.Float64
		g.MonthlyLimitUSD = &v
	}
	g.ModelAllowlist = []string{}
	if allowJSON != "" && allowJSON != "null" {
		_ = json.Unmarshal([]byte(allowJSON), &g.ModelAllowlist)
	}
	if g.ModelAllowlist == nil {
		g.ModelAllowlist = []string{}
	}
	g.CreatedAt = fromUnix(created)
	g.UpdatedAt = fromUnix(updated)
	return g, nil
}

func (s *Store) hydrateGroupCounts(groups []*Group) {
	if len(groups) == 0 {
		return
	}
	byID := make(map[int64]*Group, len(groups))
	for _, g := range groups {
		if g != nil {
			byID[g.ID] = g
		}
	}
	if rows, err := s.db.Query(`SELECT group_id, COUNT(*) FROM account_groups GROUP BY group_id`); err == nil {
		for rows.Next() {
			var gid, cnt int64
			if rows.Scan(&gid, &cnt) == nil {
				if g, ok := byID[gid]; ok {
					g.AccountCount = cnt
				}
			}
		}
		_ = rows.Close()
	}
	if rows, err := s.db.Query(`SELECT ag.group_id, COUNT(*) FROM account_groups ag JOIN accounts a ON a.id = ag.account_id WHERE a.status = ? AND a.schedulable = 1 GROUP BY ag.group_id`, StatusActive); err == nil {
		for rows.Next() {
			var gid, cnt int64
			if rows.Scan(&gid, &cnt) == nil {
				if g, ok := byID[gid]; ok {
					g.ActiveAccounts = cnt
				}
			}
		}
		_ = rows.Close()
	}
	if rows, err := s.db.Query(`SELECT group_id, COUNT(*) FROM api_keys GROUP BY group_id`); err == nil {
		for rows.Next() {
			var gid, cnt int64
			if rows.Scan(&gid, &cnt) == nil {
				if g, ok := byID[gid]; ok {
					g.KeyCount = cnt
				}
			}
		}
		_ = rows.Close()
	}
}

func (s *Store) ListGroupsPage(p PageParams) PageResult[*Group] {
	page, pageSize, offset := p.Normalize()
	var where []string
	var args []any
	if q := strings.TrimSpace(p.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, `(lower(g.name) LIKE ? OR lower(g.description) LIKE ?)`)
		args = append(args, like, like)
	}
	if st := strings.ToLower(strings.TrimSpace(p.Status)); st != "" {
		where = append(where, `g.status = ?`)
		args = append(args, st)
	}
	if plat := strings.ToLower(strings.TrimSpace(p.Platform)); plat != "" {
		where = append(where, `g.platform = ?`)
		args = append(args, plat)
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	var total int64
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM groups g`+cond, args...).Scan(&total)

	query := fmt.Sprintf(`SELECT %s FROM groups g%s ORDER BY g.sort_order ASC, g.id ASC LIMIT ? OFFSET ?`, groupSelectCols, cond)
	rows, err := s.db.Query(query, append(append([]any{}, args...), pageSize, offset)...)
	if err != nil {
		return NewPageResult([]*Group{}, total, page, pageSize)
	}
	items := make([]*Group, 0)
	for rows.Next() {
		if g, err := scanGroup(rows); err == nil {
			items = append(items, g)
		}
	}
	_ = rows.Close()
	s.hydrateGroupCounts(items)
	return NewPageResult(items, total, page, pageSize)
}

func (s *Store) ListAllGroups() []*Group {
	rows, err := s.db.Query(`SELECT ` + groupSelectCols + ` FROM groups g ORDER BY g.sort_order ASC, g.id ASC`)
	if err != nil {
		return []*Group{}
	}
	items := make([]*Group, 0)
	for rows.Next() {
		if g, err := scanGroup(rows); err == nil {
			items = append(items, g)
		}
	}
	_ = rows.Close()
	s.hydrateGroupCounts(items)
	return items
}

func (s *Store) ListGroups() []*Group { return s.ListAllGroups() }

// ListAvailableGroupsForUser 返回该用户可用于绑定 API Key 的活跃分组：
//   - standard 分组：非独占 OR 位于 user.AllowedGroups
//   - subscription 分组：仅限用户当前拥有有效活跃订阅的分组（严格对齐 sub2api）
func (s *Store) ListAvailableGroupsForUser(userID int64) []*Group {
	u := s.GetUser(userID)
	if u == nil {
		return []*Group{}
	}
	allowedSet := map[int64]bool{}
	for _, gid := range u.AllowedGroups {
		allowedSet[gid] = true
	}
	subSet := map[int64]bool{}
	now := time.Now().Unix()
	if rows, err := s.db.Query(`SELECT group_id FROM subscriptions WHERE user_id = ? AND status = ? AND (expires_at = 0 OR expires_at > ?)`, userID, StatusActive, now); err == nil {
		for rows.Next() {
			var gid int64
			if rows.Scan(&gid) == nil && gid > 0 {
				subSet[gid] = true
			}
		}
		_ = rows.Close()
	}

	all := s.ListAllGroups()
	out := make([]*Group, 0, len(all))
	for _, g := range all {
		if g.Status != StatusActive {
			continue
		}
		if g.SubscriptionType == SubTypeSubscription {
			if subSet[g.ID] {
				out = append(out, g)
			}
			continue
		}
		if !g.IsExclusive || allowedSet[g.ID] || u.Role == RoleAdmin {
			out = append(out, g)
		}
	}
	return out
}

func (s *Store) GetGroup(id int64) *Group {
	row := s.db.QueryRow(`SELECT `+groupSelectCols+` FROM groups g WHERE g.id = ?`, id)
	g, err := scanGroup(row)
	if err != nil {
		return nil
	}
	s.hydrateGroupCounts([]*Group{g})
	return g
}

func (s *Store) CreateGroup(in GroupInput) (*Group, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: group name is required", ErrInvalidInput)
	}
	plat := normalizePlatform(in.Platform)
	rate := in.RateMultiplier
	if !IsFiniteFloat(rate) {
		return nil, fmt.Errorf("%w: rate_multiplier must be a finite number", ErrInvalidInput)
	}
	if rate <= 0 {
		rate = 1.0
	}
	for _, lim := range []*float64{in.DailyLimitUSD, in.WeeklyLimitUSD, in.MonthlyLimitUSD} {
		if lim != nil && (!IsFiniteFloat(*lim) || *lim < 0) {
			return nil, fmt.Errorf("%w: group spend limit must be a finite number >= 0", ErrInvalidInput)
		}
	}
	subType := strings.ToLower(strings.TrimSpace(in.SubscriptionType))
	if subType != SubTypeSubscription {
		subType = SubTypeStandard
	}
	status := normalizeStatus(in.Status, StatusActive)
	if status == StatusDisabled {
		status = StatusInactive
	}
	allow := normalizeModelAllowlist(in.ModelAllowlist)
	rpm := in.RPMLimit
	if rpm < 0 {
		rpm = 0
	}
	excl := 0
	if in.IsExclusive {
		excl = 1
	}
	now := time.Now().Unix()
	res, err := s.db.Exec(
		`INSERT INTO groups(name, description, platform, rate_multiplier, is_exclusive, subscription_type, daily_limit_usd, weekly_limit_usd, monthly_limit_usd, model_allowlist, rpm_limit, status, sort_order, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		name, strings.TrimSpace(in.Description), plat, rate, excl, subType,
		nullableFloat(in.DailyLimitUSD), nullableFloat(in.WeeklyLimitUSD), nullableFloat(in.MonthlyLimitUSD),
		mustJSON(allow), rpm, status, in.SortOrder, now, now,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("%w: group name already exists", ErrConflict)
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetGroup(id), nil
}

func (s *Store) UpdateGroup(id int64, upd GroupUpdate) (*Group, error) {
	g := s.GetGroup(id)
	if g == nil {
		return nil, fmt.Errorf("%w: group %d", ErrNotFound, id)
	}
	if upd.Name != nil && strings.TrimSpace(*upd.Name) != "" {
		g.Name = strings.TrimSpace(*upd.Name)
	}
	if upd.Description != nil {
		g.Description = strings.TrimSpace(*upd.Description)
	}
	if upd.Platform != nil && strings.TrimSpace(*upd.Platform) != "" {
		nextPlat := normalizePlatform(*upd.Platform)
		if nextPlat != normalizePlatform(g.Platform) {
			var mismatch int64
			_ = s.db.QueryRow(
				`SELECT COUNT(*) FROM account_groups ag JOIN accounts a ON a.id = ag.account_id WHERE ag.group_id = ? AND a.platform != ?`,
				g.ID, nextPlat,
			).Scan(&mismatch)
			if mismatch > 0 {
				return nil, fmt.Errorf("%w: cannot change group platform to %s while %d bound account(s) belong to another platform", ErrConflict, nextPlat, mismatch)
			}
		}
		g.Platform = nextPlat
	}
	if upd.RateMultiplier != nil {
		if !IsFiniteFloat(*upd.RateMultiplier) || *upd.RateMultiplier <= 0 {
			return nil, fmt.Errorf("%w: rate_multiplier must be a finite number > 0", ErrInvalidInput)
		}
		g.RateMultiplier = *upd.RateMultiplier
	}
	for _, lim := range []*float64{upd.DailyLimitUSD, upd.WeeklyLimitUSD, upd.MonthlyLimitUSD} {
		if lim != nil && (!IsFiniteFloat(*lim) || *lim < 0) {
			return nil, fmt.Errorf("%w: group spend limit must be a finite number >= 0", ErrInvalidInput)
		}
	}
	if upd.IsExclusive != nil {
		g.IsExclusive = *upd.IsExclusive
	}
	if upd.SubscriptionType != nil {
		st := strings.ToLower(strings.TrimSpace(*upd.SubscriptionType))
		if st == SubTypeSubscription || st == SubTypeStandard {
			g.SubscriptionType = st
		}
	}
	if upd.ClearDailyLimit {
		g.DailyLimitUSD = nil
	} else if upd.DailyLimitUSD != nil {
		g.DailyLimitUSD = upd.DailyLimitUSD
	}
	if upd.ClearWeeklyLimit {
		g.WeeklyLimitUSD = nil
	} else if upd.WeeklyLimitUSD != nil {
		g.WeeklyLimitUSD = upd.WeeklyLimitUSD
	}
	if upd.ClearMonthlyLim {
		g.MonthlyLimitUSD = nil
	} else if upd.MonthlyLimitUSD != nil {
		g.MonthlyLimitUSD = upd.MonthlyLimitUSD
	}
	if upd.ModelAllowlist != nil {
		g.ModelAllowlist = normalizeModelAllowlist(*upd.ModelAllowlist)
	}
	if upd.RPMLimit != nil {
		rpm := *upd.RPMLimit
		if rpm < 0 {
			rpm = 0
		}
		g.RPMLimit = rpm
	}
	if upd.Status != nil {
		st := normalizeStatus(*upd.Status, g.Status)
		if st == StatusDisabled {
			st = StatusInactive
		}
		g.Status = st
	}
	if upd.SortOrder != nil {
		g.SortOrder = *upd.SortOrder
	}
	excl := 0
	if g.IsExclusive {
		excl = 1
	}
	if _, err := s.db.Exec(
		`UPDATE groups SET name=?, description=?, platform=?, rate_multiplier=?, is_exclusive=?, subscription_type=?, daily_limit_usd=?, weekly_limit_usd=?, monthly_limit_usd=?, model_allowlist=?, rpm_limit=?, status=?, sort_order=?, updated_at=? WHERE id=?`,
		g.Name, g.Description, g.Platform, g.RateMultiplier, excl, g.SubscriptionType,
		nullableFloat(g.DailyLimitUSD), nullableFloat(g.WeeklyLimitUSD), nullableFloat(g.MonthlyLimitUSD),
		mustJSON(g.ModelAllowlist), g.RPMLimit, g.Status, g.SortOrder, time.Now().Unix(), id,
	); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("%w: group name already exists", ErrConflict)
		}
		return nil, err
	}
	return s.GetGroup(id), nil
}

func (s *Store) UpdateGroupSortOrders(orders map[int64]int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().Unix()
	for id, order := range orders {
		if _, err := tx.Exec(`UPDATE groups SET sort_order = ?, updated_at = ? WHERE id = ?`, order, now, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteGroup 删除分组：最后一个活跃分组或仍有绑定的 API Key/有效订阅时返回 ErrConflict。
func (s *Store) DeleteGroup(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var gStatus string
	if err := tx.QueryRow(`SELECT status FROM groups WHERE id = ?`, id).Scan(&gStatus); err != nil {
		return fmt.Errorf("%w: group %d", ErrNotFound, id)
	}
	var activeGroups int64
	_ = tx.QueryRow(`SELECT COUNT(*) FROM groups WHERE status = ?`, StatusActive).Scan(&activeGroups)
	if gStatus == StatusActive && activeGroups <= 1 {
		return fmt.Errorf("%w: cannot delete the last active group", ErrConflict)
	}
	var keyCount, subCount int64
	_ = tx.QueryRow(`SELECT COUNT(*) FROM api_keys WHERE group_id = ?`, id).Scan(&keyCount)
	_ = tx.QueryRow(`SELECT COUNT(*) FROM subscriptions WHERE group_id = ? AND status = ?`, id, StatusActive).Scan(&subCount)
	if keyCount > 0 || subCount > 0 {
		return fmt.Errorf("%w: group still has %d bound API keys and %d active subscriptions", ErrConflict, keyCount, subCount)
	}
	_, _ = tx.Exec(`DELETE FROM account_groups WHERE group_id = ?`, id)
	if _, err := tx.Exec(`DELETE FROM groups WHERE id = ?`, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	go s.notifySync()
	return nil
}

func nullableFloat(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}
