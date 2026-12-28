package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStoreBootstrapAndCRUD(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "management.json")
	t.Setenv("CHAT2API_ADMIN_PASSWORD", "admin-pass-123")
	st, err := InitAt(path)
	if err != nil {
		t.Fatal(err)
	}
	// admin bootstrap + default group
	admin, err := st.Authenticate("admin", "admin-pass-123")
	if err != nil || admin.Role != RoleAdmin {
		t.Fatalf("admin login failed: %v %+v", err, admin)
	}
	groups := st.ListGroups()
	if len(groups) != 1 || groups[0].Platform != PlatformChatGPT {
		t.Fatalf("groups=%+v", groups)
	}
	defaultGroup := groups[0].ID

	// user CRUD + session
	u, err := st.CreateUser("alice", "a@example.com", "pw123456", RoleUser, StatusActive, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Authenticate("alice", "pw123456"); err != nil {
		t.Fatal(err)
	}
	sess, err := st.CreateSession(u.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, got := st.GetSession(sess.Token); got == nil || got.ID != u.ID {
		t.Fatalf("session lookup failed")
	}
	newEmail := "alice2@example.com"
	if updated, err := st.UpdateUser(u.ID, UserUpdate{Email: &newEmail}); err != nil || updated.Email != newEmail {
		t.Fatalf("update user: %v %+v", err, updated)
	}

	// proxy CRUD
	proxy, err := st.CreateProxy("p1", "http://127.0.0.1:7890")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateProxy(proxy.ID, ProxyUpdate{Name: strPtr("p1-renamed")}); err != nil {
		t.Fatal(err)
	}

	// group CRUD
	grp, err := st.CreateGroup("g2", "anthropic", "reserved", StatusActive, []string{"claude-*", "gpt-4o"}, 60)
	if err != nil {
		t.Fatal(err)
	}
	if grp.Platform != "anthropic" {
		t.Fatalf("platform=%s", grp.Platform)
	}

	// account CRUD + proxy binding
	acc, err := st.CreateAccount(AccountInput{Name: "acc1", AccessToken: "eyJhbGciOiJSUzI1NiI.eyJleHAiOjQxMDI0NDQ4MDB9.sig", GroupID: defaultGroup, ProxyID: proxy.ID, RefreshToken: "rt"})
	if err != nil {
		t.Fatal(err)
	}
	if acc.ExpiresAt <= time.Now().Unix() {
		t.Fatalf("expires_at=%d", acc.ExpiresAt)
	}
	newPrio := 5
	if updated, err := st.UpdateAccount(acc.ID, AccountUpdate{Priority: &newPrio}); err != nil || updated.Priority != 5 {
		t.Fatalf("update account: %v", err)
	}
	if got := ProxyForAccount(st, acc); got != proxy.URL {
		t.Fatalf("proxy bind=%q", got)
	}

	// api key CRUD + validation
	key, err := st.CreateAPIKey(APIKeyInput{Name: "k1", UserID: u.ID, GroupID: defaultGroup, QuotaTokens: 100})
	if err != nil {
		t.Fatal(err)
	}
	if found := st.FindAPIKey(key.Key); found == nil || found.ID != key.ID {
		t.Fatal("api key lookup failed")
	}
	if code, _ := st.ValidateAPIKey(key); code != 0 {
		t.Fatalf("valid key rejected: %d", code)
	}
	st.AddAPIKeyUsage(key.ID, 100)
	if code, _ := st.ValidateAPIKey(st.GetAPIKey(key.ID)); code != 429 {
		t.Fatalf("quota check failed: %d", code)
	}
	newKey, err := st.ResetAPIKeyValue(key.ID)
	if err != nil || newKey.Key == key.Key {
		t.Fatalf("reset key failed: %v", err)
	}
	if st.FindAPIKey(key.Key) != nil {
		t.Fatal("old key should be invalid after reset")
	}

	// delete group falls back accounts/keys to another group
	if err := st.DeleteGroup(defaultGroup); err != nil {
		t.Fatal(err)
	}
	if got := st.GetAccount(acc.ID); got.GroupID != grp.ID {
		t.Fatalf("account group fallback=%d want %d", got.GroupID, grp.ID)
	}

	// persistence: reload file and verify
	if err := st.saveLocked(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	reloaded, err := InitAt(path)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.FindAPIKey(newKey.Key) == nil {
		t.Fatal("persisted key missing after reload")
	}
	if len(reloaded.ListAccounts()) != 1 {
		t.Fatalf("accounts=%d", len(reloaded.ListAccounts()))
	}
}

func strPtr(s string) *string { return &s }

func TestGroupPolicyAllowlistAndAudit(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CHAT2API_ADMIN_PASSWORD", "pw")
	st, err := InitAt(filepath.Join(dir, "management.json"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := st.CreateGroup("policy", "chatgpt", "", StatusActive, []string{"gpt-6", "auto"}, 30)
	if err != nil {
		t.Fatal(err)
	}
	if !g.AllowsModel("gpt-6") || !g.AllowsModel("AUTO") || g.AllowsModel("gpt-4o") {
		t.Fatalf("allowlist mismatch: %+v", g.ModelAllowlist)
	}
	allow := []string{"claude-*"}
	if updated, err := st.UpdateGroup(g.ID, GroupUpdate{ModelAllowlist: &allow, RPM: intPtr(10)}); err != nil || updated.RPM != 10 || !updated.AllowsModel("claude-*") || updated.AllowsModel("gpt-6") {
		t.Fatalf("update group failed: %v %+v", err, updated)
	}
	st.AppendAudit("admin", "group.update", "policy", "rpm=10")
	logs := st.ListAudits(10)
	if len(logs) != 1 || logs[0].Action != "group.update" || logs[0].Actor != "admin" {
		t.Fatalf("audits=%+v", logs)
	}
	// SQLite 默认存储：路径应为 .db 文件
	if _, err := os.Stat(st.Path()); err != nil {
		t.Fatalf("sqlite db missing: %v", err)
	}
}

func intPtr(v int) *int { return &v }

func TestModerationMaskAndBlock(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CHAT2API_ADMIN_PASSWORD", "pw")
	st, err := InitAt(filepath.Join(dir, "management.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateModerationRule(ModerationRuleInput{Name: "mask1", Pattern: "秘密词", Action: "mask"}); err != nil {
		t.Fatal(err)
	}
	d := st.ModerateRequest("这里有秘密词")
	if d.Blocked || d.Action != "mask" || !strings.Contains(d.Text, "***") || strings.Contains(d.Text, "秘密词") {
		t.Fatalf("mask decision=%+v", d)
	}
	if _, err := st.CreateModerationRule(ModerationRuleInput{Name: "block1", Pattern: "^bad", IsRegex: true, Action: "block"}); err != nil {
		t.Fatal(err)
	}
	d2 := st.ModerateRequest("bad content")
	if !d2.Blocked || d2.Rule != "block1" {
		t.Fatalf("block decision=%+v", d2)
	}
	if d3 := st.ModerateRequest("normal text"); d3.Blocked {
		t.Fatalf("normal text should pass: %+v", d3)
	}
}

func TestBillingOrderAndRedeem(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CHAT2API_ADMIN_PASSWORD", "pw")
	st, err := InitAt(filepath.Join(dir, "management.json"))
	if err != nil {
		t.Fatal(err)
	}
	u, err := st.CreateUser("payuser", "", "pw123456", RoleUser, StatusActive, "")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := st.CreatePlan(PlanInput{Name: "basic", PriceCents: 100, TokenQuota: 1000, DurationDays: 10})
	if err != nil {
		t.Fatal(err)
	}
	order, err := st.CreateOrder(u.ID, plan.ID, "mock", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.PayOrder(order.ID); err != nil {
		t.Fatal(err)
	}
	hasQuota, remaining, sub := st.QuotaState(u.ID)
	if !hasQuota || remaining != 1000 || sub == nil || sub.TokenQuota != 1000 {
		t.Fatalf("after pay: has=%v remaining=%d sub=%+v", hasQuota, remaining, sub)
	}
	// 二次支付被拒绝
	if _, _, err := st.PayOrder(order.ID); err == nil {
		t.Fatal("double pay should fail")
	}
	// 用量扣减
	st.ConsumeUserTokens(u.ID, 300)
	if _, remaining, _ := st.QuotaState(u.ID); remaining != 700 {
		t.Fatalf("remaining=%d", remaining)
	}
	// 兑换码
	codes, err := st.CreateRedeemCodes(RedeemCodeInput{PlanID: plan.ID, Count: 1})
	if err != nil || len(codes) != 1 {
		t.Fatalf("codes=%v err=%v", codes, err)
	}
	if _, _, err := st.RedeemCodeForUser(u.ID, codes[0].Code); err != nil {
		t.Fatal(err)
	}
	if _, remaining, _ := st.QuotaState(u.ID); remaining != 1700 {
		t.Fatalf("after redeem remaining=%d", remaining)
	}
	if _, _, err := st.RedeemCodeForUser(u.ID, codes[0].Code); err == nil {
		t.Fatal("reuse code should fail")
	}
	// 额度耗尽
	st.ConsumeUserTokens(u.ID, 1700)
	if has, remaining, _ := st.QuotaState(u.ID); !has || remaining > 0 {
		t.Fatalf("exhausted: has=%v remaining=%d", has, remaining)
	}
}
