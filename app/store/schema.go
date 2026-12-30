package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const schemaDDL = `
CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  email TEXT NOT NULL DEFAULT '',
  username TEXT NOT NULL DEFAULT '',
  password_hash TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL DEFAULT 'user',
  status TEXT NOT NULL DEFAULT 'active',
  balance REAL NOT NULL DEFAULT 0,
  balance_tokens INTEGER NOT NULL DEFAULT 0,
  used_tokens INTEGER NOT NULL DEFAULT 0,
  concurrency INTEGER NOT NULL DEFAULT 5,
  allowed_groups TEXT NOT NULL DEFAULT '[]',
  token_version INTEGER NOT NULL DEFAULT 1,
  notes TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS refresh_tokens (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  token_hash TEXT UNIQUE NOT NULL,
  user_id INTEGER NOT NULL,
  family_id TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  revoked_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS verify_codes (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  email TEXT NOT NULL,
  purpose TEXT NOT NULL,
  code_hash TEXT NOT NULL,
  failed_attempts INTEGER NOT NULL DEFAULT 0,
  expires_at INTEGER NOT NULL,
  used_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS proxies (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL DEFAULT '',
  protocol TEXT NOT NULL DEFAULT 'http',
  host TEXT NOT NULL DEFAULT '',
  port INTEGER NOT NULL DEFAULT 0,
  username TEXT NOT NULL DEFAULT '',
  password TEXT NOT NULL DEFAULT '',
  url TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'active',
  last_check_at INTEGER NOT NULL DEFAULT 0,
  last_ok INTEGER NOT NULL DEFAULT 0,
  latency_ms INTEGER NOT NULL DEFAULT 0,
  exit_ip TEXT NOT NULL DEFAULT '',
  exit_country TEXT NOT NULL DEFAULT '',
  last_error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS groups (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT UNIQUE NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  platform TEXT NOT NULL DEFAULT 'chatgpt',
  rate_multiplier REAL NOT NULL DEFAULT 1.0,
  is_exclusive INTEGER NOT NULL DEFAULT 0,
  subscription_type TEXT NOT NULL DEFAULT 'standard',
  daily_limit_usd REAL,
  weekly_limit_usd REAL,
  monthly_limit_usd REAL,
  model_allowlist TEXT NOT NULL DEFAULT '[]',
  rpm_limit INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'active',
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS accounts (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL DEFAULT '',
  notes TEXT NOT NULL DEFAULT '',
  platform TEXT NOT NULL DEFAULT 'chatgpt',
  type TEXT NOT NULL DEFAULT 'oauth',
  group_id INTEGER NOT NULL DEFAULT 0,
  credentials TEXT NOT NULL DEFAULT '{}',
  access_token TEXT NOT NULL DEFAULT '',
  refresh_token TEXT NOT NULL DEFAULT '',
  id_token TEXT NOT NULL DEFAULT '',
  account_id TEXT NOT NULL DEFAULT '',
  team_user_id TEXT NOT NULL DEFAULT '',
  puid TEXT NOT NULL DEFAULT '',
  email TEXT NOT NULL DEFAULT '',
  base_url TEXT NOT NULL DEFAULT '',
  extra TEXT NOT NULL DEFAULT '{}',
  proxy_id INTEGER NOT NULL DEFAULT 0,
  concurrency INTEGER NOT NULL DEFAULT 3,
  priority INTEGER NOT NULL DEFAULT 50,
  rate_multiplier REAL NOT NULL DEFAULT 1.0,
  schedulable INTEGER NOT NULL DEFAULT 1,
  status TEXT NOT NULL DEFAULT 'active',
  error_message TEXT NOT NULL DEFAULT '',
  expires_at INTEGER NOT NULL DEFAULT 0,
  rate_limited_until INTEGER NOT NULL DEFAULT 0,
  last_used_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS account_groups (
  account_id INTEGER NOT NULL,
  group_id INTEGER NOT NULL,
  priority INTEGER NOT NULL DEFAULT 50,
  created_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (account_id, group_id)
);

CREATE TABLE IF NOT EXISTS api_keys (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL DEFAULT 0,
  group_id INTEGER NOT NULL DEFAULT 0,
  name TEXT NOT NULL DEFAULT '',
  key TEXT UNIQUE NOT NULL,
  status TEXT NOT NULL DEFAULT 'active',
  ip_whitelist TEXT NOT NULL DEFAULT '[]',
  ip_blacklist TEXT NOT NULL DEFAULT '[]',
  quota REAL NOT NULL DEFAULT 0,
  quota_used REAL NOT NULL DEFAULT 0,
  quota_tokens INTEGER NOT NULL DEFAULT 0,
  used_tokens INTEGER NOT NULL DEFAULT 0,
  rate_limit_5h REAL NOT NULL DEFAULT 0,
  rate_limit_1d REAL NOT NULL DEFAULT 0,
  rate_limit_7d REAL NOT NULL DEFAULT 0,
  expires_at INTEGER NOT NULL DEFAULT 0,
  last_used_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS subscriptions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL DEFAULT 0,
  group_id INTEGER NOT NULL DEFAULT 0,
  plan_id INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'active',
  daily_usage_usd REAL NOT NULL DEFAULT 0,
  weekly_usage_usd REAL NOT NULL DEFAULT 0,
  monthly_usage_usd REAL NOT NULL DEFAULT 0,
  daily_window_start INTEGER NOT NULL DEFAULT 0,
  weekly_window_start INTEGER NOT NULL DEFAULT 0,
  monthly_window_start INTEGER NOT NULL DEFAULT 0,
  token_quota INTEGER NOT NULL DEFAULT 0,
  used_tokens INTEGER NOT NULL DEFAULT 0,
  start_at INTEGER NOT NULL DEFAULT 0,
  end_at INTEGER NOT NULL DEFAULT 0,
  expires_at INTEGER NOT NULL DEFAULT 0,
  assigned_by INTEGER NOT NULL DEFAULT 0,
  notes TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS redeem_codes (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  code TEXT UNIQUE NOT NULL,
  type TEXT NOT NULL DEFAULT 'balance',
  value REAL NOT NULL DEFAULT 0,
  group_id INTEGER NOT NULL DEFAULT 0,
  validity_days INTEGER NOT NULL DEFAULT 30,
  plan_id INTEGER NOT NULL DEFAULT 0,
  tokens INTEGER NOT NULL DEFAULT 0,
  days INTEGER NOT NULL DEFAULT 0,
  batch TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'unused',
  used_by INTEGER NOT NULL DEFAULT 0,
  used_by_user_id INTEGER NOT NULL DEFAULT 0,
  used_at INTEGER NOT NULL DEFAULT 0,
  expires_at INTEGER NOT NULL DEFAULT 0,
  notes TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS promo_codes (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  code TEXT UNIQUE NOT NULL,
  bonus_amount REAL NOT NULL DEFAULT 0,
  max_uses INTEGER NOT NULL DEFAULT 0,
  used_count INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'active',
  expires_at INTEGER NOT NULL DEFAULT 0,
  notes TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS usage_logs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  time INTEGER NOT NULL DEFAULT 0,
  user_id INTEGER NOT NULL DEFAULT 0,
  api_key_id INTEGER NOT NULL DEFAULT 0,
  account_id INTEGER NOT NULL DEFAULT 0,
  group_id INTEGER NOT NULL DEFAULT 0,
  platform TEXT NOT NULL DEFAULT 'chatgpt',
  model TEXT NOT NULL DEFAULT '',
  path TEXT NOT NULL DEFAULT '',
  request_path TEXT NOT NULL DEFAULT '',
  stream INTEGER NOT NULL DEFAULT 0,
  prompt_tokens INTEGER NOT NULL DEFAULT 0,
  completion_tokens INTEGER NOT NULL DEFAULT 0,
  input_tokens INTEGER NOT NULL DEFAULT 0,
  output_tokens INTEGER NOT NULL DEFAULT 0,
  reasoning_tokens INTEGER NOT NULL DEFAULT 0,
  total_tokens INTEGER NOT NULL DEFAULT 0,
  cost_usd REAL NOT NULL DEFAULT 0,
  duration_ms INTEGER NOT NULL DEFAULT 0,
  status_code INTEGER NOT NULL DEFAULT 200,
  created_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS monitors (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL DEFAULT '',
  platform TEXT NOT NULL DEFAULT 'chatgpt',
  group_id INTEGER NOT NULL DEFAULT 0,
  account_id INTEGER NOT NULL DEFAULT 0,
  interval_sec INTEGER NOT NULL DEFAULT 300,
  status TEXT NOT NULL DEFAULT 'active',
  last_checked_at INTEGER NOT NULL DEFAULT 0,
  last_ok INTEGER NOT NULL DEFAULT 0,
  last_latency_ms INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS moderation_rules (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL DEFAULT '',
  pattern TEXT NOT NULL DEFAULT '',
  is_regex INTEGER NOT NULL DEFAULT 0,
  action TEXT NOT NULL DEFAULT 'block',
  scope TEXT NOT NULL DEFAULT 'request',
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS audit_logs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  time INTEGER NOT NULL DEFAULT 0,
  actor TEXT NOT NULL DEFAULT '',
  action TEXT NOT NULL DEFAULT '',
  target TEXT NOT NULL DEFAULT '',
  detail TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS conversation_affinity (
  key TEXT PRIMARY KEY,
  conversation_id TEXT NOT NULL DEFAULT '',
  last_message_id TEXT NOT NULL DEFAULT '',
  account_id INTEGER NOT NULL DEFAULT 0,
  raw_count INTEGER NOT NULL DEFAULT 0,
  raw_digest TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS plugins (
  id TEXT PRIMARY KEY,
  kind TEXT UNIQUE NOT NULL,
  display_name TEXT NOT NULL DEFAULT '',
  version TEXT NOT NULL DEFAULT '',
  runtime TEXT NOT NULL DEFAULT 'process',
  source TEXT NOT NULL DEFAULT 'upload',
  endpoint_url TEXT NOT NULL DEFAULT '',
  auth_token TEXT NOT NULL DEFAULT '',
  binary_path TEXT NOT NULL DEFAULT '',
  install_dir TEXT NOT NULL DEFAULT '',
  sha256 TEXT NOT NULL DEFAULT '',
  manifest_json TEXT NOT NULL DEFAULT '{}',
  config_json TEXT NOT NULL DEFAULT '{}',
  enabled INTEGER NOT NULL DEFAULT 1,
  status TEXT NOT NULL DEFAULT 'installed',
  last_error TEXT NOT NULL DEFAULT '',
  installed_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS plans (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  description TEXT DEFAULT '',
  price_cents INTEGER DEFAULT 0,
  token_quota INTEGER DEFAULT 0,
  duration_days INTEGER DEFAULT 30,
  status TEXT DEFAULT 'active',
  created_at INTEGER DEFAULT 0,
  updated_at INTEGER DEFAULT 0
);

CREATE TABLE IF NOT EXISTS orders (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  order_no TEXT UNIQUE NOT NULL,
  user_id INTEGER DEFAULT 0,
  plan_id INTEGER DEFAULT 0,
  amount_cents INTEGER DEFAULT 0,
  status TEXT DEFAULT 'pending',
  payment_method TEXT DEFAULT 'mock',
  paid_at INTEGER DEFAULT 0,
  remark TEXT DEFAULT '',
  created_at INTEGER DEFAULT 0,
  updated_at INTEGER DEFAULT 0
);
`

