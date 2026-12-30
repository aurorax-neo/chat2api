package service

import (
	"chat2api/app/chatgpt_backend"
	"chat2api/app/conf"
	"chat2api/app/oauth"
	"chat2api/app/platform"
	"chat2api/app/store"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func validateEnabledPlatform(raw string) (string, error) {
	kind := platform.NormalizeKind(raw)
	if !platform.IsEnabled(kind) {
		enabledList := make([]string, 0, 4)
		for _, d := range platform.Descriptors() {
			if d.Enabled {
				enabledList = append(enabledList, string(d.Kind))
			}
		}
		if len(enabledList) == 0 {
			enabledList = []string{string(platform.ChatGPT)}
		}
		return "", fmt.Errorf("platform %q is not enabled (enabled platforms: %s)", kind, strings.Join(enabledList, ", "))
	}
	return string(kind), nil
}

type adminAccountView struct {
	*store.Account
	HasAccessToken        bool     `json:"has_access_token"`
	HasRefreshToken       bool     `json:"has_refresh_token"`
	HasSessionToken       bool     `json:"has_session_token"`
	TokenPreview          string   `json:"token_preview,omitempty"`
	SecretExtraConfigured []string `json:"secret_extra_configured,omitempty"`
}

func secretExtraFieldSet(plat string) map[string]bool {
	desc, ok := platform.GetDescriptor(platform.NormalizeKind(plat))
	if !ok || len(desc.CredentialSchema) == 0 {
		return nil
	}
	out := make(map[string]bool)
	for _, f := range desc.CredentialSchema {
		target := strings.ToLower(strings.TrimSpace(f.Target))
		if (target == "" || target == "extra") && (f.Secret || f.Type == "password") {
			out[f.Key] = true
		}
	}
	return out
}

func validateAccountCredentialsBySchema(plat string, in store.AccountInput) error {
	if plat == store.PlatformChatGPT {
		return nil
	}
	desc, ok := platform.GetDescriptor(platform.NormalizeKind(plat))
	if !ok || len(desc.CredentialSchema) == 0 {
		return nil
	}
	for _, f := range desc.CredentialSchema {
		if !f.Required {
			continue
		}
		var val string
		switch strings.ToLower(strings.TrimSpace(f.Target)) {
		case "access_token":
			val = in.AccessToken
		case "refresh_token":
			val = in.RefreshToken
		case "session_token":
			val = in.SessionToken
		case "base_url":
			val = in.BaseURL
		case "email":
			val = in.Email
		case "account_id":
			val = in.AccountID
		case "team_user_id":
			val = in.TeamUserID
		default:
			if in.Extra != nil {
				val = in.Extra[f.Key]
			}
		}
		if strings.TrimSpace(val) == "" {
			label := strings.TrimSpace(f.Label)
			if label == "" {
				label = f.Key
			}
			return fmt.Errorf("credential field %q (%s) is required for platform %s", label, f.Key, plat)
		}
	}
	return nil
}

func mergeAccountSecretExtraOnUpdate(existing *store.Account, targetPlat string, incoming map[string]string) map[string]string {
	if incoming == nil {
		return nil
	}
	merged := make(map[string]string, len(incoming))
	for k, v := range incoming {
		merged[k] = v
	}
	secrets := secretExtraFieldSet(targetPlat)
	if len(secrets) == 0 || existing == nil || len(existing.Extra) == 0 {
		return merged
	}
	for k := range secrets {
		if strings.TrimSpace(merged[k]) == "" && strings.TrimSpace(existing.Extra[k]) != "" {
			merged[k] = existing.Extra[k]
		}
	}
	return merged
}

func toAdminAccountView(a *store.Account) *adminAccountView {
	if a == nil {
		return nil
	}
	preview := ""
	if tok := strings.TrimSpace(a.AccessToken); tok != "" {
		if len(tok) > 16 {
			preview = tok[:4] + "****" + tok[len(tok)-4:]
		} else {
			preview = "****"
		}
	}
	accView := a
	var secretConfigured []string
	if secrets := secretExtraFieldSet(a.Platform); len(secrets) > 0 && len(a.Extra) > 0 {
		cp := *a
		masked := make(map[string]string, len(a.Extra))
		for k, v := range a.Extra {
			if secrets[k] {
				if strings.TrimSpace(v) != "" {
					secretConfigured = append(secretConfigured, k)
				}
				masked[k] = ""
			} else {
				masked[k] = v
			}
		}
		sort.Strings(secretConfigured)
		cp.Extra = masked
		accView = &cp
	}
	return &adminAccountView{
		Account:               accView,
		HasAccessToken:        strings.TrimSpace(a.AccessToken) != "",
		HasRefreshToken:       strings.TrimSpace(a.RefreshToken) != "",
		HasSessionToken:       strings.TrimSpace(a.SessionToken) != "",
		TokenPreview:          preview,
		SecretExtraConfigured: secretConfigured,
	}
}

func toAdminAccountViews(items []*store.Account) []*adminAccountView {
	out := make([]*adminAccountView, 0, len(items))
	for _, a := range items {
		out = append(out, toAdminAccountView(a))
	}
	return out
}

// ─── Admin Users ─────────────────────────────────────────────────────────────

func V1AdminListUsers(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	RespPaginated(c, st.ListUsersPage(parsePageParams(c)))
}

func V1AdminGetUser(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	u := st.GetUser(id)
	if u == nil {
		RespError(c, http.StatusNotFound, "user not found")
		return
	}
	RespSuccess(c, u)
}

func V1AdminCreateUser(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req store.UserInput
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	u, err := st.CreateUser(req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "user.create", u.Email, fmt.Sprintf("id=%d role=%s", u.ID, u.Role))
	RespSuccess(c, u)
}

func V1AdminUpdateUser(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	var req store.UserUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	u, err := st.UpdateUser(id, req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "user.update", u.Email, fmt.Sprintf("id=%d status=%s role=%s", u.ID, u.Status, u.Role))
	RespSuccess(c, u)
}

func V1AdminDeleteUser(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	if err := st.DeleteUser(id); err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "user.delete", strconv.FormatInt(id, 10), "")
	RespSuccess(c, gin.H{"deleted": true})
}

