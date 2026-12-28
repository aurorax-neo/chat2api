package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

const sqliteSchema = `
CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY, username TEXT UNIQUE NOT NULL, email TEXT DEFAULT '', password_hash TEXT DEFAULT '',
  role TEXT DEFAULT 'user', status TEXT DEFAULT 'active', notes TEXT DEFAULT '',
  balance_tokens INTEGER DEFAULT 0, used_tokens INTEGER DEFAULT 0,
  created_at INTEGER DEFAULT 0, updated_at INTEGER DEFAULT 0
);
CREATE TABLE IF NOT EXISTS sessions (
  token TEXT PRIMARY KEY, user_id INTEGER, expires_at INTEGER, created_at INTEGER
);
CREATE TABLE IF NOT EXISTS proxies (
  id INTEGER PRIMARY KEY, name TEXT DEFAULT '', url TEXT DEFAULT '', status TEXT DEFAULT 'active',
  last_check_at INTEGER DEFAULT 0, last_ok INTEGER DEFAULT 0, latency_ms INTEGER DEFAULT 0
);
CREATE TABLE IF NOT EXISTS groups (
  id INTEGER PRIMARY KEY, name TEXT UNIQUE NOT NULL, platform TEXT DEFAULT 'chatgpt', description TEXT DEFAULT '',
  status TEXT DEFAULT 'active', model_allowlist TEXT DEFAULT '[]', rpm INTEGER DEFAULT 0,
  created_at INTEGER DEFAULT 0, updated_at INTEGER DEFAULT 0
);
CREATE TABLE IF NOT EXISTS accounts (
  id INTEGER PRIMARY KEY, name TEXT DEFAULT '', platform TEXT DEFAULT 'chatgpt', group_id INTEGER DEFAULT 0,
  access_token TEXT DEFAULT '', refresh_token TEXT DEFAULT '', id_token TEXT DEFAULT '',
  account_id TEXT DEFAULT '', team_user_id TEXT DEFAULT '', puid TEXT DEFAULT '', email TEXT DEFAULT '',
  type TEXT DEFAULT '', base_url TEXT DEFAULT '', extra TEXT DEFAULT '{}', proxy_id INTEGER DEFAULT 0,
  priority INTEGER DEFAULT 0, status TEXT DEFAULT 'active', expires_at INTEGER DEFAULT 0,
  rate_limited_until INTEGER DEFAULT 0, last_used_at INTEGER DEFAULT 0, created_at INTEGER DEFAULT 0, updated_at INTEGER DEFAULT 0
);
CREATE TABLE IF NOT EXISTS api_keys (
  id INTEGER PRIMARY KEY, name TEXT DEFAULT '', key TEXT UNIQUE NOT NULL, user_id INTEGER DEFAULT 0,
  group_id INTEGER DEFAULT 0, status TEXT DEFAULT 'active', expires_at INTEGER DEFAULT 0,
  quota_tokens INTEGER DEFAULT 0, used_tokens INTEGER DEFAULT 0, last_used_at INTEGER DEFAULT 0,
  created_at INTEGER DEFAULT 0, updated_at INTEGER DEFAULT 0
);
CREATE TABLE IF NOT EXISTS audits (
  id INTEGER PRIMARY KEY, time INTEGER DEFAULT 0, actor TEXT DEFAULT '', action TEXT DEFAULT '',
  target TEXT DEFAULT '', detail TEXT DEFAULT ''
);
CREATE TABLE IF NOT EXISTS plans (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, description TEXT DEFAULT '', price_cents INTEGER DEFAULT 0,
  token_quota INTEGER DEFAULT 0, duration_days INTEGER DEFAULT 30, status TEXT DEFAULT 'active',
  created_at INTEGER DEFAULT 0, updated_at INTEGER DEFAULT 0
);
CREATE TABLE IF NOT EXISTS subscriptions (
  id INTEGER PRIMARY KEY, user_id INTEGER DEFAULT 0, plan_id INTEGER DEFAULT 0, status TEXT DEFAULT 'active',
  token_quota INTEGER DEFAULT 0, used_tokens INTEGER DEFAULT 0, start_at INTEGER DEFAULT 0, end_at INTEGER DEFAULT 0,
  created_at INTEGER DEFAULT 0, updated_at INTEGER DEFAULT 0
);
CREATE TABLE IF NOT EXISTS orders (
  id INTEGER PRIMARY KEY, order_no TEXT UNIQUE NOT NULL, user_id INTEGER DEFAULT 0, plan_id INTEGER DEFAULT 0,
  amount_cents INTEGER DEFAULT 0, status TEXT DEFAULT 'pending', payment_method TEXT DEFAULT 'mock',
  paid_at INTEGER DEFAULT 0, remark TEXT DEFAULT '', created_at INTEGER DEFAULT 0, updated_at INTEGER DEFAULT 0
);
CREATE TABLE IF NOT EXISTS redeem_codes (
  id INTEGER PRIMARY KEY, code TEXT UNIQUE NOT NULL, plan_id INTEGER DEFAULT 0, tokens INTEGER DEFAULT 0,
  days INTEGER DEFAULT 0, batch TEXT DEFAULT '', status TEXT DEFAULT 'unused', used_by_user_id INTEGER DEFAULT 0,
  used_at INTEGER DEFAULT 0, expires_at INTEGER DEFAULT 0, created_at INTEGER DEFAULT 0, updated_at INTEGER DEFAULT 0
);
CREATE TABLE IF NOT EXISTS monitors (
  id INTEGER PRIMARY KEY, name TEXT DEFAULT '', platform TEXT DEFAULT 'chatgpt', group_id INTEGER DEFAULT 0,
  account_id INTEGER DEFAULT 0, interval_sec INTEGER DEFAULT 300, status TEXT DEFAULT 'active',
  last_checked_at INTEGER DEFAULT 0, last_ok INTEGER DEFAULT 0, last_latency_ms INTEGER DEFAULT 0,
  last_error TEXT DEFAULT '', created_at INTEGER DEFAULT 0, updated_at INTEGER DEFAULT 0
);
CREATE TABLE IF NOT EXISTS moderation_rules (
  id INTEGER PRIMARY KEY, name TEXT DEFAULT '', pattern TEXT DEFAULT '', is_regex INTEGER DEFAULT 0,
  action TEXT DEFAULT 'block', scope TEXT DEFAULT 'request', enabled INTEGER DEFAULT 1,
  created_at INTEGER DEFAULT 0, updated_at INTEGER DEFAULT 0
);
CREATE TABLE IF NOT EXISTS usage_logs (
  id INTEGER PRIMARY KEY, time INTEGER DEFAULT 0, user_id INTEGER DEFAULT 0, api_key_id INTEGER DEFAULT 0,
  model TEXT DEFAULT '', path TEXT DEFAULT '', prompt_tokens INTEGER DEFAULT 0, completion_tokens INTEGER DEFAULT 0,
  total_tokens INTEGER DEFAULT 0
);
`

