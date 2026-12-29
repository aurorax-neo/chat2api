package middleware

import (
	"chat2api/app/store"
	"net/http"
	"testing"
)

func TestReserveInFlightSpendScalesWithLargeRequestBody(t *testing.T) {
	cfg := store.SystemSettings{
		DefaultInputPricePer1M:  10.0, // $10 / 1M input tokens
		DefaultOutputPricePer1M: 20.0,
	}
	user := &store.User{
		ID:      99001,
		Role:    store.RoleUser,
		Balance: 1.00, // $1.00 balance
	}
	key := &store.APIKey{ID: 99001}
	group := &store.Group{ID: 1, SubscriptionType: store.SubTypeStandard, RateMultiplier: 1.0}

	// A 300KB request (~100K input tokens @ $10/1M = $1.00 estimated input cost)
	rel1, code1, msg1 := reserveInFlightSpendWithSize("/v1/responses", http.MethodPost, 300_000, cfg, user, key, group, nil)
	if code1 != 0 {
		t.Fatalf("expected first large request to pass initial balance check, got %d %s", code1, msg1)
	}
	defer rel1()

	// Second concurrent large request MUST be blocked because first hold already reserved ~$1.00 of the $1.00 balance!
	rel2, code2, _ := reserveInFlightSpendWithSize("/v1/responses", http.MethodPost, 300_000, cfg, user, key, group, nil)
	if rel2 != nil {
		defer rel2()
	}
	if code2 != http.StatusPaymentRequired {
		t.Fatalf("expected second concurrent large request to be blocked with 402 (proportional hold), got code=%d", code2)
	}
}
