package store

import (
	"errors"
	"math"
	"path/filepath"
	"testing"
	"time"
)

func TestSettleRequestUsageDoesNotDoubleCountReasoningTokens(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "reasoning_bill.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	_, err = st.UpdateSystemSettings(map[string]string{
		"default_input_price_per_1m":  "2.0",
		"default_output_price_per_1m": "10.0",
	})
	if err != nil {
		t.Fatalf("UpdateSystemSettings: %v", err)
	}
	u, err := st.CreateUser(UserInput{Email: "bill@example.com", Password: "password123", Balance: 10.0})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	grp := st.ListAllGroups()[0]
	k, err := st.CreateAPIKey(APIKeyInput{UserID: u.ID, GroupID: grp.ID, Name: "k1"})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	// Per OpenAI Responses API semantics, OutputTokens (2000) already includes ReasoningTokens (500).
	// Expected total_tokens = 1000 + 2000 = 3000.
	// Expected cost = (1000*2 + 2000*10) / 1e6 = 0.022 USD (NOT 0.027 USD).
	log, err := st.SettleRequestUsage(UsageSettlementInput{
		UserID:          u.ID,
		APIKeyID:        k.ID,
		GroupID:         grp.ID,
		Platform:        PlatformChatGPT,
		Model:           "gpt-5",
		InputTokens:     1000,
		OutputTokens:    2000,
		ReasoningTokens: 500,
	})
	if err != nil {
		t.Fatalf("SettleRequestUsage: %v", err)
	}
	if log.TotalTokens != 3000 {
		t.Fatalf("expected total_tokens=3000 (not double-counting reasoning), got %d", log.TotalTokens)
	}
	if math.Abs(log.CostUSD-0.022) > 1e-6 {
		t.Fatalf("expected cost_usd=0.022 (not double-billing reasoning), got %f", log.CostUSD)
	}
}

func TestUpdateAccountPreservesRefreshAndIDTokenOnEmptyString(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "acc_preserve.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	acc, err := st.CreateAccount(AccountInput{
		Name:         "acc-1",
		Platform:     PlatformChatGPT,
		AccessToken:  "at-1",
		RefreshToken: "rt-keep",
		IDToken:      "id-keep",
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	empty := ""
	updated, err := st.UpdateAccount(acc.ID, AccountUpdate{
		AccessToken:  &empty,
		RefreshToken: &empty,
		IDToken:      &empty,
	})
	if err != nil {
		t.Fatalf("UpdateAccount: %v", err)
	}
	if updated.RefreshToken != "rt-keep" || updated.IDToken != "id-keep" {
		t.Fatalf("expected empty update strings to preserve tokens, got rt=%q id=%q", updated.RefreshToken, updated.IDToken)
	}
}

func TestUpdateUserProtectsLastAdmin(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "last_admin.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	admin := st.FindUserByEmail("admin@chat2api.local")
	if admin == nil {
		t.Fatalf("missing bootstrap admin")
	}
	disabled := StatusDisabled
	if _, err := st.UpdateUser(admin.ID, UserUpdate{Status: &disabled}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict disabling last admin, got %v", err)
	}
	roleUser := RoleUser
	if _, err := st.UpdateUser(admin.ID, UserUpdate{Role: &roleUser}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict demoting last admin, got %v", err)
	}
}

