package service

import (
	"chat2api/app/common"
	"chat2api/app/platform"
	"chat2api/app/store"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// requestPlatform 根据管理存储 API Key 绑定的账号分组解析目标平台。
// 非存储 Key（旧版直传 token / serverless 模式）默认走 chatgpt。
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
		common.ErrorResponse(c, http.StatusForbidden, "model not allowed by API key group: "+model, nil)
		return false
	}
	return true
}
