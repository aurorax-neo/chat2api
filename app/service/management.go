package service

import (
	"chat2api/app/conf"
	"chat2api/app/middleware"
	"chat2api/app/oauth"
	"chat2api/app/platform"
	"chat2api/app/store"
	"chat2api/pkg/logx"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func mgmtError(c *gin.Context, status int, msg string) {
	c.AbortWithStatusJSON(status, gin.H{"error": msg})
}

// checkModelAllowed 按 API Key 所属分组校验模型白名单。
func checkModelAllowed(c *gin.Context, model string) bool {
	model = strings.TrimSpace(model)
	if model == "" {
		model = "auto"
	}
	key := store.APIKeyFromContext(c.Request.Context())
	if key == nil {
		return true
	}
	st := store.Get()
	if st == nil {
		return true
	}
	group := st.GetGroup(key.GroupID)
	if group == nil {
		return true
	}
	if !group.AllowsModel(model) {
		mgmtError(c, http.StatusForbidden, "model not allowed by API key group: "+model)
		return false
	}
	return true
}

func mgmtStore(c *gin.Context) *store.Store {
	st := store.Get()
	if st == nil {
		mgmtError(c, http.StatusServiceUnavailable, "management store is not initialized")
		return nil
	}
	return st
}

func pathID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || id <= 0 {
		mgmtError(c, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	return id, true
}

func maskSecret(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if len(v) <= 12 {
		return "***"
	}
	return v[:6] + "..." + v[len(v)-4:]
}

// ─── 认证（用户登录 / 个人信息 / 自助 API Key） ──────────────────────────────

func AuthLogin(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	st := mgmtStore(c)
	if st == nil {
		return
	}
	user, err := st.Authenticate(req.Username, req.Password)
	if err != nil {
		mgmtError(c, http.StatusUnauthorized, err.Error())
		return
	}
	sess, err := st.CreateSession(user.ID, 7*24*time.Hour)
	if err != nil {
		mgmtError(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"token": sess.Token, "expires_at": sess.ExpiresAt, "user": userView(user)})
}

func AuthLogout(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	auth := strings.TrimSpace(c.Request.Header.Get("Authorization"))
	token := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	if token != "" {
		st.DeleteSession(token)
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func AuthMe(c *gin.Context) {
	user := middleware.StoreUserFromContext(c)
	if user == nil {
		mgmtError(c, http.StatusUnauthorized, "not logged in")
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": userView(user)})
}

func userView(u *store.User) gin.H {
	if u == nil {
		return nil
	}
	return gin.H{
		"id": u.ID, "username": u.Username, "email": u.Email, "role": u.Role,
		"status": u.Status, "notes": u.Notes,
		"balance_tokens": u.BalanceTokens, "used_tokens": u.UsedTokens,
		"created_at": u.CreatedAt, "updated_at": u.UpdatedAt,
	}
}

// UserListOwnKeys 用户自助查看自己的 API Key。
func UserListOwnKeys(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	user := middleware.StoreUserFromContext(c)
	if user == nil {
		mgmtError(c, http.StatusUnauthorized, "not logged in")
		return
	}
	keys := st.ListAPIKeysByUser(user.ID)
	out := make([]gin.H, 0, len(keys))
	for _, k := range keys {
		out = append(out, apiKeyView(k, st))
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func UserCreateOwnKey(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	user := middleware.StoreUserFromContext(c)
	if user == nil {
		mgmtError(c, http.StatusUnauthorized, "not logged in")
		return
	}
	var in store.APIKeyInput
	if err := c.ShouldBindJSON(&in); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	in.UserID = user.ID
	if in.GroupID == 0 {
		groups := st.ListGroups()
		if len(groups) > 0 {
			in.GroupID = groups[0].ID
		}
	}
	key, err := st.CreateAPIKey(in)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, apiKeyView(key, st))
}

func UserDeleteOwnKey(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	user := middleware.StoreUserFromContext(c)
	if user == nil {
		mgmtError(c, http.StatusUnauthorized, "not logged in")
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	key := st.GetAPIKey(id)
	if key == nil || key.UserID != user.ID {
		mgmtError(c, http.StatusNotFound, "api key not found")
		return
	}
	if err := st.DeleteAPIKey(id); err != nil {
		mgmtError(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// ─── 统计 / 平台 ─────────────────────────────────────────────────────────────

func AdminStats(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	c.JSON(http.StatusOK, st.Stats())
}

func AdminPlatforms(c *gin.Context) {
	descs := platform.Descriptors()
	c.JSON(http.StatusOK, gin.H{"data": descs, "registered": platform.RegisteredAdapters()})
}

// ─── 用户管理 ───────────────────────────────────────────────────────────────

func AdminListUsers(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	users := st.ListUsers()
	out := make([]gin.H, 0, len(users))
	for _, u := range users {
		out = append(out, userView(u))
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func AdminCreateUser(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	var req struct {
		Username string `json:"username"`
		Email    string `json:"email"`
		Password string `json:"password"`
		Role     string `json:"role"`
		Status   string `json:"status"`
		Notes    string `json:"notes"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	u, err := st.CreateUser(req.Username, req.Email, req.Password, req.Role, req.Status, req.Notes)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "user.create", u.Username, "role="+u.Role)
	c.JSON(http.StatusOK, userView(u))
}

func AdminUpdateUser(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	var upd store.UserUpdate
	if err := c.ShouldBindJSON(&upd); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	u, err := st.UpdateUser(id, upd)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, userView(u))
}

func AdminDeleteUser(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := st.DeleteUser(id); err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "user.delete", fmt.Sprintf("id=%d", id), "")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// ─── 账号分组 ───────────────────────────────────────────────────────────────

func groupView(g *store.Group, st *store.Store) gin.H {
	accounts, keys := 0, 0
	if st != nil {
		for _, a := range st.ListAccounts() {
			if a.GroupID == g.ID {
				accounts++
			}
		}
		for _, k := range st.ListAPIKeys() {
			if k.GroupID == g.ID {
				keys++
			}
		}
	}
	return gin.H{
		"id": g.ID, "name": g.Name, "platform": g.Platform, "description": g.Description,
		"status": g.Status, "model_allowlist": g.ModelAllowlist, "rpm": g.RPM,
		"account_count": accounts, "key_count": keys,
		"created_at": g.CreatedAt, "updated_at": g.UpdatedAt,
	}
}

func AdminListGroups(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	out := make([]gin.H, 0)
	for _, g := range st.ListGroups() {
		out = append(out, groupView(g, st))
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func AdminCreateGroup(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	var req struct {
		Name           string   `json:"name"`
		Platform       string   `json:"platform"`
		Description    string   `json:"description"`
		Status         string   `json:"status"`
		ModelAllowlist []string `json:"model_allowlist"`
		RPM            int      `json:"rpm"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	kind := platform.NormalizeKind(req.Platform)
	if !platform.IsKnown(kind) {
		mgmtError(c, http.StatusBadRequest, "unknown platform: "+string(kind))
		return
	}
	g, err := st.CreateGroup(req.Name, string(kind), req.Description, req.Status, req.ModelAllowlist, req.RPM)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "group.create", g.Name, fmt.Sprintf("platform=%s rpm=%d allowlist=%v", g.Platform, g.RPM, g.ModelAllowlist))
	c.JSON(http.StatusOK, groupView(g, st))
}

func AdminUpdateGroup(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	var upd store.GroupUpdate
	if err := c.ShouldBindJSON(&upd); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if upd.Platform != nil {
		if !platform.IsKnown(platform.NormalizeKind(*upd.Platform)) {
			mgmtError(c, http.StatusBadRequest, "unknown platform: "+*upd.Platform)
			return
		}
	}
	g, err := st.UpdateGroup(id, upd)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, groupView(g, st))
}

func AdminDeleteGroup(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := st.DeleteGroup(id); err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// ─── 代理管理 ───────────────────────────────────────────────────────────────

func proxyView(p *store.Proxy, st *store.Store) gin.H {
	bound := 0
	if st != nil {
		for _, a := range st.ListAccounts() {
			if a.ProxyID == p.ID {
				bound++
			}
		}
	}
	return gin.H{
		"id": p.ID, "name": p.Name, "url": p.URL, "status": p.Status,
		"last_check_at": p.LastCheckAt, "last_ok": p.LastOK, "latency_ms": p.LatencyMS,
		"last_error": p.LastError, "bound_accounts": bound,
		"created_at": p.CreatedAt, "updated_at": p.UpdatedAt,
	}
}

func AdminListProxies(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	out := make([]gin.H, 0)
	for _, p := range st.ListProxies() {
		out = append(out, proxyView(p, st))
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func AdminCreateProxy(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	var req struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	p, err := st.CreateProxy(req.Name, req.URL)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "proxy.create", p.Name, p.URL)
	c.JSON(http.StatusOK, proxyView(p, st))
}

func AdminUpdateProxy(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	var upd store.ProxyUpdate
	if err := c.ShouldBindJSON(&upd); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	p, err := st.UpdateProxy(id, upd)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, proxyView(p, st))
}

func AdminDeleteProxy(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := st.DeleteProxy(id); err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func AdminTestProxy(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	p := st.GetProxy(id)
	if p == nil {
		mgmtError(c, http.StatusNotFound, "proxy not found")
		return
	}
	okRes, latency, errMsg := store.CheckProxy(p.URL)
	updated := st.RecordProxyTest(id, okRes, latency, errMsg)
	c.JSON(http.StatusOK, proxyView(updated, st))
}

// ─── 上游账号管理 ───────────────────────────────────────────────────────────

func accountView(a *store.Account, st *store.Store) gin.H {
	groupName := ""
	if g := st.GetGroup(a.GroupID); g != nil {
		groupName = g.Name
	}
	proxyURL := ""
	if a.ProxyID != 0 {
		proxyURL = st.ProxyURL(a.ProxyID)
	}
	return gin.H{
		"id": a.ID, "name": a.Name, "platform": a.Platform, "group_id": a.GroupID, "group_name": groupName,
		"access_token": maskSecret(a.AccessToken), "has_access_token": a.AccessToken != "",
		"refresh_token": maskSecret(a.RefreshToken), "has_refresh_token": a.RefreshToken != "",
		"id_token": maskSecret(a.IDToken), "has_id_token": a.IDToken != "",
		"account_id": a.AccountID, "team_user_id": a.TeamUserID, "puid": a.PUID,
		"email": a.Email, "type": a.Type, "base_url": a.BaseURL, "extra": a.Extra, "proxy_id": a.ProxyID, "proxy_url": proxyURL,
		"priority": a.Priority, "status": a.Status, "expires_at": a.ExpiresAt,
		"rate_limited_until": a.RateLimitedUntil, "last_used_at": a.LastUsedAt,
		"created_at": a.CreatedAt, "updated_at": a.UpdatedAt,
	}
}

func AdminListAccounts(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	out := make([]gin.H, 0)
	for _, a := range st.ListAccounts() {
		out = append(out, accountView(a, st))
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func AdminCreateAccount(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	var in store.AccountInput
	if err := c.ShouldBindJSON(&in); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	a, err := st.CreateAccount(in)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "account.create", a.Name, fmt.Sprintf("group=%d proxy=%d", a.GroupID, a.ProxyID))
	c.JSON(http.StatusOK, accountView(a, st))
}

func AdminUpdateAccount(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	var upd store.AccountUpdate
	if err := c.ShouldBindJSON(&upd); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	a, err := st.UpdateAccount(id, upd)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, accountView(a, st))
}

func AdminDeleteAccount(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := st.DeleteAccount(id); err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// AdminRefreshAccount 手动触发一次 refresh_token 换新 access_token（并写回存储）。
func AdminRefreshAccount(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	a := st.GetAccount(id)
	if a == nil {
		mgmtError(c, http.StatusNotFound, "account not found")
		return
	}
	if strings.TrimSpace(a.RefreshToken) == "" {
		mgmtError(c, http.StatusBadRequest, "account has no refresh_token")
		return
	}
	proxy := st.ProxyURL(a.ProxyID)
	if proxy == "" {
		proxy = strings.TrimSpace(conf.GetApp().Proxy)
	}
	result, err := oauth.RefreshAccessToken(a.RefreshToken, proxy)
	if err != nil {
		mgmtError(c, http.StatusBadGateway, err.Error())
		return
	}
	expiresAt := conf.ParseJWTExpiry(result.AccessToken)
	if expiresAt <= 0 && result.ExpiresIn > 0 {
		expiresAt = time.Now().Unix() + result.ExpiresIn
	}
	if err := st.UpdateAccountTokens(id, result.AccessToken, result.RefreshToken, result.IDToken, expiresAt); err != nil {
		mgmtError(c, http.StatusInternalServerError, err.Error())
		return
	}
	if updated := st.GetAccount(id); updated != nil {
		c.JSON(http.StatusOK, accountView(updated, st))
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// ─── API Key 管理 ───────────────────────────────────────────────────────────

func apiKeyView(k *store.APIKey, st *store.Store) gin.H {
	userName := ""
	if u := st.GetUser(k.UserID); u != nil {
		userName = u.Username
	}
	groupName := ""
	if g := st.GetGroup(k.GroupID); g != nil {
		groupName = g.Name
	}
	return gin.H{
		"id": k.ID, "name": k.Name, "key": k.Key, "user_id": k.UserID, "username": userName,
		"group_id": k.GroupID, "group_name": groupName, "status": k.Status,
		"expires_at": k.ExpiresAt, "quota_tokens": k.QuotaTokens, "used_tokens": k.UsedTokens,
		"last_used_at": k.LastUsedAt, "created_at": k.CreatedAt, "updated_at": k.UpdatedAt,
	}
}

func AdminListKeys(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	out := make([]gin.H, 0)
	for _, k := range st.ListAPIKeys() {
		out = append(out, apiKeyView(k, st))
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func AdminCreateKey(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	var in store.APIKeyInput
	if err := c.ShouldBindJSON(&in); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if in.UserID == 0 {
		// 默认挂到第一个管理员
		for _, u := range st.ListUsers() {
			if u.Role == store.RoleAdmin {
				in.UserID = u.ID
				break
			}
		}
	}
	key, err := st.CreateAPIKey(in)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	logx.WithContext(c.Request.Context()).Infof("api key created: id=%d name=%s group=%d", key.ID, key.Name, key.GroupID)
	audit(c, "key.create", key.Name, fmt.Sprintf("group=%d user=%d", key.GroupID, key.UserID))
	c.JSON(http.StatusOK, apiKeyView(key, st))
}

func AdminUpdateKey(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	var upd store.APIKeyUpdate
	if err := c.ShouldBindJSON(&upd); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	k, err := st.UpdateAPIKey(id, upd)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, apiKeyView(k, st))
}

func AdminDeleteKey(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := st.DeleteAPIKey(id); err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func AdminResetKey(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	id, ok := pathID(c)
	if !ok {
		return
	}
	k, err := st.ResetAPIKeyValue(id)
	if err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "key.reset", k.Name, fmt.Sprintf("id=%d", k.ID))
	c.JSON(http.StatusOK, apiKeyView(k, st))
}

// audit 记录管理操作审计日志。
func audit(c *gin.Context, action, target, detail string) {
	st := store.Get()
	if st == nil {
		return
	}
	c.Set("audit_manual", true)
	actor := "admin-key"
	if u := middleware.StoreUserFromContext(c); u != nil {
		actor = u.Username
	}
	st.AppendAudit(actor, action, target, detail)
}

// AdminListAudits 返回管理操作审计日志。
func AdminListAudits(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": st.ListAudits(200)})
}

// AuthChangePassword 用户自助改密码。
func AuthChangePassword(c *gin.Context) {
	st := mgmtStore(c)
	if st == nil {
		return
	}
	user := middleware.StoreUserFromContext(c)
	if user == nil {
		mgmtError(c, http.StatusUnauthorized, "not logged in")
		return
	}
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		mgmtError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := st.ChangeOwnPassword(user.ID, req.OldPassword, req.NewPassword); err != nil {
		mgmtError(c, http.StatusBadRequest, err.Error())
		return
	}
	audit(c, "user.change_password", user.Username, "")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