func TestAvailableGroupsRequiresSubscriptionEvenForAdmin(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "avail_sub_admin.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	admin := st.FindUserByEmail("admin@chat2api.local")
	subGrp, err := st.CreateGroup(GroupInput{
		Name:             "sub-only",
		Platform:         PlatformChatGPT,
		SubscriptionType: SubTypeSubscription,
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	for _, g := range st.ListAvailableGroupsForUser(admin.ID) {
		if g.ID == subGrp.ID {
			t.Fatalf("admin should not see unsubscribed subscription group in available groups (V1Auth requires active subscription)")
		}
	}
	if _, err := st.AssignSubscription(SubscriptionAssignInput{UserID: admin.ID, GroupID: subGrp.ID, ValidityDays: 7}); err != nil {
		t.Fatalf("AssignSubscription: %v", err)
	}
	found := false
	for _, g := range st.ListAvailableGroupsForUser(admin.ID) {
		if g.ID == subGrp.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected admin to see subscription group after active subscription assigned")
	}
}

func TestVerifyCodeBruteForceInvalidatedAfterMaxFailures(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "verify_brute.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	// 1) Up to 4 wrong tries followed by the right hash still succeeds
	_ = st.SaveVerifyCode("ok@example.com", "reset_password", "real-hash-1", time.Now().Add(10*time.Minute))
	for i := 0; i < 2; i++ {
		if st.ConsumeVerifyCode("ok@example.com", "reset_password", "wrong-hash") {
			t.Fatalf("unexpected success on wrong hash")
		}
	}
	if !st.ConsumeVerifyCode("ok@example.com", "reset_password", "real-hash-1") {
		t.Fatalf("expected valid code to succeed after 2 wrong attempts")
	}

	// 2) 5 wrong tries must invalidate the active verify code so the 6th attempt with the real hash fails
	_ = st.SaveVerifyCode("victim@example.com", "reset_password", "real-hash-2", time.Now().Add(10*time.Minute))
	for i := 0; i < 5; i++ {
		if st.ConsumeVerifyCode("victim@example.com", "reset_password", "wrong-hash") {
			t.Fatalf("unexpected success on wrong hash")
		}
	}
	if st.ConsumeVerifyCode("victim@example.com", "reset_password", "real-hash-2") {
		t.Fatalf("expected verify code to be invalidated after 5 failed attempts")
	}
}

func TestProxyJSONRedactsPasswordAndUpdatePreservesEmptyPassword(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "proxy_redact.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	p, err := st.CreateProxy(ProxyInput{
		Name:     "hk-1",
		Protocol: "http",
		Host:     "127.0.0.1",
		Port:     8080,
		Username: "proxyuser",
		Password: "SuperSecretProxyPassword!",
	})
	if err != nil {
		t.Fatalf("CreateProxy: %v", err)
	}
	if p.BuildURL() != "http://proxyuser:SuperSecretProxyPassword%21@127.0.0.1:8080" {
		t.Fatalf("expected internal BuildURL to keep credentials, got %q", p.BuildURL())
	}

	rawProxyJSON, err := mustMarshalErr(p)
	if err != nil {
		t.Fatalf("marshal proxy: %v", err)
	}
	if containsStr(rawProxyJSON, "SuperSecretProxyPassword") {
		t.Fatalf("Proxy JSON leaked cleartext password: %s", rawProxyJSON)
	}
	if !containsStr(rawProxyJSON, `"has_password":true`) {
		t.Fatalf("expected Proxy JSON to include has_password:true, got %s", rawProxyJSON)
	}

	acc, err := st.CreateAccount(AccountInput{
		Name:        "proxied-acc",
		Platform:    PlatformChatGPT,
		AccessToken: "at-1",
		ProxyID:     p.ID,
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if !containsStr(acc.ProxyURL, "SuperSecretProxyPassword") {
		t.Fatalf("expected in-memory Account.ProxyURL for pool sync, got %q", acc.ProxyURL)
	}
	rawAccJSON, err := mustMarshalErr(acc)
	if err != nil {
		t.Fatalf("marshal account: %v", err)
	}
	if containsStr(rawAccJSON, "SuperSecretProxyPassword") {
		t.Fatalf("Account JSON leaked ProxyURL password: %s", rawAccJSON)
	}

	// Empty password on UpdateProxy preserves existing password
	empty := ""
	updated, err := st.UpdateProxy(p.ID, ProxyUpdate{Password: &empty})
	if err != nil {
		t.Fatalf("UpdateProxy: %v", err)
	}
	if !containsStr(updated.BuildURL(), "SuperSecretProxyPassword") {
		t.Fatalf("expected empty password update to preserve existing password, got %q", updated.BuildURL())
	}
}

func mustMarshalErr(v any) (string, error) {
	b, err := jsonMarshalForTest(v)
	return string(b), err
}

func TestFindChatGPTAccountByIdentitySeparatesPersonalAndTeamSameEmail(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "acc_identity.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	personal, err := st.CreateAccount(AccountInput{
		Name:        "personal",
		Platform:    PlatformChatGPT,
		Email:       "owner@example.com",
		AccountID:   "acc-personal-111",
		AccessToken: "at-p",
	})
	if err != nil {
		t.Fatalf("CreateAccount personal: %v", err)
	}

	// Looking up a DIFFERENT workspace AccountID under the SAME email must NOT return personal!
	if got := st.FindChatGPTAccountByIdentity("acc-team-222", "owner@example.com"); got != nil {
		t.Fatalf("expected nil for new workspace acc-team-222 under same email, got account id=%d (%s)", got.ID, got.AccountID)
	}
	// Exact account_id match returns personal
	if got := st.FindChatGPTAccountByIdentity("acc-personal-111", "owner@example.com"); got == nil || got.ID != personal.ID {
		t.Fatalf("expected exact account_id match, got %+v", got)
	}

	// Legacy account without AccountID falls back to email match
	legacy, err := st.CreateAccount(AccountInput{
		Name:        "legacy",
		Platform:    PlatformChatGPT,
		Email:       "legacy@example.com",
		AccountID:   "",
		AccessToken: "at-l",
	})
	if err != nil {
		t.Fatalf("CreateAccount legacy: %v", err)
	}
	if got := st.FindChatGPTAccountByIdentity("acc-upgraded-333", "legacy@example.com"); got == nil || got.ID != legacy.ID {
		t.Fatalf("expected email fallback for legacy account without account_id, got %+v", got)
	}
}

