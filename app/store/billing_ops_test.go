package store

import (
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func floatPtr(v float64) *float64 { return &v }

func TestSubscriptionWindowResetAndStrictQuota(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "billing.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	u, err := st.CreateUser(UserInput{Email: "subuser@example.com", Password: "password123"})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	grp, err := st.CreateGroup(GroupInput{
		Name:             "sub-pro",
		Platform:         PlatformChatGPT,
		SubscriptionType: SubTypeSubscription,
		RateMultiplier:   1.0,
		DailyLimitUSD:    floatPtr(1.0),
		Status:           StatusActive,
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	key, err := st.CreateAPIKey(APIKeyInput{Name: "sub-key", UserID: u.ID, GroupID: grp.ID})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	_, err = st.UpdateSystemSettings(map[string]string{
		"default_input_price_per_1m":  "1000",
		"default_output_price_per_1m": "1000",
	})
	if err != nil {
		t.Fatalf("UpdateSystemSettings: %v", err)
	}

	sub, err := st.AssignSubscription(SubscriptionAssignInput{UserID: u.ID, GroupID: grp.ID, ValidityDays: 30, Notes: "pro"})
	if err != nil {
		t.Fatalf("AssignSubscription: %v", err)
	}
	if ok, _ := st.CheckSubscriptionWindowQuota(sub, grp); !ok {
		t.Fatalf("expected fresh subscription allowed")
	}

	// Settle $0.60 (600 input tokens at $1000/1M)
	if _, err := st.SettleRequestUsage(UsageSettlementInput{
		UserID: u.ID, APIKeyID: key.ID, GroupID: grp.ID, Model: "gpt-6", RequestPath: "/v1/responses", InputTokens: 600,
	}); err != nil {
		t.Fatalf("Settle 1: %v", err)
	}
	sub = st.GetActiveUserGroupSubscription(u.ID, grp.ID)
	if ok, _ := st.CheckSubscriptionWindowQuota(sub, grp); !ok {
		t.Fatalf("expected $0.60 < $1.00 still allowed, got daily=%v", sub.DailyUsageUSD)
	}

	// Settle another $0.50 -> total $1.10 >= $1.00
	if _, err := st.SettleRequestUsage(UsageSettlementInput{
		UserID: u.ID, APIKeyID: key.ID, GroupID: grp.ID, Model: "gpt-6", RequestPath: "/v1/responses", InputTokens: 500,
	}); err != nil {
		t.Fatalf("Settle 2: %v", err)
	}
	sub = st.GetActiveUserGroupSubscription(u.ID, grp.ID)
	if ok, _ := st.CheckSubscriptionWindowQuota(sub, grp); ok {
		t.Fatalf("expected daily limit exceeded (daily=%v >= 1.0)", sub.DailyUsageUSD)
	}

	resetSub, err := st.ResetSubscriptionQuota(sub.ID)
	if err != nil || resetSub.DailyUsageUSD != 0 {
		t.Fatalf("ResetSubscriptionQuota failed: %v %+v", err, resetSub)
	}
	if ok, _ := st.CheckSubscriptionWindowQuota(resetSub, grp); !ok {
		t.Fatalf("expected reset subscription allowed")
	}

	revoked, err := st.RevokeSubscription(sub.ID)
	if err != nil || revoked.Status != "revoked" {
		t.Fatalf("RevokeSubscription: %v %+v", err, revoked)
	}
	if st.GetActiveUserGroupSubscription(u.ID, grp.ID) != nil {
		t.Fatalf("revoked subscription must not be active")
	}
	restored, err := st.RestoreSubscription(sub.ID)
	if err != nil || restored.Status != StatusActive {
		t.Fatalf("RestoreSubscription: %v %+v", err, restored)
	}
}

func TestConcurrentRedeemCodeSingleUseRace(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "race.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	u, err := st.CreateUser(UserInput{Email: "racer@example.com", Password: "password123"})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	codes, err := st.GenerateRedeemCodes(RedeemGenerateInput{Type: "balance", Value: 10.0, Count: 1})
	if err != nil || len(codes) != 1 {
		t.Fatalf("GenerateRedeemCodes: %v %+v", err, codes)
	}

	var okCount int64
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := st.RedeemCodeForUser(u.ID, codes[0].Code); err == nil {
				atomic.AddInt64(&okCount, 1)
			}
		}()
	}
	wg.Wait()

	if okCount != 1 {
		t.Fatalf("expected exactly 1 successful redemption, got %d", okCount)
	}
	after := st.GetUser(u.ID)
	if after.Balance != 10.0 {
		t.Fatalf("expected balance 10.0, got %v", after.Balance)
	}
}

func TestPromoCodeValidationAndMaxUses(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "promo.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	p, err := st.CreatePromoCode(PromoCodeInput{Code: "WELCOME25", BonusAmount: 2.5, MaxUses: 1, Status: StatusActive})
	if err != nil {
		t.Fatalf("CreatePromoCode: %v", err)
	}
	if _, err := st.ValidatePromoCode(p.Code); err != nil {
		t.Fatalf("ValidatePromoCode: %v", err)
	}

	tx1, _ := st.DB().Begin()
	bonus, err := st.ConsumePromoCodeTx(tx1, "welcome25")
	if err != nil || bonus != 2.5 {
		_ = tx1.Rollback()
		t.Fatalf("first consume expected 2.5, got bonus=%v err=%v", bonus, err)
	}
	_ = tx1.Commit()

	tx2, _ := st.DB().Begin()
	if _, err := st.ConsumePromoCodeTx(tx2, "WELCOME25"); err == nil {
		_ = tx2.Rollback()
		t.Fatalf("second consume must fail when max_uses=1")
	}
	_ = tx2.Rollback()
}

