package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const accountSelectCols = `a.id, a.name, a.notes, a.platform, a.type, a.group_id, a.credentials, a.extra, a.proxy_id, a.concurrency, a.priority, a.rate_multiplier, a.schedulable, a.status, a.error_message, a.expires_at, a.rate_limited_until, a.last_used_at, a.created_at, a.updated_at`

func scanAccount(scanner interface{ Scan(...any) error }) (*Account, error) {
	a := &Account{}
	var credsJSON, extraJSON string
	var sched int
	var lastUsed, created, updated int64
	if err := scanner.Scan(
		&a.ID, &a.Name, &a.Notes, &a.Platform, &a.Type, &a.GroupID,
		&credsJSON, &extraJSON, &a.ProxyID, &a.Concurrency, &a.Priority,
		&a.RateMultiplier, &sched, &a.Status, &a.ErrorMessage,
		&a.ExpiresAt, &a.RateLimitedUntil, &lastUsed, &created, &updated,
	); err != nil {
		return nil, err
	}
	a.Schedulable = sched != 0
	var creds AccountCredentials
	if credsJSON != "" && credsJSON != "null" {
		_ = json.Unmarshal([]byte(credsJSON), &creds)
	}
	a.AccessToken = creds.AccessToken
	a.RefreshToken = creds.RefreshToken
	a.IDToken = creds.IDToken
	a.SessionToken = creds.SessionToken
	a.AccountID = creds.AccountID
	a.TeamUserID = creds.TeamUserID
	a.PUID = creds.PUID
	a.Email = creds.Email
	a.BaseURL = creds.BaseURL
	if extraJSON != "" && extraJSON != "null" {
		_ = json.Unmarshal([]byte(extraJSON), &a.Extra)
	}
	if a.Extra == nil {
		a.Extra = map[string]string{}
	}
	if lastUsed > 0 {
		t := fromUnix(lastUsed)
		a.LastUsedAt = &t
	}
	a.GroupIDs = []int64{}
	a.GroupNames = []string{}
	a.CreatedAt = fromUnix(created)
	a.UpdatedAt = fromUnix(updated)
	return a, nil
}

func (s *Store) hydrateAccounts(accounts []*Account) {
	if len(accounts) == 0 {
		return
	}
	groupNames := map[int64]string{}
	if rows, err := s.db.Query(`SELECT id, name FROM groups`); err == nil {
		for rows.Next() {
			var id int64
			var name string
			if rows.Scan(&id, &name) == nil {
				groupNames[id] = name
			}
		}
		_ = rows.Close()
	}
	proxyMap := map[int64]*Proxy{}
	if rows, err := s.db.Query(`SELECT ` + proxySelectCols + ` FROM proxies`); err == nil {
		for rows.Next() {
			if pr, err := scanProxy(rows); err == nil {
				proxyMap[pr.ID] = pr
			}
		}
		_ = rows.Close()
	}

	// 批量拉取 account_groups，消除 N+1 查询
	placeholders := make([]string, 0, len(accounts))
	idArgs := make([]any, 0, len(accounts))
	for _, a := range accounts {
		if a == nil {
			continue
		}
		placeholders = append(placeholders, "?")
		idArgs = append(idArgs, a.ID)
	}
	groupIDsByAcc := make(map[int64][]int64, len(idArgs))
	if len(idArgs) > 0 {
		q := `SELECT account_id, group_id FROM account_groups WHERE account_id IN (` + strings.Join(placeholders, ",") + `) ORDER BY account_id ASC, group_id ASC`
		if rows, err := s.db.Query(q, idArgs...); err == nil {
			for rows.Next() {
				var aid, gid int64
				if rows.Scan(&aid, &gid) == nil {
					groupIDsByAcc[aid] = append(groupIDsByAcc[aid], gid)
				}
			}
			_ = rows.Close()
		}
	}

	for _, a := range accounts {
		if a == nil {
			continue
		}
		if ids := groupIDsByAcc[a.ID]; len(ids) > 0 {
			names := make([]string, 0, len(ids))
			for _, gid := range ids {
				if n := groupNames[gid]; n != "" {
					names = append(names, n)
				}
			}
			a.GroupIDs = ids
			a.GroupNames = names
			a.GroupID = ids[0]
		}
		if a.ProxyID > 0 {
			if pr, ok := proxyMap[a.ProxyID]; ok {
				a.ProxyName = pr.Name
				if pr.Status == StatusActive {
					a.ProxyURL = pr.BuildURL()
				}
			}
		}
	}
}

