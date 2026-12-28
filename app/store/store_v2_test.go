package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestInitAt_BootstrapDefaults(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "management.db")
	t.Setenv("CHAT2API_ADMIN_EMAIL", "")
	t.Setenv("CHAT2API_ADMIN_PASSWORD", "")

	st, err := InitAt(dbPath)
	if err != nil {
		t.Fatalf("InitAt failed: %v", err)
	}
	defer st.Close()

	admin := st.FindUserByEmail("admin@chat2api.local")
	if admin == nil {
		t.Fatalf("expected bootstrap admin admin@chat2api.local")
	}
	if admin.Role != RoleAdmin || admin.Status != StatusActive {
		t.Fatalf("unexpected admin role/status: %+v", admin)
	}

	credPath := filepath.Join(dir, "admin.credentials.txt")
	info, err := os.Stat(credPath)
	if err != nil {
		t.Fatalf("expected credentials file %s: %v", credPath, err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("expected credentials perm 0600, got %o", perm)
	}

	groups := st.ListAllGroups()
	if len(groups) != 1 || groups[0].Name != "default" || groups[0].Platform != PlatformChatGPT || groups[0].Status != StatusActive {
		t.Fatalf("unexpected bootstrap groups: %+v", groups)
	}

	cfg := st.GetSystemSettings()
	if cfg.RegistrationEnabled {
		t.Fatalf("expected RegistrationEnabled=false by default")
	}
	if cfg.DefaultBalance != 0 || cfg.DefaultConcurrency != 5 {
		t.Fatalf("unexpected default balance/concurrency: %+v", cfg)
	}
	if cfg.DefaultInputPricePer1M != 0 || cfg.DefaultOutputPricePer1M != 0 || cfg.ImagePriceUSD != 0 {
		t.Fatalf("expected default model/image prices to be 0, got %+v", cfg)
	}
	if len(st.GetJWTSecret()) < 32 {
		t.Fatalf("expected >=32 byte jwt secret, got %d", len(st.GetJWTSecret()))
	}
}

func TestLegacyDBMigration(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "legacy.db")

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	legacyDDL := `
	CREATE TABLE users (
	  id INTEGER PRIMARY KEY, username TEXT UNIQUE NOT NULL, email TEXT DEFAULT '', password_hash TEXT DEFAULT '',
	  role TEXT DEFAULT 'user', status TEXT DEFAULT 'active', notes TEXT DEFAULT '',
	  balance_tokens INTEGER DEFAULT 0, used_tokens INTEGER DEFAULT 0,
	  created_at INTEGER DEFAULT 0, updated_at INTEGER DEFAULT 0
	);
	CREATE TABLE proxies (
	  id INTEGER PRIMARY KEY, name TEXT DEFAULT '', url TEXT DEFAULT '', status TEXT DEFAULT 'active',
	  last_check_at INTEGER DEFAULT 0, last_ok INTEGER DEFAULT 0, latency_ms INTEGER DEFAULT 0
	);
	CREATE TABLE groups (
	  id INTEGER PRIMARY KEY, name TEXT UNIQUE NOT NULL, platform TEXT DEFAULT 'chatgpt', description TEXT DEFAULT '',
	  status TEXT DEFAULT 'active', model_allowlist TEXT DEFAULT '[]', rpm INTEGER DEFAULT 0,
	  created_at INTEGER DEFAULT 0, updated_at INTEGER DEFAULT 0
	);
	CREATE TABLE accounts (
	  id INTEGER PRIMARY KEY, name TEXT DEFAULT '', platform TEXT DEFAULT 'chatgpt', group_id INTEGER DEFAULT 0,
	  access_token TEXT DEFAULT '', refresh_token TEXT DEFAULT '', id_token TEXT DEFAULT '',
	  account_id TEXT DEFAULT '', team_user_id TEXT DEFAULT '', puid TEXT DEFAULT '', email TEXT DEFAULT '',
	  type TEXT DEFAULT '', base_url TEXT DEFAULT '', extra TEXT DEFAULT '{}', proxy_id INTEGER DEFAULT 0,
	  priority INTEGER DEFAULT 0, status TEXT DEFAULT 'active', expires_at INTEGER DEFAULT 0,
	  rate_limited_until INTEGER DEFAULT 0, last_used_at INTEGER DEFAULT 0, created_at INTEGER DEFAULT 0, updated_at INTEGER DEFAULT 0
	);
	INSERT INTO users(id,username,email,password_hash,role,status) VALUES (1,'alice','','hash1','admin','active');
	INSERT INTO users(id,username,email,password_hash,role,status) VALUES (2,'bob','','hash2','user','active');
	INSERT INTO proxies(id,name,url,status) VALUES (1,'good','socks5://u:p@127.0.0.1:1080','active');
	INSERT INTO proxies(id,name,url,status) VALUES (2,'bad','not a url','active');
	INSERT INTO groups(id,name,platform,status,rpm) VALUES (1,'default','chatgpt','active',60);
	INSERT INTO groups(id,name,platform,status,rpm) VALUES (2,'team','chatgpt','active',120);
	INSERT INTO accounts(id,name,platform,group_id,access_token,refresh_token,proxy_id,status) VALUES (10,'acc1','chatgpt',2,'tok_abc','ref_xyz',1,'active');
	`
	if _, err := db.Exec(legacyDDL); err != nil {
		t.Fatalf("seed legacy db: %v", err)
	}
	_ = db.Close()

	st, err := InitAt(dbPath)
	if err != nil {
		t.Fatalf("InitAt migration failed: %v", err)
	}
	defer st.Close()

	alice := st.FindUserByEmail("alice@chat2api.local")
	bob := st.FindUserByEmail("bob@chat2api.local")
	if alice == nil || bob == nil {
		t.Fatalf("expected migrated fallback emails for alice and bob, got alice=%v bob=%v", alice, bob)
	}

	p1 := st.GetProxy(1)
	if p1 == nil || p1.Protocol != "socks5" || p1.Host != "127.0.0.1" || p1.Port != 1080 || p1.Username != "u" || p1.Password != "p" {
		t.Fatalf("unexpected migrated proxy 1: %+v", p1)
	}
	if p1.BuildURL() != "socks5://u:p@127.0.0.1:1080" {
		t.Fatalf("unexpected BuildURL: %s", p1.BuildURL())
	}
	if st.GetProxy(2) == nil {
		t.Fatalf("malformed legacy proxy should survive migration")
	}

	acc := st.GetAccount(10)
	if acc == nil || len(acc.GroupIDs) != 1 || acc.GroupIDs[0] != 2 {
		t.Fatalf("expected account 10 migrated into account_groups [2], got %+v", acc)
	}
	if acc.AccessToken != "tok_abc" || acc.RefreshToken != "ref_xyz" {
		t.Fatalf("expected migrated credentials preserved, got access=%q refresh=%q", acc.AccessToken, acc.RefreshToken)
	}
}

