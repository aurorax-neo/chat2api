package chatgpt_backend

import (
	"chat2api/app/token_pool"
	"errors"
	"testing"
	"time"
)

func TestTokenNeedsRefresh(t *testing.T) {
	now := time.Now().Unix()
	cases := []struct {
		name  string
		token *token_pool.AccessToken
		want  bool
	}{
		{"nil", nil, false},
		{"no refresh token", &token_pool.AccessToken{ExpiresAt: now - 10}, false},
		{"expired", &token_pool.AccessToken{ExpiresAt: now - 10, RefreshToken: "rt"}, true},
		{"expired with session_token", &token_pool.AccessToken{ExpiresAt: now - 10, SessionToken: "st"}, true},
		{"within lead window", &token_pool.AccessToken{ExpiresAt: now + 60, RefreshToken: "rt"}, true},
		{"within lead window session_token", &token_pool.AccessToken{ExpiresAt: now + 60, SessionToken: "st"}, true},
		{"fresh", &token_pool.AccessToken{ExpiresAt: now + 86400, RefreshToken: "rt"}, false},
		{"fresh session_token", &token_pool.AccessToken{ExpiresAt: now + 86400, SessionToken: "st"}, false},
	}
	for _, tc := range cases {
		if got := tokenNeedsRefresh(tc.token); got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestIsTokenAuthError(t *testing.T) {
	if isTokenAuthError(nil) {
		t.Fatal("nil error should be false")
	}
	if !isTokenAuthError(errors.New("sentinel prepare failed: status=401 body=...unauthorized_unknown")) {
		t.Fatal("401 should be detected")
	}
	if !isTokenAuthError(errors.New("force login required")) {
		t.Fatal("force login should be detected")
	}
	if isTokenAuthError(errors.New("timeout")) {
		t.Fatal("timeout should not be detected")
	}
}
