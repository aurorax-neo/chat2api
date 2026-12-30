package store

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBootstrapAdminDoesNotPrintPasswordAndRemovesCredentialsFileOnPasswordChange(t *testing.T) {
	t.Setenv("CHAT2API_ADMIN_PASSWORD", "")
	t.Setenv("CHAT2API_ADMIN_EMAIL", "admin@audit.local")

	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "management.db")
	credPath := filepath.Join(tmpDir, "admin.credentials.txt")

	// Capture stdout during bootstrap
	origStdout := os.Stdout
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = wPipe
	st, initErr := InitAt(dbPath)
	_ = wPipe.Close()
	os.Stdout = origStdout
	var outBuf bytes.Buffer
	_, _ = io.Copy(&outBuf, rPipe)
	_ = rPipe.Close()

	if initErr != nil {
		t.Fatalf("InitAt: %v", initErr)
	}
	defer st.Close()

	rawCred, err := os.ReadFile(credPath)
	if err != nil {
		t.Fatalf("expected bootstrap credentials file %s to exist: %v", credPath, err)
	}
	var initPass string
	for _, line := range strings.Split(string(rawCred), "\n") {
		if strings.HasPrefix(line, "password=") {
			initPass = strings.TrimSpace(strings.TrimPrefix(line, "password="))
		}
	}
	if initPass == "" {
		t.Fatalf("expected password= line in %s, got %q", credPath, string(rawCred))
	}
	if strings.Contains(outBuf.String(), initPass) {
		t.Fatalf("stdout leaked plaintext bootstrap admin password! output=%q", outBuf.String())
	}

	admin := st.FindUserByEmail("admin@audit.local")
	if admin == nil {
		t.Fatalf("bootstrap admin not found")
	}
	if err := st.ChangeOwnPassword(admin.ID, initPass, "newStrongPass999"); err != nil {
		t.Fatalf("ChangeOwnPassword: %v", err)
	}
	if _, statErr := os.Stat(credPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected %s to be removed after admin changes password, statErr=%v", credPath, statErr)
	}
}