type colDef struct {
	table string
	col   string
	ddl   string
}

var additiveColumns = []colDef{
	{"users", "balance", "REAL NOT NULL DEFAULT 0"},
	{"users", "balance_tokens", "INTEGER NOT NULL DEFAULT 0"},
	{"users", "used_tokens", "INTEGER NOT NULL DEFAULT 0"},
	{"users", "concurrency", "INTEGER NOT NULL DEFAULT 5"},
	{"users", "allowed_groups", "TEXT NOT NULL DEFAULT '[]'"},
	{"users", "token_version", "INTEGER NOT NULL DEFAULT 1"},
	{"proxies", "protocol", "TEXT NOT NULL DEFAULT 'http'"},
	{"proxies", "host", "TEXT NOT NULL DEFAULT ''"},
	{"proxies", "port", "INTEGER NOT NULL DEFAULT 0"},
	{"proxies", "username", "TEXT NOT NULL DEFAULT ''"},
	{"proxies", "password", "TEXT NOT NULL DEFAULT ''"},
	{"proxies", "exit_ip", "TEXT NOT NULL DEFAULT ''"},
	{"proxies", "exit_country", "TEXT NOT NULL DEFAULT ''"},
	{"proxies", "last_error", "TEXT NOT NULL DEFAULT ''"},
	{"proxies", "created_at", "INTEGER NOT NULL DEFAULT 0"},
	{"proxies", "updated_at", "INTEGER NOT NULL DEFAULT 0"},
	{"groups", "rate_multiplier", "REAL NOT NULL DEFAULT 1.0"},
	{"groups", "is_exclusive", "INTEGER NOT NULL DEFAULT 0"},
	{"groups", "subscription_type", "TEXT NOT NULL DEFAULT 'standard'"},
	{"groups", "daily_limit_usd", "REAL"},
	{"groups", "weekly_limit_usd", "REAL"},
	{"groups", "monthly_limit_usd", "REAL"},
	{"groups", "rpm_limit", "INTEGER NOT NULL DEFAULT 0"},
	{"groups", "sort_order", "INTEGER NOT NULL DEFAULT 0"},
	{"accounts", "notes", "TEXT NOT NULL DEFAULT ''"},
	{"accounts", "credentials", "TEXT NOT NULL DEFAULT '{}'"},
	{"accounts", "concurrency", "INTEGER NOT NULL DEFAULT 3"},
	{"accounts", "rate_multiplier", "REAL NOT NULL DEFAULT 1.0"},
	{"accounts", "schedulable", "INTEGER NOT NULL DEFAULT 1"},
	{"accounts", "error_message", "TEXT NOT NULL DEFAULT ''"},
	{"api_keys", "ip_whitelist", "TEXT NOT NULL DEFAULT '[]'"},
	{"api_keys", "ip_blacklist", "TEXT NOT NULL DEFAULT '[]'"},
	{"api_keys", "quota", "REAL NOT NULL DEFAULT 0"},
	{"api_keys", "quota_used", "REAL NOT NULL DEFAULT 0"},
	{"api_keys", "rate_limit_5h", "REAL NOT NULL DEFAULT 0"},
	{"api_keys", "rate_limit_1d", "REAL NOT NULL DEFAULT 0"},
	{"api_keys", "rate_limit_7d", "REAL NOT NULL DEFAULT 0"},
	{"subscriptions", "group_id", "INTEGER NOT NULL DEFAULT 0"},
	{"subscriptions", "daily_usage_usd", "REAL NOT NULL DEFAULT 0"},
	{"subscriptions", "weekly_usage_usd", "REAL NOT NULL DEFAULT 0"},
	{"subscriptions", "monthly_usage_usd", "REAL NOT NULL DEFAULT 0"},
	{"subscriptions", "daily_window_start", "INTEGER NOT NULL DEFAULT 0"},
	{"subscriptions", "weekly_window_start", "INTEGER NOT NULL DEFAULT 0"},
	{"subscriptions", "monthly_window_start", "INTEGER NOT NULL DEFAULT 0"},
	{"subscriptions", "expires_at", "INTEGER NOT NULL DEFAULT 0"},
	{"subscriptions", "assigned_by", "INTEGER NOT NULL DEFAULT 0"},
	{"subscriptions", "notes", "TEXT NOT NULL DEFAULT ''"},
	{"redeem_codes", "type", "TEXT NOT NULL DEFAULT 'balance'"},
	{"redeem_codes", "value", "REAL NOT NULL DEFAULT 0"},
	{"redeem_codes", "group_id", "INTEGER NOT NULL DEFAULT 0"},
	{"redeem_codes", "validity_days", "INTEGER NOT NULL DEFAULT 30"},
	{"redeem_codes", "used_by", "INTEGER NOT NULL DEFAULT 0"},
	{"redeem_codes", "notes", "TEXT NOT NULL DEFAULT ''"},
	{"usage_logs", "account_id", "INTEGER NOT NULL DEFAULT 0"},
	{"usage_logs", "group_id", "INTEGER NOT NULL DEFAULT 0"},
	{"usage_logs", "platform", "TEXT NOT NULL DEFAULT 'chatgpt'"},
	{"usage_logs", "request_path", "TEXT NOT NULL DEFAULT ''"},
	{"usage_logs", "stream", "INTEGER NOT NULL DEFAULT 0"},
	{"usage_logs", "input_tokens", "INTEGER NOT NULL DEFAULT 0"},
	{"usage_logs", "output_tokens", "INTEGER NOT NULL DEFAULT 0"},
	{"usage_logs", "reasoning_tokens", "INTEGER NOT NULL DEFAULT 0"},
	{"usage_logs", "cost_usd", "REAL NOT NULL DEFAULT 0"},
	{"usage_logs", "duration_ms", "INTEGER NOT NULL DEFAULT 0"},
	{"usage_logs", "status_code", "INTEGER NOT NULL DEFAULT 200"},
	{"usage_logs", "created_at", "INTEGER NOT NULL DEFAULT 0"},
	{"conversation_affinity", "account_id", "INTEGER NOT NULL DEFAULT 0"},
	{"verify_codes", "failed_attempts", "INTEGER NOT NULL DEFAULT 0"},
}

