package service

import (
	"chat2api/app/store"
	"strings"

	"github.com/gin-gonic/gin"
)

// recordStoreAPIKeyUsage 累加管理存储 API Key 的 token 用量（用于配额控制）、
// 记录用户用量扣减（订阅/余额）并写入用量日志。
func recordStoreAPIKeyUsage(c *gin.Context, tokens int) {
	if c == nil || tokens <= 0 {
		return
	}
	key := store.APIKeyFromContext(c.Request.Context())
	st := store.Get()
	if st == nil {
		return
	}
	if key != nil && key.ID > 0 {
		st.AddAPIKeyUsage(key.ID, int64(tokens))
	}
	userID := int64(0)
	keyID := int64(0)
	if key != nil {
		userID = key.UserID
		keyID = key.ID
	}
	if userID > 0 {
		st.ConsumeUserTokens(userID, int64(tokens))
	}
	st.RecordUsage(userID, keyID, "", strings.TrimSpace(c.FullPath()), tokens, 0)
}