func TestAccountManyToManyGroupsAndProxyBinding(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	g1 := st.ListAllGroups()[0]
	g2, err := st.CreateGroup(GroupInput{Name: "pro", Platform: PlatformChatGPT, Status: StatusActive, RateMultiplier: 1.5})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	p1, err := st.CreateProxy(ProxyInput{Name: "us-1", Protocol: "http", Host: "10.0.0.2", Port: 8080, Status: StatusActive})
	if err != nil {
		t.Fatalf("CreateProxy: %v", err)
	}

	acc, err := st.CreateAccount(AccountInput{
		Name:        "cgpt-1",
		Platform:    PlatformChatGPT,
		Type:        "oauth",
		AccessToken: "eyJtest.token",
		GroupIDs:    []int64{g1.ID, g2.ID},
		ProxyID:     p1.ID,
		Concurrency: 4,
		Priority:    10,
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	loaded := st.GetAccount(acc.ID)
	if loaded == nil || len(loaded.GroupIDs) != 2 {
		t.Fatalf("expected 2 group_ids, got %+v", loaded)
	}

	page := st.ListAccountsPage(PageParams{Page: 1, PageSize: 20, GroupID: g2.ID})
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != acc.ID {
		t.Fatalf("expected account filtered by g2, got %+v", page)
	}

	bound := st.ListProxyAccounts(p1.ID)
	if len(bound) != 1 || bound[0].ID != acc.ID {
		t.Fatalf("expected 1 bound account for proxy, got %+v", bound)
	}

	if err := st.DeleteProxy(p1.ID); err != nil {
		t.Fatalf("DeleteProxy: %v", err)
	}
	after := st.GetAccount(acc.ID)
	if after.ProxyID != 0 {
		t.Fatalf("expected proxy_id cleared to 0 after proxy delete, got %d", after.ProxyID)
	}
}

func TestGroupDeletionConflictGuard(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	def := st.ListAllGroups()[0]
	admin := st.FindUserByEmail("admin@chat2api.local")
	vip, err := st.CreateGroup(GroupInput{Name: "vip", Platform: PlatformChatGPT, IsExclusive: true, Status: StatusActive})
	if err != nil {
		t.Fatalf("CreateGroup vip: %v", err)
	}
	key, err := st.CreateAPIKey(APIKeyInput{Name: "vip-key", UserID: admin.ID, GroupID: vip.ID})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	if err := st.DeleteGroup(vip.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict deleting group with bound api key, got %v", err)
	}

	if err := st.DeleteAPIKey(key.ID); err != nil {
		t.Fatalf("DeleteAPIKey: %v", err)
	}
	if err := st.DeleteGroup(vip.ID); err != nil {
		t.Fatalf("expected DeleteGroup vip to succeed once unbound, got %v", err)
	}
	if err := st.DeleteGroup(def.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict deleting last active group, got %v", err)
	}
}

func TestAPIKeyRequiresValidGroup(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	admin := st.FindUserByEmail("admin@chat2api.local")
	def := st.ListAllGroups()[0]

	if _, err := st.CreateAPIKey(APIKeyInput{Name: "bad", UserID: admin.ID, GroupID: 0}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for group_id=0, got %v", err)
	}

	k, err := st.CreateAPIKey(APIKeyInput{
		Name:        "custom",
		UserID:      admin.ID,
		GroupID:     def.ID,
		CustomKey:   "sk-mycustomkey1234567890",
		IPWhitelist: []string{"127.0.0.1", "10.0.0.0/8"},
		IPBlacklist: []string{"192.168.1.5"},
		Quota:       25.5,
		QuotaTokens: 100000,
		RateLimit5h: 2.0,
		RateLimit1d: 5.0,
		RateLimit7d: 20.0,
	})
	if err != nil {
		t.Fatalf("CreateAPIKey custom: %v", err)
	}
	found := st.FindAPIKey("sk-mycustomkey1234567890")
	if found == nil || found.ID != k.ID || len(found.IPWhitelist) != 2 || found.Quota != 25.5 || found.RateLimit5h != 2.0 {
		t.Fatalf("unexpected loaded api key: %+v", found)
	}
}

func TestCheckProxyParsesTrace(t *testing.T) {
	ip, loc := parseCloudflareTrace("fl=123\nh=chatgpt.com\nip=1.2.3.4\nts=1700000000\nloc=US\n")
	if ip != "1.2.3.4" || loc != "US" {
		t.Fatalf("expected ip=1.2.3.4 loc=US, got ip=%q loc=%q", ip, loc)
	}
}