func V1AdminAdjustUserBalance(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	var req struct {
		Amount float64 `json:"amount"`
		Mode   string  `json:"mode"` // add | subtract | set
		Notes  string  `json:"notes"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "add"
	}
	u, err := st.AdjustUserBalance(id, req.Amount, mode)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "user.balance", u.Email, fmt.Sprintf("mode=%s amount=%.4f balance=%.4f %s", mode, req.Amount, u.Balance, strings.TrimSpace(req.Notes)))
	RespSuccess(c, u)
}

func V1AdminGetUserAPIKeys(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	p := parsePageParams(c)
	p.UserID = id
	RespPaginated(c, st.ListAPIKeysPage(p))
}

func V1AdminGetUserUsage(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	p := parsePageParams(c)
	f := store.UsageFilter{
		Page:     p.Page,
		PageSize: p.PageSize,
		UserID:   id,
		GroupID:  p.GroupID,
		Model:    strings.TrimSpace(c.Query("model")),
	}
	RespPaginated(c, st.ListUsageLogsPage(f))
}

func V1AdminGetUserSubscriptions(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	RespSuccess(c, st.ListUserSubscriptions(id))
}

func V1AdminBatchDisableUsers(c *gin.Context) {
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
	affected, err := st.BatchDisableUsers(req.IDs)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "user.batch_disable", fmt.Sprintf("%d users", affected), "")
	RespSuccess(c, gin.H{"affected": affected})
}

// ─── Admin Groups ────────────────────────────────────────────────────────────

func V1AdminListGroups(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	RespPaginated(c, st.ListGroupsPage(parsePageParams(c)))
}

func V1AdminListAllGroups(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	RespSuccess(c, st.ListAllGroups())
}

func V1AdminGetGroup(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	g := st.GetGroup(id)
	if g == nil {
		RespError(c, http.StatusNotFound, "group not found")
		return
	}
	RespSuccess(c, g)
}

func V1AdminCreateGroup(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req store.GroupInput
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
	g, err := st.CreateGroup(req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "group.create", g.Name, fmt.Sprintf("id=%d platform=%s type=%s", g.ID, g.Platform, g.SubscriptionType))
	RespSuccess(c, g)
}

func V1AdminUpdateGroup(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	var req store.GroupUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Platform != nil {
		plat, err := validateEnabledPlatform(*req.Platform)
		if err != nil {
			RespError(c, http.StatusBadRequest, err.Error())
			return
		}
		req.Platform = &plat
	}
	g, err := st.UpdateGroup(id, req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "group.update", g.Name, fmt.Sprintf("id=%d status=%s", g.ID, g.Status))
	RespSuccess(c, g)
}

func V1AdminDeleteGroup(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	if err := st.DeleteGroup(id); err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "group.delete", strconv.FormatInt(id, 10), "")
	RespSuccess(c, gin.H{"deleted": true})
}

func V1AdminGroupStats(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	g := st.GetGroup(id)
	if g == nil {
		RespError(c, http.StatusNotFound, "group not found")
		return
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	var stat store.GroupStat
	stat.GroupID = g.ID
	stat.GroupName = g.Name
	for _, gs := range st.DashboardGroups(days) {
		if gs.GroupID == g.ID {
			stat = gs
			break
		}
	}
	RespSuccess(c, gin.H{
		"group":                g,
		"account_count":        g.AccountCount,
		"active_account_count": g.ActiveAccounts,
		"key_count":            g.KeyCount,
		"requests":             stat.Requests,
		"tokens":               stat.Tokens,
		"cost_usd":             stat.CostUSD,
	})
}

func V1AdminGroupAPIKeys(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	p := parsePageParams(c)
	p.GroupID = id
	RespPaginated(c, st.ListAPIKeysPage(p))
}

func V1AdminUpdateGroupSortOrder(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req struct {
		Orders []struct {
			ID        int64 `json:"id"`
			SortOrder int   `json:"sort_order"`
		} `json:"orders"`
		Items []struct {
			ID        int64 `json:"id"`
			SortOrder int   `json:"sort_order"`
		} `json:"items"`
		OrderMap map[int64]int `json:"order_map"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	orders := make(map[int64]int)
	for k, v := range req.OrderMap {
		orders[k] = v
	}
	for _, it := range req.Orders {
		if it.ID > 0 {
			orders[it.ID] = it.SortOrder
		}
	}
	for _, it := range req.Items {
		if it.ID > 0 {
			orders[it.ID] = it.SortOrder
		}
	}
	if err := st.UpdateGroupSortOrders(orders); err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "group.sort_order", fmt.Sprintf("%d groups", len(orders)), "")
	RespSuccess(c, gin.H{"updated": len(orders)})
}

