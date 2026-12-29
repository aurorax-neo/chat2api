package service

import (
	"bytes"
	"chat2api/app/auth"
	"chat2api/app/middleware"
	"chat2api/app/platform"
	"chat2api/app/store"
	"chat2api/app/token_pool"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// ─── Admin Dashboard ─────────────────────────────────────────────────────────

func V1AdminDashboardStats(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	RespSuccess(c, st.DashboardStats(0))
}

func V1AdminDashboardRealtime(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	pool := token_pool.GetAccessTokenPool()
	stats := st.DashboardStats(0)
	RespSuccess(c, gin.H{
		"in_flight_requests":    middleware.TotalUserInFlight(),
		"pool_total":            pool.Size(),
		"pool_available":        pool.CanUseSize(),
		"total_accounts":        stats.TotalAccounts,
		"active_accounts":       stats.ActiveAccounts,
		"healthy_accounts":      stats.HealthyAccounts,
		"error_accounts":        stats.ErrorAccounts,
		"rate_limited_accounts": stats.RateLimitedAccounts,
		"inactive_accounts":     stats.InactiveAccounts,
		"active_proxies":        stats.ActiveProxies,
		"today_requests":        stats.TodayRequests,
		"today_tokens":          stats.TodayTokens,
		"today_cost_usd":        stats.TodayCostUSD,
		"timestamp":             time.Now().Unix(),
	})
}

func V1AdminDashboardHealth(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	hours, _ := strconv.Atoi(c.DefaultQuery("hours", "24"))
	RespSuccess(c, st.DashboardHealth(hours))
}

func V1AdminDashboardTrend(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	RespSuccess(c, st.DashboardTrend(0, days))
}

func V1AdminDashboardModels(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	RespSuccess(c, st.DashboardModels(0, days))
}

func V1AdminDashboardGroups(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	RespSuccess(c, st.DashboardGroups(days))
}

// ─── Admin Subscriptions ─────────────────────────────────────────────────────

func V1AdminListSubscriptions(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	RespPaginated(c, st.ListSubscriptionsPage(parsePageParams(c)))
}

func V1AdminAssignSubscription(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req store.SubscriptionAssignInput
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if admin := middleware.StoreUserFromContext(c); admin != nil {
		req.AssignedBy = admin.ID
	}
	sub, err := st.AssignSubscription(req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "subscription.assign", fmt.Sprintf("user=%d group=%d", sub.UserID, sub.GroupID), fmt.Sprintf("sub_id=%d days=%d", sub.ID, req.ValidityDays))
	RespSuccess(c, sub)
}

func V1AdminExtendSubscription(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	var req struct {
		Days int `json:"days"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Days <= 0 {
		RespError(c, http.StatusBadRequest, "days must be > 0")
		return
	}
	sub, err := st.ExtendSubscription(id, req.Days)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "subscription.extend", strconv.FormatInt(id, 10), fmt.Sprintf("days=%d", req.Days))
	RespSuccess(c, sub)
}

func V1AdminResetSubscriptionQuota(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	sub, err := st.ResetSubscriptionQuota(id)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "subscription.reset_quota", strconv.FormatInt(id, 10), "")
	RespSuccess(c, sub)
}

func V1AdminRevokeSubscription(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	sub, err := st.RevokeSubscription(id)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "subscription.revoke", strconv.FormatInt(id, 10), "")
	RespSuccess(c, sub)
}

func V1AdminRestoreSubscription(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	sub, err := st.RestoreSubscription(id)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "subscription.restore", strconv.FormatInt(id, 10), "")
	RespSuccess(c, sub)
}

// ─── Admin Redeem & Promo Codes ──────────────────────────────────────────────

func V1AdminListRedeemCodes(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	RespPaginated(c, st.ListRedeemCodesPage(parsePageParams(c)))
}

func V1AdminRedeemCodeStats(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	RespSuccess(c, st.RedeemCodeStats())
}

func V1AdminGenerateRedeemCodes(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req store.RedeemGenerateInput
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	codes, err := st.GenerateRedeemCodes(req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "redeem.generate", req.Type, fmt.Sprintf("count=%d value=%.2f", len(codes), req.Value))
	RespSuccess(c, codes)
}

func sanitizeCSVFormula(s string) string {
	if s == "" {
		return ""
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	default:
		return s
	}
}

func V1AdminExportRedeemCodes(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	p := parsePageParams(c)
	p.PageSize = 200
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"id", "code", "type", "value", "group_name", "validity_days", "status", "used_by_email", "notes", "created_at"})
	for page := 1; ; page++ {
		p.Page = page
		res := st.ListRedeemCodesPage(p)
		if len(res.Items) == 0 {
			break
		}
		for _, rc := range res.Items {
			_ = w.Write([]string{
				strconv.FormatInt(rc.ID, 10),
				sanitizeCSVFormula(rc.Code),
				sanitizeCSVFormula(rc.Type),
				strconv.FormatFloat(rc.Value, 'f', 2, 64),
				sanitizeCSVFormula(rc.GroupName),
				strconv.Itoa(rc.ValidityDays),
				sanitizeCSVFormula(rc.Status),
				sanitizeCSVFormula(rc.UsedByEmail),
				sanitizeCSVFormula(rc.Notes),
				rc.CreatedAt.Format(time.RFC3339),
			})
		}
		if page >= res.Pages || int64(page*p.PageSize) >= res.Total {
			break
		}
	}
	w.Flush()
	c.Header("Content-Disposition", `attachment; filename="redeem_codes.csv"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}

func V1AdminExpireRedeemCode(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	rc, err := st.ExpireRedeemCode(id)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "redeem.expire", rc.Code, "")
	RespSuccess(c, rc)
}

func V1AdminDeleteRedeemCode(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	if err := st.DeleteRedeemCode(id); err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "redeem.delete", strconv.FormatInt(id, 10), "")
	RespSuccess(c, gin.H{"deleted": true})
}

