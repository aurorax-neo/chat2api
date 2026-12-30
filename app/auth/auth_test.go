package auth

import (
	"chat2api/app/store"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestJWTSignParseAndTamperReject(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	u := &store.User{ID: 42, Email: "alice@example.com", Role: store.RoleAdmin, TokenVersion: 3}

	tok, err := SignAccessToken(secret, u, time.Hour)
	if err != nil {
		t.Fatalf("SignAccessToken: %v", err)
	}
	claims, err := ParseAccessToken(secret, tok)
	if err != nil {
		t.Fatalf("ParseAccessToken: %v", err)
	}
	if claims.Sub != 42 || claims.Email != "alice@example.com" || claims.Role != store.RoleAdmin || claims.Ver != 3 {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	// Tamper payload
	parts := strings.Split(tok, ".")
	tampered := parts[0] + "." + parts[1] + "x." + parts[2]
	if _, err := ParseAccessToken(secret, tampered); err == nil {
		t.Fatalf("expected tampered JWT to fail")
	}

	// Expired token
	expired, err := SignAccessToken(secret, u, -time.Minute)
	if err != nil {
		t.Fatalf("SignAccessToken expired: %v", err)
	}
	if _, err := ParseAccessToken(secret, expired); err == nil {
		t.Fatalf("expected expired JWT to fail")
	}
}

func TestRefreshTokenRotationAndReplayReject(t *testing.T) {
	st, err := store.InitAt(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	u, err := st.CreateUser(store.UserInput{Email: "rot@example.com", Password: "password123"})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	pair1, err := IssueTokenPair(st, u)
	if err != nil || pair1.AccessToken == "" || pair1.RefreshToken == "" || pair1.TokenType != "Bearer" {
		t.Fatalf("IssueTokenPair: %+v err=%v", pair1, err)
	}

	pair2, u2, err := RotateRefreshToken(st, pair1.RefreshToken)
	if err != nil || u2.ID != u.ID || pair2.RefreshToken == pair1.RefreshToken {
		t.Fatalf("RotateRefreshToken: %+v err=%v", pair2, err)
	}

	// Replaying pair1.RefreshToken must fail AND revoke the family (invalidating pair2.RefreshToken)
	if _, _, err := RotateRefreshToken(st, pair1.RefreshToken); err == nil {
		t.Fatalf("replayed refresh token must fail")
	}
	if _, _, err := RotateRefreshToken(st, pair2.RefreshToken); err == nil {
		t.Fatalf("family-revoked refresh token must fail")
	}

	// Disabled user or incremented token_version fails rotation
	pair3, err := IssueTokenPair(st, u)
	if err != nil {
		t.Fatalf("IssueTokenPair 3: %v", err)
	}
	disabled := store.StatusDisabled
	if _, err := st.UpdateUser(u.ID, store.UserUpdate{Status: &disabled}); err != nil {
		t.Fatalf("disable user: %v", err)
	}
	if _, _, err := RotateRefreshToken(st, pair3.RefreshToken); err == nil {
		t.Fatalf("disabled user refresh must fail")
	}
}

func TestVerifyCodeCooldownAndSingleUse(t *testing.T) {
	st, err := store.InitAt(filepath.Join(t.TempDir(), "verify.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	var sentCode string
	origSender := sendMailFunc
	sendMailFunc = func(cfg store.SystemSettings, to, subject, body string) error {
		// extract 6-digit code from body
		for _, tok := range strings.Fields(body) {
			if len(tok) == 6 && tok[0] >= '0' && tok[0] <= '9' {
				sentCode = tok
				break
			}
		}
		return nil
	}
	defer func() { sendMailFunc = origSender }()

	cd, err := GenerateAndSendVerifyCode(st, "user@example.com", "register")
	if err != nil || cd <= 0 || len(sentCode) != 6 {
		t.Fatalf("GenerateAndSendVerifyCode: cd=%d code=%q err=%v", cd, sentCode, err)
	}
	// Rapid resend must be rejected by cooldown
	if _, err := GenerateAndSendVerifyCode(st, "user@example.com", "register"); err == nil {
		t.Fatalf("expected cooldown error on immediate resend")
	}
	if !VerifyAndConsumeCode(st, "user@example.com", "register", sentCode) {
		t.Fatalf("expected valid code to verify and consume")
	}
	if VerifyAndConsumeCode(st, "user@example.com", "register", sentCode) {
		t.Fatalf("second consume must fail")
	}
}

func TestVerifyTurnstileMockServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("response") == "good-token" {
			_, _ = w.Write([]byte(`{"success":true}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":false,"error-codes":["invalid-input-response"]}`))
	}))
	defer srv.Close()

	orig := turnstileVerifyURL
	turnstileVerifyURL = srv.URL
	defer func() { turnstileVerifyURL = orig }()

	if err := VerifyTurnstile(context.Background(), "sec", "good-token", "1.2.3.4"); err != nil {
		t.Fatalf("expected good-token success, got %v", err)
	}
	if err := VerifyTurnstile(context.Background(), "sec", "bad-token", "1.2.3.4"); err == nil {
		t.Fatalf("expected bad-token failure")
	}
	if err := VerifyTurnstile(context.Background(), "sec", "", "1.2.3.4"); err == nil {
		t.Fatalf("expected empty token failure")
	}
}

func TestIPRateLimiterWindow(t *testing.T) {
	rl := NewIPRateLimiter()
	for i := 0; i < 5; i++ {
		if !rl.Allow("register", "10.0.0.1", 5, time.Minute) {
			t.Fatalf("expected attempt %d allowed", i+1)
		}
	}
	if rl.Allow("register", "10.0.0.1", 5, time.Minute) {
		t.Fatalf("expected 6th attempt blocked")
	}
	if !rl.Allow("register", "10.0.0.2", 5, time.Minute) {
		t.Fatalf("expected independent IP allowed")
	}
}