// ─── Admin Accounts ──────────────────────────────────────────────────────────

func V1AdminListAccounts(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	res := st.ListAccountsPage(parsePageParams(c))
	RespPaginated(c, store.PageResult[*adminAccountView]{
		Items:    toAdminAccountViews(res.Items),
		Total:    res.Total,
		Page:     res.Page,
		PageSize: res.PageSize,
		Pages:    res.Pages,
	})
}

func V1AdminGetAccount(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	a := st.GetAccount(id)
	if a == nil {
		RespError(c, http.StatusNotFound, "account not found")
		return
	}
	RespSuccess(c, toAdminAccountView(a))
}

func V1AdminCreateAccount(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req store.AccountInput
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
	if err := validateAccountCredentialsBySchema(plat, req); err != nil {
		RespError(c, http.StatusBadRequest, err.Error())
		return
	}
	a, err := st.CreateAccount(req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	InvalidatePluginModelsCache(a.Platform)
	recordAdminAudit(c, "account.create", a.Name, fmt.Sprintf("id=%d platform=%s proxy_id=%d groups=%v", a.ID, a.Platform, a.ProxyID, a.GroupIDs))
	RespSuccess(c, toAdminAccountView(a))
}

func V1AdminUpdateAccount(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	existing := st.GetAccount(id)
	if existing == nil {
		RespError(c, http.StatusNotFound, "account not found")
		return
	}
	var req store.AccountUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	targetPlat := existing.Platform
	if req.Platform != nil {
		plat, err := validateEnabledPlatform(*req.Platform)
		if err != nil {
			RespError(c, http.StatusBadRequest, err.Error())
			return
		}
		req.Platform = &plat
		targetPlat = plat
	}
	if req.Extra != nil {
		req.Extra = mergeAccountSecretExtraOnUpdate(existing, targetPlat, req.Extra)
	}
	a, err := st.UpdateAccount(id, req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	InvalidatePluginModelsCache(a.Platform)
	recordAdminAudit(c, "account.update", a.Name, fmt.Sprintf("id=%d status=%s proxy_id=%d groups=%v", a.ID, a.Status, a.ProxyID, a.GroupIDs))
	RespSuccess(c, toAdminAccountView(a))
}

func V1AdminDeleteAccount(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	if err := st.DeleteAccount(id); err != nil {
		RespStoreError(c, err)
		return
	}
	InvalidatePluginModelsCache("")
	InvalidateUpstreamModelsCache()
	recordAdminAudit(c, "account.delete", strconv.FormatInt(id, 10), "")
	RespSuccess(c, gin.H{"deleted": true})
}

func V1AdminTestAccount(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	acc := st.GetAccount(id)
	if acc == nil {
		RespError(c, http.StatusNotFound, "account not found")
		return
	}
	if platform.NormalizeKind(acc.Platform) != platform.ChatGPT {
		testExternalPluginAccount(c, st, acc)
		return
	}
	appConf := conf.GetApp()
	baseURL := strings.TrimRight(strings.TrimSpace(acc.BaseURL), "/")
	if baseURL == "" {
		baseURL = strings.TrimRight(strings.TrimSpace(appConf.ChatGPTBaseUrl), "/")
	}
	if baseURL == "" {
		baseURL = "https://chatgpt.com"
	}
	proxyURL, proxyErr := st.ResolveAccountProxyURL(acc, appConf.Proxy)
	if proxyErr != nil {
		errMsg := proxyErr.Error()
		st.SetAccountError(id, errMsg)
		updated := st.GetAccount(id)
		recordAdminAudit(c, "account.test", acc.Name, fmt.Sprintf("ok=false refreshed=false latency_ms=0 err=%s", errMsg))
		RespSuccess(c, gin.H{
			"ok":         false,
			"refreshed":  false,
			"latency_ms": int64(0),
			"error":      errMsg,
			"account":    toAdminAccountView(updated),
		})
		return
	}
	probeOpts := chatgpt_backend.ProbeOptions{
		BaseURL:      baseURL,
		Proxy:        proxyURL,
		DeviceID:     acc.EffectiveDeviceID(),
		TeamUserID:   strings.TrimSpace(acc.TeamUserID),
		PUID:         strings.TrimSpace(acc.PUID),
		Locale:       strings.TrimSpace(acc.Extra["locale"]),
		SessionToken: strings.TrimSpace(acc.SessionToken),
	}
	start := time.Now()
	probeOK, probeErr := chatgpt_backend.ProbeAccountWithOptions(acc.AccessToken, probeOpts)
	refreshed := false
	var perr *chatgpt_backend.ProbeError
	if errors.As(probeErr, &perr) && perr.IsAuthError() {
		unlock := chatgpt_backend.LockAccountRefresh(id)
		defer unlock()
		if fresh := st.GetAccount(id); fresh != nil {
			acc = fresh
			if strings.TrimSpace(fresh.SessionToken) != "" {
				probeOpts.SessionToken = strings.TrimSpace(fresh.SessionToken)
			}
		}
		// 401 时优先尝试 refresh_token，若失败或未配置则回退尝试 session_token，续期后更新 probeOpts.SessionToken 再复测一次。
		oauthRefreshed := false
		if strings.TrimSpace(acc.RefreshToken) != "" {
			if res, rerr := oauth.RefreshAccessToken(acc.RefreshToken, proxyURL); rerr == nil {
				newAccess := strings.TrimPrefix(strings.TrimSpace(res.AccessToken), "Bearer ")
				if newAccess != "" && newAccess != acc.AccessToken {
					exp := conf.ParseJWTExpiry(newAccess)
					if exp <= 0 && res.ExpiresIn > 0 {
						exp = time.Now().Unix() + res.ExpiresIn
					}
					nextRT := strings.TrimSpace(res.RefreshToken)
					if nextRT == "" {
						nextRT = acc.RefreshToken
					}
					_ = st.UpdateAccountTokens(id, newAccess, nextRT, res.IDToken, exp)
					probeOK, probeErr = chatgpt_backend.ProbeAccountWithOptions(newAccess, probeOpts)
					refreshed = probeOK && probeErr == nil
					oauthRefreshed = true
				}
			}
		}
		if !oauthRefreshed && strings.TrimSpace(acc.SessionToken) != "" {
			if newAccess, nextSession, exp, rerr := refreshChatGPTAccountViaSession(acc, baseURL, proxyURL, true); rerr == nil {
				if newAccess != "" && newAccess != acc.AccessToken {
					_ = st.UpdateAccountSessionTokens(id, newAccess, nextSession, exp)
					if strings.TrimSpace(nextSession) != "" {
						probeOpts.SessionToken = strings.TrimSpace(nextSession)
					}
					probeOK, probeErr = chatgpt_backend.ProbeAccountWithOptions(newAccess, probeOpts)
					refreshed = probeOK && probeErr == nil
				}
			} else if rerr != nil {
				probeErr = fmt.Errorf("%v; %v", probeErr, rerr)
			}
		}
	}
	latency := time.Since(start).Milliseconds()
	errMsg := ""
	if probeErr != nil {
		errMsg = probeErr.Error()
		st.SetAccountError(id, errMsg)
	} else if !probeOK {
		errMsg = "account probe returned unhealthy"
		st.SetAccountError(id, errMsg)
	} else {
		_, _ = st.ClearAccountError(id)
	}
	updated := st.GetAccount(id)
	recordAdminAudit(c, "account.test", acc.Name, fmt.Sprintf("ok=%v refreshed=%v latency_ms=%d err=%s", probeOK && probeErr == nil, refreshed, latency, errMsg))
	RespSuccess(c, gin.H{
		"ok":         probeOK && probeErr == nil,
		"refreshed":  refreshed,
		"latency_ms": latency,
		"error":      errMsg,
		"account":    toAdminAccountView(updated),
	})
}

func V1AdminRefreshAccount(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	acc := st.GetAccount(id)
	if acc == nil {
		RespError(c, http.StatusNotFound, "account not found")
		return
	}
	if platform.NormalizeKind(acc.Platform) != platform.ChatGPT {
		refreshExternalPluginAccount(c, st, acc)
		return
	}
	unlock := chatgpt_backend.LockAccountRefresh(id)
	defer unlock()
	if fresh := st.GetAccount(id); fresh != nil {
		acc = fresh
	}
	proxyURL, proxyErr := st.ResolveAccountProxyURL(acc, conf.GetApp().Proxy)
	if proxyErr != nil {
		RespError(c, http.StatusBadRequest, proxyErr.Error())
		return
	}
	if strings.TrimSpace(acc.RefreshToken) == "" {
		if strings.TrimSpace(acc.SessionToken) == "" {
			RespError(c, http.StatusBadRequest, "account has neither refresh_token nor session_token configured")
			return
		}
		access, nextSession, exp, err := refreshChatGPTAccountViaSession(acc, acc.BaseURL, proxyURL, true)
		if err != nil {
			if chatgpt_backend.IsTerminalRefreshError(err) {
				st.SetAccountError(id, err.Error())
			}
			RespError(c, http.StatusBadGateway, "session refresh failed: "+err.Error())
			return
		}
		if err := st.UpdateAccountSessionTokens(id, access, nextSession, exp); err != nil {
			RespStoreError(c, err)
			return
		}
		recordAdminAudit(c, "account.refresh_session", acc.Name, fmt.Sprintf("expires_at=%d", exp))
		RespSuccess(c, toAdminAccountView(st.GetAccount(id)))
		return
	}
	res, err := oauth.RefreshAccessToken(acc.RefreshToken, proxyURL)
	if err != nil {
		if strings.TrimSpace(acc.SessionToken) != "" {
			if access, nextSession, exp, serr := refreshChatGPTAccountViaSession(acc, acc.BaseURL, proxyURL, true); serr == nil {
				if uerr := st.UpdateAccountSessionTokens(id, access, nextSession, exp); uerr != nil {
					RespStoreError(c, uerr)
					return
				}
				recordAdminAudit(c, "account.refresh_session_fallback", acc.Name, fmt.Sprintf("expires_at=%d", exp))
				RespSuccess(c, toAdminAccountView(st.GetAccount(id)))
				return
			}
		}
		if chatgpt_backend.IsTerminalRefreshError(err) {
			st.SetAccountError(id, err.Error())
		}
		RespError(c, http.StatusBadGateway, "refresh failed: "+err.Error())
		return
	}
	access := strings.TrimPrefix(strings.TrimSpace(res.AccessToken), "Bearer ")
	if access == "" {
		RespError(c, http.StatusBadGateway, "refresh response missing access_token")
		return
	}
	exp := conf.ParseJWTExpiry(access)
	if exp <= 0 {
		if res.ExpiresIn > 0 {
			exp = time.Now().Unix() + res.ExpiresIn
		} else {
			exp = time.Now().Add(24 * time.Hour).Unix()
		}
	}
	newRT := strings.TrimSpace(res.RefreshToken)
	if newRT == "" {
		newRT = acc.RefreshToken
	}
	if err := st.UpdateAccountTokens(id, access, newRT, res.IDToken, exp); err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "account.refresh", acc.Name, fmt.Sprintf("expires_at=%d", exp))
	RespSuccess(c, toAdminAccountView(st.GetAccount(id)))
}

func V1AdminClearAccountError(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	a, err := st.ClearAccountError(id)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "account.clear_error", a.Name, "")
	RespSuccess(c, toAdminAccountView(a))
}

