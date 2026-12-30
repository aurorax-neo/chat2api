package service

import (
	"bytes"
	"chat2api/app/conf"
	"chat2api/app/middleware"
	"chat2api/app/store"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
)

func setupAuthUserTestRouter(t *testing.T) (*gin.Engine, *store.Store) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("CHAT2API_ADMIN_EMAIL", "admin@chat2api.local")
	t.Setenv("CHAT2API_ADMIN_PASSWORD", "admin123456")
	st, err := store.InitAt(filepath.Join(t.TempDir(), "v1auth.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	r := gin.New()
	r.GET("/health", Health)
	r.GET("/setup/status", SetupStatus)
	v1 := r.Group("/api/v1")
	v1.GET("/settings/public", GetPublicSettings)
	authG := v1.Group("/auth")
	authG.POST("/register", V1AuthRegister)
	authG.POST("/login", V1AuthLogin)
	authG.POST("/refresh", V1AuthRefresh)
	authG.POST("/logout", V1AuthLogout)
	authG.POST("/validate-promo-code", V1AuthValidatePromoCode)
	authG.POST("/validate-invitation-code", V1AuthValidateInvitationCode)
	authG.GET("/me", middleware.JWTAuth, V1AuthMe)

	authed := v1.Group("")
	authed.Use(middleware.JWTAuth)
	authed.GET("/user/profile", V1UserGetProfile)
	authed.PUT("/user/profile", V1UserUpdateProfile)
	authed.PUT("/user/password", V1UserChangePassword)
	authed.GET("/keys", V1UserListKeys)
	authed.GET("/keys/:id", V1UserGetKey)
	authed.POST("/keys", V1UserCreateKey)
	authed.PUT("/keys/:id", V1UserUpdateKey)
	authed.DELETE("/keys/:id", V1UserDeleteKey)
	authed.GET("/groups/available", V1UserAvailableGroups)
	authed.POST("/redeem", V1UserRedeem)
	authed.GET("/redeem/history", V1UserRedeemHistory)

	adm := v1.Group("/admin")
	adm.Use(middleware.AdminAuth)
	adm.GET("/users", func(c *gin.Context) { RespSuccess(c, gin.H{"ok": true}) })

	gw := r.Group("/v1")
	gw.Use(middleware.V1Auth)
	gw.GET("/ping-auth", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	return r, st
}

func doJSONReq(r http.Handler, method, path, token string, body any, remoteAddr ...string) *httptest.ResponseRecorder {
	var reader *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if len(remoteAddr) > 0 && remoteAddr[0] != "" {
		req.RemoteAddr = remoteAddr[0]
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestAuthRegistrationMatrix(t *testing.T) {
	r, st := setupAuthUserTestRouter(t)

	// 1) Default registration_enabled=false -> 403
	w0 := doJSONReq(r, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"email": "new@example.com", "password": "password123",
	})
	if w0.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when registration disabled, got %d body=%s", w0.Code, w0.Body.String())
	}

	// 2) Enable registration + suffix whitelist + invitation + promo
	_, err := st.UpdateSystemSettings(map[string]string{
		"registration_enabled":                "true",
		"invitation_code_enabled":             "true",
		"promo_code_enabled":                  "true",
		"registration_email_suffix_whitelist": `["example.com"]`,
		"default_balance":                     "1.0",
		"default_concurrency":                 "5",
	})
	if err != nil {
		t.Fatalf("UpdateSystemSettings: %v", err)
	}
	invCodes, err := st.GenerateRedeemCodes(store.RedeemGenerateInput{Type: "invitation", Count: 1})
	if err != nil {
		t.Fatalf("GenerateRedeemCodes: %v", err)
	}
	promo, err := st.CreatePromoCode(store.PromoCodeInput{Code: "BONUS5", BonusAmount: 5.0, MaxUses: 5})
	if err != nil {
		t.Fatalf("CreatePromoCode: %v", err)
	}

	// Wrong domain rejected
	wDomain := doJSONReq(r, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"email": "user@other.org", "password": "password123", "invitation_code": invCodes[0].Code,
	})
	if wDomain.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for disallowed email suffix, got %d body=%s", wDomain.Code, wDomain.Body.String())
	}

	// Missing invitation rejected
	wNoInv := doJSONReq(r, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"email": "user@example.com", "password": "password123",
	})
	if wNoInv.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing invitation code, got %d body=%s", wNoInv.Code, wNoInv.Body.String())
	}

	// Valid registration with invitation + promo
	wOK := doJSONReq(r, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"email":           "user@example.com",
		"password":        "password123",
		"invitation_code": invCodes[0].Code,
		"promo_code":      promo.Code,
	})
	if wOK.Code != http.StatusOK {
		t.Fatalf("expected 200 register success, got %d body=%s", wOK.Code, wOK.Body.String())
	}
	var env struct {
		Code int `json:"code"`
		Data struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
			User         struct {
				Email       string  `json:"email"`
				Balance     float64 `json:"balance"`
				Concurrency int     `json:"concurrency"`
			} `json:"user"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wOK.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal register response: %v", err)
	}
	if env.Code != 0 || env.Data.AccessToken == "" || env.Data.RefreshToken == "" || env.Data.User.Balance != 6.0 || env.Data.User.Concurrency != 5 {
		t.Fatalf("unexpected register payload: %+v", env)
	}
}

func TestAuthLoginRefreshLogoutAndStaleJWTRevocation(t *testing.T) {
	r, _ := setupAuthUserTestRouter(t)

	wLogin := doJSONReq(r, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": "admin@chat2api.local", "password": "admin123456",
	})
	if wLogin.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", wLogin.Code, wLogin.Body.String())
	}
	var loginEnv struct {
		Data struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &loginEnv)
	oldAccess := loginEnv.Data.AccessToken

	if w := doJSONReq(r, http.MethodGet, "/api/v1/auth/me", oldAccess, nil); w.Code != http.StatusOK {
		t.Fatalf("/auth/me failed: %d %s", w.Code, w.Body.String())
	}

	// Change password -> old access_token MUST immediately fail with 401
	wChg := doJSONReq(r, http.MethodPut, "/api/v1/user/password", oldAccess, map[string]any{
		"old_password": "admin123456",
		"new_password": "newpassword789",
	})
	if wChg.Code != http.StatusOK {
		t.Fatalf("change password failed: %d %s", wChg.Code, wChg.Body.String())
	}
	if w := doJSONReq(r, http.MethodGet, "/api/v1/auth/me", oldAccess, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("stale JWT after password change must return 401, got %d", w.Code)
	}

	// Login with new password -> rotate refresh -> logout -> replay fails
	wLogin2 := doJSONReq(r, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": "admin@chat2api.local", "password": "newpassword789",
	})
	var login2 struct {
		Data struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wLogin2.Body.Bytes(), &login2)

	wRef := doJSONReq(r, http.MethodPost, "/api/v1/auth/refresh", "", map[string]any{"refresh_token": login2.Data.RefreshToken})
	if wRef.Code != http.StatusOK {
		t.Fatalf("refresh failed: %d %s", wRef.Code, wRef.Body.String())
	}
	var refEnv struct {
		Data struct {
			RefreshToken string `json:"refresh_token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wRef.Body.Bytes(), &refEnv)

	wOut := doJSONReq(r, http.MethodPost, "/api/v1/auth/logout", "", map[string]any{"refresh_token": refEnv.Data.RefreshToken})
	if wOut.Code != http.StatusOK {
		t.Fatalf("logout failed: %d", wOut.Code)
	}
	wReplay := doJSONReq(r, http.MethodPost, "/api/v1/auth/refresh", "", map[string]any{"refresh_token": refEnv.Data.RefreshToken})
	if wReplay.Code != http.StatusUnauthorized {
		t.Fatalf("revoked refresh replay expected 401, got %d", wReplay.Code)
	}
}

