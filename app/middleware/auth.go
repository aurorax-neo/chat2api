package middleware

import (
	"chat2api/app/auth"
	"chat2api/app/common"
	"chat2api/app/conf"
	"chat2api/app/store"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const ctxStoreUserKey = "chat2api.store_user"

// StoreUserFromContext 返回已通过 JWT 认证的用户。
func StoreUserFromContext(c *gin.Context) *store.User {
	if c == nil {
		return nil
	}
	if v, ok := c.Get(ctxStoreUserKey); ok {
		if u, ok := v.(*store.User); ok {
			return u
		}
	}
	return nil
}

// ─── 分组 RPM 限流器 & 用户并发计数器 & 认证 IP 限流器 ──────────────────────

type rpmWindow struct {
	minute int64
	count  int
}

var (
	rpmMu         sync.Mutex
	rpmWindows    = map[int64]*rpmWindow{}
	concMu        sync.Mutex
	userInFlight  = map[int64]int{}
	authIPRateLim = auth.NewIPRateLimiter()
)

func allowGroupRPM(groupID int64, rpm int) bool {
	if rpm <= 0 || groupID <= 0 {
		return true
	}
	nowMinute := time.Now().Unix() / 60
	rpmMu.Lock()
	defer rpmMu.Unlock()
	w, ok := rpmWindows[groupID]
	if !ok || w.minute != nowMinute {
		rpmWindows[groupID] = &rpmWindow{minute: nowMinute, count: 1}
		return true
	}
	if w.count >= rpm {
		return false
	}
	w.count++
	return true
}

func acquireUserConcurrency(userID int64, limit int) (bool, func()) {
	if userID <= 0 || limit <= 0 {
		return true, func() {}
	}
	concMu.Lock()
	if userInFlight[userID] >= limit {
		concMu.Unlock()
		return false, func() {}
	}
	userInFlight[userID]++
	concMu.Unlock()
	var once sync.Once
	return true, func() {
		once.Do(func() {
			concMu.Lock()
			if userInFlight[userID] > 0 {
				userInFlight[userID]--
				if userInFlight[userID] == 0 {
					delete(userInFlight, userID)
				}
			}
			concMu.Unlock()
		})
	}
}

// TotalUserInFlight 返回当前活跃网关请求并发数（供实时运维统计使用）。
func TotalUserInFlight() int {
	concMu.Lock()
	defer concMu.Unlock()
	total := 0
	for _, v := range userInFlight {
		total += v
	}
	return total
}

func bearerToken(c *gin.Context) string {
	authHeader := strings.TrimSpace(c.Request.Header.Get("Authorization"))
	if authHeader == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}
	return authHeader
}

func apiEnvelopeError(c *gin.Context, status int, msg string) {
	c.AbortWithStatusJSON(status, gin.H{
		"code":    status,
		"message": msg,
	})
}

// AuthRateLimit 对公开认证入口（登录/注册/验证码/找回密码）按 IP 限流。
func AuthRateLimit(bucket string, limit int, window time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !authIPRateLim.Allow(bucket, c.ClientIP(), limit, window) {
			apiEnvelopeError(c, http.StatusTooManyRequests, "too many requests, please try again later")
			return
		}
		c.Next()
	}
}

