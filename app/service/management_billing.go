package service

import (
	"chat2api/app/middleware"
	"chat2api/app/store"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// ─── 管理端：套餐 / 订单 / 订阅 / 兑换码 / 监控 / 审核规则 / 用量 ─────────────

func AdminListPlans(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": st.ListPlans()})
}

func AdminCreatePlan(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	var in store.PlanInput
	if err := c.ShouldBindJSON(&in); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	p, err := st.CreatePlan(in)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "plan.create", p.Name, fmt.Sprintf("price=%d quota=%d days=%d", p.PriceCents, p.TokenQuota, p.DurationDays))
	c.JSON(http.StatusOK, p)
}

func AdminUpdatePlan(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	var in store.PlanInput
	if err := c.ShouldBindJSON(&in); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	// 字段缺省视为不修改：负值保护
	if in.PriceCents == 0 {
		in.PriceCents = -1
	}
	if in.TokenQuota == 0 {
		in.TokenQuota = -1
	}
	p, err := st.UpdatePlan(id, in)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "plan.update", p.Name, fmt.Sprintf("id=%d", p.ID))
	c.JSON(http.StatusOK, p)
}

func AdminDeletePlan(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := st.DeletePlan(id); err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "plan.delete", fmt.Sprintf("id=%d", id), "")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func AdminListOrders(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	var userID int64
	if v := strings.TrimSpace(c.Query("user_id")); v != "" {
		userID, _ = strconv.ParseInt(v, 10, 64)
	}
	c.JSON(http.StatusOK, gin.H{"data": st.ListOrders(userID)})
}

func AdminPayOrder(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	order, sub, err := st.PayOrder(id)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "order.pay", order.OrderNo, fmt.Sprintf("user=%d plan=%d", order.UserID, order.PlanID))
	c.JSON(http.StatusOK, gin.H{"order": order, "subscription": sub})
}

func AdminUpdateOrder(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req struct {
		Status string `json:"status"`
		Remark string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	order, err := st.UpdateOrderStatus(id, req.Status, req.Remark)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "order.update", order.OrderNo, "status="+order.Status)
	c.JSON(http.StatusOK, order)
}

func AdminListSubscriptions(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	var userID int64
	if v := strings.TrimSpace(c.Query("user_id")); v != "" {
		userID, _ = strconv.ParseInt(v, 10, 64)
	}
	c.JSON(http.StatusOK, gin.H{"data": st.ListSubscriptions(userID)})
}

func AdminListRedeemCodes(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": st.ListRedeemCodes()})
}

func AdminCreateRedeemCodes(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	var in store.RedeemCodeInput
	if err := c.ShouldBindJSON(&in); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	codes, err := st.CreateRedeemCodes(in)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "redeem.create", in.Batch, fmt.Sprintf("count=%d plan=%d tokens=%d days=%d", len(codes), in.PlanID, in.Tokens, in.Days))
	c.JSON(http.StatusOK, gin.H{"data": codes})
}

func AdminUpdateRedeemCode(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	code, err := st.UpdateRedeemCodeStatus(id, req.Status)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "redeem.update", code.Code, "status="+code.Status)
	c.JSON(http.StatusOK, code)
}

func AdminDeleteRedeemCode(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := st.DeleteRedeemCode(id); err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func AdminListMonitors(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": st.ListMonitors()})
}

func AdminCreateMonitor(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	var in store.MonitorInput
	if err := c.ShouldBindJSON(&in); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	m, err := st.CreateMonitor(in)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "monitor.create", m.Name, fmt.Sprintf("platform=%s group=%d", m.Platform, m.GroupID))
	c.JSON(http.StatusOK, m)
}

func AdminUpdateMonitor(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	var in store.MonitorInput
	if err := c.ShouldBindJSON(&in); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	m, err := st.UpdateMonitor(id, in)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, m)
}

func AdminDeleteMonitor(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := st.DeleteMonitor(id); err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func AdminCheckMonitor(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	m := st.GetMonitor(id)
	if m == nil {
		mgmtError(c, http.StatusNotFound, "monitor not found")
		return
	}
	updated := runMonitorCheck(c.Request.Context(), st, m)
	c.JSON(http.StatusOK, updated)
}

func AdminListModerationRules(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": st.ListModerationRules()})
}

func AdminCreateModerationRule(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	var in store.ModerationRuleInput
	if err := c.ShouldBindJSON(&in); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	r, err := st.CreateModerationRule(in)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "moderation.create", r.Name, fmt.Sprintf("action=%s scope=%s", r.Action, r.Scope))
	c.JSON(http.StatusOK, r)
}

func AdminUpdateModerationRule(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	var in store.ModerationRuleInput
	if err := c.ShouldBindJSON(&in); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	r, err := st.UpdateModerationRule(id, in)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "moderation.update", r.Name, fmt.Sprintf("enabled=%v", r.Enabled))
	c.JSON(http.StatusOK, r)
}

func AdminDeleteModerationRule(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := st.DeleteModerationRule(id); err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func AdminListUsage(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	var userID int64
	if v := strings.TrimSpace(c.Query("user_id")); v != "" {
		userID, _ = strconv.ParseInt(v, 10, 64)
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	c.JSON(http.StatusOK, gin.H{"data": st.ListUsageLogs(userID, limit)})
}

// ─── 用户自助：套餐 / 下单 / 模拟支付 / 兑换码 / 账单 / 用量 ────────────────

func currentStoreUser(c *gin.Context) *store.User {
	u := middleware.StoreUserFromContext(c)
	if u == nil {
		mgmtError(c, http.StatusUnauthorized, "not logged in")
		return nil
	}
	return u
}

func UserListPlans(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	out := make([]*store.Plan, 0)
	for _, p := range st.ListPlans() {
		if p.Status == store.StatusActive {
			out = append(out, p)
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func UserBilling(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	user := currentStoreUser(c)
	if user == nil {
		return
	}
	hasQuota, remaining, sub := st.QuotaState(user.ID)
	c.JSON(http.StatusOK, gin.H{
		"user_id": user.ID, "balance_tokens": user.BalanceTokens, "used_tokens": user.UsedTokens,
		"has_quota": hasQuota, "remaining_tokens": remaining, "active_subscription": sub,
		"subscriptions": st.ListSubscriptions(user.ID),
	})
}

func UserListOrders(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	user := currentStoreUser(c)
	if user == nil {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": st.ListOrders(user.ID)})
}

func UserCreateOrder(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	user := currentStoreUser(c)
	if user == nil {
		return
	}
	var req struct {
		PlanID int64  `json:"plan_id"`
		Remark string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	order, err := st.CreateOrder(user.ID, req.PlanID, "mock", req.Remark)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, order)
}

// UserPayOrder 模拟支付闭环（生产可替换为真实支付网关回调）。
func UserPayOrder(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	user := currentStoreUser(c)
	if user == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	order := st.GetOrder(id)
	if order == nil || order.UserID != user.ID {
		mgmtError(c, http.StatusNotFound, "order not found")
		return
	}
	paid, sub, err := st.PayOrder(id)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"order": paid, "subscription": sub})
}

func UserRedeemCode(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	user := currentStoreUser(c)
	if user == nil {
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	sub, code, err := st.RedeemCodeForUser(user.ID, req.Code)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "redeem.use", user.Username, fmt.Sprintf("code=%s tokens=%d", code.Code, sub.TokenQuota))
	c.JSON(http.StatusOK, gin.H{"subscription": sub, "code": code})
}

func UserUsage(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	user := currentStoreUser(c)
	if user == nil {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": st.ListUsageLogs(user.ID, 200)})
}
