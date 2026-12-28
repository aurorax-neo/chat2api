package middleware

import (
	"chat2api/app/common"
	"chat2api/app/conf"
	"chat2api/app/store"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const ctxStoreUserKey = "chat2api.store_user"

// StoreUserFromContext 返回已登录的管理存储用户（仅 AdminAuth/UserAuth 注入）。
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

// bearerToken 提取 Authorization: Bearer <token>。
// groupRPMLimiter 按分钟固定窗口统计分组请求数（每分组独立计数）。
type rpmWindow struct {
	minute int64
	count  int
}

var (
	rpmMu      sync.Mutex
	rpmWindows = map[int64]*rpmWindow{}
)

// allowGroupRPM 返回 false 表示超过分组每分钟请求上限。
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

// V1Auth 校验本地 API key：
//  1. 管理存储中的 API Key（sk-...，绑定用户/分组/额度）
//  2. access_token_prefix 直传模式
//  3. 真实 ChatGPT JWT 直传（Bearer eyJhbGciOiJSUzI1NiI...）
//  4. 旧版 YAML auth.access_tokens
func V1Auth(c *gin.Context) {
	authToken := c.Request.Header.Get("Authorization")
	localToken := strings.TrimSpace(strings.TrimPrefix(authToken, "Bearer "))
	appConf := conf.GetApp()
	hasAccessTokenPrefix := appConf.HasAccessTokenPrefix()
	if authToken == "" {
		common.ErrorResponse(c, 401, missingAPIKeyMessage(hasAccessTokenPrefix), nil)
		return
	}
	// 1) 管理存储 API key
	if st := store.Get(); st != nil && localToken != "" {
		if key := st.FindAPIKey(localToken); key != nil {
			if code, msg := st.ValidateAPIKey(key); code != 0 {
				common.ErrorResponse(c, code, msg, nil)
				return
			}
			if group := st.GetGroup(key.GroupID); group != nil {
				if group.Status != store.StatusActive {
					common.ErrorResponse(c, 403, "API key group is disabled", nil)
					return
				}
				if !allowGroupRPM(group.ID, group.RPM) {
					common.ErrorResponse(c, 429, fmt.Sprintf("group rate limit exceeded (%d requests/minute)", group.RPM), nil)
					return
				}
			}
			if key.UserID > 0 {
				if hasQuota, remaining, _ := st.QuotaState(key.UserID); hasQuota && remaining <= 0 {
					common.ErrorResponse(c, 429, "user token quota exhausted", nil)
					return
				}
			}
			c.Request = c.Request.WithContext(store.WithAPIKey(c.Request.Context(), key))
			c.Next()
			return
		}
	}
	if _, ok := appConf.DirectAccessToken(localToken); ok {
		c.Next()
		return
	}
	if appConf.DirectAccessTokenPrefixMatched(localToken) {
		common.ErrorResponse(c, 401, "Invalid access token for access_token_prefix mode. Use Authorization: Bearer <configured-prefix><real_access_token>.", nil)
		return
	}
	if strings.HasPrefix(authToken, "Bearer eyJhbGciOiJSUzI1NiI") {
		c.Next()
		return
	}
	common.ErrorResponse(c, 401, incorrectAPIKeyMessage(hasAccessTokenPrefix), nil)
}

// AdminAuth 管理 API 鉴权：支持旧版 YAML 管理 key、管理员登录会话、管理员名下的存储 API key。
func AdminAuth(c *gin.Context) {
	localToken := bearerToken(c)
	if localToken == "" {
		common.ErrorResponse(c, 401, "Admin API requires an API key or login session.", nil)
		return
	}
	if st := store.Get(); st != nil {
		if _, user := st.GetSession(localToken); user != nil && user.Role == store.RoleAdmin && user.Status == store.StatusActive {
			c.Set(ctxStoreUserKey, user)
			c.Next()
			return
		}
		if key := st.FindAPIKey(localToken); key != nil {
			if code, msg := st.ValidateAPIKey(key); code != 0 {
				common.ErrorResponse(c, code, msg, nil)
				return
			}
			if user := st.GetUser(key.UserID); user != nil && user.Role == store.RoleAdmin && user.Status == store.StatusActive {
				c.Set(ctxStoreUserKey, user)
				c.Next()
				return
			}
		}
	}
	common.ErrorResponse(c, 401, "Incorrect admin API key.", nil)
}

// StoreUserAuth 用户会话鉴权（Authorization: Bearer uc_... 或存储 API key）。
func StoreUserAuth(c *gin.Context) {
	token := bearerToken(c)
	if token == "" {
		common.ErrorResponse(c, 401, "Login required.", nil)
		return
	}
	if st := store.Get(); st != nil {
		if _, user := st.GetSession(token); user != nil && user.Status == store.StatusActive {
			c.Set(ctxStoreUserKey, user)
			c.Next()
			return
		}
	}
	common.ErrorResponse(c, 401, "Invalid or expired session.", nil)
}

// OptionalStoreUser 若携带有效会话则注入用户，否则放行（用于 /api/auth/me 等）。
func OptionalStoreUser(c *gin.Context) {
	token := bearerToken(c)
	if token != "" {
		if st := store.Get(); st != nil {
			if _, user := st.GetSession(token); user != nil && user.Status == store.StatusActive {
				c.Set(ctxStoreUserKey, user)
			}
		}
	}
	c.Next()
}

func missingAPIKeyMessage(hasAccessTokenPrefix bool) string {
	if hasAccessTokenPrefix {
		return "You didn't provide an API key. Use Authorization: Bearer <local-api-key>, or Authorization: Bearer <configured-prefix><real_access_token> for access_token_prefix mode."
	}
	return "You didn't provide an API key. You need to provide your API key in an Authorization header using Bearer auth (i.e. Authorization: Bearer YOUR_KEY)."
}

func noLocalAPIKeysMessage(hasAccessTokenPrefix bool) string {
	if hasAccessTokenPrefix {
		return "No local API keys are configured. Use Authorization: Bearer <configured-prefix><real_access_token> for access_token_prefix mode."
	}
	return "No local API keys are configured"
}

func incorrectAPIKeyMessage(hasAccessTokenPrefix bool) string {
	if hasAccessTokenPrefix {
		return "Incorrect API key provided. Use a configured local API key, or Authorization: Bearer <configured-prefix><real_access_token> for access_token_prefix mode."
	}
	return "Incorrect API key provided."
}

// AdminAudit 为管理 API 写操作记录审计日志（未在 handler 内手动记录时兜底）。
func AdminAudit(c *gin.Context) {
	method := c.Request.Method
	if method == "GET" || method == "OPTIONS" || method == "HEAD" {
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
		actor := "admin-key"
		if u := StoreUserFromContext(c); u != nil {
			actor = u.Username
		}
		st.AppendAudit(actor, strings.ToLower(method)+" "+c.FullPath(), "", fmt.Sprintf("status=%d", c.Writer.Status()))
	}
}
