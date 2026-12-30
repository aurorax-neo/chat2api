package middleware

import (
	"chat2api/app/conf"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

func V1Cors(c *gin.Context) {
	path := c.Request.URL.Path
	origin := strings.TrimSpace(c.Request.Header.Get("Origin"))

	if strings.HasPrefix(path, "/v1/") || path == "/v1" {
		// 开放式 AI 网关端点通过 Bearer Key 鉴权（不使用 Cookie），仅开放通配来源且绝不下发 Allow-Credentials。
		c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
	} else if origin != "" && isAllowedOrigin(origin, c.Request.Host, conf.GetApp().EffectiveCORSAllowedOrigins()) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", origin)
		c.Writer.Header().Add("Vary", "Origin")
	}

	c.Writer.Header().Set("Access-Control-Allow-Headers", "Authorization, Token, Content-Type, Accept")
	c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	if c.Request.Method == "OPTIONS" {
		c.AbortWithStatus(204)
		return
	}
	c.Next()
}

func isAllowedOrigin(origin, reqHost string, allowlist []string) bool {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	if reqHost != "" && strings.EqualFold(u.Host, reqHost) {
		return true
	}
	normOrigin := strings.TrimRight(origin, "/")
	for _, allowed := range allowlist {
		if allowed == "*" {
			return false
		}
		if strings.EqualFold(normOrigin, strings.TrimRight(strings.TrimSpace(allowed), "/")) {
			return true
		}
	}
	return false
}
