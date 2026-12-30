package middleware

import (
	"chat2api/app/common"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type trackingMaxBytesBody struct {
	io.ReadCloser
	c     *gin.Context
	limit int64
}

func (t *trackingMaxBytesBody) Read(p []byte) (int, error) {
	n, err := t.ReadCloser.Read(p)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) && t.c != nil {
			t.c.Set(common.BodyTooLargeContextKey, true)
		}
	}
	return n, err
}

// MaxBodyBytes 限制单个 HTTP 请求体大小，支持 Content-Length 与 Chunked 双场景自动返回 413。
func MaxBodyBytes(limit int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if limit <= 0 || c.Request == nil || c.Request.Body == nil {
			c.Next()
			return
		}
		if c.Request.ContentLength > limit {
			abortBodyTooLarge(c, limit)
			return
		}
		c.Request.Body = &trackingMaxBytesBody{
			ReadCloser: http.MaxBytesReader(c.Writer, c.Request.Body, limit),
			c:          c,
			limit:      limit,
		}
		c.Next()
		if !c.Writer.Written() && c.GetBool(common.BodyTooLargeContextKey) {
			abortBodyTooLarge(c, limit)
		}
	}
}

// APIBodyLimit 为管理与用户 API 路由分层配置请求体上限：
// - 插件压缩包上传（/api/v1/admin/plugins/install/upload）：68 MiB
// - 批量账号导入（/api/v1/admin/accounts/import）：10 MiB
// - 其余 /api/v1/* 接口：4 MiB
func APIBodyLimit() gin.HandlerFunc {
	const (
		defaultAPILimit = 4 << 20
		importAPILimit  = 10 << 20
		pluginZipLimit  = 68 << 20
	)
	return func(c *gin.Context) {
		limit := int64(defaultAPILimit)
		switch c.Request.URL.Path {
		case "/api/v1/admin/plugins/install/upload":
			limit = pluginZipLimit
		case "/api/v1/admin/accounts/import":
			limit = importAPILimit
		}
		MaxBodyBytes(limit)(c)
	}
}

func abortBodyTooLarge(c *gin.Context, limit int64) {
	msg := fmt.Sprintf("request body too large (max %d bytes)", limit)
	if strings.HasPrefix(c.Request.URL.Path, "/v1/") {
		common.ErrorResponse(c, http.StatusRequestEntityTooLarge, msg, nil)
		return
	}
	c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{
		"code":    http.StatusRequestEntityTooLarge,
		"message": msg,
	})
}