const schemaIndexes = `
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email_lower ON users(lower(email)) WHERE email != '';
CREATE INDEX IF NOT EXISTS idx_refresh_tokens_user ON refresh_tokens(user_id);
CREATE INDEX IF NOT EXISTS idx_verify_codes_lookup ON verify_codes(lower(email), purpose, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_account_groups_group ON account_groups(group_id);
CREATE INDEX IF NOT EXISTS idx_api_keys_user ON api_keys(user_id);
CREATE INDEX IF NOT EXISTS idx_api_keys_group ON api_keys(group_id);
CREATE INDEX IF NOT EXISTS idx_subscriptions_user_group ON subscriptions(user_id, group_id, status);
CREATE INDEX IF NOT EXISTS idx_usage_logs_created ON usage_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_usage_logs_user_created ON usage_logs(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_usage_logs_key_created ON usage_logs(api_key_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_usage_logs_key_time_cost ON usage_logs(api_key_id, created_at DESC, cost_usd);
CREATE INDEX IF NOT EXISTS idx_audit_logs_time ON audit_logs(time DESC);
CREATE INDEX IF NOT EXISTS idx_conversation_affinity_updated ON conversation_affinity(updated_at);
`

func (s *Store) openDB() error {
	if s.db != nil {
		return nil
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		if os.IsPermission(err) {
			return fmt.Errorf("create data dir %s: %w (hint: in Docker non-root mode run 'chown -R 10001:10001' on mounted conf/ and logs/ directories)", dir, err)
		}
		return err
	}
	dsn := s.path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(0)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schemaDDL); err != nil {
		_ = db.Close()
		if strings.Contains(strings.ToLower(err.Error()), "readonly") || strings.Contains(strings.ToLower(err.Error()), "unable to open database") {
			return fmt.Errorf("init sqlite schema (%s): %w (hint: ensure directory %s is writable by the process user; in Docker run 'chown -R 10001:10001' on mounted conf/ and logs/)", s.path, err, dir)
		}
		return fmt.Errorf("init sqlite schema: %w", err)
	}
	s.db = db
	if err := s.migrateLegacySchema(); err != nil {
		_ = db.Close()
		s.db = nil
		return fmt.Errorf("migrate sqlite schema: %w", err)
	}
	if _, err := s.db.Exec(schemaIndexes); err != nil {
		_ = db.Close()
		s.db = nil
		return fmt.Errorf("create sqlite indexes: %w", err)
	}
	return nil
}

