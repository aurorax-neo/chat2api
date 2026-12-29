package chatgpt_backend

import (
	"chat2api/app/conf"
	"chat2api/app/oauth"
	"chat2api/app/store"
	"chat2api/app/token_pool"
	"chat2api/pkg/logx"
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// tokenRefreshLeadSeconds 在 access_token 到期前 1 小时提前刷新。
const tokenRefreshLeadSeconds = 3600

var (
	tokenRefreshMu      sync.Mutex
	accountRefreshMapMu sync.Mutex
	accountRefreshLocks = map[int64]*sync.Mutex{}
)

// LockAccountRefresh 获取指定存储账号 ID 的刷新互斥锁（后台手动测活/续期与网关 401 自动续期共用，防止并发重放旋转 Refresh Token）。
func LockAccountRefresh(storeAccountID int64) func() {
	if storeAccountID <= 0 {
		tokenRefreshMu.Lock()
		return tokenRefreshMu.Unlock
	}
	accountRefreshMapMu.Lock()
	mu, ok := accountRefreshLocks[storeAccountID]
	if !ok {
		mu = &sync.Mutex{}
		accountRefreshLocks[storeAccountID] = mu
	}
	accountRefreshMapMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

// IsTerminalRefreshError 判断续期失败是否属于凭据终态失效（而非代理抖动/网络超时等瞬时故障）。
func IsTerminalRefreshError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, kw := range []string{
		"status=400", "status=401", "status=403",
		"http 400", "http 401", "http 403",
		"invalid_grant", "token_revoked", "refresh_token_reused",
		"account_deactivated", "force login required", "session expired",
		"missing accesstoken in session", "neither refresh_token nor session_token",
	} {
		if strings.Contains(msg, kw) {
			return true
		}
	}
	return false
}

// tokenNeedsRefresh 判断账号 token 是否已过期或进入提前刷新窗口。
func tokenNeedsRefresh(token *token_pool.AccessToken) bool {
	if token == nil || (strings.TrimSpace(token.RefreshToken) == "" && strings.TrimSpace(token.SessionToken) == "") {
		return false
	}
	now := time.Now().Unix()
	if token.ExpiresAt <= now {
		return true
	}
	return token.ExpiresAt-now <= tokenRefreshLeadSeconds
}

// isTokenAuthError 判断上游错误是否属于 token 失效类（可尝试 refresh 后重试）。
func isTokenAuthError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "status=401") ||
		strings.Contains(msg, "token_revoked") ||
		strings.Contains(msg, "unauthorized_unknown") ||
		strings.Contains(msg, "force login required")
}

// refreshPoolToken 使用账号的 refresh_token 或 session_token 续期，写回存储并更新内存账号池。
func refreshPoolToken(token *token_pool.AccessToken) (*token_pool.AccessToken, error) {
	if token == nil {
		return nil, fmt.Errorf("nil access token")
	}
	hasRT := strings.TrimSpace(token.RefreshToken) != ""
	hasST := strings.TrimSpace(token.SessionToken) != ""
	if !hasRT && !hasST {
		return nil, fmt.Errorf("account has neither refresh_token nor session_token")
	}

	unlock := LockAccountRefresh(token.StoreAccountID)
	defer unlock()

	pool := token_pool.GetAccessTokenPool()
	// 并发场景：其他请求可能已经完成刷新，直接复用新 token。
	if token.AccountIndex >= 0 {
		if current := pool.FindByAccountIndex(token.AccountIndex); current != nil &&
			current.Token != token.Token && !tokenNeedsRefresh(current) {
			return current, nil
		}
	}

	refreshViaSession := func() (*token_pool.AccessToken, error) {
		baseURL := strings.TrimRight(strings.TrimSpace(conf.GetApp().ChatGPTBaseUrl), "/")
		res, err := RefreshAccessTokenViaSession(token.SessionToken, token.DeviceID, baseURL, refreshProxy(token), true)
		if err != nil {
			logx.WithContext(context.Background()).Errorf("refresh access token via session failed: %+v", err)
			return nil, err
		}
		expiresAt := conf.ParseJWTExpiry(res.AccessToken)
		if expiresAt <= 0 {
			expiresAt = time.Now().Add(24 * time.Hour).Unix()
		}
		if token.StoreAccountID > 0 {
			if st := store.Get(); st != nil {
				_ = st.UpdateAccountSessionTokens(token.StoreAccountID, res.AccessToken, res.SessionToken, expiresAt)
			}
		}
		if updated := pool.UpdateAccountSessionToken(token.AccountIndex, token.Token, res.AccessToken, expiresAt, res.SessionToken); updated != nil {
			logx.WithContext(context.Background()).Infof("access token refreshed via session: account=%d expires_at=%s", token.AccountIndex, time.Unix(expiresAt, 0).Format("2006-01-02 15:04:05"))
			return updated, nil
		}
		cp := *token
		cp.Token = "Bearer " + res.AccessToken
		cp.ExpiresAt = expiresAt
		cp.SessionToken = res.SessionToken
		return &cp, nil
	}

	if !hasRT && hasST {
		return refreshViaSession()
	}

	result, err := oauth.RefreshAccessToken(token.RefreshToken, refreshProxy(token))
	if err != nil {
		logx.WithContext(context.Background()).Errorf("refresh access token failed: %+v", err)
		if hasST {
			return refreshViaSession()
		}
		return nil, err
	}
	accessToken := strings.TrimPrefix(strings.TrimSpace(result.AccessToken), "Bearer ")
	if accessToken == "" {
		if hasST {
			return refreshViaSession()
		}
		return nil, fmt.Errorf("refresh response missing access_token")
	}
	expiresAt := conf.ParseJWTExpiry(accessToken)
	if expiresAt <= 0 {
		if result.ExpiresIn > 0 {
			expiresAt = time.Now().Unix() + result.ExpiresIn
		} else {
			expiresAt = time.Now().Add(24 * time.Hour).Unix()
		}
	}
	newRefreshToken := strings.TrimSpace(result.RefreshToken)
	if newRefreshToken == "" {
		newRefreshToken = token.RefreshToken
	}
	now := time.Now()
	if token.StoreAccountID > 0 {
		if st := store.Get(); st != nil {
			_ = st.UpdateAccountTokens(token.StoreAccountID, accessToken, newRefreshToken, result.IDToken, expiresAt)
		}
	} else if token.AccountIndex >= 0 {
		_ = conf.UpdateAccountTokens(token.AccountIndex, accessToken, newRefreshToken, result.IDToken, now, time.Unix(expiresAt, 0))
	}
	if updated := pool.UpdateAccountToken(token.AccountIndex, token.Token, accessToken, expiresAt, newRefreshToken); updated != nil {
		logx.WithContext(context.Background()).Infof("access token refreshed: account=%d expires_at=%s", token.AccountIndex, time.Unix(expiresAt, 0).Format("2006-01-02 15:04:05"))
		return updated, nil
	}
	cp := *token
	cp.Token = "Bearer " + accessToken
	cp.ExpiresAt = expiresAt
	cp.RefreshToken = newRefreshToken
	return &cp, nil
}

