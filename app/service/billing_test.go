package service

import (
	"chat2api/app/store"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestBillingEndpointsReflectManagedAPIKeyQuotaAndUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.InitAt(filepath.Join(t.TempDir(), "billing_real.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	u, err := st.CreateUser(store.UserInput{Email: "bill@example.com", Password: "password123", Balance: 25.0})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	grp := st.ListAllGroups()[0]
	key, err := st.CreateAPIKey(store.APIKeyInput{UserID: u.ID, GroupID: grp.ID, Name: "billed-k", Quota: 50.0})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	_, _ = st.DB().Exec(`UPDATE api_keys SET quota_used = 12.5, used_tokens = 1234 WHERE id = ?`, key.ID)
	key = st.GetAPIKey(key.ID)

	// 1. /v1/dashboard/billing/subscription -> hard_limit_usd should reflect API key quota (50.0), not hardcoded 100
	wSub := httptest.NewRecorder()
	cSub, _ := gin.CreateTestContext(wSub)
	rSub := httptest.NewRequest(http.MethodGet, "/v1/dashboard/billing/subscription", nil)
	cSub.Request = rSub.WithContext(store.WithAPIKey(rSub.Context(), key))
	BillingSubscription(cSub)
	var subResp BillingSubscriptionResponse
	_ = json.Unmarshal(wSub.Body.Bytes(), &subResp)
	if subResp.HardLimitUSD != 50.0 {
		t.Fatalf("expected HardLimitUSD=50.0 for quota-capped key, got %.2f", subResp.HardLimitUSD)
	}

	// 2. /v1/dashboard/billing/usage -> current_usage_usd should reflect key.QuotaUsed (12.5) and total_usage in cents (1250)
	wUse := httptest.NewRecorder()
	cUse, _ := gin.CreateTestContext(wUse)
	rUse := httptest.NewRequest(http.MethodGet, "/v1/dashboard/billing/usage", nil)
	cUse.Request = rUse.WithContext(store.WithAPIKey(rUse.Context(), key))
	Usage(cUse)
	var useResp UsageResponse
	_ = json.Unmarshal(wUse.Body.Bytes(), &useResp)
	if useResp.CurrentUsageUSD != 12.5 || useResp.TotalUsage != 1250 {
		t.Fatalf("expected CurrentUsageUSD=12.5 TotalUsage=1250, got %+v", useResp)
	}
}
