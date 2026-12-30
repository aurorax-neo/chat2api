package store

import (
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestListSubscriptionsPageDoesNotDeadlockOnWindowRolloverOrExpiry(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "sub_deadlock.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	u, err := st.CreateUser(UserInput{Email: "sub@deadlock.local", Password: "password123"})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	grp, err := st.CreateGroup(GroupInput{Name: "sub-grp", Platform: PlatformChatGPT, SubscriptionType: SubTypeSubscription})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	past := time.Now().Add(-48 * time.Hour).Unix()
	_, err = st.DB().Exec(
		`INSERT INTO subscriptions(user_id, group_id, status, daily_usage_usd, weekly_usage_usd, monthly_usage_usd, daily_window_start, weekly_window_start, monthly_window_start, expires_at, assigned_by, notes, created_at, updated_at)
		 VALUES(?, ?, 'active', 5.0, 10.0, 20.0, ?, ?, ?, ?, 1, '', ?, ?)`,
		u.ID, grp.ID, past, past, past, past, past, past,
	)
	if err != nil {
		t.Fatalf("insert stale subscription: %v", err)
	}

	done := make(chan PageResult[*Subscription], 1)
	go func() {
		done <- st.ListSubscriptionsPage(PageParams{Page: 1, PageSize: 20, UserID: u.ID})
	}()

	select {
	case res := <-done:
		if len(res.Items) != 1 || res.Items[0].Status != "expired" || res.Items[0].DailyUsageUSD != 0 {
			t.Fatalf("expected normalized expired subscription with reset usage, got %+v", res.Items)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("ListSubscriptionsPage deadlocked on MaxOpenConns(1) while normalizing subscription windows!")
	}
}

func TestConcurrentAssignSubscriptionDoesNotCreateDuplicateActiveRows(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "sub_conc.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	u, _ := st.CreateUser(UserInput{Email: "conc@sub.local", Password: "password123"})
	grp, _ := st.CreateGroup(GroupInput{Name: "conc-sub-grp", Platform: PlatformChatGPT, SubscriptionType: SubTypeSubscription})

	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := st.AssignSubscription(SubscriptionAssignInput{
				UserID:       u.ID,
				GroupID:      grp.ID,
				ValidityDays: 10,
			}); err != nil {
				t.Errorf("AssignSubscription err: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()

	var activeCnt int64
	_ = st.DB().QueryRow(`SELECT COUNT(*) FROM subscriptions WHERE user_id = ? AND group_id = ? AND status = 'active'`, u.ID, grp.ID).Scan(&activeCnt)
	if activeCnt != 1 {
		t.Fatalf("expected exactly 1 active subscription row after concurrent AssignSubscription, got %d", activeCnt)
	}
}

func TestAccountAndProxySearchDoNotMatchHiddenSecretsAndMicroCostCeils(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "search_blind.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	_, err = st.CreateAccount(AccountInput{
		Name:        "visible-acc",
		Platform:    PlatformChatGPT,
		Email:       "visible@example.com",
		AccessToken: "SECRET_HIDDEN_ACC_TOKEN_XYZ987",
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if res := st.ListAccountsPage(PageParams{Page: 1, PageSize: 20, Search: "SECRET_HIDDEN_ACC_TOKEN"}); res.Total != 0 {
		t.Fatalf("ListAccountsPage matched hidden access_token via LIKE search! total=%d", res.Total)
	}

	_, err = st.CreateProxy(ProxyInput{
		Name:     "visible-proxy",
		Protocol: "http",
		Host:     "198.51.100.5",
		Port:     8080,
		Username: "puser",
		Password: "SECRET_PROXY_PASSWORD_QWE123",
	})
	if err != nil {
		t.Fatalf("CreateProxy: %v", err)
	}
	if res := st.ListProxiesPage(PageParams{Page: 1, PageSize: 20, Search: "SECRET_PROXY_PASSWORD"}); res.Total != 0 {
		t.Fatalf("ListProxiesPage matched hidden proxy password via LIKE search! total=%d", res.Total)
	}

	// Micro-cost settlement must ceil positive non-zero spend to at least $0.000001 instead of rounding to 0
	_, _ = st.UpdateSystemSettings(map[string]string{
		"default_input_price_per_1m":  "0.1", // 1 token = $1e-7 < $0.5e-6
		"default_output_price_per_1m": "0.1",
	})
	u, _ := st.CreateUser(UserInput{Email: "micro@bill.local", Password: "password123", Balance: 1.0})
	grp := st.ListAllGroups()[0]
	k, _ := st.CreateAPIKey(APIKeyInput{UserID: u.ID, GroupID: grp.ID, Name: "micro-k"})
	logItem, err := st.SettleRequestUsage(UsageSettlementInput{
		UserID:      u.ID,
		APIKeyID:    k.ID,
		GroupID:     grp.ID,
		Model:       "gpt-6-mini",
		InputTokens: 1,
		StatusCode:  200,
	})
	if err != nil {
		t.Fatalf("SettleRequestUsage: %v", err)
	}
	if logItem.CostUSD <= 0 {
		t.Fatalf("expected positive micro-spend floor (>= 1e-6), got %.8f", logItem.CostUSD)
	}
}

func TestInactiveBoundProxyExcludedFromPoolAndSchedulableList(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "inactive_proxy.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	inactiveStatus := StatusInactive
	pr, err := st.CreateProxy(ProxyInput{
		Name:     "down-proxy",
		Protocol: "http",
		Host:     "198.51.100.88",
		Port:     8080,
		Status:   inactiveStatus,
	})
	if err != nil {
		t.Fatalf("CreateProxy: %v", err)
	}
	grp := st.ListAllGroups()[0]
	_, err = st.CreateAccount(AccountInput{
		Name:        "bound-cg",
		Platform:    PlatformChatGPT,
		GroupIDs:    []int64{grp.ID},
		ProxyID:     pr.ID,
		AccessToken: "at-bound-inactive-proxy",
	})
	if err != nil {
		t.Fatalf("CreateAccount chatgpt: %v", err)
	}
	st.SyncPool()

	extGrp, _ := st.CreateGroup(GroupInput{Name: "ext-p", Platform: "openai-compat"})
	_, _ = st.CreateAccount(AccountInput{
		Name:        "bound-ext",
		Platform:    "openai-compat",
		GroupIDs:    []int64{extGrp.ID},
		ProxyID:     pr.ID,
		AccessToken: "sk-bound-inactive-proxy",
	})
	if cands := st.ListSchedulableAccountsByPlatform("openai-compat", extGrp.ID); len(cands) != 0 {
		t.Fatalf("expected account with inactive bound proxy excluded from ListSchedulableAccountsByPlatform, got %d", len(cands))
	}

	// UpdateUser & UpdateAPIKey non-overwrite regression check
	u, _ := st.CreateUser(UserInput{Email: "concurrent-upd@test.local", Password: "password123", Balance: 10.0})
	k, _ := st.CreateAPIKey(APIKeyInput{UserID: u.ID, GroupID: grp.ID, Name: "orig-k", Quota: 50.0})
	// Simulate concurrent settlement directly in DB after application layer could have loaded old struct
	_, _ = st.DB().Exec(`UPDATE users SET balance = 3.25 WHERE id = ?`, u.ID)
	_, _ = st.DB().Exec(`UPDATE api_keys SET quota_used = 12.75, used_tokens = 4321 WHERE id = ?`, k.ID)

	newName := "new-nick"
	afterU, err := st.UpdateUser(u.ID, UserUpdate{Username: &newName})
	if err != nil || afterU.Balance != 3.25 {
		t.Fatalf("UpdateUser without Balance field overwrote settled balance! got %.2f err=%v", afterU.Balance, err)
	}
	newKeyName := "renamed-k"
	afterK, err := st.UpdateAPIKey(k.ID, APIKeyUpdate{Name: &newKeyName})
	if err != nil || afterK.QuotaUsed != 12.75 || afterK.UsedTokens != 4321 {
		t.Fatalf("UpdateAPIKey without Reset flags overwrote settled usage! got %+v err=%v", afterK, err)
	}
}