func V1AdminBatchDeleteRedeemCodes(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	n, err := st.BatchDeleteRedeemCodes(req.IDs)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "redeem.batch_delete", fmt.Sprintf("%d codes", n), "")
	RespSuccess(c, gin.H{"deleted": n})
}

func V1AdminListPromoCodes(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	RespPaginated(c, st.ListPromoCodesPage(parsePageParams(c)))
}

func V1AdminCreatePromoCode(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req store.PromoCodeInput
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	pc, err := st.CreatePromoCode(req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "promo.create", pc.Code, fmt.Sprintf("bonus=%.2f max_uses=%d", pc.BonusAmount, pc.MaxUses))
	RespSuccess(c, pc)
}

func V1AdminUpdatePromoCode(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	var req store.PromoCodeUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	pc, err := st.UpdatePromoCode(id, req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "promo.update", pc.Code, fmt.Sprintf("status=%s", pc.Status))
	RespSuccess(c, pc)
}

func V1AdminDeletePromoCode(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	if err := st.DeletePromoCode(id); err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "promo.delete", strconv.FormatInt(id, 10), "")
	RespSuccess(c, gin.H{"deleted": true})
}

// ─── Admin Usage, Monitors, Moderation & Audit Logs ──────────────────────────

func V1AdminListUsage(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	p := parsePageParams(c)
	apiKeyID, _ := strconv.ParseInt(strings.TrimSpace(c.Query("api_key_id")), 10, 64)
	startTs, _ := strconv.ParseInt(strings.TrimSpace(c.Query("start_time")), 10, 64)
	endTs, _ := strconv.ParseInt(strings.TrimSpace(c.Query("end_time")), 10, 64)
	f := store.UsageFilter{
		Page:      p.Page,
		PageSize:  p.PageSize,
		UserID:    p.UserID,
		APIKeyID:  apiKeyID,
		GroupID:   p.GroupID,
		Model:     strings.TrimSpace(c.Query("model")),
		StartTime: startTs,
		EndTime:   endTs,
	}
	RespPaginated(c, st.ListUsageLogsPage(f))
}

func V1AdminUsageStats(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	userID, _ := strconv.ParseInt(strings.TrimSpace(c.Query("user_id")), 10, 64)
	days, _ := strconv.Atoi(c.DefaultQuery("days", "0"))
	RespSuccess(c, st.UsageSummary(userID, days))
}

func V1AdminListMonitors(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	RespSuccess(c, st.ListMonitors())
}

