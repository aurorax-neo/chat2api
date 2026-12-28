package service

import (
	"chat2api/app/middleware"
	_ "chat2api/app/platform/chatgpt"
	"chat2api/app/store"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func setupAdminTestRouter(t *testing.T) (*gin.Engine, *store.Store, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("CHAT2API_ADMIN_EMAIL", "admin@chat2api.local")
	t.Setenv("CHAT2API_ADMIN_PASSWORD", "admin123456")
	st, err := store.InitAt(filepath.Join(t.TempDir(), "v1admin.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	r := gin.New()
	v1 := r.Group("/api/v1")
	v1.GET("/settings/public", GetPublicSettings)
	v1.POST("/auth/login", V1AuthLogin)

	adm := v1.Group("/admin")
	adm.Use(middleware.AdminAuth)
	adm.Use(middleware.AdminAudit)
	{
		adm.GET("/dashboard/stats", V1AdminDashboardStats)
		adm.GET("/dashboard/realtime", V1AdminDashboardRealtime)
		adm.GET("/dashboard/trend", V1AdminDashboardTrend)
		adm.GET("/dashboard/models", V1AdminDashboardModels)
		adm.GET("/dashboard/groups", V1AdminDashboardGroups)

		adm.GET("/users", V1AdminListUsers)
		adm.GET("/users/:id", V1AdminGetUser)
		adm.POST("/users", V1AdminCreateUser)
		adm.PUT("/users/:id", V1AdminUpdateUser)
		adm.DELETE("/users/:id", V1AdminDeleteUser)
		adm.POST("/users/:id/balance", V1AdminAdjustUserBalance)
		adm.GET("/users/:id/api-keys", V1AdminGetUserAPIKeys)
		adm.GET("/users/:id/usage", V1AdminGetUserUsage)
		adm.GET("/users/:id/subscriptions", V1AdminGetUserSubscriptions)
		adm.POST("/users/batch-disable", V1AdminBatchDisableUsers)

		adm.GET("/groups", V1AdminListGroups)
		adm.GET("/groups/all", V1AdminListAllGroups)
		adm.GET("/groups/:id", V1AdminGetGroup)
		adm.POST("/groups", V1AdminCreateGroup)
		adm.PUT("/groups/:id", V1AdminUpdateGroup)
		adm.DELETE("/groups/:id", V1AdminDeleteGroup)
		adm.GET("/groups/:id/stats", V1AdminGroupStats)
		adm.GET("/groups/:id/api-keys", V1AdminGroupAPIKeys)
		adm.PUT("/groups/sort-order", V1AdminUpdateGroupSortOrder)

		adm.GET("/accounts", V1AdminListAccounts)
		adm.GET("/accounts/:id", V1AdminGetAccount)
		adm.POST("/accounts", V1AdminCreateAccount)
		adm.PUT("/accounts/:id", V1AdminUpdateAccount)
		adm.DELETE("/accounts/:id", V1AdminDeleteAccount)
		adm.POST("/accounts/:id/test", V1AdminTestAccount)
		adm.POST("/accounts/:id/refresh", V1AdminRefreshAccount)
		adm.POST("/accounts/:id/clear-error", V1AdminClearAccountError)
		adm.POST("/accounts/:id/clear-rate-limit", V1AdminClearAccountRateLimit)
		adm.POST("/accounts/:id/schedulable", V1AdminSetAccountSchedulable)
		adm.POST("/accounts/batch-delete", V1AdminBatchDeleteAccounts)
		adm.POST("/accounts/batch-update", V1AdminBatchUpdateAccounts)

		adm.GET("/proxies", V1AdminListProxies)
		adm.GET("/proxies/all", V1AdminListAllProxies)
		adm.GET("/proxies/:id", V1AdminGetProxy)
		adm.POST("/proxies", V1AdminCreateProxy)
		adm.POST("/proxies/batch", V1AdminBatchCreateProxies)
		adm.PUT("/proxies/:id", V1AdminUpdateProxy)
		adm.DELETE("/proxies/:id", V1AdminDeleteProxy)
		adm.POST("/proxies/batch-delete", V1AdminBatchDeleteProxies)
		adm.POST("/proxies/:id/test", V1AdminTestProxy)
		adm.GET("/proxies/:id/accounts", V1AdminGetProxyAccounts)

		adm.GET("/api-keys", V1AdminListAPIKeys)
		adm.POST("/api-keys", V1AdminCreateAPIKey)
		adm.PUT("/api-keys/:id", V1AdminUpdateAPIKey)
		adm.DELETE("/api-keys/:id", V1AdminDeleteAPIKey)
		adm.POST("/api-keys/:id/reset", V1AdminResetAPIKey)

		adm.GET("/subscriptions", V1AdminListSubscriptions)
		adm.POST("/subscriptions/assign", V1AdminAssignSubscription)
		adm.POST("/subscriptions/:id/extend", V1AdminExtendSubscription)
		adm.POST("/subscriptions/:id/reset-quota", V1AdminResetSubscriptionQuota)
		adm.POST("/subscriptions/:id/revoke", V1AdminRevokeSubscription)
		adm.POST("/subscriptions/:id/restore", V1AdminRestoreSubscription)

		adm.GET("/redeem-codes", V1AdminListRedeemCodes)
		adm.GET("/redeem-codes/stats", V1AdminRedeemCodeStats)
		adm.POST("/redeem-codes/generate", V1AdminGenerateRedeemCodes)
		adm.GET("/redeem-codes/export", V1AdminExportRedeemCodes)
		adm.POST("/redeem-codes/:id/expire", V1AdminExpireRedeemCode)
		adm.DELETE("/redeem-codes/:id", V1AdminDeleteRedeemCode)
		adm.POST("/redeem-codes/batch-delete", V1AdminBatchDeleteRedeemCodes)

		adm.GET("/promo-codes", V1AdminListPromoCodes)
		adm.POST("/promo-codes", V1AdminCreatePromoCode)
		adm.PUT("/promo-codes/:id", V1AdminUpdatePromoCode)
		adm.DELETE("/promo-codes/:id", V1AdminDeletePromoCode)

		adm.GET("/usage", V1AdminListUsage)
		adm.GET("/usage/stats", V1AdminUsageStats)

		adm.GET("/monitors", V1AdminListMonitors)
		adm.POST("/monitors", V1AdminCreateMonitor)
		adm.PUT("/monitors/:id", V1AdminUpdateMonitor)
		adm.DELETE("/monitors/:id", V1AdminDeleteMonitor)
		adm.POST("/monitors/:id/check", V1AdminCheckMonitor)

		adm.GET("/moderation", V1AdminListModeration)
		adm.POST("/moderation", V1AdminCreateModeration)
		adm.PUT("/moderation/:id", V1AdminUpdateModeration)
		adm.DELETE("/moderation/:id", V1AdminDeleteModeration)

		adm.GET("/audit-logs", V1AdminListAuditLogs)

		adm.GET("/settings", V1AdminGetSettings)
		adm.PUT("/settings", V1AdminUpdateSettings)
		adm.POST("/settings/test-smtp", V1AdminTestSMTP)
		adm.GET("/settings/platforms", V1AdminGetPlatforms)
	}

	// Login as admin to get JWT
	wLogin := doJSONReq(r, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email":    "admin@chat2api.local",
		"password": "admin123456",
	})
	if wLogin.Code != http.StatusOK {
		t.Fatalf("admin login failed: %d %s", wLogin.Code, wLogin.Body.String())
	}
	var loginResp struct {
		Data struct {
			AccessToken string `json:"access_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wLogin.Body.Bytes(), &loginResp); err != nil {
		t.Fatalf("unmarshal login: %v", err)
	}
	return r, st, loginResp.Data.AccessToken
}

func TestAdminPlatformGuardRejectsDisabledPlatforms(t *testing.T) {
	r, _, token := setupAdminTestRouter(t)

	// Disabled platform anthropic for group -> 400
	wGrpBad := doJSONReq(r, http.MethodPost, "/api/v1/admin/groups", token, map[string]any{
		"name":     "claude-group",
		"platform": "anthropic",
	})
	if wGrpBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for disabled platform group, got %d body=%s", wGrpBad.Code, wGrpBad.Body.String())
	}
	if !strings.Contains(strings.ToLower(wGrpBad.Body.String()), "enabled") && !strings.Contains(wGrpBad.Body.String(), "启用") {
		t.Fatalf("expected disabled/reserved message, got %s", wGrpBad.Body.String())
	}

	// Disabled platform gemini for account -> 400
	wAccBad := doJSONReq(r, http.MethodPost, "/api/v1/admin/accounts", token, map[string]any{
		"name":         "gemini-acc",
		"platform":     "gemini",
		"access_token": "tok-1234567890",
	})
	if wAccBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for disabled platform account, got %d body=%s", wAccBad.Code, wAccBad.Body.String())
	}

	// ChatGPT group succeeds (200)
	wGrpOK := doJSONReq(r, http.MethodPost, "/api/v1/admin/groups", token, map[string]any{
		"name":     "chatgpt-pro",
		"platform": "chatgpt",
	})
	if wGrpOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for chatgpt group, got %d body=%s", wGrpOK.Code, wGrpOK.Body.String())
	}

	// ChatGPT account succeeds (200)
	wAccOK := doJSONReq(r, http.MethodPost, "/api/v1/admin/accounts", token, map[string]any{
		"name":         "chatgpt-acc-1",
		"platform":     "chatgpt",
		"access_token": "tok-chatgpt-secret-1234",
	})
	if wAccOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for chatgpt account, got %d body=%s", wAccOK.Code, wAccOK.Body.String())
	}
}

func TestAdminGroupProxyAccountFullLifecycle(t *testing.T) {
	r, st, token := setupAdminTestRouter(t)

	// 1. Batch create proxies
	wBatchProxy := doJSONReq(r, http.MethodPost, "/api/v1/admin/proxies/batch", token, map[string]any{
		"urls": []string{"http://user:pass@10.0.0.1:8080", "socks5://10.0.0.2:1080"},
	})
	if wBatchProxy.Code != http.StatusOK {
		t.Fatalf("batch proxy create failed: %d %s", wBatchProxy.Code, wBatchProxy.Body.String())
	}
	var batchProxyResp struct {
		Data struct {
			Created []store.Proxy `json:"created"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wBatchProxy.Body.Bytes(), &batchProxyResp)
	if len(batchProxyResp.Data.Created) != 2 {
		t.Fatalf("expected 2 proxies created, got %d", len(batchProxyResp.Data.Created))
	}
	proxyID := batchProxyResp.Data.Created[0].ID

	// 2. Create 2 ChatGPT groups
	wG1 := doJSONReq(r, http.MethodPost, "/api/v1/admin/groups", token, map[string]any{"name": "pool-a", "platform": "chatgpt"})
	wG2 := doJSONReq(r, http.MethodPost, "/api/v1/admin/groups", token, map[string]any{"name": "pool-b", "platform": "chatgpt"})
	if wG1.Code != http.StatusOK || wG2.Code != http.StatusOK {
		t.Fatalf("group create failed: %d %d", wG1.Code, wG2.Code)
	}
	var g1Resp, g2Resp struct {
		Data store.Group `json:"data"`
	}
	_ = json.Unmarshal(wG1.Body.Bytes(), &g1Resp)
	_ = json.Unmarshal(wG2.Body.Bytes(), &g2Resp)

	// 3. Create account bound to both groups + proxy
	secretToken := "super-secret-chatgpt-access-token-xyz"
	wAcc := doJSONReq(r, http.MethodPost, "/api/v1/admin/accounts", token, map[string]any{
		"name":         "multi-group-acc",
		"platform":     "chatgpt",
		"group_ids":    []int64{g1Resp.Data.ID, g2Resp.Data.ID},
		"proxy_id":     proxyID,
		"access_token": secretToken,
	})
	if wAcc.Code != http.StatusOK {
		t.Fatalf("account create failed: %d %s", wAcc.Code, wAcc.Body.String())
	}
	var accResp struct {
		Data store.Account `json:"data"`
	}
	_ = json.Unmarshal(wAcc.Body.Bytes(), &accResp)
	accID := accResp.Data.ID
	if len(accResp.Data.GroupIDs) != 2 {
		t.Fatalf("expected 2 bound group_ids, got %+v", accResp.Data.GroupIDs)
	}

	// 4. Verify GET /proxies/:id/accounts lists the account
	wProxyAccs := doJSONReq(r, http.MethodGet, fmt.Sprintf("/api/v1/admin/proxies/%d/accounts", proxyID), token, nil)
	if wProxyAccs.Code != http.StatusOK {
		t.Fatalf("proxy accounts failed: %d %s", wProxyAccs.Code, wProxyAccs.Body.String())
	}
	if !strings.Contains(wProxyAccs.Body.String(), "multi-group-acc") {
		t.Fatalf("expected account in proxy accounts response: %s", wProxyAccs.Body.String())
	}

	// 5. Verify GET /accounts redacts access_token
	wListAcc := doJSONReq(r, http.MethodGet, "/api/v1/admin/accounts", token, nil)
	if wListAcc.Code != http.StatusOK {
		t.Fatalf("list accounts failed: %d", wListAcc.Code)
	}
	if strings.Contains(wListAcc.Body.String(), secretToken) {
		t.Fatalf("expected access_token to be redacted from GET /accounts response!")
	}

	// 6. Test clear-error, clear-rate-limit, schedulable toggle
	st.SetAccountError(accID, "401 unauthorized")
	st.SetAccountRateLimit(accID, 9999999999)
	wClearErr := doJSONReq(r, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/clear-error", accID), token, nil)
	if wClearErr.Code != http.StatusOK {
		t.Fatalf("clear-error failed: %d %s", wClearErr.Code, wClearErr.Body.String())
	}
	wClearRL := doJSONReq(r, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/clear-rate-limit", accID), token, nil)
	if wClearRL.Code != http.StatusOK {
		t.Fatalf("clear-rate-limit failed: %d %s", wClearRL.Code, wClearRL.Body.String())
	}
	wSched := doJSONReq(r, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/schedulable", accID), token, map[string]any{"schedulable": false})
	if wSched.Code != http.StatusOK {
		t.Fatalf("schedulable toggle failed: %d %s", wSched.Code, wSched.Body.String())
	}
	if accAfter := st.GetAccount(accID); accAfter == nil || accAfter.Status != store.StatusActive || accAfter.RateLimitedUntil != 0 || accAfter.Schedulable {
		t.Fatalf("unexpected account state after ops: %+v", accAfter)
	}

	// 7. Bind API key to group 2 -> DELETE group 2 returns 409 -> delete key -> DELETE group 2 returns 200
	adminUser := st.FindUserByEmail("admin@chat2api.local")
	wKey := doJSONReq(r, http.MethodPost, "/api/v1/admin/api-keys", token, map[string]any{
		"user_id":  adminUser.ID,
		"group_id": g2Resp.Data.ID,
		"name":     "bound-key",
	})
	if wKey.Code != http.StatusOK {
		t.Fatalf("create admin key failed: %d %s", wKey.Code, wKey.Body.String())
	}
	var keyResp struct {
		Data store.APIKey `json:"data"`
	}
	_ = json.Unmarshal(wKey.Body.Bytes(), &keyResp)

	wDelConflict := doJSONReq(r, http.MethodDelete, fmt.Sprintf("/api/v1/admin/groups/%d", g2Resp.Data.ID), token, nil)
	if wDelConflict.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict deleting group with bound key, got %d body=%s", wDelConflict.Code, wDelConflict.Body.String())
	}

	wDelKey := doJSONReq(r, http.MethodDelete, fmt.Sprintf("/api/v1/admin/api-keys/%d", keyResp.Data.ID), token, nil)
	if wDelKey.Code != http.StatusOK {
		t.Fatalf("delete key failed: %d", wDelKey.Code)
	}
	wDelOK := doJSONReq(r, http.MethodDelete, fmt.Sprintf("/api/v1/admin/groups/%d", g2Resp.Data.ID), token, nil)
	if wDelOK.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting unreferenced group, got %d body=%s", wDelOK.Code, wDelOK.Body.String())
	}
}

func TestAdminUsersSubscriptionsRedeemSettingsAndAudits(t *testing.T) {
	r, st, token := setupAdminTestRouter(t)

	// 1. Create user + adjust balance
	wUser := doJSONReq(r, http.MethodPost, "/api/v1/admin/users", token, map[string]any{
		"email":    "alice@example.com",
		"username": "alice",
		"password": "password123",
		"balance":  10.0,
	})
	if wUser.Code != http.StatusOK {
		t.Fatalf("create user failed: %d %s", wUser.Code, wUser.Body.String())
	}
	var userResp struct {
		Data store.User `json:"data"`
	}
	_ = json.Unmarshal(wUser.Body.Bytes(), &userResp)
	uid := userResp.Data.ID

	wBal := doJSONReq(r, http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/balance", uid), token, map[string]any{
		"amount": 25.5,
		"mode":   "add",
	})
	if wBal.Code != http.StatusOK {
		t.Fatalf("adjust balance failed: %d %s", wBal.Code, wBal.Body.String())
	}
	if u := st.GetUser(uid); u == nil || u.Balance != 35.5 {
		t.Fatalf("expected balance 35.5, got %+v", u)
	}

	// 2. Assign subscription + extend + revoke
	defaultGroup := st.ListAllGroups()[0]
	wSub := doJSONReq(r, http.MethodPost, "/api/v1/admin/subscriptions/assign", token, map[string]any{
		"user_id":       uid,
		"group_id":      defaultGroup.ID,
		"validity_days": 7,
	})
	if wSub.Code != http.StatusOK {
		t.Fatalf("assign subscription failed: %d %s", wSub.Code, wSub.Body.String())
	}
	var subResp struct {
		Data store.Subscription `json:"data"`
	}
	_ = json.Unmarshal(wSub.Body.Bytes(), &subResp)
	subID := subResp.Data.ID

	wExt := doJSONReq(r, http.MethodPost, fmt.Sprintf("/api/v1/admin/subscriptions/%d/extend", subID), token, map[string]any{"days": 14})
	if wExt.Code != http.StatusOK {
		t.Fatalf("extend subscription failed: %d %s", wExt.Code, wExt.Body.String())
	}
	wRev := doJSONReq(r, http.MethodPost, fmt.Sprintf("/api/v1/admin/subscriptions/%d/revoke", subID), token, nil)
	if wRev.Code != http.StatusOK {
		t.Fatalf("revoke subscription failed: %d %s", wRev.Code, wRev.Body.String())
	}
	if sub := st.GetSubscription(subID); sub == nil || sub.Status != "revoked" {
		t.Fatalf("expected revoked subscription, got %+v", sub)
	}

	// 3. Generate 3 redeem codes + list/export
	wGen := doJSONReq(r, http.MethodPost, "/api/v1/admin/redeem-codes/generate", token, map[string]any{
		"type":  "balance",
		"value": 5.0,
		"count": 3,
	})
	if wGen.Code != http.StatusOK {
		t.Fatalf("generate redeem codes failed: %d %s", wGen.Code, wGen.Body.String())
	}
	wListCodes := doJSONReq(r, http.MethodGet, "/api/v1/admin/redeem-codes", token, nil)
	if wListCodes.Code != http.StatusOK {
		t.Fatalf("list redeem codes failed: %d", wListCodes.Code)
	}
	var codeList struct {
		Data struct {
			Total int64 `json:"total"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wListCodes.Body.Bytes(), &codeList)
	if codeList.Data.Total != 3 {
		t.Fatalf("expected 3 redeem codes, got %d", codeList.Data.Total)
	}

	// 4. Update system settings -> verify reflected in /api/v1/settings/public
	wSet := doJSONReq(r, http.MethodPut, "/api/v1/admin/settings", token, map[string]any{
		"registration_enabled": true,
		"site_name":            "MyGateway",
	})
	if wSet.Code != http.StatusOK {
		t.Fatalf("update settings failed: %d %s", wSet.Code, wSet.Body.String())
	}
	wPub := doJSONReq(r, http.MethodGet, "/api/v1/settings/public", "", nil)
	if wPub.Code != http.StatusOK {
		t.Fatalf("public settings failed: %d", wPub.Code)
	}
	var pubResp struct {
		Data store.PublicSettings `json:"data"`
	}
	_ = json.Unmarshal(wPub.Body.Bytes(), &pubResp)
	if !pubResp.Data.RegistrationEnabled || pubResp.Data.SiteName != "MyGateway" {
		t.Fatalf("public settings did not reflect updates: %+v", pubResp.Data)
	}

	// 5. Verify audit logs recorded write operations
	wAudits := doJSONReq(r, http.MethodGet, "/api/v1/admin/audit-logs", token, nil)
	if wAudits.Code != http.StatusOK {
		t.Fatalf("audit logs failed: %d %s", wAudits.Code, wAudits.Body.String())
	}
	var auditResp struct {
		Data struct {
			Total int64 `json:"total"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wAudits.Body.Bytes(), &auditResp)
	if auditResp.Data.Total < 5 {
		t.Fatalf("expected >=5 audit logs recorded, got %d body=%s", auditResp.Data.Total, wAudits.Body.String())
	}
}