func TestLegacySchemaDropsInlineUsernameUniqueAndBackfillsZeroGroupKeys(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy_v1.db")
	// Seed a legacy v1 schema with inline `username TEXT UNIQUE` and a disabled admin + zero-group key/account
	rawSt := &Store{path: dbPath}
	rawDB, err := openRawSQLiteForTest(dbPath)
	if err != nil {
		t.Fatalf("openRawSQLite: %v", err)
	}
	_, err = rawDB.Exec(`
		CREATE TABLE users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT UNIQUE NOT NULL,
			email TEXT NOT NULL DEFAULT '',
			password_hash TEXT NOT NULL DEFAULT 'x',
			role TEXT NOT NULL DEFAULT 'admin',
			status TEXT NOT NULL DEFAULT 'disabled',
			notes TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL DEFAULT 1,
			updated_at INTEGER NOT NULL DEFAULT 1
		);
		INSERT INTO users(username, email, role, status) VALUES('oldadmin', 'oldadmin@local.test', 'admin', 'disabled');
		CREATE TABLE api_keys (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER NOT NULL DEFAULT 0,
			group_id INTEGER NOT NULL DEFAULT 0,
			name TEXT NOT NULL DEFAULT 'legacy-key',
			key TEXT UNIQUE NOT NULL,
			status TEXT NOT NULL DEFAULT 'active',
			quota_tokens INTEGER NOT NULL DEFAULT 0,
			used_tokens INTEGER NOT NULL DEFAULT 0,
			expires_at INTEGER NOT NULL DEFAULT 0,
			last_used_at INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL DEFAULT 1,
			updated_at INTEGER NOT NULL DEFAULT 1
		);
		INSERT INTO api_keys(user_id, group_id, name, key) VALUES(0, 0, 'legacy-k', 'sk-legacy-1234567890abcdef');
		CREATE TABLE accounts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL DEFAULT 'legacy-acc',
			platform TEXT NOT NULL DEFAULT 'chatgpt',
			type TEXT NOT NULL DEFAULT 'oauth',
			group_id INTEGER NOT NULL DEFAULT 0,
			access_token TEXT NOT NULL DEFAULT 'at-legacy',
			refresh_token TEXT NOT NULL DEFAULT '',
			id_token TEXT NOT NULL DEFAULT '',
			account_id TEXT NOT NULL DEFAULT '',
			team_user_id TEXT NOT NULL DEFAULT '',
			puid TEXT NOT NULL DEFAULT '',
			email TEXT NOT NULL DEFAULT '',
			base_url TEXT NOT NULL DEFAULT '',
			extra TEXT NOT NULL DEFAULT '{}',
			proxy_id INTEGER NOT NULL DEFAULT 0,
			priority INTEGER NOT NULL DEFAULT 50,
			status TEXT NOT NULL DEFAULT 'active',
			expires_at INTEGER NOT NULL DEFAULT 0,
			rate_limited_until INTEGER NOT NULL DEFAULT 0,
			last_used_at INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL DEFAULT 1,
			updated_at INTEGER NOT NULL DEFAULT 1
		);
		INSERT INTO accounts(name, access_token) VALUES('legacy-acc', 'at-legacy');
	`)
	_ = rawDB.Close()
	_ = rawSt
	if err != nil {
		t.Fatalf("seed legacy schema: %v", err)
	}

	st, err := InitAt(dbPath)
	if err != nil {
		t.Fatalf("InitAt on legacy DB: %v", err)
	}
	defer st.Close()

	// 1) Two users sharing same email prefix ("alice") across domains must NOT fail on username UNIQUE
	if _, err := st.CreateUser(UserInput{Email: "alice@domain1.com", Password: "password123"}); err != nil {
		t.Fatalf("CreateUser alice@domain1.com: %v", err)
	}
	if _, err := st.CreateUser(UserInput{Email: "alice@domain2.com", Password: "password123"}); err != nil {
		t.Fatalf("CreateUser alice@domain2.com failed (inline username UNIQUE left behind!): %v", err)
	}

	// 2) At least one active admin exists
	var activeAdmins int
	_ = st.DB().QueryRow(`SELECT COUNT(*) FROM users WHERE role = 'admin' AND status = 'active'`).Scan(&activeAdmins)
	if activeAdmins < 1 {
		t.Fatalf("expected bootstrap to ensure >=1 active admin when existing admin was disabled, got %d", activeAdmins)
	}

	// 3) Legacy api_key with user_id=0, group_id=0 is backfilled so V1Auth accepts it
	k := st.FindAPIKey("sk-legacy-1234567890abcdef")
	if k == nil || k.GroupID <= 0 || k.UserID <= 0 {
		t.Fatalf("expected legacy api_key backfilled with valid user_id and group_id, got %+v", k)
	}
	accs := st.ListAccounts()
	if len(accs) == 0 || len(accs[0].GroupIDs) == 0 {
		t.Fatalf("expected orphan legacy account backfilled into default group, got %+v", accs)
	}
}