func TestSettleRequestUsage_StandardVsSubscription(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "settle.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	admin := st.FindUserByEmail("admin@chat2api.local")
	u, err := st.CreateUser(UserInput{Email: "bill@example.com", Password: "password123", Balance: 5.0})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	stdGrp := st.ListAllGroups()[0]
	_, _ = st.UpdateGroup(stdGrp.ID, GroupUpdate{RateMultiplier: floatPtr(2.0)})
	stdKey, _ := st.CreateAPIKey(APIKeyInput{Name: "k-std", UserID: u.ID, GroupID: stdGrp.ID})
	adminKey, _ := st.CreateAPIKey(APIKeyInput{Name: "k-adm", UserID: admin.ID, GroupID: stdGrp.ID})

	// (a) Zero-price mode -> cost 0, balance unchanged
	log0, err := st.SettleRequestUsage(UsageSettlementInput{
		UserID: u.ID, APIKeyID: stdKey.ID, GroupID: stdGrp.ID, Model: "gpt-6", RequestPath: "/v1/responses",
		InputTokens: 1000, OutputTokens: 500,
	})
	if err != nil || log0.CostUSD != 0 || log0.TotalTokens != 1500 {
		t.Fatalf("zero price settle: %+v err=%v", log0, err)
	}
	if st.GetUser(u.ID).Balance != 5.0 {
		t.Fatalf("expected balance unchanged at 5.0, got %v", st.GetUser(u.ID).Balance)
	}

	// (b) Non-zero pricing ($1000/1M in, $2000/1M out) * rate_multiplier 2.0
	// 500 in ($0.50) + 250 out ($0.50) = $1.00 * 2.0 = $2.00
	_, _ = st.UpdateSystemSettings(map[string]string{
		"default_input_price_per_1m":  "1000",
		"default_output_price_per_1m": "2000",
	})
	log1, err := st.SettleRequestUsage(UsageSettlementInput{
		UserID: u.ID, APIKeyID: stdKey.ID, GroupID: stdGrp.ID, Model: "gpt-6", RequestPath: "/v1/responses",
		InputTokens: 500, OutputTokens: 250,
	})
	if err != nil || log1.CostUSD < 1.99 || log1.CostUSD > 2.01 {
		t.Fatalf("priced settle expected ~$2.00, got %+v err=%v", log1, err)
	}
	if got := st.GetUser(u.ID).Balance; got < 2.99 || got > 3.01 {
		t.Fatalf("expected user balance ~$3.00, got %v", got)
	}
	// Admin balance stays >= 0 (non-blocking)
	if _, err := st.SettleRequestUsage(UsageSettlementInput{
		UserID: admin.ID, APIKeyID: adminKey.ID, GroupID: stdGrp.ID, Model: "gpt-6", RequestPath: "/v1/responses",
		InputTokens: 500, OutputTokens: 250,
	}); err != nil {
		t.Fatalf("admin settle: %v", err)
	}

	// (c) Subscription group does not deduct user balance
	subGrp, _ := st.CreateGroup(GroupInput{Name: "sub-only", Platform: PlatformChatGPT, SubscriptionType: SubTypeSubscription, RateMultiplier: 1.0})
	_, _ = st.AssignSubscription(SubscriptionAssignInput{UserID: u.ID, GroupID: subGrp.ID, ValidityDays: 30})
	subKey, _ := st.CreateAPIKey(APIKeyInput{Name: "k-sub", UserID: u.ID, GroupID: subGrp.ID})
	balBefore := st.GetUser(u.ID).Balance
	if _, err := st.SettleRequestUsage(UsageSettlementInput{
		UserID: u.ID, APIKeyID: subKey.ID, GroupID: subGrp.ID, Model: "gpt-6", RequestPath: "/v1/responses",
		InputTokens: 500, OutputTokens: 250,
	}); err != nil {
		t.Fatalf("sub settle: %v", err)
	}
	if st.GetUser(u.ID).Balance != balBefore {
		t.Fatalf("subscription settle must not deduct user balance")
	}

	// (d) Window spend on stdKey
	s5h, s1d, s7d := st.APIKeyWindowSpend(stdKey.ID)
	if s5h < 1.99 || s1d < 1.99 || s7d < 1.99 {
		t.Fatalf("expected window spends >= 2.0, got 5h=%v 1d=%v 7d=%v", s5h, s1d, s7d)
	}
}

func TestModerationRequestOnly(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "mod.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	r1, err := st.CreateModerationRule(ModerationRuleInput{Name: "mask-secret", Pattern: "secret-[0-9]+", IsRegex: true, Action: "mask", Scope: "response"})
	if err != nil {
		t.Fatalf("CreateModerationRule 1: %v", err)
	}
	if r1.Scope != "request" {
		t.Fatalf("expected scope forced to request, got %q", r1.Scope)
	}
	_, err = st.CreateModerationRule(ModerationRuleInput{Name: "block-bad", Pattern: "forbidden", Action: "block", Scope: "both"})
	if err != nil {
		t.Fatalf("CreateModerationRule 2: %v", err)
	}

	d1 := st.ModerateRequest("token is secret-1234 ok")
	if d1.Blocked || d1.Action != "mask" || !strings.Contains(d1.Text, "***") || strings.Contains(d1.Text, "secret-1234") {
		t.Fatalf("unexpected mask decision: %+v", d1)
	}
	d2 := st.ModerateRequest("contains forbidden word")
	if !d2.Blocked || d2.Rule != "block-bad" {
		t.Fatalf("unexpected block decision: %+v", d2)
	}
}