// refreshProxy 账号代理优先，与业务请求保持一致（回退全局 proxy）。
func refreshProxy(token *token_pool.AccessToken) string {
	if token != nil && strings.TrimSpace(token.Proxy) != "" {
		return strings.TrimSpace(token.Proxy)
	}
	return strings.TrimSpace(conf.GetApp().Proxy)
}

// resolvePoolToken 返回本次请求可用的账号 token（不占用并发槽，供向后兼容测试使用）。
func resolvePoolToken(ctx context.Context) (*token_pool.AccessToken, error) {
	tok, rel, err := resolvePoolTokenWithSlot(ctx)
	if rel != nil {
		rel()
	}
	return tok, err
}

// resolvePoolTokenWithSlot 返回本次请求可用的账号 token 并占用并发槽；必要时先续期。
// 若请求上下文中带有管理存储的 API Key，则只从该 Key 绑定账号分组的账号中选择。
func resolvePoolTokenWithSlot(ctx context.Context) (*token_pool.AccessToken, func(), error) {
	pool := token_pool.GetAccessTokenPool()
	if pool.IsEmpty() {
		return nil, nil, fmt.Errorf("access token pool is empty")
	}
	var groupID int64
	if k := store.APIKeyFromContext(ctx); k != nil {
		groupID = k.GroupID
	}
	preferredAccountID := store.PreferredAccountIDFromContext(ctx)
	var accessToken *token_pool.AccessToken
	var release func()
	if preferredAccountID > 0 {
		accessToken, _, release = pool.AcquirePreferredForGroup(groupID, preferredAccountID)
	} else {
		accessToken, release = pool.AcquireForGroup(groupID)
	}
	if accessToken == nil {
		// 全部分组账号已过期：尝试取带 refresh_token 或 session_token 的账号续期，并正常占用并发槽。
		accessToken, release = pool.AcquireRefreshableForGroup(groupID)
	}
	if accessToken == nil || accessToken.Token == "" {
		if release != nil {
			release()
		}
		if until := pool.NextAvailableAtForGroup(groupID); until > 0 {
			return nil, nil, &token_pool.CooldownError{Until: until}
		}
		return nil, nil, fmt.Errorf("access token pool is empty")
	}
	if tokenNeedsRefresh(accessToken) {
		if refreshed, err := refreshPoolToken(accessToken); err == nil && refreshed != nil {
			accessToken = refreshed
		}
	}
	return accessToken, release, nil
}

// Release 释放账号池并发槽（幂等，可安全多次调用）。
func (c *Client) Release() {
	if c == nil {
		return
	}
	c.releaseOnce.Do(func() {
		if c.releaseFn != nil {
			c.releaseFn()
		}
	})
}