func TestStoreBackfillDoesNotAttachNonChatGPTAccountToChatGPTDefaultGroup(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "backfill.db")
	st, err := InitAt(dbPath)
	if err != nil {
		t.Fatalf("InitAt 1: %v", err)
	}
	extAcc, err := st.CreateAccount(AccountInput{
		Name:        "ungrouped-openai",
		Platform:    "openai-compat",
		AccessToken: "sk-ext-1",
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if len(extAcc.GroupIDs) != 0 || extAcc.GroupID != 0 {
		t.Fatalf("expected newly created ungrouped external account to have no groups, got %+v", extAcc)
	}
	_ = st.Close()

	// Re-open store (triggers bootstrap backfill)
	st2, err := InitAt(dbPath)
	if err != nil {
		t.Fatalf("InitAt 2: %v", err)
	}
	defer st2.Close()

	reloaded := st2.GetAccount(extAcc.ID)
	if reloaded == nil {
		t.Fatalf("expected external account to survive restart")
	}
	if len(reloaded.GroupIDs) != 0 || reloaded.GroupID != 0 {
		t.Fatalf("bootstrap backfill attached non-chatgpt account to chatgpt default group! got group_id=%d group_ids=%v", reloaded.GroupID, reloaded.GroupIDs)
	}
}

func TestUpdateGroupRejectsPlatformChangeWhenBoundAccountsExist(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "grp_plat.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	grp, err := st.CreateGroup(GroupInput{Name: "cg-grp", Platform: PlatformChatGPT})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	acc, err := st.CreateAccount(AccountInput{
		Name:        "cg-acc",
		Platform:    PlatformChatGPT,
		GroupIDs:    []int64{grp.ID},
		AccessToken: "at-1",
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	nextPlat := "openai-compat"
	if _, err := st.UpdateGroup(grp.ID, GroupUpdate{Platform: &nextPlat}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict changing group platform while bound accounts exist, got %v", err)
	}

	// After removing bound account, platform change succeeds
	if err := st.DeleteAccount(acc.ID); err != nil {
		t.Fatalf("DeleteAccount: %v", err)
	}
	updated, err := st.UpdateGroup(grp.ID, GroupUpdate{Platform: &nextPlat})
	if err != nil || updated.Platform != "openai-compat" {
		t.Fatalf("expected platform update to succeed after unbinding accounts, got updated=%+v err=%v", updated, err)
	}
}

func TestStoreBatchHydrationWindowSpendIndexAndRateLimitDiag(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "perf.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	// 1. Covering index idx_usage_logs_key_time_cost exists
	var idxName string
	if err := st.DB().QueryRow(`SELECT name FROM sqlite_master WHERE type='index' AND name='idx_usage_logs_key_time_cost'`).Scan(&idxName); err != nil {
		t.Fatalf("expected covering index idx_usage_logs_key_time_cost to exist, got err=%v", err)
	}

	// 2. Batch hydration counts & single-query APIKeyWindowSpend
	pr, err := st.CreateProxy(ProxyInput{Name: "p-batch", Protocol: "http", Host: "10.1.2.3", Port: 8080})
	if err != nil {
		t.Fatalf("CreateProxy: %v", err)
	}
	grp, err := st.CreateGroup(GroupInput{Name: "g-batch", Platform: "openai-compat"})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	a1, err := st.CreateAccount(AccountInput{Name: "a1", Platform: "openai-compat", GroupIDs: []int64{grp.ID}, ProxyID: pr.ID, AccessToken: "k1"})
	if err != nil {
		t.Fatalf("CreateAccount a1: %v", err)
	}
	if _, err := st.CreateAccount(AccountInput{Name: "a2", Platform: "openai-compat", GroupIDs: []int64{grp.ID}, ProxyID: pr.ID, AccessToken: "k2"}); err != nil {
		t.Fatalf("CreateAccount a2: %v", err)
	}

	proxies := st.ListAllProxies()
	if len(proxies) != 1 || proxies[0].AccountCnt != 2 {
		t.Fatalf("expected proxy account count 2, got %+v", proxies)
	}
	groups := st.ListAllGroups()
	var foundGrp *Group
	for _, g := range groups {
		if g.ID == grp.ID {
			foundGrp = g
		}
	}
	if foundGrp == nil || foundGrp.AccountCount != 2 || foundGrp.ActiveAccounts != 2 {
		t.Fatalf("expected group account_count=2 active_accounts=2, got %+v", foundGrp)
	}
	accs := st.ListAccountsPage(PageParams{Page: 1, PageSize: 20, Platform: "openai-compat"}).Items
	if len(accs) != 2 || accs[0].ProxyName != "p-batch" || len(accs[0].GroupNames) != 1 || accs[0].GroupNames[0] != "g-batch" {
		t.Fatalf("expected hydrated account proxy & group names, got %+v", accs)
	}

	// 3. HasRateLimitedPlatformAccount diagnostic check
	if st.HasRateLimitedPlatformAccount("openai-compat", grp.ID) {
		t.Fatalf("expected HasRateLimitedPlatformAccount=false before cooldown")
	}
	st.SetAccountRateLimit(a1.ID, time.Now().Add(2*time.Minute).Unix())
	if !st.HasRateLimitedPlatformAccount("openai-compat", grp.ID) {
		t.Fatalf("expected HasRateLimitedPlatformAccount=true after cooldown")
	}

	// 4. APIKeyWindowSpend across 5h, 1d, 7d buckets
	admin := st.FindUserByEmail("admin@chat2api.local")
	key, err := st.CreateAPIKey(APIKeyInput{UserID: admin.ID, GroupID: grp.ID, Name: "win-key"})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	now := time.Now().Unix()
	_, _ = st.DB().Exec(`INSERT INTO usage_logs(user_id, api_key_id, group_id, platform, model, cost_usd, status_code, created_at) VALUES(?, ?, ?, 'openai-compat', 'm1', 1.25, 200, ?)`, admin.ID, key.ID, grp.ID, now-60)
	_, _ = st.DB().Exec(`INSERT INTO usage_logs(user_id, api_key_id, group_id, platform, model, cost_usd, status_code, created_at) VALUES(?, ?, ?, 'openai-compat', 'm1', 2.50, 200, ?)`, admin.ID, key.ID, grp.ID, now-8*3600)
	_, _ = st.DB().Exec(`INSERT INTO usage_logs(user_id, api_key_id, group_id, platform, model, cost_usd, status_code, created_at) VALUES(?, ?, ?, 'openai-compat', 'm1', 4.00, 200, ?)`, admin.ID, key.ID, grp.ID, now-3*24*3600)
	_, _ = st.DB().Exec(`INSERT INTO usage_logs(user_id, api_key_id, group_id, platform, model, cost_usd, status_code, created_at) VALUES(?, ?, ?, 'openai-compat', 'm1', 9.00, 200, ?)`, admin.ID, key.ID, grp.ID, now-10*24*3600)

	s5h, s1d, s7d := st.APIKeyWindowSpend(key.ID)
	if s5h != 1.25 || s1d != 3.75 || s7d != 7.75 {
		t.Fatalf("unexpected APIKeyWindowSpend: got (%.2f, %.2f, %.2f), want (1.25, 3.75, 7.75)", s5h, s1d, s7d)
	}
}