func TestDeleteUserCountsOnlyActiveAdminsAndAdjustBalanceValidatesInput(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "del_admin.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	admin1 := st.FindUserByEmail("admin@chat2api.local")
	admin2, err := st.CreateUser(UserInput{Email: "admin2@chat2api.local", Password: "password123", Role: RoleAdmin})
	if err != nil {
		t.Fatalf("CreateUser admin2: %v", err)
	}
	disabled := StatusDisabled
	if _, err := st.UpdateUser(admin2.ID, UserUpdate{Status: &disabled}); err != nil {
		t.Fatalf("disable admin2: %v", err)
	}
	// Deleting admin1 when admin2 is disabled would leave 0 active admins!
	if err := st.DeleteUser(admin1.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict deleting sole active admin when other admin is disabled, got %v", err)
	}

	u, err := st.CreateUser(UserInput{Email: "bal@example.com", Password: "password123", Balance: 10})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -5} {
		if _, err := st.AdjustUserBalance(u.ID, bad, "add"); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput for amount=%v, got %v", bad, err)
		}
	}
	if after := st.GetUser(u.ID); after.Balance != 10 {
		t.Fatalf("expected balance untouched at 10, got %v", after.Balance)
	}
}

func TestRedeemSubscriptionCodeFailsWithoutBurningIfGroupDeleted(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "redeem_del_grp.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	u, err := st.CreateUser(UserInput{Email: "subuser@example.com", Password: "password123"})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	grp, err := st.CreateGroup(GroupInput{Name: "temp-sub-grp", Platform: PlatformChatGPT, SubscriptionType: SubTypeSubscription})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	codes, err := st.GenerateRedeemCodes(RedeemGenerateInput{Type: "subscription", GroupID: grp.ID, ValidityDays: 30, Count: 1})
	if err != nil {
		t.Fatalf("GenerateRedeemCodes: %v", err)
	}
	if err := st.DeleteGroup(grp.ID); err != nil {
		t.Fatalf("DeleteGroup: %v", err)
	}

	if _, err := st.RedeemCodeForUser(u.ID, codes[0].Code); err == nil {
		t.Fatalf("expected error redeeming subscription code for deleted group")
	}
	rcAfter := st.GetRedeemCode(codes[0].ID)
	if rcAfter == nil || rcAfter.Status != "unused" {
		t.Fatalf("expected redeem code not burned when target group is missing, got %+v", rcAfter)
	}
}