func TestAPIKeyCannotAccessConsoleAuth(t *testing.T) {
	r, st := setupAuthUserTestRouter(t)
	admin := st.FindUserByEmail("admin@chat2api.local")
	grp := st.ListAllGroups()[0]
	key, err := st.CreateAPIKey(store.APIKeyInput{Name: "gw-only", UserID: admin.ID, GroupID: grp.ID})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	for _, path := range []string{"/api/v1/auth/me", "/api/v1/keys", "/api/v1/admin/users"} {
		w := doJSONReq(r, http.MethodGet, path, key.Key, nil)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("API key must NOT access %s, expected 401 got %d", path, w.Code)
		}
	}
}

func TestV1AuthStrictGating(t *testing.T) {
	r, st := setupAuthUserTestRouter(t)
	admin := st.FindUserByEmail("admin@chat2api.local")
	defGrp := st.ListAllGroups()[0]

	u, _ := st.CreateUser(store.UserInput{Email: "u@example.com", Password: "password123", Balance: 100.0})

	// (a) IP whitelist & blacklist CIDR
	ipKey, _ := st.CreateAPIKey(store.APIKeyInput{
		Name:        "ip-guarded",
		UserID:      u.ID,
		GroupID:     defGrp.ID,
		IPWhitelist: []string{"10.1.0.0/16"},
		IPBlacklist: []string{"10.1.2.3"},
	})
	if w := doJSONReq(r, http.MethodGet, "/v1/ping-auth", ipKey.Key, nil, "10.1.2.3:1234"); w.Code != http.StatusForbidden {
		t.Fatalf("blacklisted IP expected 403, got %d", w.Code)
	}
	if w := doJSONReq(r, http.MethodGet, "/v1/ping-auth", ipKey.Key, nil, "192.168.1.5:1234"); w.Code != http.StatusForbidden {
		t.Fatalf("non-whitelisted IP expected 403, got %d", w.Code)
	}
	if w := doJSONReq(r, http.MethodGet, "/v1/ping-auth", ipKey.Key, nil, "10.1.9.9:1234"); w.Code != http.StatusOK {
		t.Fatalf("whitelisted IP expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	// (b) Subscription group strictly rejects unsubscribed user even with $100 balance
	subGrp, _ := st.CreateGroup(store.GroupInput{Name: "sub-only", Platform: store.PlatformChatGPT, SubscriptionType: store.SubTypeSubscription})
	subKey, _ := st.CreateAPIKey(store.APIKeyInput{Name: "sub-k", UserID: u.ID, GroupID: subGrp.ID})
	if w := doJSONReq(r, http.MethodGet, "/v1/ping-auth", subKey.Key, nil); w.Code != http.StatusForbidden {
		t.Fatalf("unsubscribed user on subscription group expected 403, got %d", w.Code)
	}

	// (c) Standard group with non-zero price rejects $0 normal user, allows $0 admin
	_, _ = st.UpdateSystemSettings(map[string]string{"default_input_price_per_1m": "1.0"})
	zeroUser, _ := st.CreateUser(store.UserInput{Email: "zero@example.com", Password: "password123", Balance: 0})
	zeroKey, _ := st.CreateAPIKey(store.APIKeyInput{Name: "zero-k", UserID: zeroUser.ID, GroupID: defGrp.ID})
	adminKey, _ := st.CreateAPIKey(store.APIKeyInput{Name: "adm-k", UserID: admin.ID, GroupID: defGrp.ID})
	if w := doJSONReq(r, http.MethodGet, "/v1/ping-auth", zeroKey.Key, nil); w.Code != http.StatusPaymentRequired && w.Code != http.StatusTooManyRequests {
		t.Fatalf("zero balance normal user with non-zero price expected 402/429, got %d", w.Code)
	}
	if w := doJSONReq(r, http.MethodGet, "/v1/ping-auth", adminKey.Key, nil); w.Code != http.StatusOK {
		t.Fatalf("zero balance admin must be exempt, got %d body=%s", w.Code, w.Body.String())
	}

	// (d) User concurrency limit rejects excess concurrent request with 429
	one := 1
	concUser, _ := st.CreateUser(store.UserInput{Email: "conc@example.com", Password: "password123", Balance: 10, Concurrency: &one})
	concKey, _ := st.CreateAPIKey(store.APIKeyInput{Name: "conc-k", UserID: concUser.ID, GroupID: defGrp.ID})
	holdCh := make(chan struct{})
	startedCh := make(chan struct{})
	rConc := gin.New()
	rConc.GET("/v1/slow", middleware.V1Auth, func(c *gin.Context) {
		close(startedCh)
		<-holdCh
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = doJSONReq(rConc, http.MethodGet, "/v1/slow", concKey.Key, nil)
	}()
	<-startedCh
	wExcess := doJSONReq(rConc, http.MethodGet, "/v1/slow", concKey.Key, nil)
	close(holdCh)
	wg.Wait()
	if wExcess.Code != http.StatusTooManyRequests {
		t.Fatalf("excess concurrent request expected 429, got %d", wExcess.Code)
	}

	// (e) Serverless fallback when store == nil uses conf.InitServerless + AUTH_TOKENS
	_ = st.Close()
	t.Setenv("AUTH_TOKENS", "legacy-serverless-token")
	conf.InitServerless(context.Background())

	if w := doJSONReq(r, http.MethodGet, "/v1/ping-auth", "legacy-serverless-token", nil); w.Code != http.StatusOK {
		t.Fatalf("serverless fallback token expected 200, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestUserAvailableGroupsExcludesUnassignedExclusiveAndUnsubscribed(t *testing.T) {
	r, st := setupAuthUserTestRouter(t)
	vip, _ := st.CreateGroup(store.GroupInput{Name: "vip-excl", Platform: store.PlatformChatGPT, IsExclusive: true})
	subGrp, _ := st.CreateGroup(store.GroupInput{Name: "pro-sub", Platform: store.PlatformChatGPT, SubscriptionType: store.SubTypeSubscription})

	u, _ := st.CreateUser(store.UserInput{Email: "member@example.com", Password: "password123"})
	wLogin := doJSONReq(r, http.MethodPost, "/api/v1/auth/login", "", map[string]any{"email": "member@example.com", "password": "password123"})
	var loginEnv struct {
		Data struct {
			AccessToken string `json:"access_token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &loginEnv)
	tok := loginEnv.Data.AccessToken

	// Initially sees only default
	wAvail1 := doJSONReq(r, http.MethodGet, "/api/v1/groups/available", tok, nil)
	if wAvail1.Code != http.StatusOK || strings.Contains(wAvail1.Body.String(), "vip-excl") || strings.Contains(wAvail1.Body.String(), "pro-sub") {
		t.Fatalf("unassigned user should only see default group, got %d %s", wAvail1.Code, wAvail1.Body.String())
	}

	// Attempting to create key for unauthorized exclusive group returns 403
	wBadKey := doJSONReq(r, http.MethodPost, "/api/v1/keys", tok, map[string]any{"name": "try-vip", "group_id": vip.ID})
	if wBadKey.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthorized group_id, got %d body=%s", wBadKey.Code, wBadKey.Body.String())
	}

	// Grant vip + assign pro-sub -> user sees all 3
	allowed := []int64{vip.ID}
	_, _ = st.UpdateUser(u.ID, store.UserUpdate{AllowedGroups: &allowed})
	_, _ = st.AssignSubscription(store.SubscriptionAssignInput{UserID: u.ID, GroupID: subGrp.ID, ValidityDays: 30})

	wAvail2 := doJSONReq(r, http.MethodGet, "/api/v1/groups/available", tok, nil)
	if wAvail2.Code != http.StatusOK || !strings.Contains(wAvail2.Body.String(), "vip-excl") || !strings.Contains(wAvail2.Body.String(), "pro-sub") {
		t.Fatalf("expected all 3 groups available after grant, got %d %s", wAvail2.Code, wAvail2.Body.String())
	}
}
