package service

import (
	"chat2api/app/common"
	"chat2api/app/platform"
	"chat2api/app/store"
	"chat2api/app/types/responses"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// requestPlatform 根据管理存储 API Key 绑定的账号分组解析请求应路由到的平台。
// 非存储 Key（旧版 YAML key / 直传 token）默认走 chatgpt。
func requestPlatform(c *gin.Context) platform.Kind {
	if c == nil {
		return platform.ChatGPT
	}
	key := store.APIKeyFromContext(c.Request.Context())
	if key == nil {
		return platform.ChatGPT
	}
	st := store.Get()
	if st == nil {
		return platform.ChatGPT
	}
	group := st.GetGroup(key.GroupID)
	if group == nil {
		return platform.ChatGPT
	}
	return platform.NormalizeKind(group.Platform)
}

// dispatchPlatformResponses 对非 chatgpt 平台请求通过平台适配器执行。
// 返回 true 表示请求已在该函数内处理完毕（含错误响应）。
func dispatchPlatformResponses(c *gin.Context, apiReq *responses.ApiReq) bool {
	kind := requestPlatform(c)
	if kind == platform.ChatGPT {
		return false
	}
	adapter := platform.GetAdapter(kind)
	if adapter == nil {
		common.ErrorResponse(c, http.StatusNotImplemented, "platform adapter is not enabled: "+string(kind), nil)
		return true
	}
	key := store.APIKeyFromContext(c.Request.Context())
	st := store.Get()
	if key == nil || st == nil {
		common.ErrorResponse(c, http.StatusUnauthorized, "platform routing requires a managed API key", nil)
		return true
	}
	// 在 API Key 绑定的分组里寻找该平台的可用账号。
	var creds *platform.Credentials
	for _, a := range st.ListAccounts() {
		if a.GroupID != key.GroupID || a.Platform != string(kind) || a.Status != store.StatusActive {
			continue
		}
		creds = &platform.Credentials{
			AccountID:         a.ID,
			Name:              a.Name,
			Platform:          a.Platform,
			AccessToken:       a.AccessToken,
			RefreshToken:      a.RefreshToken,
			IDToken:           a.IDToken,
			UpstreamAccountID: a.AccountID,
			TeamUserID:        a.TeamUserID,
			PUID:              a.PUID,
			ProxyURL:          st.ProxyURL(a.ProxyID),
			BaseURL:           a.BaseURL,
			Extra:             a.Extra,
		}
		break
	}
	if creds == nil {
		common.ErrorResponse(c, http.StatusServiceUnavailable, "no active account for platform "+string(kind)+" in group", nil)
		return true
	}
	emit := func(ev responses.Event) error {
		_, err := c.Writer.WriteString(responses.SSE(ev))
		if err == nil {
			c.Writer.Flush()
		}
		return err
	}
	if apiReq.Stream {
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		c.Header("Connection", "keep-alive")
		c.Header("X-Accel-Buffering", "no")
	}
	resp, err := adapter.Responses(c.Request.Context(), apiReq, creds, apiReq.Stream, emit)
	if err != nil {
		if apiReq.Stream {
			_, _ = c.Writer.WriteString("data: [DONE]\n\n")
			c.Writer.Flush()
			return true
		}
		common.ErrorResponse(c, http.StatusBadGateway, "platform request failed", err.Error())
		return true
	}
	if apiReq.Stream {
		_, _ = c.Writer.WriteString("data: [DONE]\n\n")
		c.Writer.Flush()
		return true
	}
	c.JSON(http.StatusOK, resp)
	return true
}

var _ = strings.TrimSpace
