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
	for _, p := range s.ListAllProxies() {
		proxyMap[p.ID] = p
	}
	for _, a := range accounts {
		if a == nil {
			continue
		}
		if rows, err := s.db.Query(`SELECT group_id FROM account_groups WHERE account_id = ? ORDER BY group_id ASC`, a.ID); err == nil {
			ids := make([]int64, 0)
			names := make([]string, 0)
			for rows.Next() {
				var gid int64
				if rows.Scan(&gid) == nil {
					ids = append(ids, gid)
					if n := groupNames[gid]; n != "" {
						names = append(names, n)
					}
				}
			}
			_ = rows.Close()
			a.GroupIDs = ids
			a.GroupNames = names
			if len(ids) > 0 {
				a.GroupID = ids[0]
			}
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
		where = append(where, `(lower(a.name) LIKE ? OR lower(a.notes) LIKE ? OR lower(a.credentials) LIKE ?)`)
		args = append(args, like, like, like)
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
	defer rows.Close()
	items := make([]*Account, 0)
	for rows.Next() {
		if a, err := scanAccount(rows); err == nil {
			items = append(items, a)
		}
	}
	s.hydrateAccounts(items)
	return NewPageResult(items, total, page, pageSize)
}

func (s *Store) ListAccounts() []*Account {
	res := s.ListAccountsPage(PageParams{Page: 1, PageSize: 2000})
	return res.Items
}

func (s *Store) ListActiveChatGPTAccounts() []*Account {
	rows, err := s.db.Query(
		`SELECT `+accountSelectCols+` FROM accounts a WHERE a.platform = ? AND a.status = ? AND a.schedulable = 1 ORDER BY a.priority ASC, a.id ASC`,
		PlatformChatGPT, StatusActive,
	)
	if err != nil {
		return []*Account{}
	}
	defer rows.Close()
	items := make([]*Account, 0)
	for rows.Next() {
		if a, err := scanAccount(rows); err == nil {
			items = append(items, a)
		}
	}
	s.hydrateAccounts(items)
	return items
}

func (s *Store) ListProxyAccounts(proxyID int64) []*Account {
	rows, err := s.db.Query(`SELECT `+accountSelectCols+` FROM accounts a WHERE a.proxy_id = ? ORDER BY a.id ASC`, proxyID)
	if err != nil {
		return []*Account{}
	}
	defer rows.Close()
	items := make([]*Account, 0)
	for rows.Next() {
		if a, err := scanAccount(rows); err == nil {
			items = append(items, a)
		}
	}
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
	access := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(in.AccessToken), "Bearer "))
	if access == "" {
		return nil, fmt.Errorf("%w: access_token is required", ErrInvalidInput)
	}
	plat := normalizePlatform(in.Platform)
	groupIDs := dedupeIDs(in.GroupIDs)
	if len(groupIDs) == 0 && in.GroupID > 0 {
		groupIDs = []int64{in.GroupID}
	}
	if len(groupIDs) == 0 {
		all := s.ListAllGroups()
		if len(all) > 0 {
			groupIDs = []int64{all[0].ID}
		}
	}
	for _, gid := range groupIDs {
		if s.GetGroup(gid) == nil {
			return nil, fmt.Errorf("%w: group %d not found", ErrInvalidInput, gid)
		}
	}
	if in.ProxyID > 0 && s.GetProxy(in.ProxyID) == nil {
		return nil, fmt.Errorf("%w: proxy %d not found", ErrInvalidInput, in.ProxyID)
	}
	expiresAt := in.ExpiresAt
	if expiresAt <= 0 {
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
	if groupChanged {
		for _, gid := range groupIDs {
			if s.GetGroup(gid) == nil {
				return nil, fmt.Errorf("%w: group %d not found", ErrInvalidInput, gid)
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
	now := time.Now().Unix()
	if _, err := s.db.Exec(
		`UPDATE accounts SET credentials=?, access_token=?, refresh_token=?, id_token=?, expires_at=?, status=?, error_message='', updated_at=? WHERE id=?`,
		accountCredsJSON(a), a.AccessToken, a.RefreshToken, a.IDToken, a.ExpiresAt, StatusActive, now, id,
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
	now := time.Now().Unix()
	if _, err := s.db.Exec(
		`UPDATE accounts SET credentials=?, access_token=?, expires_at=?, status=?, error_message='', updated_at=? WHERE id=?`,
		accountCredsJSON(a), a.AccessToken, a.ExpiresAt, StatusActive, now, id,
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
	for _, a := range s.ListAccounts() {
		if a.Platform != PlatformChatGPT {
			continue
		}
		if accountID != "" && strings.EqualFold(strings.TrimSpace(a.AccountID), accountID) {
			return a
		}
		if email != "" && strings.EqualFold(strings.TrimSpace(a.Email), email) {
			return a
		}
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
