package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const apiKeySelectCols = `k.id, k.user_id, COALESCE(u.username,''), COALESCE(u.email,''), k.group_id, COALESCE(g.name,''), k.name, k.key, k.status, k.ip_whitelist, k.ip_blacklist, k.quota, k.quota_used, k.quota_tokens, k.used_tokens, k.rate_limit_5h, k.rate_limit_1d, k.rate_limit_7d, k.expires_at, k.last_used_at, k.created_at, k.updated_at`

func scanAPIKey(scanner interface{ Scan(...any) error }) (*APIKey, error) {
	k := &APIKey{}
	var wlJSON, blJSON string
	var exp, lastUsed, created, updated int64
	if err := scanner.Scan(
		&k.ID, &k.UserID, &k.Username, &k.UserEmail, &k.GroupID, &k.GroupName,
		&k.Name, &k.Key, &k.Status, &wlJSON, &blJSON, &k.Quota, &k.QuotaUsed,
		&k.QuotaTokens, &k.UsedTokens, &k.RateLimit5h, &k.RateLimit1d, &k.RateLimit7d,
		&exp, &lastUsed, &created, &updated,
	); err != nil {
		return nil, err
	}
	k.IPWhitelist = []string{}
	k.IPBlacklist = []string{}
	if wlJSON != "" && wlJSON != "null" {
		_ = json.Unmarshal([]byte(wlJSON), &k.IPWhitelist)
	}
	if blJSON != "" && blJSON != "null" {
		_ = json.Unmarshal([]byte(blJSON), &k.IPBlacklist)
	}
	if k.IPWhitelist == nil {
		k.IPWhitelist = []string{}
	}
	if k.IPBlacklist == nil {
		k.IPBlacklist = []string{}
	}
	if exp > 0 {
		t := fromUnix(exp)
		k.ExpiresAt = &t
	}
	if lastUsed > 0 {
		t := fromUnix(lastUsed)
		k.LastUsedAt = &t
	}
	k.CreatedAt = fromUnix(created)
	k.UpdatedAt = fromUnix(updated)
	return k, nil
}

func (s *Store) ListAPIKeysPage(p PageParams) PageResult[*APIKey] {
	page, pageSize, offset := p.Normalize()
	var where []string
	var args []any
	if p.UserID > 0 {
		where = append(where, `k.user_id = ?`)
		args = append(args, p.UserID)
	}
	if p.GroupID > 0 {
		where = append(where, `k.group_id = ?`)
		args = append(args, p.GroupID)
	}
	if st := strings.ToLower(strings.TrimSpace(p.Status)); st != "" {
		where = append(where, `k.status = ?`)
		args = append(args, st)
	}
	if q := strings.TrimSpace(p.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, `(lower(k.name) LIKE ? OR lower(k.key) LIKE ? OR lower(COALESCE(u.email,'')) LIKE ?)`)
		args = append(args, like, like, like)
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	joinClause := ` FROM api_keys k LEFT JOIN users u ON u.id = k.user_id LEFT JOIN groups g ON g.id = k.group_id`
	var total int64
	_ = s.db.QueryRow(`SELECT COUNT(*)`+joinClause+cond, args...).Scan(&total)

	rows, err := s.db.Query(
		`SELECT `+apiKeySelectCols+joinClause+cond+` ORDER BY k.id DESC LIMIT ? OFFSET ?`,
		append(append([]any{}, args...), pageSize, offset)...,
	)
	if err != nil {
		return NewPageResult([]*APIKey{}, total, page, pageSize)
	}
	defer rows.Close()
	items := make([]*APIKey, 0)
	for rows.Next() {
		if k, err := scanAPIKey(rows); err == nil {
			items = append(items, k)
		}
	}
	return NewPageResult(items, total, page, pageSize)
}

func (s *Store) ListAPIKeys() []*APIKey {
	return s.ListAPIKeysPage(PageParams{Page: 1, PageSize: 2000}).Items
}