func (s *Store) tableColumns(table string) (map[string]bool, error) {
	rows, err := s.db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, err
		}
		cols[strings.ToLower(name)] = true
	}
	return cols, rows.Err()
}

func (s *Store) migrateLegacySchema() error {
	colCache := map[string]map[string]bool{}
	hasCol := func(table, col string) (bool, error) {
		cols, ok := colCache[table]
		if !ok {
			var err error
			cols, err = s.tableColumns(table)
			if err != nil {
				return false, err
			}
			colCache[table] = cols
		}
		return cols[strings.ToLower(col)], nil
	}

	for _, c := range additiveColumns {
		exists, err := hasCol(c.table, c.col)
		if err != nil {
			return err
		}
		if !exists {
			stmt := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", c.table, c.col, c.ddl)
			if _, err := s.db.Exec(stmt); err != nil {
				return fmt.Errorf("alter %s.%s: %w", c.table, c.col, err)
			}
			colCache[c.table][strings.ToLower(c.col)] = true
		}
	}

	// 1) Legacy users with empty email -> unique fallback <username>@chat2api.local (or user-<id>@chat2api.local)
	type legacyUserRow struct {
		id       int64
		username string
		email    string
	}
	var usersToFix []legacyUserRow
	usedEmails := map[string]bool{}
	if rows, err := s.db.Query(`SELECT id, username, email FROM users`); err == nil {
		for rows.Next() {
			var r legacyUserRow
			if rows.Scan(&r.id, &r.username, &r.email) == nil {
				e := strings.ToLower(strings.TrimSpace(r.email))
				if e != "" {
					usedEmails[e] = true
				} else {
					usersToFix = append(usersToFix, r)
				}
			}
		}
		_ = rows.Close()
	}
	for _, r := range usersToFix {
		base := strings.ToLower(strings.TrimSpace(r.username))
		base = strings.Map(func(ch rune) rune {
			if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '_' || ch == '-' {
				return ch
			}
			return '-'
		}, base)
		if base == "" {
			base = fmt.Sprintf("user-%d", r.id)
		}
		candidate := base + "@chat2api.local"
		if usedEmails[candidate] {
			candidate = fmt.Sprintf("%s-%d@chat2api.local", base, r.id)
		}
		usedEmails[candidate] = true
		_, _ = s.db.Exec(`UPDATE users SET email = ? WHERE id = ?`, candidate, r.id)
	}
	_, _ = s.db.Exec(`UPDATE users SET email = lower(trim(email)) WHERE email != lower(trim(email))`)

	// 1b) Legacy v1 users table had inline `username TEXT UNIQUE`, which breaks sub2api email registration
	// when two users share the same email prefix across different domains (e.g. alice@a.com & alice@b.com).
	var usersDDL string
	_ = s.db.QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name='users'`).Scan(&usersDDL)
	normUsersDDL := strings.Join(strings.Fields(strings.ToLower(usersDDL)), " ")
	if strings.Contains(normUsersDDL, "username text unique") {
		tx, err := s.db.Begin()
		if err != nil {
			return fmt.Errorf("begin users table rebuild: %w", err)
		}
		rebuildStmts := []string{
			`CREATE TABLE users_v2_mig (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				email TEXT NOT NULL DEFAULT '',
				username TEXT NOT NULL DEFAULT '',
				password_hash TEXT NOT NULL DEFAULT '',
				role TEXT NOT NULL DEFAULT 'user',
				status TEXT NOT NULL DEFAULT 'active',
				balance REAL NOT NULL DEFAULT 0,
				balance_tokens INTEGER NOT NULL DEFAULT 0,
				used_tokens INTEGER NOT NULL DEFAULT 0,
				concurrency INTEGER NOT NULL DEFAULT 5,
				allowed_groups TEXT NOT NULL DEFAULT '[]',
				token_version INTEGER NOT NULL DEFAULT 1,
				notes TEXT NOT NULL DEFAULT '',
				created_at INTEGER NOT NULL DEFAULT 0,
				updated_at INTEGER NOT NULL DEFAULT 0
			)`,
			`INSERT INTO users_v2_mig(id, email, username, password_hash, role, status, balance, balance_tokens, used_tokens, concurrency, allowed_groups, token_version, notes, created_at, updated_at)
			 SELECT id, COALESCE(email,''), COALESCE(username,''), COALESCE(password_hash,''), COALESCE(role,'user'), COALESCE(status,'active'),
			        COALESCE(balance,0), COALESCE(balance_tokens,0), COALESCE(used_tokens,0), COALESCE(concurrency,5),
			        COALESCE(allowed_groups,'[]'), COALESCE(token_version,1), COALESCE(notes,''), COALESCE(created_at,0), COALESCE(updated_at,0)
			 FROM users`,
			`DROP TABLE users`,
			`ALTER TABLE users_v2_mig RENAME TO users`,
		}
		for _, stmt := range rebuildStmts {
			if _, err := tx.Exec(stmt); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("rebuild legacy users table: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit legacy users table rebuild: %w", err)
		}
	}

	// 2) Legacy groups.rpm -> groups.rpm_limit
	if ok, _ := hasCol("groups", "rpm"); ok {
		_, _ = s.db.Exec(`UPDATE groups SET rpm_limit = rpm WHERE rpm_limit = 0 AND rpm > 0`)
	}

	// 3) Legacy proxies.url -> structured protocol/host/port/username/password
	type legacyProxyRow struct {
		id  int64
		url string
	}
	var proxiesToFix []legacyProxyRow
	if rows, err := s.db.Query(`SELECT id, url FROM proxies WHERE host = '' AND url != ''`); err == nil {
		for rows.Next() {
			var r legacyProxyRow
			if rows.Scan(&r.id, &r.url) == nil {
				proxiesToFix = append(proxiesToFix, r)
			}
		}
		_ = rows.Close()
	}
	for _, r := range proxiesToFix {
		parsed, err := ParseProxyURL(r.url)
		if err != nil {
			continue
		}
		_, _ = s.db.Exec(`UPDATE proxies SET protocol = ?, host = ?, port = ?, username = ?, password = ? WHERE id = ?`,
			parsed.Protocol, parsed.Host, parsed.Port, parsed.Username, parsed.Password, r.id)
	}

	// 4) Legacy accounts.group_id -> account_groups + legacy flat credential columns -> credentials JSON
	type legacyAccRow struct {
		id                                                          int64
		groupID                                                     int64
		priority                                                    int
		credsJSON                                                   string
		access, refresh, idTok, accID, teamID, puid, email, baseURL string
	}
	var accsToFix []legacyAccRow
	if rows, err := s.db.Query(`SELECT id, group_id, priority, credentials, access_token, refresh_token, id_token, account_id, team_user_id, puid, email, base_url FROM accounts`); err == nil {
		for rows.Next() {
			var r legacyAccRow
			if rows.Scan(&r.id, &r.groupID, &r.priority, &r.credsJSON, &r.access, &r.refresh, &r.idTok, &r.accID, &r.teamID, &r.puid, &r.email, &r.baseURL) == nil {
				accsToFix = append(accsToFix, r)
			}
		}
		_ = rows.Close()
	}
	now := time.Now().Unix()
	for _, r := range accsToFix {
		if r.groupID > 0 {
			prio := r.priority
			if prio == 0 {
				prio = 50
			}
			_, _ = s.db.Exec(`INSERT OR IGNORE INTO account_groups(account_id, group_id, priority, created_at) VALUES(?, ?, ?, ?)`, r.id, r.groupID, prio, now)
		}
		if (r.credsJSON == "" || r.credsJSON == "{}") && (r.access != "" || r.refresh != "" || r.email != "") {
			creds := AccountCredentials{
				AccessToken:  r.access,
				RefreshToken: r.refresh,
				IDToken:      r.idTok,
				AccountID:    r.accID,
				TeamUserID:   r.teamID,
				PUID:         r.puid,
				Email:        r.email,
				BaseURL:      r.baseURL,
			}
			if raw, err := json.Marshal(creds); err == nil {
				_, _ = s.db.Exec(`UPDATE accounts SET credentials = ? WHERE id = ?`, string(raw), r.id)
			}
		}
	}

	// 5) Legacy audits table -> audit_logs
	if ok, _ := s.tableExists("audits"); ok {
		var count int64
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM audit_logs`).Scan(&count)
		if count == 0 {
			_, _ = s.db.Exec(`INSERT INTO audit_logs(time, actor, action, target, detail) SELECT time, actor, action, target, detail FROM audits`)
		}
	}

	// 6) Legacy usage_logs time/path/prompt_tokens/completion_tokens -> created_at/request_path/input_tokens/output_tokens
	_, _ = s.db.Exec(`UPDATE usage_logs SET created_at = time WHERE created_at = 0 AND time > 0`)
	_, _ = s.db.Exec(`UPDATE usage_logs SET request_path = path WHERE request_path = '' AND path != ''`)
	_, _ = s.db.Exec(`UPDATE usage_logs SET input_tokens = prompt_tokens WHERE input_tokens = 0 AND prompt_tokens > 0`)
	_, _ = s.db.Exec(`UPDATE usage_logs SET output_tokens = completion_tokens WHERE output_tokens = 0 AND completion_tokens > 0`)

	return nil
}

func (s *Store) tableExists(name string) (bool, error) {
	var found string
	err := s.db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&found)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return found != "", err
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