// JWTAuth 校验管理与用户端 Bearer JWT（拒绝一切 sk-... API Key；实时核验 token_version 与用户状态）。
func JWTAuth(c *gin.Context) {
	st := store.Get()
	if st == nil {
		apiEnvelopeError(c, http.StatusServiceUnavailable, "management store is unavailable")
		return
	}
	tok := bearerToken(c)
	if tok == "" || strings.HasPrefix(tok, "sk-") {
		apiEnvelopeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	claims, err := auth.ParseAccessToken(st.GetJWTSecret(), tok)
	if err != nil {
		apiEnvelopeError(c, http.StatusUnauthorized, "invalid or expired token")
		return
	}
	user := st.GetUser(claims.Sub)
	if user == nil || user.Status != store.StatusActive || user.TokenVersion != claims.Ver {
		apiEnvelopeError(c, http.StatusUnauthorized, "session invalidated, please log in again")
		return
	}
	c.Set(ctxStoreUserKey, user)
	c.Next()
}

// AdminAuth 校验管理员 JWT 权限。
func AdminAuth(c *gin.Context) {
	JWTAuth(c)
	if c.IsAborted() {
		return
	}
	user := StoreUserFromContext(c)
	if user == nil || user.Role != store.RoleAdmin {
		apiEnvelopeError(c, http.StatusForbidden, "admin permission required")
		return
	}
	c.Next()
}

// ipMatchesRules 判断 clientIP 是否命中 IP/CIDR 列表。
func ipMatchesRules(clientIP string, rules []string) bool {
	if len(rules) == 0 {
		return false
	}
	ip := net.ParseIP(strings.TrimSpace(clientIP))
	for _, r := range rules {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if r == "*" || strings.EqualFold(r, clientIP) {
			return true
		}
		if ip != nil {
			if strings.Contains(r, "/") {
				if _, cidr, err := net.ParseCIDR(r); err == nil && cidr.Contains(ip) {
					return true
				}
			} else if target := net.ParseIP(r); target != nil && target.Equal(ip) {
				return true
			}
		}
	}
	return false
}

// V1Auth 校验 /v1/* 网关接口凭证：
//  1. 管理库托管 API Key（严格校验状态/过期/IP 黑白名单/强制分组/订阅或余额/Key 限额与窗口限速/分组 RPM/用户并发）
//  2. 无库 Serverless 降级模式回退到 conf.Auth.AccessTokens
//  3. access_token_prefix 直传模式与真实 ChatGPT JWT 直传
func V1Auth(c *gin.Context) {
	authToken := c.Request.Header.Get("Authorization")
	localToken := strings.TrimSpace(strings.TrimPrefix(authToken, "Bearer "))
	appConf := conf.GetApp()
	hasAccessTokenPrefix := appConf.HasAccessTokenPrefix()
	if authToken == "" {
		common.ErrorResponse(c, http.StatusUnauthorized, missingAPIKeyMessage(hasAccessTokenPrefix), nil)
		return
	}

	// 1) 管理存储托管 API Key
	if st := store.Get(); st != nil && localToken != "" {
		if key := st.FindAPIKey(localToken); key != nil {
			if code, msg := st.ValidateAPIKey(key); code != 0 {
				common.ErrorResponse(c, code, msg, nil)
				return
			}
			// IP 黑白名单校验
			clientIP := c.ClientIP()
			if len(key.IPBlacklist) > 0 && ipMatchesRules(clientIP, key.IPBlacklist) {
				common.ErrorResponse(c, http.StatusForbidden, "IP address is blacklisted for this API key", nil)
				return
			}
			if len(key.IPWhitelist) > 0 && !ipMatchesRules(clientIP, key.IPWhitelist) {
				common.ErrorResponse(c, http.StatusForbidden, "IP address is not in API key whitelist", nil)
				return
			}
			// 强制有效分组校验（禁止 group_id=0 绕过独占分组隔离）
			if key.GroupID <= 0 {
				common.ErrorResponse(c, http.StatusForbidden, "API key is not bound to a valid group", nil)
				return
			}
			group := st.GetGroup(key.GroupID)
			if group == nil || group.Status != store.StatusActive {
				common.ErrorResponse(c, http.StatusForbidden, "API key group is disabled or missing", nil)
				return
			}
			// 用户状态与分组计费模式校验
			user := st.GetUser(key.UserID)
			if user == nil || user.Status != store.StatusActive {
				common.ErrorResponse(c, http.StatusForbidden, "API key owner account is disabled", nil)
				return
			}
			if group.SubscriptionType == store.SubTypeSubscription {
				sub := st.GetActiveUserGroupSubscription(user.ID, group.ID)
				if sub == nil {
					common.ErrorResponse(c, http.StatusForbidden, "active subscription required for this group", nil)
					return
				}
				if ok, reason := st.CheckSubscriptionWindowQuota(sub, group); !ok {
					common.ErrorResponse(c, http.StatusTooManyRequests, reason, nil)
					return
				}
			} else {
				// 余额制：当配置了非零单价且用户非管理员时校验余额 > 0
				cfg := st.GetSystemSettings()
				hasPricing := cfg.DefaultInputPricePer1M > 0 || cfg.DefaultOutputPricePer1M > 0 || cfg.ImagePriceUSD > 0
				if hasPricing && user.Role != store.RoleAdmin && user.Balance <= 0 {
					common.ErrorResponse(c, http.StatusPaymentRequired, "insufficient account balance", nil)
					return
				}
			}
			// API Key 滚动窗口限速（5h / 1d / 7d USD）
			if key.RateLimit5h > 0 || key.RateLimit1d > 0 || key.RateLimit7d > 0 {
				s5h, s1d, s7d := st.APIKeyWindowSpend(key.ID)
				if key.RateLimit5h > 0 && s5h >= key.RateLimit5h {
					common.ErrorResponse(c, http.StatusTooManyRequests, "API key 5h rate limit exceeded", nil)
					return
				}
				if key.RateLimit1d > 0 && s1d >= key.RateLimit1d {
					common.ErrorResponse(c, http.StatusTooManyRequests, "API key daily rate limit exceeded", nil)
					return
				}
				if key.RateLimit7d > 0 && s7d >= key.RateLimit7d {
					common.ErrorResponse(c, http.StatusTooManyRequests, "API key weekly rate limit exceeded", nil)
					return
				}
			}
			// 分组 RPM 限流
			if !allowGroupRPM(group.ID, group.RPMLimit) {
				common.ErrorResponse(c, http.StatusTooManyRequests, fmt.Sprintf("group rate limit exceeded (%d requests/minute)", group.RPMLimit), nil)
				return
			}
			// 用户级并发槽控制
			okConc, release := acquireUserConcurrency(user.ID, user.Concurrency)
			if !okConc {
				common.ErrorResponse(c, http.StatusTooManyRequests, fmt.Sprintf("user concurrency limit exceeded (%d)", user.Concurrency), nil)
				return
			}
			defer release()

			c.Request = c.Request.WithContext(store.WithAPIKey(c.Request.Context(), key))
			c.Next()
			return
		}
	}

	// 2) 无盘 Serverless 降级回退：当 SQLite 未初始化时允许旧版 conf.Auth.AccessTokens
	if store.Get() == nil && localToken != "" {
		for _, tok := range appConf.Auth.AccessTokens {
			if strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(tok), "Bearer ")) == localToken {
				c.Next()
				return
			}
		}
	}

	// 3) 直传模式与真实 ChatGPT JWT 兼容
	if _, ok := appConf.DirectAccessToken(localToken); ok {
		c.Next()
		return
	}
	if appConf.DirectAccessTokenPrefixMatched(localToken) {
		common.ErrorResponse(c, http.StatusUnauthorized, "Invalid access token for access_token_prefix mode. Use Authorization: Bearer <configured-prefix><real_access_token>.", nil)
		return
	}
	if strings.HasPrefix(authToken, "Bearer eyJhbGciOiJSUzI1NiI") {
		c.Next()
		return
	}
	common.ErrorResponse(c, http.StatusUnauthorized, incorrectAPIKeyMessage(hasAccessTokenPrefix), nil)
}