func (s *Store) openDB() error {
	if s.db != nil {
		return nil
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	dsn := s.path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(0)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(sqliteSchema); err != nil {
		_ = db.Close()
		return fmt.Errorf("init sqlite schema: %w", err)
	}
	s.db = db
	return nil
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func fromUnix(v int64) time.Time {
	if v <= 0 {
		return time.Time{}
	}
	return time.Unix(v, 0)
}

func mustJSON(v interface{}) string {
	data, err := json.Marshal(v)
	if err != nil || len(data) == 0 {
		return "null"
	}
	return string(data)
}

func (s *Store) loadAll() error {
	s.data = &Data{Version: 2, Settings: map[string]string{}}
	if err := s.loadTableUsers(); err != nil {
		return err
	}
	if err := s.loadTableSessions(); err != nil {
		return err
	}
	if err := s.loadTableProxies(); err != nil {
		return err
	}
	if err := s.loadTableGroups(); err != nil {
		return err
	}
	if err := s.loadTableAccounts(); err != nil {
		return err
	}
	if err := s.loadTableAPIKeys(); err != nil {
		return err
	}
	if err := s.loadTableAudits(); err != nil {
		return err
	}
	if err := s.loadBilling(); err != nil {
		return err
	}
	if err := s.loadOps(); err != nil {
		return err
	}
	// 恢复 NextID
	maxID := int64(0)
	for _, u := range s.data.Users {
		if u.ID > maxID {
			maxID = u.ID
		}
	}
	for _, p := range s.data.Proxies {
		if p.ID > maxID {
			maxID = p.ID
		}
	}
	for _, g := range s.data.Groups {
		if g.ID > maxID {
			maxID = g.ID
		}
	}
	for _, a := range s.data.Accounts {
		if a.ID > maxID {
			maxID = a.ID
		}
	}
	for _, k := range s.data.APIKeys {
		if k.ID > maxID {
			maxID = k.ID
		}
	}
	for _, a := range s.data.Audits {
		if a.ID > maxID {
			maxID = a.ID
		}
	}
	for _, p := range s.data.Plans {
		if p.ID > maxID {
			maxID = p.ID
		}
	}
	for _, x := range s.data.Subscriptions {
		if x.ID > maxID {
			maxID = x.ID
		}
	}
	for _, x := range s.data.Orders {
		if x.ID > maxID {
			maxID = x.ID
		}
	}
	for _, x := range s.data.RedeemCodes {
		if x.ID > maxID {
			maxID = x.ID
		}
	}
	for _, x := range s.data.Monitors {
		if x.ID > maxID {
			maxID = x.ID
		}
	}
	for _, x := range s.data.ModerationRules {
		if x.ID > maxID {
			maxID = x.ID
		}
	}
	for _, x := range s.data.UsageLogs {
		if x.ID > maxID {
			maxID = x.ID
		}
	}
	s.data.NextID = maxID
	return nil
}

func (s *Store) queryRows(query string, scan func(rows *sql.Rows) error) error {
	rows, err := s.db.Query(query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *Store) loadTableUsers() error {
	return s.queryRows(`SELECT id,username,email,password_hash,role,status,notes,balance_tokens,used_tokens,created_at,updated_at FROM users`, func(rows *sql.Rows) error {
		u := &User{}
		var created, updated int64
		if err := rows.Scan(&u.ID, &u.Username, &u.Email, &u.PasswordHash, &u.Role, &u.Status, &u.Notes, &u.BalanceTokens, &u.UsedTokens, &created, &updated); err != nil {
			return err
		}
		u.CreatedAt, u.UpdatedAt = fromUnix(created), fromUnix(updated)
		s.data.Users = append(s.data.Users, u)
		return nil
	})
}

func (s *Store) loadTableSessions() error {
	return s.queryRows(`SELECT token,user_id,expires_at,created_at FROM sessions`, func(rows *sql.Rows) error {
		x := &Session{}
		var exp, created int64
		if err := rows.Scan(&x.Token, &x.UserID, &exp, &created); err != nil {
			return err
		}
		x.ExpiresAt, x.CreatedAt = fromUnix(exp), fromUnix(created)
		s.data.Sessions = append(s.data.Sessions, x)
		return nil
	})
}

func (s *Store) loadTableProxies() error {
	return s.queryRows(`SELECT id,name,url,status,last_check_at,last_ok,latency_ms FROM proxies`, func(rows *sql.Rows) error {
		p := &Proxy{}
		var lastCheck, lastOK int64
		if err := rows.Scan(&p.ID, &p.Name, &p.URL, &p.Status, &lastCheck, &lastOK, &p.LatencyMS); err != nil {
			return err
		}
		if lastCheck > 0 {
			t := fromUnix(lastCheck)
			p.LastCheckAt = &t
		}
		p.LastOK = lastOK != 0
		s.data.Proxies = append(s.data.Proxies, p)
		return nil
	})
}

func (s *Store) loadTableGroups() error {
	return s.queryRows(`SELECT id,name,platform,description,status,model_allowlist,rpm,created_at,updated_at FROM groups`, func(rows *sql.Rows) error {
		g := &Group{}
		var allowJSON string
		var created, updated int64
		if err := rows.Scan(&g.ID, &g.Name, &g.Platform, &g.Description, &g.Status, &allowJSON, &g.RPM, &created, &updated); err != nil {
			return err
		}
		g.CreatedAt, g.UpdatedAt = fromUnix(created), fromUnix(updated)
		if allowJSON != "" && allowJSON != "null" {
			_ = json.Unmarshal([]byte(allowJSON), &g.ModelAllowlist)
		}
		s.data.Groups = append(s.data.Groups, g)
		return nil
	})
}

func (s *Store) loadTableAccounts() error {
	return s.queryRows(`SELECT id,name,platform,group_id,access_token,refresh_token,id_token,account_id,team_user_id,puid,email,type,base_url,extra,proxy_id,priority,status,expires_at,rate_limited_until,last_used_at,created_at,updated_at FROM accounts`, func(rows *sql.Rows) error {
		a := &Account{}
		var extraJSON string
		var lastUsed, created, updated int64
		if err := rows.Scan(&a.ID, &a.Name, &a.Platform, &a.GroupID, &a.AccessToken, &a.RefreshToken, &a.IDToken, &a.AccountID, &a.TeamUserID, &a.PUID, &a.Email, &a.Type, &a.BaseURL, &extraJSON, &a.ProxyID, &a.Priority, &a.Status, &a.ExpiresAt, &a.RateLimitedUntil, &lastUsed, &created, &updated); err != nil {
			return err
		}
		if extraJSON != "" && extraJSON != "null" {
			_ = json.Unmarshal([]byte(extraJSON), &a.Extra)
		}
		if lastUsed > 0 {
			t := fromUnix(lastUsed)
			a.LastUsedAt = &t
		}
		a.CreatedAt, a.UpdatedAt = fromUnix(created), fromUnix(updated)
		s.data.Accounts = append(s.data.Accounts, a)
		return nil
	})
}

func (s *Store) loadTableAPIKeys() error {
	return s.queryRows(`SELECT id,name,key,user_id,group_id,status,expires_at,quota_tokens,used_tokens,last_used_at,created_at,updated_at FROM api_keys`, func(rows *sql.Rows) error {
		k := &APIKey{}
		var exp, lastUsed, created, updated int64
		if err := rows.Scan(&k.ID, &k.Name, &k.Key, &k.UserID, &k.GroupID, &k.Status, &exp, &k.QuotaTokens, &k.UsedTokens, &lastUsed, &created, &updated); err != nil {
			return err
		}
		if exp > 0 {
			t := fromUnix(exp)
			k.ExpiresAt = &t
		}
		if lastUsed > 0 {
			t := fromUnix(lastUsed)
			k.LastUsedAt = &t
		}
		k.CreatedAt, k.UpdatedAt = fromUnix(created), fromUnix(updated)
		s.data.APIKeys = append(s.data.APIKeys, k)
		return nil
	})
}

func (s *Store) loadTableAudits() error {
	return s.queryRows(`SELECT id,time,actor,action,target,detail FROM audits ORDER BY id`, func(rows *sql.Rows) error {
		a := &AuditLog{}
		var ts int64
		if err := rows.Scan(&a.ID, &ts, &a.Actor, &a.Action, &a.Target, &a.Detail); err != nil {
			return err
		}
		a.Time = fromUnix(ts)
		s.data.Audits = append(s.data.Audits, a)
		if len(s.data.Audits) > maxAuditLogs {
			s.data.Audits = s.data.Audits[len(s.data.Audits)-maxAuditLogs:]
		}
		return nil
	})
}

// saveAll 在单个事务中把内存快照写入 SQLite（数据量小，语义简单可靠）。
func (s *Store) saveAll() error {
	if s.db == nil {
		return fmt.Errorf("sqlite db is not open")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM users`); err != nil {
		return err
	}
	for _, u := range s.data.Users {
		if _, err := tx.Exec(`INSERT INTO users(id,username,email,password_hash,role,status,notes,balance_tokens,used_tokens,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			u.ID, u.Username, u.Email, u.PasswordHash, u.Role, u.Status, u.Notes, u.BalanceTokens, u.UsedTokens, unix(u.CreatedAt), unix(u.UpdatedAt)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM sessions`); err != nil {
		return err
	}
	for _, x := range s.data.Sessions {
		if _, err := tx.Exec(`INSERT INTO sessions(token,user_id,expires_at,created_at) VALUES(?,?,?,?)`, x.Token, x.UserID, unix(x.ExpiresAt), unix(x.CreatedAt)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM proxies`); err != nil {
		return err
	}
	for _, p := range s.data.Proxies {
		var lastCheck int64
		if p.LastCheckAt != nil {
			lastCheck = unix(*p.LastCheckAt)
		}
		lastOK := int64(0)
		if p.LastOK {
			lastOK = 1
		}
		if _, err := tx.Exec(`INSERT INTO proxies(id,name,url,status,last_check_at,last_ok,latency_ms) VALUES(?,?,?,?,?,?,?)`,
			p.ID, p.Name, p.URL, p.Status, lastCheck, lastOK, p.LatencyMS); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM groups`); err != nil {
		return err
	}
	for _, g := range s.data.Groups {
		if _, err := tx.Exec(`INSERT INTO groups(id,name,platform,description,status,model_allowlist,rpm,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
			g.ID, g.Name, g.Platform, g.Description, g.Status, mustJSON(g.ModelAllowlist), g.RPM, unix(g.CreatedAt), unix(g.UpdatedAt)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM accounts`); err != nil {
		return err
	}
	for _, a := range s.data.Accounts {
		var lastUsed int64
		if a.LastUsedAt != nil {
			lastUsed = unix(*a.LastUsedAt)
		}
		if _, err := tx.Exec(`INSERT INTO accounts(id,name,platform,group_id,access_token,refresh_token,id_token,account_id,team_user_id,puid,email,type,base_url,extra,proxy_id,priority,status,expires_at,rate_limited_until,last_used_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			a.ID, a.Name, a.Platform, a.GroupID, a.AccessToken, a.RefreshToken, a.IDToken, a.AccountID, a.TeamUserID, a.PUID, a.Email, a.Type, a.BaseURL, mustJSON(a.Extra), a.ProxyID, a.Priority, a.Status, a.ExpiresAt, a.RateLimitedUntil, lastUsed, unix(a.CreatedAt), unix(a.UpdatedAt)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM api_keys`); err != nil {
		return err
	}
	for _, k := range s.data.APIKeys {
		var exp, lastUsed int64
		if k.ExpiresAt != nil {
			exp = unix(*k.ExpiresAt)
		}
		if k.LastUsedAt != nil {
			lastUsed = unix(*k.LastUsedAt)
		}
		if _, err := tx.Exec(`INSERT INTO api_keys(id,name,key,user_id,group_id,status,expires_at,quota_tokens,used_tokens,last_used_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			k.ID, k.Name, k.Key, k.UserID, k.GroupID, k.Status, exp, k.QuotaTokens, k.UsedTokens, lastUsed, unix(k.CreatedAt), unix(k.UpdatedAt)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM audits`); err != nil {
		return err
	}
	for _, a := range s.data.Audits {
		if _, err := tx.Exec(`INSERT INTO audits(id,time,actor,action,target,detail) VALUES(?,?,?,?,?,?)`, a.ID, unix(a.Time), a.Actor, a.Action, a.Target, a.Detail); err != nil {
			return err
		}
	}
	if err := saveBillingTx(tx, s.data); err != nil {
		return err
	}
	if err := saveOpsTx(tx, s.data); err != nil {
		return err
	}
	return tx.Commit()
}
