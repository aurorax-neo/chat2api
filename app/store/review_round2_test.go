package store

import (
	"errors"
	"math"
	"path/filepath"
	"testing"
	"time"
)

func TestStoreRejectsNonFiniteAmounts(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "nonfinite.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	u, err := st.CreateUser(UserInput{Email: "finite@example.com", Password: "password123", Balance: 5})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := st.GenerateRedeemCodes(RedeemGenerateInput{Type: "balance", Value: bad, Count: 1}); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("expected GenerateRedeemCodes to reject value=%v, got %v", bad, err)
		}
		if _, err := st.CreatePromoCode(PromoCodeInput{BonusAmount: bad}); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("expected CreatePromoCode to reject bonus=%v, got %v", bad, err)
		}
		badCopy := bad
		if _, err := st.UpdateUser(u.ID, UserUpdate{Balance: &badCopy}); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("expected UpdateUser to reject balance=%v, got %v", bad, err)
		}
		if _, err := st.CreateGroup(GroupInput{Name: "bad-rate", RateMultiplier: bad}); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("expected CreateGroup to reject rate=%v, got %v", bad, err)
		}
	}
	pc, err := st.CreatePromoCode(PromoCodeInput{Code: "FINITE10", BonusAmount: 10})
	if err != nil {
		t.Fatalf("CreatePromoCode valid: %v", err)
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -2} {
		badCopy := bad
		if _, err := st.UpdatePromoCode(pc.ID, PromoCodeUpdate{BonusAmount: &badCopy}); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("expected UpdatePromoCode to reject bonus=%v, got %v", bad, err)
		}
	}
	_, _ = st.UpdateSystemSettings(map[string]string{
		"default_balance": "NaN",
		"image_price_usd": "Inf",
	})
	cfg := st.GetSystemSettings()
	if !IsFiniteFloat(cfg.DefaultBalance) || !IsFiniteFloat(cfg.ImagePriceUSD) {
		t.Fatalf("parseFloat allowed non-finite settings into SystemSettings: %+v", cfg)
	}
}

func TestSettleNegativeTokensAccountStatusPriorityWindowAndModeration(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "step2_store.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	_, _ = st.UpdateSystemSettings(map[string]string{
		"default_input_price_per_1m":  "10",
		"default_output_price_per_1m": "20",
	})
	grp := st.ListAllGroups()[0]
	u, err := st.CreateUser(UserInput{Email: "neg@example.com", Password: "password123", Balance: 5.0})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	// 1. Negative tokens must NOT credit user balance
	if _, err := st.SettleRequestUsage(UsageSettlementInput{
		UserID:          u.ID,
		GroupID:         grp.ID,
		Platform:        PlatformChatGPT,
		Model:           "gpt-5",
		RequestPath:     "/v1/responses",
		InputTokens:     -100000,
		OutputTokens:    -100000,
		ReasoningTokens: -50000,
		StatusCode:      200,
	}); err != nil {
		t.Fatalf("SettleRequestUsage: %v", err)
	}
	if after := st.GetUser(u.ID); after.Balance > 5.0 {
		t.Fatalf("negative tokens credited user balance! expected <= 5.0, got %v", after.Balance)
	}

	// 2. Token refresh on an admin-disabled (inactive) account must NOT silently reactivate it
	acc, err := st.CreateAccount(AccountInput{
		Name:        "disabled-acc",
		Platform:    PlatformChatGPT,
		GroupIDs:    []int64{grp.ID},
		AccessToken: "at-1",
		Priority:    50,
		Status:      StatusInactive,
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if err := st.UpdateAccountTokens(acc.ID, "at-2", "rt-2", "", 9999999999); err != nil {
		t.Fatalf("UpdateAccountTokens: %v", err)
	}
	if got := st.GetAccount(acc.ID); got.Status != StatusInactive {
		t.Fatalf("UpdateAccountTokens silently reactivated inactive account! status=%s", got.Status)
	}
	if err := st.UpdateAccountSessionTokens(acc.ID, "at-3", "st-3", 9999999999); err != nil {
		t.Fatalf("UpdateAccountSessionTokens: %v", err)
	}
	if got := st.GetAccount(acc.ID); got.Status != StatusInactive {
		t.Fatalf("UpdateAccountSessionTokens silently reactivated inactive account! status=%s", got.Status)
	}

	// 3. Updating account priority without changing GroupIDs must update account_groups.priority
	newPrio := 7
	if _, err := st.UpdateAccount(acc.ID, AccountUpdate{Priority: &newPrio}); err != nil {
		t.Fatalf("UpdateAccount priority: %v", err)
	}
	var agPrio int
	_ = st.DB().QueryRow(`SELECT priority FROM account_groups WHERE account_id = ? LIMIT 1`, acc.ID).Scan(&agPrio)
	if agPrio != 7 {
		t.Fatalf("expected account_groups.priority updated to 7, got %d", agPrio)
	}

	// 4. UsageSummary(days=7) and DashboardTrend(days=7) must share the same 7-calendar-day cutoff
	now := time.Now()
	loc := now.Location()
	startOfToday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	// Insert a log 6 days + 2 hours before startOfToday (i.e. inside 7 rolling 24h days if now is afternoon,
	// OR outside 7 calendar days [today-6 .. today]): specifically at startOfToday - 6 days - 2 hours
	outsideSevenCalendarDays := startOfToday.AddDate(0, 0, -6).Add(-2 * time.Hour).Unix()
	_, _ = st.DB().Exec(
		`INSERT INTO usage_logs(time, user_id, group_id, platform, model, path, request_path, total_tokens, cost_usd, status_code, created_at)
		 VALUES(?, ?, ?, 'chatgpt', 'gpt-5', '/v1/responses', '/v1/responses', 999, 1.25, 200, ?)`,
		outsideSevenCalendarDays, u.ID, grp.ID, outsideSevenCalendarDays,
	)
	trend := st.DashboardTrend(u.ID, 7)
	var trendReqs int64
	for _, pt := range trend {
		trendReqs += pt.Requests
	}
	summary := st.UsageSummary(u.ID, 7)
	if summary.TotalRequests != trendReqs {
		t.Fatalf("7d window mismatch: UsageSummary.TotalRequests=%d vs DashboardTrend sum=%d", summary.TotalRequests, trendReqs)
	}

	// 5. UpdateModerationRule must allow toggling IsRegex without changing Pattern
	rule, err := st.CreateModerationRule(ModerationRuleInput{
		Name:    "mod-toggle",
		Pattern: "foo.*bar",
		IsRegex: true,
		Action:  "block",
	})
	if err != nil {
		t.Fatalf("CreateModerationRule: %v", err)
	}
	updatedRule, err := st.UpdateModerationRule(rule.ID, ModerationRuleInput{
		IsRegex: false,
	})
	if err != nil {
		t.Fatalf("UpdateModerationRule: %v", err)
	}
	if updatedRule.IsRegex {
		t.Fatalf("expected UpdateModerationRule with empty Pattern to still update IsRegex=false, got true")
	}
}