func V1AdminClearAccountRateLimit(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	a, err := st.ClearAccountRateLimit(id)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "account.clear_rate_limit", a.Name, "")
	RespSuccess(c, toAdminAccountView(a))
}

func V1AdminSetAccountSchedulable(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	acc := st.GetAccount(id)
	if acc == nil {
		RespError(c, http.StatusNotFound, "account not found")
		return
	}
	var req struct {
		Schedulable *bool `json:"schedulable"`
	}
	_ = c.ShouldBindJSON(&req)
	next := !acc.Schedulable
	if req.Schedulable != nil {
		next = *req.Schedulable
	}
	a, err := st.SetAccountSchedulable(id, next)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "account.schedulable", a.Name, fmt.Sprintf("schedulable=%v", next))
	RespSuccess(c, toAdminAccountView(a))
}

func V1AdminBatchDeleteAccounts(c *gin.Context) {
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
	n, err := st.BatchDeleteAccounts(req.IDs)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	InvalidatePluginModelsCache("")
	InvalidateUpstreamModelsCache()
	recordAdminAudit(c, "account.batch_delete", fmt.Sprintf("%d accounts", n), "")
	RespSuccess(c, gin.H{"deleted": n})
}

func V1AdminBatchUpdateAccounts(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req struct {
		IDs         []int64  `json:"ids"`
		GroupIDs    *[]int64 `json:"group_ids"`
		ProxyID     *int64   `json:"proxy_id"`
		Priority    *int     `json:"priority"`
		Concurrency *int     `json:"concurrency"`
		Schedulable *bool    `json:"schedulable"`
		Status      *string  `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	n, err := st.BatchUpdateAccounts(req.IDs, store.AccountBatchUpdate{
		GroupIDs:    req.GroupIDs,
		ProxyID:     req.ProxyID,
		Priority:    req.Priority,
		Concurrency: req.Concurrency,
		Schedulable: req.Schedulable,
		Status:      req.Status,
	})
	if err != nil {
		RespStoreError(c, err)
		return
	}
	InvalidatePluginModelsCache("")
	InvalidateUpstreamModelsCache()
	recordAdminAudit(c, "account.batch_update", fmt.Sprintf("%d accounts", n), "")
	RespSuccess(c, gin.H{"updated": n})
}

// ─── Admin Proxies ───────────────────────────────────────────────────────────

func V1AdminListProxies(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	p := parsePageParams(c)
	if proto := strings.TrimSpace(c.Query("protocol")); proto != "" {
		p.Platform = proto
	}
	RespPaginated(c, st.ListProxiesPage(p))
}

func V1AdminListAllProxies(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	RespSuccess(c, st.ListAllProxies())
}

func V1AdminGetProxy(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	pr := st.GetProxy(id)
	if pr == nil {
		RespError(c, http.StatusNotFound, "proxy not found")
		return
	}
	RespSuccess(c, pr)
}

func V1AdminCreateProxy(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req store.ProxyInput
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	pr, err := st.CreateProxy(req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "proxy.create", pr.Name, fmt.Sprintf("id=%d %s://%s:%d", pr.ID, pr.Protocol, pr.Host, pr.Port))
	RespSuccess(c, pr)
}

func V1AdminBatchCreateProxies(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req struct {
		URLs []string `json:"urls"`
		Text string   `json:"text"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	urls := make([]string, 0, len(req.URLs))
	urls = append(urls, req.URLs...)
	if strings.TrimSpace(req.Text) != "" {
		for _, line := range strings.Split(req.Text, "\n") {
			if s := strings.TrimSpace(line); s != "" {
				urls = append(urls, s)
			}
		}
	}
	if len(urls) == 0 {
		RespError(c, http.StatusBadRequest, "at least one proxy url is required")
		return
	}
	created, errs := st.BatchCreateProxies(urls)
	recordAdminAudit(c, "proxy.batch_create", fmt.Sprintf("%d created", len(created)), fmt.Sprintf("%d errors", len(errs)))
	RespSuccess(c, gin.H{
		"created": created,
		"errors":  errs,
		"count":   len(created),
	})
}

func V1AdminUpdateProxy(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	var req store.ProxyUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	pr, err := st.UpdateProxy(id, req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "proxy.update", pr.Name, fmt.Sprintf("id=%d status=%s", pr.ID, pr.Status))
	RespSuccess(c, pr)
}

func V1AdminDeleteProxy(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	if err := st.DeleteProxy(id); err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "proxy.delete", strconv.FormatInt(id, 10), "")
	RespSuccess(c, gin.H{"deleted": true})
}