func missingAPIKeyMessage(hasAccessTokenPrefix bool) string {
	if hasAccessTokenPrefix {
		return "You didn't provide an API key. Use Authorization: Bearer <local-api-key>, or Authorization: Bearer <configured-prefix><real_access_token> for access_token_prefix mode."
	}
	return "You didn't provide an API key. You need to provide your API key in an Authorization header using Bearer auth (i.e. Authorization: Bearer YOUR_KEY)."
}

func incorrectAPIKeyMessage(hasAccessTokenPrefix bool) string {
	if hasAccessTokenPrefix {
		return "Incorrect API key provided. Use a configured local API key, or Authorization: Bearer <configured-prefix><real_access_token> for access_token_prefix mode."
	}
	return "Incorrect API key provided."
}

// AdminAudit 为管理员写操作记录审计日志（未在 handler 内手动记录时兜底）。
func AdminAudit(c *gin.Context) {
	method := c.Request.Method
	if method == http.MethodGet || method == http.MethodOptions || method == http.MethodHead {
		c.Next()
		return
	}
	c.Next()
	if c.Writer.Status() >= 400 {
		return
	}
	if v, ok := c.Get("audit_manual"); ok && v == true {
		return
	}
	if st := store.Get(); st != nil {
		actor := "admin"
		if u := StoreUserFromContext(c); u != nil {
			actor = u.Email
		}
		st.AppendAudit(actor, strings.ToLower(method)+" "+c.FullPath(), "", fmt.Sprintf("status=%d", c.Writer.Status()))
	}
}