func TestDashboardStatsMutuallyExclusiveAccountBuckets(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "dash_buckets.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	schedFalse := false
	// 1) Healthy active schedulable account
	if _, err := st.CreateAccount(AccountInput{Name: "healthy", Platform: PlatformChatGPT, AccessToken: "at-1"}); err != nil {
		t.Fatalf("create healthy: %v", err)
	}
	// 2) Active schedulable but currently rate-limited
	rlAcc, err := st.CreateAccount(AccountInput{Name: "rl", Platform: PlatformChatGPT, AccessToken: "at-2"})
	if err != nil {
		t.Fatalf("create rl: %v", err)
	}
	st.SetAccountRateLimit(rlAcc.ID, time.Now().Add(time.Hour).Unix())
	// 3) Error account (also has a stale future rate_limited_until to verify no double-counting)
	errAcc, err := st.CreateAccount(AccountInput{Name: "err", Platform: PlatformChatGPT, AccessToken: "at-3"})
	if err != nil {
		t.Fatalf("create err: %v", err)
	}
	st.SetAccountRateLimit(errAcc.ID, time.Now().Add(time.Hour).Unix())
	st.SetAccountError(errAcc.ID, "401 revoked")
	// 4) Inactive / non-schedulable account
	if _, err := st.CreateAccount(AccountInput{Name: "paused", Platform: PlatformChatGPT, AccessToken: "at-4", Schedulable: &schedFalse}); err != nil {
		t.Fatalf("create paused: %v", err)
	}

	stats := st.DashboardStats(0)
	if stats.TotalAccounts != 4 {
		t.Fatalf("expected TotalAccounts=4, got %d", stats.TotalAccounts)
	}
	if stats.HealthyAccounts != 1 || stats.RateLimitedAccounts != 1 || stats.ErrorAccounts != 1 || stats.InactiveAccounts != 1 {
		t.Fatalf("expected mutually exclusive buckets (1/1/1/1), got healthy=%d rl=%d err=%d inactive=%d",
			stats.HealthyAccounts, stats.RateLimitedAccounts, stats.ErrorAccounts, stats.InactiveAccounts)
	}
	if stats.HealthyAccounts+stats.RateLimitedAccounts+stats.ErrorAccounts+stats.InactiveAccounts != stats.TotalAccounts {
		t.Fatalf("account buckets do not sum to TotalAccounts")
	}
}

func TestDashboardHealthAggregatesHourlyBuckets(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "dash_health.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	for _, code := range []int{200, 200, 429, 502} {
		if _, err := st.SettleRequestUsage(UsageSettlementInput{
			Platform:   PlatformChatGPT,
			Model:      "gpt-6",
			StatusCode: code,
		}); err != nil {
			t.Fatalf("SettleRequestUsage(%d): %v", code, err)
		}
	}

	res := st.DashboardHealth(24)
	if len(res.Buckets) != 24 {
		t.Fatalf("expected 24 hourly buckets, got %d", len(res.Buckets))
	}
	if res.TotalSuccess != 2 || res.Total4xx != 1 || res.Total5xx != 1 {
		t.Fatalf("expected 2 success / 1 4xx / 1 5xx, got %+v", res)
	}
	if math.Abs(res.SuccessRate-50.0) > 0.01 {
		t.Fatalf("expected SuccessRate=50.0, got %f", res.SuccessRate)
	}
}