func V1AdminBatchDeleteProxies(c *gin.Context) {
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
	n, err := st.BatchDeleteProxies(req.IDs)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "proxy.batch_delete", fmt.Sprintf("%d proxies", n), "")
	RespSuccess(c, gin.H{"deleted": n})
}

func V1AdminTestProxy(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	pr := st.GetProxy(id)
	if pr == nil {
		RespError(c, http.StatusNotFound, "proxy not found")
		return
	}
	res := store.CheckProxy(pr.BuildURL())
	updated := st.RecordProxyTest(id, res)
	recordAdminAudit(c, "proxy.test", pr.Name, fmt.Sprintf("ok=%v latency_ms=%d ip=%s", res.OK, res.LatencyMS, res.ExitIP))
	RespSuccess(c, gin.H{
		"result": res,
		"proxy":  updated,
	})
}

func V1AdminGetProxyAccounts(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	if st.GetProxy(id) == nil {
		RespError(c, http.StatusNotFound, "proxy not found")
		return
	}
	RespSuccess(c, toAdminAccountViews(st.ListProxyAccounts(id)))
}

// ─── Admin API Keys ──────────────────────────────────────────────────────────

func V1AdminListAPIKeys(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	RespPaginated(c, st.ListAPIKeysPage(parsePageParams(c)))
}