func V1AdminCreateMonitor(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req store.MonitorInput
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	plat, err := validateEnabledPlatform(req.Platform)
	if err != nil {
		RespError(c, http.StatusBadRequest, err.Error())
		return
	}
	req.Platform = plat
	m, err := st.CreateMonitor(req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "monitor.create", m.Name, fmt.Sprintf("id=%d platform=%s", m.ID, m.Platform))
	RespSuccess(c, m)
}

func V1AdminUpdateMonitor(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	var req store.MonitorInput
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.Platform) != "" {
		plat, err := validateEnabledPlatform(req.Platform)
		if err != nil {
			RespError(c, http.StatusBadRequest, err.Error())
			return
		}
		req.Platform = plat
	}
	m, err := st.UpdateMonitor(id, req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "monitor.update", m.Name, fmt.Sprintf("id=%d", m.ID))
	RespSuccess(c, m)
}

func V1AdminDeleteMonitor(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	if err := st.DeleteMonitor(id); err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "monitor.delete", strconv.FormatInt(id, 10), "")
	RespSuccess(c, gin.H{"deleted": true})
}

func V1AdminCheckMonitor(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	m := st.GetMonitor(id)
	if m == nil {
		RespError(c, http.StatusNotFound, "monitor not found")
		return
	}
	updated := runMonitorCheck(c.Request.Context(), st, m)
	recordAdminAudit(c, "monitor.check", m.Name, fmt.Sprintf("ok=%v latency_ms=%d", updated.LastOK, updated.LastLatencyMS))
	RespSuccess(c, updated)
}

func V1AdminListModeration(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	RespSuccess(c, st.ListModerationRules())
}

func V1AdminCreateModeration(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req store.ModerationRuleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Scope = "request"
	r, err := st.CreateModerationRule(req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "moderation.create", r.Name, fmt.Sprintf("action=%s", r.Action))
	RespSuccess(c, r)
}

func V1AdminUpdateModeration(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	var req store.ModerationRuleUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	r, err := st.UpdateModerationRulePatch(id, req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "moderation.update", r.Name, fmt.Sprintf("action=%s enabled=%v", r.Action, r.Enabled))
	RespSuccess(c, r)
}

func V1AdminDeleteModeration(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	if err := st.DeleteModerationRule(id); err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "moderation.delete", strconv.FormatInt(id, 10), "")
	RespSuccess(c, gin.H{"deleted": true})
}

func V1AdminListAuditLogs(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	RespPaginated(c, st.ListAuditsPage(parsePageParams(c)))
}

// ─── Admin Settings & Platforms ──────────────────────────────────────────────

type adminSettingsView struct {
	store.SystemSettings
	TurnstileSecretConfigured bool `json:"turnstile_secret_configured"`
	SMTPPasswordConfigured    bool `json:"smtp_password_configured"`
}

func toAdminSettingsView(cfg store.SystemSettings) adminSettingsView {
	out := adminSettingsView{
		SystemSettings:            cfg,
		TurnstileSecretConfigured: strings.TrimSpace(cfg.TurnstileSecretKey) != "",
		SMTPPasswordConfigured:    strings.TrimSpace(cfg.SMTPPassword) != "",
	}
	out.TurnstileSecretKey = ""
	out.SMTPPassword = ""
	return out
}

func V1AdminGetSettings(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	RespSuccess(c, toAdminSettingsView(st.GetSystemSettings()))
}

func V1AdminUpdateSettings(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var raw map[string]any
	if err := c.ShouldBindJSON(&raw); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	updates := make(map[string]string, len(raw))
	for k, v := range raw {
		if v == nil {
			continue
		}
		// 敏感凭据留空时不覆盖已有值
		if (k == "smtp_password" || k == "turnstile_secret_key") && strings.TrimSpace(fmt.Sprint(v)) == "" {
			continue
		}
		switch val := v.(type) {
		case string:
			if k == "default_balance" || k == "default_concurrency" || k == "default_input_price_per_1m" || k == "default_output_price_per_1m" || k == "image_price_usd" || k == "smtp_port" {
				parsed, perr := strconv.ParseFloat(strings.TrimSpace(val), 64)
				if perr != nil || !store.IsFiniteFloat(parsed) || parsed < 0 {
					RespError(c, http.StatusBadRequest, fmt.Sprintf("invalid numeric value for %s", k))
					return
				}
			}
			updates[k] = val
		case bool:
			updates[k] = strconv.FormatBool(val)
		case float64:
			if !store.IsFiniteFloat(val) || val < 0 {
				RespError(c, http.StatusBadRequest, fmt.Sprintf("invalid numeric value for %s", k))
				return
			}
			if val == float64(int64(val)) && (k == "smtp_port" || k == "default_concurrency") {
				updates[k] = strconv.FormatInt(int64(val), 10)
			} else {
				updates[k] = strconv.FormatFloat(val, 'f', -1, 64)
			}
		default:
			b, err := json.Marshal(val)
			if err == nil {
				updates[k] = string(b)
			}
		}
	}
	cfg, err := st.UpdateSystemSettings(updates)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "settings.update", "system", fmt.Sprintf("keys=%d", len(updates)))
	RespSuccess(c, toAdminSettingsView(cfg))
}

