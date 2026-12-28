package token_pool

import "testing"

func TestFindByTokenVariants(t *testing.T) {
	pool := GetAccessTokenPool()
	pool.Reset()
	pool.AddAccessToken(&AccessToken{
		Token:      "Bearer abc.def",
		PUID:       "p1",
		TeamUserID: "t1",
		ExpiresAt:  1 << 62,
	})
	for _, key := range []string{"Bearer abc.def", "abc.def"} {
		got := pool.FindByToken(key)
		if got == nil || got.PUID != "p1" || got.TeamUserID != "t1" {
			t.Fatalf("lookup %q failed: %+v", key, got)
		}
	}
}

func TestUpdateAccountTokenAndLookup(t *testing.T) {
	pool := GetAccessTokenPool()
	pool.Reset()
	pool.AddAccessToken(&AccessToken{
		Token:        "Bearer old.jwt.token",
		ExpiresAt:    100,
		RefreshToken: "rt-old",
		AccountIndex: 0,
		PUID:         "p1",
	})
	if got := pool.GetAccessToken(); got != nil {
		t.Fatalf("expired token should not be usable, got %+v", got)
	}
	ref := pool.GetRefreshableAccessToken()
	if ref == nil || ref.RefreshToken != "rt-old" {
		t.Fatalf("refreshable token not found: %+v", ref)
	}
	updated := pool.UpdateAccountToken(0, ref.Token, "new.jwt.token", 1<<62, "rt-new")
	if updated == nil || updated.Token != "Bearer new.jwt.token" || updated.RefreshToken != "rt-new" {
		t.Fatalf("update failed: %+v", updated)
	}
	if updated.PUID != "p1" {
		t.Fatalf("metadata lost: %+v", updated)
	}
	if byIdx := pool.FindByAccountIndex(0); byIdx == nil || byIdx.Token != "Bearer new.jwt.token" {
		t.Fatalf("find by index failed: %+v", byIdx)
	}
	if got := pool.FindByToken("Bearer old.jwt.token"); got != nil {
		t.Fatalf("old token still indexed: %+v", got)
	}
	if got := pool.GetAccessToken(); got == nil || got.Token != "Bearer new.jwt.token" {
		t.Fatalf("updated token not usable: %+v", got)
	}
}