func V1AdminCreateAPIKey(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req store.APIKeyInput
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.UserID > 0 && req.GroupID > 0 && !userCanUseGroup(st, req.UserID, req.GroupID) {
		RespError(c, http.StatusForbidden, "target user does not have permission to use this group")
		return
	}
	k, err := st.CreateAPIKey(req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "api_key.create", k.Name, fmt.Sprintf("id=%d user_id=%d group_id=%d", k.ID, k.UserID, k.GroupID))
	RespSuccess(c, k)
}

func V1AdminUpdateAPIKey(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	var req store.APIKeyUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.GroupID != nil {
		existing := st.GetAPIKey(id)
		if existing == nil {
			RespError(c, http.StatusNotFound, "api key not found")
			return
		}
		if *req.GroupID > 0 && !userCanUseGroup(st, existing.UserID, *req.GroupID) {
			RespError(c, http.StatusForbidden, "target user does not have permission to use this group")
			return
		}
	}
	k, err := st.UpdateAPIKey(id, req)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "api_key.update", k.Name, fmt.Sprintf("id=%d status=%s group_id=%d", k.ID, k.Status, k.GroupID))
	RespSuccess(c, k)
}

func V1AdminDeleteAPIKey(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	if err := st.DeleteAPIKey(id); err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "api_key.delete", strconv.FormatInt(id, 10), "")
	RespSuccess(c, gin.H{"deleted": true})
}

func V1AdminResetAPIKey(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	id, ok := parsePathID(c)
	if !ok {
		return
	}
	k, err := st.ResetAPIKeyValue(id)
	if err != nil {
		RespStoreError(c, err)
		return
	}
	recordAdminAudit(c, "api_key.reset", k.Name, fmt.Sprintf("id=%d", k.ID))
	RespSuccess(c, k)
}
