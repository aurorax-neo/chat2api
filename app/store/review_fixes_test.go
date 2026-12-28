package store

import (
	"errors"
	"math"
	"path/filepath"
	"testing"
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