func V1AdminTestSMTP(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req struct {
		To            string `json:"to"`
		SMTPHost      string `json:"smtp_host"`
		SMTPPort      int    `json:"smtp_port"`
		SMTPUsername  string `json:"smtp_username"`
		SMTPPassword  string `json:"smtp_password"`
		SMTPFromEmail string `json:"smtp_from_email"`
		SMTPFromName  string `json:"smtp_from_name"`
		SMTPUseTLS    *bool  `json:"smtp_use_tls"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	to := strings.TrimSpace(req.To)
	if to == "" {
		if u := middleware.StoreUserFromContext(c); u != nil {
			to = u.Email
		}
	}
	to, err := auth.ValidateEmail(to)
	if err != nil {
		RespError(c, http.StatusBadRequest, "valid recipient email is required")
		return
	}
	saved := st.GetSystemSettings()
	cfg := saved
	hostChanged := strings.TrimSpace(req.SMTPHost) != "" && !strings.EqualFold(strings.TrimSpace(req.SMTPHost), strings.TrimSpace(saved.SMTPHost))
	portChanged := req.SMTPPort > 0 && req.SMTPPort != saved.SMTPPort
	userChanged := strings.TrimSpace(req.SMTPUsername) != "" && strings.TrimSpace(req.SMTPUsername) != strings.TrimSpace(saved.SMTPUsername)
	tlsDowngraded := req.SMTPUseTLS != nil && saved.SMTPUseTLS && !*req.SMTPUseTLS
	if strings.TrimSpace(req.SMTPPassword) == "" && strings.TrimSpace(saved.SMTPPassword) != "" && (hostChanged || portChanged || userChanged || tlsDowngraded) {
		RespError(c, http.StatusBadRequest, "smtp_password is required when changing SMTP host, port, username, or disabling TLS")
		return
	}
	if strings.TrimSpace(req.SMTPHost) != "" {
		cfg.SMTPHost = strings.TrimSpace(req.SMTPHost)
	}
	if req.SMTPPort > 0 {
		cfg.SMTPPort = req.SMTPPort
	}
	if strings.TrimSpace(req.SMTPUsername) != "" {
		cfg.SMTPUsername = strings.TrimSpace(req.SMTPUsername)
	}
	if strings.TrimSpace(req.SMTPPassword) != "" {
		cfg.SMTPPassword = req.SMTPPassword
	}
	if strings.TrimSpace(req.SMTPFromEmail) != "" {
		cfg.SMTPFromEmail = strings.TrimSpace(req.SMTPFromEmail)
	}
	if strings.TrimSpace(req.SMTPFromName) != "" {
		cfg.SMTPFromName = strings.TrimSpace(req.SMTPFromName)
	}
	if req.SMTPUseTLS != nil {
		cfg.SMTPUseTLS = *req.SMTPUseTLS
	}
	if err := auth.SendSMTPMail(cfg, to, "["+cfg.SiteName+"] SMTP 测试邮件", "这是一封来自 "+cfg.SiteName+" 的 SMTP 连通性测试邮件。"); err != nil {
		RespError(c, http.StatusBadRequest, "SMTP test failed: "+err.Error())
		return
	}
	recordAdminAudit(c, "settings.test_smtp", to, "ok")
	RespSuccess(c, gin.H{"sent": true, "to": to})
}

func V1AdminGetPlatforms(c *gin.Context) {
	all := platform.Descriptors()
	enabled := make([]platform.Descriptor, 0, len(all))
	for _, d := range all {
		if d.Enabled {
			enabled = append(enabled, d)
		}
	}
	RespSuccess(c, enabled)
}