func (s *Store) ListAccountsPage(p PageParams) PageResult[*Account] {
	page, pageSize, offset := p.Normalize()
	var where []string
	var args []any
	if q := strings.TrimSpace(p.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, `(lower(a.name) LIKE ? OR lower(a.notes) LIKE ? OR lower(a.email) LIKE ? OR lower(a.account_id) LIKE ?)`)
		args = append(args, like, like, like, like)
	}
	if st := strings.ToLower(strings.TrimSpace(p.Status)); st != "" {
		where = append(where, `a.status = ?`)
		args = append(args, st)
	}
	if plat := strings.ToLower(strings.TrimSpace(p.Platform)); plat != "" {
		where = append(where, `a.platform = ?`)
		args = append(args, plat)
	}
	if p.GroupID > 0 {
		where = append(where, `EXISTS (SELECT 1 FROM account_groups ag WHERE ag.account_id = a.id AND ag.group_id = ?)`)
		args = append(args, p.GroupID)
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	var total int64
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM accounts a`+cond, args...).Scan(&total)

	query := fmt.Sprintf(`SELECT %s FROM accounts a%s ORDER BY a.priority ASC, a.id ASC LIMIT ? OFFSET ?`, accountSelectCols, cond)
	rows, err := s.db.Query(query, append(append([]any{}, args...), pageSize, offset)...)
	if err != nil {
		return NewPageResult([]*Account{}, total, page, pageSize)
	}
	items := make([]*Account, 0)
	for rows.Next() {
		if a, err := scanAccount(rows); err == nil {
			items = append(items, a)
		}
	}
	_ = rows.Close()
	s.hydrateAccounts(items)
	return NewPageResult(items, total, page, pageSize)
}

func (s *Store) ListAccounts() []*Account {
	res := s.ListAccountsPage(PageParams{Page: 1, PageSize: 2000})
	return res.Items
}

const activeBoundProxySQL = `(a.proxy_id <= 0 OR EXISTS (SELECT 1 FROM proxies p WHERE p.id = a.proxy_id AND p.status = 'active'))`

func (s *Store) ListActiveChatGPTAccounts() []*Account {
	rows, err := s.db.Query(
		`SELECT `+accountSelectCols+` FROM accounts a WHERE a.platform = ? AND a.status = ? AND a.schedulable = 1 AND `+activeBoundProxySQL+` ORDER BY a.priority ASC, a.id ASC`,
		PlatformChatGPT, StatusActive,
	)
	if err != nil {
		return []*Account{}
	}
	items := make([]*Account, 0)
	for rows.Next() {
		if a, err := scanAccount(rows); err == nil {
			items = append(items, a)
		}
	}
	_ = rows.Close()
	s.hydrateAccounts(items)
	return items
}

// ListSchedulableAccountsByPlatform 返回指定平台（及可选分组绑定）下所有处于活跃、可调度且未处于 429 冷却期的账号，按 priority 升序排列。
func (s *Store) ListSchedulableAccountsByPlatform(kind string, groupID int64) []*Account {
	plat := normalizePlatform(kind)
	nowUnix := time.Now().Unix()
	var rows *sql.Rows
	var err error
	if groupID > 0 {
		rows, err = s.db.Query(
			`SELECT `+accountSelectCols+` FROM accounts a
			 WHERE a.platform = ? AND a.status = ? AND a.schedulable = 1 AND a.rate_limited_until <= ?
			   AND `+activeBoundProxySQL+`
			   AND (a.group_id = ? OR EXISTS (SELECT 1 FROM account_groups ag WHERE ag.account_id = a.id AND ag.group_id = ?))
			 ORDER BY a.priority ASC, a.id ASC`,
			plat, StatusActive, nowUnix, groupID, groupID,
		)
	} else {
		rows, err = s.db.Query(
			`SELECT `+accountSelectCols+` FROM accounts a
			 WHERE a.platform = ? AND a.status = ? AND a.schedulable = 1 AND a.rate_limited_until <= ?
			   AND `+activeBoundProxySQL+`
			 ORDER BY a.priority ASC, a.id ASC`,
			plat, StatusActive, nowUnix,
		)
	}
	if err != nil {
		return []*Account{}
	}
	items := make([]*Account, 0)
	for rows.Next() {
		if a, err := scanAccount(rows); err == nil {
			items = append(items, a)
		}
	}
	_ = rows.Close()
	s.hydrateAccounts(items)
	return items
}

// HasRateLimitedPlatformAccount 轻量检查指定平台/分组下是否存在活跃但处于 429 冷却期的账号，避免全表拉取。
func (s *Store) HasRateLimitedPlatformAccount(kind string, groupID int64) bool {
	plat := normalizePlatform(kind)
	nowUnix := time.Now().Unix()
	var hit int
	var err error
	if groupID > 0 {
		err = s.db.QueryRow(
			`SELECT 1 FROM accounts a
			 WHERE a.platform = ? AND a.status = ? AND a.schedulable = 1 AND a.rate_limited_until > ?
			   AND `+activeBoundProxySQL+`
			   AND (a.group_id = ? OR EXISTS (SELECT 1 FROM account_groups ag WHERE ag.account_id = a.id AND ag.group_id = ?))
			 LIMIT 1`,
			plat, StatusActive, nowUnix, groupID, groupID,
		).Scan(&hit)
	} else {
		err = s.db.QueryRow(
			`SELECT 1 FROM accounts a
			 WHERE a.platform = ? AND a.status = ? AND a.schedulable = 1 AND a.rate_limited_until > ?
			   AND `+activeBoundProxySQL+`
			 LIMIT 1`,
			plat, StatusActive, nowUnix,
		).Scan(&hit)
	}
	return err == nil && hit == 1
}

func (s *Store) ListProxyAccounts(proxyID int64) []*Account {
	rows, err := s.db.Query(`SELECT `+accountSelectCols+` FROM accounts a WHERE a.proxy_id = ? ORDER BY a.id ASC`, proxyID)
	if err != nil {
		return []*Account{}
	}
	items := make([]*Account, 0)
	for rows.Next() {
		if a, err := scanAccount(rows); err == nil {
			items = append(items, a)
		}
	}
	_ = rows.Close()
	s.hydrateAccounts(items)
	return items
}

func (s *Store) GetAccount(id int64) *Account {
	row := s.db.QueryRow(`SELECT `+accountSelectCols+` FROM accounts a WHERE a.id = ?`, id)
	a, err := scanAccount(row)
	if err != nil {
		return nil
	}
	s.hydrateAccounts([]*Account{a})
	return a
}

func accountCredsJSON(a *Account) string {
	return mustJSON(AccountCredentials{
		AccessToken:  a.AccessToken,
		RefreshToken: a.RefreshToken,
		IDToken:      a.IDToken,
		SessionToken: a.SessionToken,
		AccountID:    a.AccountID,
		TeamUserID:   a.TeamUserID,
		PUID:         a.PUID,
		Email:        a.Email,
		BaseURL:      a.BaseURL,
	})
}

func (s *Store) replaceAccountGroupsTx(tx *sql.Tx, accountID int64, groupIDs []int64, priority int) error {
	if _, err := tx.Exec(`DELETE FROM account_groups WHERE account_id = ?`, accountID); err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, gid := range dedupeIDs(groupIDs) {
		if _, err := tx.Exec(`INSERT INTO account_groups(account_id, group_id, priority, created_at) VALUES(?, ?, ?, ?)`, accountID, gid, priority, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) CreateAccount(in AccountInput) (*Account, error) {
	plat := normalizePlatform(in.Platform)
	access := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(in.AccessToken), "Bearer "))
	if plat == PlatformChatGPT && access == "" {
		return nil, fmt.Errorf("%w: access_token is required", ErrInvalidInput)
	}
	groupIDs := dedupeIDs(in.GroupIDs)
	if len(groupIDs) == 0 && in.GroupID > 0 {
		groupIDs = []int64{in.GroupID}
	}
	if len(groupIDs) == 0 {
		for _, g := range s.ListAllGroups() {
			if g != nil && normalizePlatform(g.Platform) == plat {
				groupIDs = []int64{g.ID}
				break
			}
		}
	}
	for _, gid := range groupIDs {
		g := s.GetGroup(gid)
		if g == nil {
			return nil, fmt.Errorf("%w: group %d not found", ErrInvalidInput, gid)
		}
		if normalizePlatform(g.Platform) != plat {
			return nil, fmt.Errorf("%w: group %q (%d) belongs to platform %s, cannot bind %s account", ErrInvalidInput, g.Name, gid, g.Platform, plat)
		}
	}
	if in.ProxyID > 0 && s.GetProxy(in.ProxyID) == nil {
		return nil, fmt.Errorf("%w: proxy %d not found", ErrInvalidInput, in.ProxyID)
	}
	expiresAt := in.ExpiresAt
	if expiresAt <= 0 && access != "" {
		expiresAt = jwtExpiry(access)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		if e := strings.TrimSpace(in.Email); e != "" {
			name = e
		} else {
			name = fmt.Sprintf("%s-%s", plat, RandomToken(3))
		}
	}
	accType := strings.ToLower(strings.TrimSpace(in.Type))
	if accType == "" {
		accType = "oauth"
	}
	concurrency := in.Concurrency
	if concurrency <= 0 {
		concurrency = 3
	}
	priority := in.Priority
	if priority <= 0 {
		priority = 50
	}
	rate := in.RateMultiplier
	if rate <= 0 {
		rate = 1.0
	}
	sched := 1
	if in.Schedulable != nil && !*in.Schedulable {
		sched = 0
	}
	status := normalizeStatus(in.Status, StatusActive)
	if status == StatusDisabled {
		status = StatusInactive
	}
	primaryGroup := int64(0)
	if len(groupIDs) > 0 {
		primaryGroup = groupIDs[0]
	}
	a := &Account{
		AccessToken:  access,
		RefreshToken: strings.TrimSpace(in.RefreshToken),
		IDToken:      strings.TrimSpace(in.IDToken),
		SessionToken: strings.TrimSpace(in.SessionToken),
		AccountID:    strings.TrimSpace(in.AccountID),
		TeamUserID:   strings.TrimSpace(in.TeamUserID),
		PUID:         strings.TrimSpace(in.PUID),
		Email:        strings.TrimSpace(in.Email),
		BaseURL:      strings.TrimSpace(in.BaseURL),
	}
	extra := in.Extra
	if extra == nil {
		extra = map[string]string{}
	}
	now := time.Now().Unix()

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.Exec(
		`INSERT INTO accounts(name, notes, platform, type, group_id, credentials, access_token, refresh_token, id_token, account_id, team_user_id, puid, email, base_url, extra, proxy_id, concurrency, priority, rate_multiplier, schedulable, status, error_message, expires_at, rate_limited_until, last_used_at, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, 0, 0, ?, ?)`,
		name, strings.TrimSpace(in.Notes), plat, accType, primaryGroup, accountCredsJSON(a),
		a.AccessToken, a.RefreshToken, a.IDToken, a.AccountID, a.TeamUserID, a.PUID, a.Email, a.BaseURL,
		mustJSON(extra), in.ProxyID, concurrency, priority, rate, sched, status, expiresAt, now, now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	if err := s.replaceAccountGroupsTx(tx, id, groupIDs, priority); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	go s.notifySync()
	return s.GetAccount(id), nil
}

func (s *Store) UpdateAccount(id int64, upd AccountUpdate) (*Account, error) {
	a := s.GetAccount(id)
	if a == nil {
		return nil, fmt.Errorf("%w: account %d", ErrNotFound, id)
	}
	if upd.Name != nil && strings.TrimSpace(*upd.Name) != "" {
		a.Name = strings.TrimSpace(*upd.Name)
	}
	if upd.Notes != nil {
		a.Notes = strings.TrimSpace(*upd.Notes)
	}
	if upd.Platform != nil && strings.TrimSpace(*upd.Platform) != "" {
		a.Platform = normalizePlatform(*upd.Platform)
	}
	if upd.Type != nil && strings.TrimSpace(*upd.Type) != "" {
		a.Type = strings.ToLower(strings.TrimSpace(*upd.Type))
	}
	groupIDs := a.GroupIDs
	groupChanged := false
	if upd.GroupIDs != nil {
		groupIDs = dedupeIDs(*upd.GroupIDs)
		groupChanged = true
	} else if upd.GroupID != nil && *upd.GroupID > 0 {
		groupIDs = []int64{*upd.GroupID}
		groupChanged = true
	}
	if groupChanged || upd.Platform != nil {
		for _, gid := range groupIDs {
			g := s.GetGroup(gid)
			if g == nil {
				return nil, fmt.Errorf("%w: group %d not found", ErrInvalidInput, gid)
			}
			if normalizePlatform(g.Platform) != a.Platform {
				return nil, fmt.Errorf("%w: group %q (%d) belongs to platform %s, cannot bind %s account", ErrInvalidInput, g.Name, gid, g.Platform, a.Platform)
			}
		}
	}
	if upd.ProxyID != nil {
		if *upd.ProxyID > 0 && s.GetProxy(*upd.ProxyID) == nil {
			return nil, fmt.Errorf("%w: proxy %d not found", ErrInvalidInput, *upd.ProxyID)
		}
		a.ProxyID = *upd.ProxyID
	}
	if upd.AccessToken != nil && strings.TrimSpace(*upd.AccessToken) != "" {
		a.AccessToken = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(*upd.AccessToken), "Bearer "))
		if upd.ExpiresAt == nil {
			if exp := jwtExpiry(a.AccessToken); exp > 0 {
				a.ExpiresAt = exp
			}
		}
	}
	if upd.RefreshToken != nil && strings.TrimSpace(*upd.RefreshToken) != "" {
		a.RefreshToken = strings.TrimSpace(*upd.RefreshToken)
	}
	if upd.IDToken != nil && strings.TrimSpace(*upd.IDToken) != "" {
		a.IDToken = strings.TrimSpace(*upd.IDToken)
	}
	if upd.SessionToken != nil && strings.TrimSpace(*upd.SessionToken) != "" {
		a.SessionToken = strings.TrimSpace(*upd.SessionToken)
	}
	if upd.AccountID != nil {
		a.AccountID = strings.TrimSpace(*upd.AccountID)
	}
	if upd.TeamUserID != nil {
		a.TeamUserID = strings.TrimSpace(*upd.TeamUserID)
	}
	if upd.PUID != nil {
		a.PUID = strings.TrimSpace(*upd.PUID)
	}
	if upd.Email != nil {
		a.Email = strings.TrimSpace(*upd.Email)
	}
	if upd.BaseURL != nil {
		a.BaseURL = strings.TrimSpace(*upd.BaseURL)
	}
	if upd.Extra != nil {
		a.Extra = upd.Extra
	}
	if upd.Concurrency != nil && *upd.Concurrency > 0 {
		a.Concurrency = *upd.Concurrency
	}
	if upd.Priority != nil && *upd.Priority > 0 {
		a.Priority = *upd.Priority
	}
	if upd.RateMultiplier != nil && *upd.RateMultiplier > 0 {
		a.RateMultiplier = *upd.RateMultiplier
	}
	if upd.Schedulable != nil {
		a.Schedulable = *upd.Schedulable
	}
	if upd.Status != nil {
		st := normalizeStatus(*upd.Status, a.Status)
		if st == StatusDisabled {
			st = StatusInactive
		}
		a.Status = st
		if st == StatusActive {
			a.RateLimitedUntil = 0
			a.ErrorMessage = ""
		}
	}
	if upd.ExpiresAt != nil {
		a.ExpiresAt = *upd.ExpiresAt
	}
	primaryGroup := int64(0)
	if len(groupIDs) > 0 {
		primaryGroup = groupIDs[0]
	}
	sched := 0
	if a.Schedulable {
		sched = 1
	}
	now := time.Now().Unix()

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(
		`UPDATE accounts SET name=?, notes=?, platform=?, type=?, group_id=?, credentials=?, access_token=?, refresh_token=?, id_token=?, account_id=?, team_user_id=?, puid=?, email=?, base_url=?, extra=?, proxy_id=?, concurrency=?, priority=?, rate_multiplier=?, schedulable=?, status=?, error_message=?, expires_at=?, rate_limited_until=?, updated_at=? WHERE id=?`,
		a.Name, a.Notes, a.Platform, a.Type, primaryGroup, accountCredsJSON(a),
		a.AccessToken, a.RefreshToken, a.IDToken, a.AccountID, a.TeamUserID, a.PUID, a.Email, a.BaseURL,
		mustJSON(a.Extra), a.ProxyID, a.Concurrency, a.Priority, a.RateMultiplier, sched, a.Status, a.ErrorMessage, a.ExpiresAt, a.RateLimitedUntil, now, id,
	); err != nil {
		return nil, err
	}
	if groupChanged {
		if err := s.replaceAccountGroupsTx(tx, id, groupIDs, a.Priority); err != nil {
			return nil, err
		}
	} else if upd.Priority != nil {
		if _, err := tx.Exec(`UPDATE account_groups SET priority = ? WHERE account_id = ?`, a.Priority, id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	go s.notifySync()
	return s.GetAccount(id), nil
}

func (s *Store) DeleteAccount(id int64) error {
	if s.GetAccount(id) == nil {
		return fmt.Errorf("%w: account %d", ErrNotFound, id)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, _ = tx.Exec(`DELETE FROM account_groups WHERE account_id = ?`, id)
	if _, err := tx.Exec(`DELETE FROM accounts WHERE id = ?`, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	go s.notifySync()
	return nil
}

func (s *Store) BatchDeleteAccounts(ids []int64) (int64, error) {
	var n int64
	for _, id := range dedupeIDs(ids) {
		if err := s.DeleteAccount(id); err == nil {
			n++
		}
	}
	return n, nil
}

func (s *Store) BatchUpdateAccounts(ids []int64, upd AccountBatchUpdate) (int64, error) {
	var n int64
	for _, id := range dedupeIDs(ids) {
		_, err := s.UpdateAccount(id, AccountUpdate{
			GroupIDs:    upd.GroupIDs,
			ProxyID:     upd.ProxyID,
			Priority:    upd.Priority,
			Concurrency: upd.Concurrency,
			Schedulable: upd.Schedulable,
			Status:      upd.Status,
		})
		if err == nil {
			n++
		}
	}
	return n, nil
}

func (s *Store) UpdateAccountTokens(id int64, accessToken, refreshToken, idToken string, expiresAt int64) error {
	a := s.GetAccount(id)
	if a == nil {
		return fmt.Errorf("%w: account %d", ErrNotFound, id)
	}
	if v := strings.TrimPrefix(strings.TrimSpace(accessToken), "Bearer "); v != "" {
		a.AccessToken = v
	}
	if v := strings.TrimSpace(refreshToken); v != "" {
		a.RefreshToken = v
	}
	if v := strings.TrimSpace(idToken); v != "" {
		a.IDToken = v
	}
	if expiresAt > 0 {
		a.ExpiresAt = expiresAt
	}
	nextStatus := a.Status
	nextErrMsg := a.ErrorMessage
	if nextStatus != StatusInactive && nextStatus != StatusDisabled {
		nextStatus = StatusActive
		nextErrMsg = ""
	}
	now := time.Now().Unix()
	if _, err := s.db.Exec(
		`UPDATE accounts SET credentials=?, access_token=?, refresh_token=?, id_token=?, expires_at=?, status=?, error_message=?, updated_at=? WHERE id=?`,
		accountCredsJSON(a), a.AccessToken, a.RefreshToken, a.IDToken, a.ExpiresAt, nextStatus, nextErrMsg, now, id,
	); err != nil {
		return err
	}
	go s.notifySync()
	return nil
}

func (s *Store) UpdateAccountSessionTokens(id int64, accessToken, sessionToken string, expiresAt int64) error {
	a := s.GetAccount(id)
	if a == nil {
		return fmt.Errorf("%w: account %d", ErrNotFound, id)
	}
	if v := strings.TrimPrefix(strings.TrimSpace(accessToken), "Bearer "); v != "" {
		a.AccessToken = v
	}
	if v := strings.TrimSpace(sessionToken); v != "" {
		a.SessionToken = v
	}
	if expiresAt > 0 {
		a.ExpiresAt = expiresAt
	}
	nextStatus := a.Status
	nextErrMsg := a.ErrorMessage
	if nextStatus != StatusInactive && nextStatus != StatusDisabled {
		nextStatus = StatusActive
		nextErrMsg = ""
	}
	now := time.Now().Unix()
	if _, err := s.db.Exec(
		`UPDATE accounts SET credentials=?, access_token=?, expires_at=?, status=?, error_message=?, updated_at=? WHERE id=?`,
		accountCredsJSON(a), a.AccessToken, a.ExpiresAt, nextStatus, nextErrMsg, now, id,
	); err != nil {
		return err
	}
	go s.notifySync()
	return nil
}

func (s *Store) FindChatGPTAccountByIdentity(accountID, email string) *Account {
	accountID = strings.TrimSpace(accountID)
	email = strings.ToLower(strings.TrimSpace(email))
	if accountID == "" && email == "" {
		return nil
	}
	if accountID != "" {
		var id int64
		err := s.db.QueryRow(
			`SELECT id FROM accounts
			 WHERE platform = ?
			   AND (lower(trim(COALESCE(json_extract(credentials, '$.account_id'), ''))) = lower(?)
			        OR lower(trim(account_id)) = lower(?))
			 ORDER BY id ASC LIMIT 1`,
			PlatformChatGPT, accountID, accountID,
		).Scan(&id)
		if err == nil && id > 0 {
			return s.GetAccount(id)
		}
		if email != "" {
			// Only fall back to email when the existing account record has NO account_id yet (legacy record),
			// preventing Personal and Team workspace accounts under the same email from overwriting each other.
			err = s.db.QueryRow(
				`SELECT id FROM accounts
				 WHERE platform = ?
				   AND trim(COALESCE(json_extract(credentials, '$.account_id'), '')) = ''
				   AND trim(account_id) = ''
				   AND (lower(trim(COALESCE(json_extract(credentials, '$.email'), ''))) = ?
				        OR lower(trim(email)) = ?)
				 ORDER BY id ASC LIMIT 1`,
				PlatformChatGPT, email, email,
			).Scan(&id)
			if err == nil && id > 0 {
				return s.GetAccount(id)
			}
		}
		return nil
	}

	var id int64
	err := s.db.QueryRow(
		`SELECT id FROM accounts
		 WHERE platform = ?
		   AND (lower(trim(COALESCE(json_extract(credentials, '$.email'), ''))) = ?
		        OR lower(trim(email)) = ?)
		 ORDER BY id ASC LIMIT 1`,
		PlatformChatGPT, email, email,
	).Scan(&id)
	if err == nil && id > 0 {
		return s.GetAccount(id)
	}
	return nil
}

func (s *Store) SetAccountRateLimit(id int64, until int64) {
	_, _ = s.db.Exec(`UPDATE accounts SET rate_limited_until=?, updated_at=? WHERE id=?`, until, time.Now().Unix(), id)
}

func (s *Store) ClearAccountRateLimit(id int64) (*Account, error) {
	if s.GetAccount(id) == nil {
		return nil, fmt.Errorf("%w: account %d", ErrNotFound, id)
	}
	_, err := s.db.Exec(`UPDATE accounts SET rate_limited_until=0, updated_at=? WHERE id=?`, time.Now().Unix(), id)
	if err != nil {
		return nil, err
	}
	go s.notifySync()
	return s.GetAccount(id), nil
}

func (s *Store) SetAccountError(id int64, msg string) {
	_, _ = s.db.Exec(`UPDATE accounts SET status=?, error_message=?, updated_at=? WHERE id=?`, StatusError, strings.TrimSpace(msg), time.Now().Unix(), id)
	go s.notifySync()
}

func (s *Store) ClearAccountError(id int64) (*Account, error) {
	if s.GetAccount(id) == nil {
		return nil, fmt.Errorf("%w: account %d", ErrNotFound, id)
	}
	_, err := s.db.Exec(`UPDATE accounts SET status=?, error_message='', updated_at=? WHERE id=?`, StatusActive, time.Now().Unix(), id)
	if err != nil {
		return nil, err
	}
	go s.notifySync()
	return s.GetAccount(id), nil
}

func (s *Store) SetAccountSchedulable(id int64, sched bool) (*Account, error) {
	if s.GetAccount(id) == nil {
		return nil, fmt.Errorf("%w: account %d", ErrNotFound, id)
	}
	v := 0
	if sched {
		v = 1
	}
	_, err := s.db.Exec(`UPDATE accounts SET schedulable=?, updated_at=? WHERE id=?`, v, time.Now().Unix(), id)
	if err != nil {
		return nil, err
	}
	go s.notifySync()
	return s.GetAccount(id), nil
}

func (s *Store) TouchAccountLastUsed(id int64) {
	if id <= 0 {
		return
	}
	_, _ = s.db.Exec(`UPDATE accounts SET last_used_at=? WHERE id=?`, time.Now().Unix(), id)
}
