package service

import (
	"chat2api/app/middleware"
	"chat2api/app/store"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func mustCurrentUser(c *gin.Context) *store.User {
	u := middleware.StoreUserFromContext(c)
	if u == nil {
		RespError(c, http.StatusUnauthorized, "not authenticated")
		return nil
	}
	return u
}

func userCanUseGroup(st *store.Store, userID, groupID int64) bool {
	for _, g := range st.ListAvailableGroupsForUser(userID) {
		if g.ID == groupID {
			return true
		}
	}
	return false
}

// ─── 个人资料与改密 ──────────────────────────────────────────────────────────

func V1UserGetProfile(c *gin.Context) {
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	RespSuccess(c, u)
}

func V1UserUpdateProfile(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	var req struct {
		Username *string `json:"username"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	updated, err := st.UpdateUser(u.ID, store.UserUpdate{Username: req.Username})
	if err != nil {
		RespStoreError(c, err)
		return
	}
	RespSuccess(c, updated)
}

func V1UserChangePassword(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := st.ChangeOwnPassword(u.ID, req.OldPassword, req.NewPassword); err != nil {
		RespStoreError(c, err)
		return
	}
	RespSuccess(c, gin.H{"ok": true})
}

// ─── 用户自助 API Key 管理 ───────────────────────────────────────────────────

func V1UserListKeys(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	p := parsePageParams(c)
	p.UserID = u.ID
	RespPaginated(c, st.ListAPIKeysPage(p))
}

func V1UserGetKey(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	k := st.GetAPIKey(id)
	if k == nil || k.UserID != u.ID {
		RespError(c, http.StatusNotFound, "api key not found")
		return
	}
	RespSuccess(c, k)
}

func V1UserCreateKey(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	var in store.APIKeyInput
	if err := c.ShouldBindJSON(&in); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	in.UserID = u.ID
	if in.GroupID <= 0 {
		avail := st.ListAvailableGroupsForUser(u.ID)
		if len(avail) == 0 {
			RespError(c, http.StatusForbidden, "no available group to bind API key")
			return
		}
		in.GroupID = avail[0].ID
	} else if !userCanUseGroup(st, u.ID, in.GroupID) {
		RespError(c, http.StatusForbidden, "you do not have access to this group")
		return
	}
	key, err := st.CreateAPIKey(in)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	RespCreated(c, key)
}

func V1UserUpdateKey(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	existing := st.GetAPIKey(id)
	if existing == nil || existing.UserID != u.ID {
		RespError(c, http.StatusNotFound, "api key not found")
		return
	}
	// 用户自助更新禁止重置已消耗额度和 Token（仅管理员允许 reset_quota/reset_usage）。
	var req struct {
		Name        *string    `json:"name"`
		GroupID     *int64     `json:"group_id"`
		Status      *string    `json:"status"`
		IPWhitelist *[]string  `json:"ip_whitelist"`
		IPBlacklist *[]string  `json:"ip_blacklist"`
		Quota       *float64   `json:"quota"`
		QuotaTokens *int64     `json:"quota_tokens"`
		RateLimit5h *float64   `json:"rate_limit_5h"`
		RateLimit1d *float64   `json:"rate_limit_1d"`
		RateLimit7d *float64   `json:"rate_limit_7d"`
		ExpiresAt   *time.Time `json:"expires_at"`
		ClearExpiry *bool      `json:"clear_expiry"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.GroupID != nil && !userCanUseGroup(st, u.ID, *req.GroupID) {
		RespError(c, http.StatusForbidden, "you do not have access to this group")
		return
	}
	updated, err := st.UpdateAPIKey(id, store.APIKeyUpdate{
		Name:        req.Name,
		GroupID:     req.GroupID,
		Status:      req.Status,
		IPWhitelist: req.IPWhitelist,
		IPBlacklist: req.IPBlacklist,
		Quota:       req.Quota,
		QuotaTokens: req.QuotaTokens,
		RateLimit5h: req.RateLimit5h,
		RateLimit1d: req.RateLimit1d,
		RateLimit7d: req.RateLimit7d,
		ExpiresAt:   req.ExpiresAt,
		ClearExpiry: req.ClearExpiry,
	})
	if err != nil {
		RespStoreError(c, err)
		return
	}
	RespSuccess(c, updated)
}

func V1UserDeleteKey(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	existing := st.GetAPIKey(id)
	if existing == nil || existing.UserID != u.ID {
		RespError(c, http.StatusNotFound, "api key not found")
		return
	}
	if err := st.DeleteAPIKey(id); err != nil {
		RespStoreError(c, err)
		return
	}
	RespSuccess(c, gin.H{"ok": true})
}

// ─── 用户可用分组（剔除内部管理字段） ─────────────────────────────────────────

func V1UserAvailableGroups(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	groups := st.ListAvailableGroupsForUser(u.ID)
	out := make([]gin.H, 0, len(groups))
	for _, g := range groups {
		out = append(out, gin.H{
			"id":                g.ID,
			"name":              g.Name,
			"description":       g.Description,
			"platform":          g.Platform,
			"rate_multiplier":   g.RateMultiplier,
			"is_exclusive":      g.IsExclusive,
			"subscription_type": g.SubscriptionType,
			"daily_limit_usd":   g.DailyLimitUSD,
			"weekly_limit_usd":  g.WeeklyLimitUSD,
			"monthly_limit_usd": g.MonthlyLimitUSD,
			"model_allowlist":   g.ModelAllowlist,
			"rpm_limit":         g.RPMLimit,
			"status":            g.Status,
		})
	}
	RespSuccess(c, out)
}

// ─── 用户用量与仪表盘 ────────────────────────────────────────────────────────

func parseUsageFilter(c *gin.Context, fixedUserID int64) store.UsageFilter {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	uid := fixedUserID
	if uid == 0 {
		uid, _ = strconv.ParseInt(strings.TrimSpace(c.Query("user_id")), 10, 64)
	}
	keyID, _ := strconv.ParseInt(strings.TrimSpace(c.Query("api_key_id")), 10, 64)
	groupID, _ := strconv.ParseInt(strings.TrimSpace(c.Query("group_id")), 10, 64)
	startTS, _ := strconv.ParseInt(strings.TrimSpace(c.Query("start_time")), 10, 64)
	endTS, _ := strconv.ParseInt(strings.TrimSpace(c.Query("end_time")), 10, 64)
	return store.UsageFilter{
		Page:      page,
		PageSize:  pageSize,
		UserID:    uid,
		APIKeyID:  keyID,
		GroupID:   groupID,
		Model:     strings.TrimSpace(c.Query("model")),
		StartTime: startTS,
		EndTime:   endTS,
	}
}

func V1UserUsageList(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	RespPaginated(c, st.ListUsageLogsPage(parseUsageFilter(c, u.ID)))
}

func V1UserUsageStats(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	RespSuccess(c, st.UsageSummary(u.ID, days))
}

func V1UserDashboardStats(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	summary := st.UsageSummary(u.ID, 0)
	keys := st.ListAPIKeysByUser(u.ID)
	subs := st.ListUserSubscriptions(u.ID)
	activeSubs := 0
	for _, s := range subs {
		if s.Status == store.StatusActive {
			activeSubs++
		}
	}
	RespSuccess(c, gin.H{
		"balance":              u.Balance,
		"concurrency":          u.Concurrency,
		"used_tokens":          u.UsedTokens,
		"api_key_count":        len(keys),
		"active_subscriptions": activeSubs,
		"total_requests":       summary.TotalRequests,
		"total_tokens":         summary.TotalTokens,
		"total_cost_usd":       summary.TotalCostUSD,
		"today_requests":       summary.TodayRequests,
		"today_tokens":         summary.TodayTokens,
		"today_cost_usd":       summary.TodayCostUSD,
	})
}

func V1UserDashboardTrend(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	RespSuccess(c, st.DashboardTrend(u.ID, days))
}

func V1UserDashboardModels(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	RespSuccess(c, st.DashboardModels(u.ID, days))
}

// ─── 用户订阅与卡密兑换 ──────────────────────────────────────────────────────

func V1UserSubscriptions(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	RespSuccess(c, st.ListUserSubscriptions(u.ID))
}

func V1UserActiveSubscriptions(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	all := st.ListUserSubscriptions(u.ID)
	active := make([]*store.Subscription, 0)
	now := time.Now()
	for _, s := range all {
		if s.Status == store.StatusActive && (s.ExpiresAt.IsZero() || s.ExpiresAt.After(now)) {
			active = append(active, s)
		}
	}
	RespSuccess(c, active)
}

func V1UserSubscriptionSummary(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	all := st.ListUserSubscriptions(u.ID)
	items := make([]gin.H, 0, len(all))
	for _, s := range all {
		g := st.GetGroup(s.GroupID)
		var dailyLim, weeklyLim, monthlyLim *float64
		if g != nil {
			dailyLim = g.DailyLimitUSD
			weeklyLim = g.WeeklyLimitUSD
			monthlyLim = g.MonthlyLimitUSD
		}
		items = append(items, gin.H{
			"subscription":      s,
			"daily_limit_usd":   dailyLim,
			"weekly_limit_usd":  weeklyLim,
			"monthly_limit_usd": monthlyLim,
		})
	}
	RespSuccess(c, items)
}

func V1UserRedeem(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	res, err := st.RedeemCodeForUser(u.ID, req.Code)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	RespSuccess(c, res)
}

func V1UserRedeemHistory(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	u := mustCurrentUser(c)
	if u == nil {
		return
	}
	RespSuccess(c, st.ListUserRedeemHistory(u.ID))
}
