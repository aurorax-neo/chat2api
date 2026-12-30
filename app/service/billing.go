package service

import (
	"chat2api/app/store"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type UsageResponse struct {
	Object          string        `json:"object"`
	TotalUsage      int           `json:"total_usage"`
	CurrentUsageUSD float64       `json:"current_usage_usd"`
	DailyCosts      []interface{} `json:"daily_costs"`
}

type TokenUsageResponse struct {
	Used            int   `json:"used"`
	Total           int   `json:"total"`
	Remaining       int   `json:"remaining"`
	Usage           int   `json:"usage"`
	Limit           int   `json:"limit"`
	UsedQuota       int   `json:"used_quota"`
	RemainQuota     int   `json:"remain_quota"`
	Quota           int   `json:"quota"`
	TotalQuota      int   `json:"total_quota"`
	UsedTokens      int   `json:"used_tokens"`
	TotalTokens     int   `json:"total_tokens"`
	RemainingTokens int   `json:"remaining_tokens"`
	UnlimitedQuota  bool  `json:"unlimited_quota"`
	ExpiresAt       int64 `json:"expires_at"`
	AccessUntil     int64 `json:"access_until"`
}

type BillingSubscriptionResponse struct {
	Object                string  `json:"object"`
	BillingPeriod         string  `json:"billing_period"`
	CurrentPeriodStart    int64   `json:"current_period_start"`
	CurrentPeriodEnd      int64   `json:"current_period_end"`
	Plan                  string  `json:"plan"`
	AccountName           string  `json:"account_name"`
	SoftLimitUSD          float64 `json:"soft_limit_usd"`
	HardLimitUSD          float64 `json:"hard_limit_usd"`
	SystemHardLimitUSD    float64 `json:"system_hard_limit_usd"`
	SoftLimit             float64 `json:"soft_limit"`
	HardLimit             float64 `json:"hard_limit"`
	SystemHardLimit       float64 `json:"system_hard_limit"`
	HasPaymentMethod      bool    `json:"has_payment_method"`
	AccessUntil           int64   `json:"access_until"`
	HasActiveSubscription bool    `json:"has_active_subscription"`
}

func resolveBillingContext(c *gin.Context) (*store.APIKey, *store.User) {
	if c == nil || c.Request == nil {
		return nil, nil
	}
	st := store.Get()
	key := store.APIKeyFromContext(c.Request.Context())
	if key == nil && st != nil {
		rawAuth := strings.TrimSpace(c.Request.Header.Get("Authorization"))
		if strings.HasPrefix(strings.ToLower(rawAuth), "bearer ") {
			rawAuth = strings.TrimSpace(rawAuth[7:])
		}
		if rawAuth != "" {
			if found := st.FindAPIKey(rawAuth); found != nil {
				if code, _ := st.ValidateAPIKey(found); code == 0 {
					key = found
				}
			}
		}
	}
	if key == nil {
		return nil, nil
	}
	if st == nil {
		return key, nil
	}
	if fresh := st.GetAPIKey(key.ID); fresh != nil {
		key = fresh
	}
	return key, st.GetUser(key.UserID)
}

func Usage(c *gin.Context) {
	usedUSD := 0.0
	if key, _ := resolveBillingContext(c); key != nil {
		usedUSD = key.QuotaUsed
	}
	c.JSON(http.StatusOK, UsageResponse{
		Object:          "list",
		TotalUsage:      int(math.Round(usedUSD * 100)),
		CurrentUsageUSD: usedUSD,
		DailyCosts:      []interface{}{},
	})
}

func TokenUsage(c *gin.Context) {
	total := 0
	used := 0
	unlimited := true
	accessUntil := time.Now().AddDate(100, 0, 0).Unix()

	if key, user := resolveBillingContext(c); key != nil {
		used = int(math.Round(key.QuotaUsed * 100))
		if key.Quota > 0 {
			total = int(math.Round(key.Quota * 100))
			unlimited = false
		} else if user != nil && user.Role != store.RoleAdmin {
			total = int(math.Round((user.Balance + key.QuotaUsed) * 100))
			unlimited = false
		}
		if key.ExpiresAt != nil && !key.ExpiresAt.IsZero() {
			accessUntil = key.ExpiresAt.Unix()
		}
	}
	remaining := total - used
	if remaining < 0 {
		remaining = 0
	}

	c.JSON(http.StatusOK, TokenUsageResponse{
		Used:            used,
		Total:           total,
		Remaining:       remaining,
		Usage:           used,
		Limit:           total,
		UsedQuota:       used,
		RemainQuota:     remaining,
		Quota:           total,
		TotalQuota:      total,
		UsedTokens:      used,
		TotalTokens:     total,
		RemainingTokens: remaining,
		UnlimitedQuota:  unlimited,
		ExpiresAt:       accessUntil,
		AccessUntil:     accessUntil,
	})
}

func BillingSubscription(c *gin.Context) {
	now := time.Now()
	periodStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	periodEnd := periodStart.AddDate(0, 1, 0)
	accessUntil := now.AddDate(100, 0, 0).Unix()

	limitUSD := 0.0
	plan := "Chat2API"
	accountName := "Chat2API"
	hasActive := false

	if key, user := resolveBillingContext(c); key != nil {
		hasActive = key.Status == store.StatusActive
		if key.Name != "" {
			accountName = key.Name
		}
		if user != nil && user.Email != "" {
			accountName = user.Email
		}
		if key.Quota > 0 {
			limitUSD = key.Quota
		} else if user != nil {
			limitUSD = user.Balance + key.QuotaUsed
		}
		if key.ExpiresAt != nil && !key.ExpiresAt.IsZero() {
			accessUntil = key.ExpiresAt.Unix()
		}
	}

	c.JSON(http.StatusOK, BillingSubscriptionResponse{
		Object:                "billing_subscription",
		BillingPeriod:         "monthly",
		CurrentPeriodStart:    periodStart.Unix(),
		CurrentPeriodEnd:      periodEnd.Unix(),
		Plan:                  plan,
		AccountName:           accountName,
		SoftLimitUSD:          limitUSD,
		HardLimitUSD:          limitUSD,
		SystemHardLimitUSD:    limitUSD,
		SoftLimit:             limitUSD,
		HardLimit:             limitUSD,
		SystemHardLimit:       limitUSD,
		HasPaymentMethod:      hasActive,
		AccessUntil:           accessUntil,
		HasActiveSubscription: hasActive,
	})
}
