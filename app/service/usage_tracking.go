package service

import (
	"chat2api/app/store"
	"strings"

	"github.com/gin-gonic/gin"
)

const ginGatewayAccountIDKey = "gateway_account_id"

func setGatewayAccountID(c *gin.Context, accountID int64) {
	if c != nil && accountID > 0 {
		c.Set(ginGatewayAccountIDKey, accountID)
	}
}

func gatewayAccountID(c *gin.Context) int64 {
	if c == nil {
		return 0
	}
	if v, ok := c.Get(ginGatewayAccountIDKey); ok {
		if id, ok := v.(int64); ok {
			return id
		}
	}
	return 0
}

func recordGatewayUsage(c *gin.Context, model, path string, stream bool, inputTokens, outputTokens, reasoningTokens, imageCount int, durationMS int64, statusCode int) {
	st := store.Get()
	if st == nil || c == nil {
		return
	}
	key := store.APIKeyFromContext(c.Request.Context())
	var userID, keyID, groupID int64
	platformName := store.PlatformChatGPT
	if key != nil {
		userID = key.UserID
		keyID = key.ID
		groupID = key.GroupID
		if g := st.GetGroup(groupID); g != nil && strings.TrimSpace(g.Platform) != "" {
			platformName = g.Platform
		}
	}
	if strings.TrimSpace(path) == "" {
		path = strings.TrimSpace(c.FullPath())
		if path == "" && c.Request != nil {
			path = c.Request.URL.Path
		}
	}
	_, _ = st.SettleRequestUsage(store.UsageSettlementInput{
		UserID:          userID,
		APIKeyID:        keyID,
		AccountID:       gatewayAccountID(c),
		GroupID:         groupID,
		Platform:        platformName,
		Model:           model,
		RequestPath:     path,
		Stream:          stream,
		InputTokens:     inputTokens,
		OutputTokens:    outputTokens,
		ReasoningTokens: reasoningTokens,
		ImageCount:      imageCount,
		DurationMS:      durationMS,
		StatusCode:      statusCode,
	})
}

func recordImageUsage(c *gin.Context, model string, count int, path string, durationMS int64) {
	if count <= 0 {
		count = 1
	}
	recordGatewayUsage(c, model, path, false, 0, 0, 0, count, durationMS, 200)
}
