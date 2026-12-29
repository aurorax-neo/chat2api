package token_pool

import "testing"

func TestUpdateAccountTokenMatchesExactAccountIndexWhenSharingInitialToken(t *testing.T) {
	p := &AccessTokenPool{AccessTokens: []*AccessToken{
		{
			Token:          "Bearer shared-initial-jwt",
			RefreshToken:   "rt-personal",
			SessionToken:   "sess-personal",
			AccountIndex:   0,
			StoreAccountID: 101,
			GroupIDs:       []int64{1},
			TeamUserID:     "",
			Proxy:          "http://10.0.0.1:8080",
		},
		{
			Token:          "Bearer shared-initial-jwt",
			RefreshToken:   "rt-team",
			SessionToken:   "sess-team",
			AccountIndex:   1,
			StoreAccountID: 202,
			GroupIDs:       []int64{2},
			TeamUserID:     "ws-team-uuid",
			Proxy:          "http://10.0.0.2:8080",
		},
	}}

	// Refreshing AccountIndex=1 (Team workspace in Group 2) MUST update entry 1, NOT entry 0!
	updated := p.UpdateAccountToken(1, "Bearer shared-initial-jwt", "fresh-team-jwt", 1900000000, "rt-team-rotated")
	if updated == nil {
		t.Fatalf("expected non-nil updated AccessToken")
	}
	if updated.StoreAccountID != 202 || updated.TeamUserID != "ws-team-uuid" || updated.Proxy != "http://10.0.0.2:8080" {
		t.Fatalf("UpdateAccountToken cross-contaminated Personal account metadata! got %+v", updated)
	}

	personal := p.FindByAccountIndex(0)
	team := p.FindByAccountIndex(1)
	if personal == nil || personal.Token != "Bearer shared-initial-jwt" || personal.RefreshToken != "rt-personal" {
		t.Fatalf("Personal account (index 0) should remain untouched, got %+v", personal)
	}
	if team == nil || team.Token != "Bearer fresh-team-jwt" || team.RefreshToken != "rt-team-rotated" {
		t.Fatalf("Team account (index 1) was NOT updated in pool! got %+v", team)
	}

	// Same isolation requirement for UpdateAccountSessionToken
	p.AccessTokens = []*AccessToken{
		{
			Token:          "Bearer shared-sess-jwt",
			SessionToken:   "sess-shared",
			AccountIndex:   0,
			StoreAccountID: 101,
			TeamUserID:     "",
		},
		{
			Token:          "Bearer shared-sess-jwt",
			SessionToken:   "sess-shared",
			AccountIndex:   1,
			StoreAccountID: 202,
			TeamUserID:     "ws-team-uuid",
		},
	}
	sessUpdated := p.UpdateAccountSessionToken(1, "Bearer shared-sess-jwt", "fresh-sess-team-jwt", 1900000000, "sess-team-rotated")
	if sessUpdated == nil || sessUpdated.StoreAccountID != 202 || sessUpdated.TeamUserID != "ws-team-uuid" {
		t.Fatalf("UpdateAccountSessionToken cross-contaminated Personal account! got %+v", sessUpdated)
	}
	if p.FindByAccountIndex(1).Token != "Bearer fresh-sess-team-jwt" || p.FindByAccountIndex(0).Token != "Bearer shared-sess-jwt" {
		t.Fatalf("UpdateAccountSessionToken updated wrong slot: idx0=%+v idx1=%+v", p.FindByAccountIndex(0), p.FindByAccountIndex(1))
	}
}