func (s *Store) ListAPIKeysByUser(userID int64) []*APIKey {
	return s.ListAPIKeysPage(PageParams{Page: 1, PageSize: 1000, UserID: userID}).Items
}

func (s *Store) GetAPIKey(id int64) *APIKey {
	row := s.db.QueryRow(`SELECT `+apiKeySelectCols+` FROM api_keys k LEFT JOIN users u ON u.id = k.user_id LEFT JOIN groups g ON g.id = k.group_id WHERE k.id = ?`, id)
	k, err := scanAPIKey(row)
	if err != nil {
		return nil
	}
	return k
}

func (s *Store) FindAPIKey(key string) *APIKey {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	row := s.db.QueryRow(`SELECT `+apiKeySelectCols+` FROM api_keys k LEFT JOIN users u ON u.id = k.user_id LEFT JOIN groups g ON g.id = k.group_id WHERE k.key = ?`, key)
	k, err := scanAPIKey(row)
	if err != nil {
		return nil
	}
	return k
}

func cleanStringList(items []string) []string {
	out := make([]string, 0, len(items))
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (s *Store) CreateAPIKey(in APIKeyInput) (*APIKey, error) {
	if in.UserID <= 0 || s.GetUser(in.UserID) == nil {
		return nil, fmt.Errorf("%w: valid user_id is required", ErrInvalidInput)
	}
	if in.GroupID <= 0 || s.GetGroup(in.GroupID) == nil {
		return nil, fmt.Errorf("%w: valid group_id (>0) is required", ErrInvalidInput)
	}
	keyVal := strings.TrimSpace(in.CustomKey)
	if keyVal == "" {
		keyVal = NewAPIKeyString()
	} else {
		if len(keyVal) < 16 {
			return nil, fmt.Errorf("%w: custom key must be at least 16 characters", ErrInvalidInput)
		}
		if !strings.HasPrefix(keyVal, "sk-") {
			keyVal = "sk-" + keyVal
		}
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "key-" + RandomToken(3)
	}
	st := normalizeStatus(in.Status, StatusActive)
	if st == StatusDisabled {
		st = StatusInactive
	}
	var exp int64
	if in.ExpiresAt != nil {
		exp = in.ExpiresAt.Unix()
	} else if in.ExpiresInDays > 0 {
		exp = time.Now().AddDate(0, 0, in.ExpiresInDays).Unix()
	}
	now := time.Now().Unix()

	res, err := s.db.Exec(
		`INSERT INTO api_keys(user_id, group_id, name, key, status, ip_whitelist, ip_blacklist, quota, quota_used, quota_tokens, used_tokens, rate_limit_5h, rate_limit_1d, rate_limit_7d, expires_at, last_used_at, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, 0, ?, 0, ?, ?, ?, ?, 0, ?, ?)`,
		in.UserID, in.GroupID, name, keyVal, st,
		mustJSON(cleanStringList(in.IPWhitelist)), mustJSON(cleanStringList(in.IPBlacklist)),
		maxFloat0(in.Quota), maxInt640(in.QuotaTokens),
		maxFloat0(in.RateLimit5h), maxFloat0(in.RateLimit1d), maxFloat0(in.RateLimit7d),
		exp, now, now,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("%w: api key already exists", ErrConflict)
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetAPIKey(id), nil
}

func (s *Store) UpdateAPIKey(id int64, upd APIKeyUpdate) (*APIKey, error) {
	k := s.GetAPIKey(id)
	if k == nil {
		return nil, fmt.Errorf("%w: api key %d", ErrNotFound, id)
	}
	if upd.Name != nil && strings.TrimSpace(*upd.Name) != "" {
		k.Name = strings.TrimSpace(*upd.Name)
	}
	if upd.GroupID != nil {
		if *upd.GroupID <= 0 || s.GetGroup(*upd.GroupID) == nil {
			return nil, fmt.Errorf("%w: valid group_id (>0) is required", ErrInvalidInput)
		}
		k.GroupID = *upd.GroupID
	}
	if upd.Status != nil {
		st := normalizeStatus(*upd.Status, k.Status)
		if st == StatusDisabled {
			st = StatusInactive
		}
		k.Status = st
	}
	if upd.IPWhitelist != nil {
		k.IPWhitelist = cleanStringList(*upd.IPWhitelist)
	}
	if upd.IPBlacklist != nil {
		k.IPBlacklist = cleanStringList(*upd.IPBlacklist)
	}
	if upd.Quota != nil {
		k.Quota = maxFloat0(*upd.Quota)
	}
	if upd.QuotaTokens != nil {
		k.QuotaTokens = maxInt640(*upd.QuotaTokens)
	}
	if upd.RateLimit5h != nil {
		k.RateLimit5h = maxFloat0(*upd.RateLimit5h)
	}
	if upd.RateLimit1d != nil {
		k.RateLimit1d = maxFloat0(*upd.RateLimit1d)
	}
	if upd.RateLimit7d != nil {
		k.RateLimit7d = maxFloat0(*upd.RateLimit7d)
	}
	if upd.ClearExpiry != nil && *upd.ClearExpiry {
		k.ExpiresAt = nil
	} else if upd.ExpiresAt != nil {
		k.ExpiresAt = upd.ExpiresAt
	}
	resetQuota := 0
	resetTokens := 0
	if upd.ResetQuota != nil && *upd.ResetQuota {
		resetQuota = 1
	}
	if upd.ResetUsage != nil && *upd.ResetUsage {
		resetQuota = 1
		resetTokens = 1
	}
	var exp int64
	if k.ExpiresAt != nil {
		exp = k.ExpiresAt.Unix()
	}
	if _, err := s.db.Exec(
		`UPDATE api_keys SET group_id=?, name=?, status=?, ip_whitelist=?, ip_blacklist=?, quota=?,
		 quota_used = CASE WHEN ? = 1 THEN 0 ELSE quota_used END,
		 quota_tokens=?,
		 used_tokens = CASE WHEN ? = 1 THEN 0 ELSE used_tokens END,
		 rate_limit_5h=?, rate_limit_1d=?, rate_limit_7d=?, expires_at=?, updated_at=? WHERE id=?`,
		k.GroupID, k.Name, k.Status, mustJSON(k.IPWhitelist), mustJSON(k.IPBlacklist),
		k.Quota, resetQuota, k.QuotaTokens, resetTokens, k.RateLimit5h, k.RateLimit1d, k.RateLimit7d,
		exp, time.Now().Unix(), id,
	); err != nil {
		return nil, err
	}
	return s.GetAPIKey(id), nil
}

func (s *Store) ResetAPIKeyValue(id int64) (*APIKey, error) {
	if s.GetAPIKey(id) == nil {
		return nil, fmt.Errorf("%w: api key %d", ErrNotFound, id)
	}
	nextKey := NewAPIKeyString()
	if _, err := s.db.Exec(`UPDATE api_keys SET key = ?, updated_at = ? WHERE id = ?`, nextKey, time.Now().Unix(), id); err != nil {
		return nil, err
	}
	return s.GetAPIKey(id), nil
}

func (s *Store) DeleteAPIKey(id int64) error {
	res, err := s.db.Exec(`DELETE FROM api_keys WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("%w: api key %d", ErrNotFound, id)
	}
	return nil
}

func (s *Store) AddAPIKeyUsage(id int64, tokens int64) {
	if id <= 0 || tokens <= 0 {
		return
	}
	now := time.Now().Unix()
	_, _ = s.db.Exec(`UPDATE api_keys SET used_tokens = used_tokens + ?, last_used_at = ?, updated_at = ? WHERE id = ?`, tokens, now, now, id)
}

func maxFloat0(v float64) float64 {
	if v < 0 {
		return 0
	}
	return v
}

func maxInt640(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}
