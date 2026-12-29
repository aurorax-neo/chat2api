package token_pool

import (
	"testing"
	"time"
)

func TestPoolMultiGroupSelection(t *testing.T) {
	p := newAccessTokenPool()
	exp := time.Now().Add(time.Hour).Unix()
	p.AddAccessToken(&AccessToken{
		Token:          "Bearer tokA",
		ExpiresAt:      exp,
		StoreAccountID: 1,
		GroupIDs:       []int64{1, 2},
		Priority:       50,
		Concurrency:    3,
	})
	p.AddAccessToken(&AccessToken{
		Token:          "Bearer tokB",
		ExpiresAt:      exp,
		StoreAccountID: 2,
		GroupIDs:       []int64{2},
		Priority:       50,
		Concurrency:    3,
	})

	for i := 0; i < 3; i++ {
		tok, rel := p.AcquireForGroup(1)
		if tok == nil || tok.StoreAccountID != 1 {
			t.Fatalf("group 1 expected account 1, got %+v", tok)
		}
		rel()
	}

	seen := map[int64]int{}
	for i := 0; i < 4; i++ {
		tok, rel := p.AcquireForGroup(2)
		if tok == nil {
			t.Fatalf("group 2 expected token")
		}
		seen[tok.StoreAccountID]++
		rel()
	}
	if seen[1] == 0 || seen[2] == 0 {
		t.Fatalf("expected round-robin across accounts 1 and 2, got %+v", seen)
	}
}

func TestPoolPriorityAndConcurrencySlots(t *testing.T) {
	p := newAccessTokenPool()
	exp := time.Now().Add(time.Hour).Unix()
	p.AddAccessToken(&AccessToken{
		Token:          "Bearer tokA",
		ExpiresAt:      exp,
		StoreAccountID: 10,
		GroupIDs:       []int64{1},
		Priority:       10,
		Concurrency:    1,
	})
	p.AddAccessToken(&AccessToken{
		Token:          "Bearer tokB",
		ExpiresAt:      exp,
		StoreAccountID: 20,
		GroupIDs:       []int64{1},
		Priority:       20,
		Concurrency:    2,
	})

	tok1, rel1 := p.AcquireForGroup(1)
	if tok1 == nil || tok1.StoreAccountID != 10 {
		t.Fatalf("1st acquire expected priority account 10, got %+v", tok1)
	}
	if p.InFlightCount(10) != 1 {
		t.Fatalf("expected InFlightCount(10)=1, got %d", p.InFlightCount(10))
	}

	// While A is saturated (concurrency=1), 2nd & 3rd acquire spill to B
	tok2, rel2 := p.AcquireForGroup(1)
	tok3, rel3 := p.AcquireForGroup(1)
	if tok2 == nil || tok2.StoreAccountID != 20 || tok3 == nil || tok3.StoreAccountID != 20 {
		t.Fatalf("expected spill to account 20, got %+v %+v", tok2, tok3)
	}

	// Both saturated -> nil
	if tok4, _ := p.AcquireForGroup(1); tok4 != nil {
		t.Fatalf("expected nil when all accounts saturated, got %+v", tok4)
	}

	// Release A -> next acquire picks A again
	rel1()
	rel1() // idempotent double release must not go negative
	if p.InFlightCount(10) != 0 {
		t.Fatalf("expected InFlightCount(10)=0 after release, got %d", p.InFlightCount(10))
	}
	tok5, rel5 := p.AcquireForGroup(1)
	if tok5 == nil || tok5.StoreAccountID != 10 {
		t.Fatalf("expected account 10 once released, got %+v", tok5)
	}
	rel5()
	rel2()
	rel3()
}

func TestAcquirePreferredForGroupPinsConversationOwnerAccount(t *testing.T) {
	p := newAccessTokenPool()
	exp := time.Now().Add(time.Hour).Unix()
	p.AddAccessToken(&AccessToken{
		Token:          "Bearer tok1",
		ExpiresAt:      exp,
		StoreAccountID: 1,
		GroupIDs:       []int64{1},
		Priority:       50,
		Concurrency:    1,
	})
	p.AddAccessToken(&AccessToken{
		Token:          "Bearer tok2",
		ExpiresAt:      exp,
		StoreAccountID: 2,
		GroupIDs:       []int64{1},
		Priority:       50,
		Concurrency:    1,
	})

	// Turn 1 acquires account 1
	t1, r1 := p.AcquireForGroup(1)
	if t1 == nil || t1.StoreAccountID != 1 {
		t.Fatalf("expected account 1 first, got %+v", t1)
	}
	r1()

	// Without preference, next round-robin would pick account 2; with preferredAccountID=1, it MUST pin account 1!
	pinned, matched, rPin := p.AcquirePreferredForGroup(1, 1)
	if pinned == nil || !matched || pinned.StoreAccountID != 1 {
		t.Fatalf("expected pinned account 1 with matched=true, got tok=%+v matched=%v", pinned, matched)
	}

	// While account 1 is busy (concurrency=1), another request asking for preferred=1 falls back to account 2 with matched=false
	fb, fbMatched, rFb := p.AcquirePreferredForGroup(1, 1)
	if fb == nil || fbMatched || fb.StoreAccountID != 2 {
		t.Fatalf("expected fallback to account 2 with matched=false when pinned busy, got tok=%+v matched=%v", fb, fbMatched)
	}
	rPin()
	rFb()
}
