package middleware

import (
	"chat2api/app/common"
	"chat2api/pkg/logx"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const requestIDHeader = "X-Request-ID"

func Logger() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		requestID := ensureRequestID(ctx)
		reqCtx := logx.TagContext(ctx.Request.Context(), "request")
		reqCtx = logx.TraceIdContext(reqCtx, requestID)
		ctx.Request = ctx.Request.WithContext(reqCtx)
		start := time.Now()
		ctx.Next()
		spent := time.Since(start)
		logx.WithContext(ctx.Request.Context()).WithFields(logx.Fields{
			"client":  ctx.ClientIP(),
			"method":  ctx.Request.Method,
			"status":  ctx.Writer.Status(),
			"latency": spent.Truncate(time.Microsecond).String(),
			"path":    ctx.Request.URL.Path,
		}).Info("request completed")
	}
}

func isValidRequestID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '_' || ch == '-') {
			return false
		}
	}
	return true
}

func ensureRequestID(ctx *gin.Context) string {
	// request_id 是前端、网关、operation_log 和应用日志之间的最小串联键。
	// 输入前置条件：调用方可通过 X-Request-ID 传入已有链路 ID；为空或含非法控制字符时由后端重新生成。
	requestID := strings.TrimSpace(ctx.GetHeader(requestIDHeader))
	if !isValidRequestID(requestID) {
		requestID = newRequestID()
		ctx.Request.Header.Set(requestIDHeader, requestID)
	}
	ctx.Header(requestIDHeader, requestID)
	return requestID
}

func newRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("%d", time.Now().UnixNano())
}

// Recovery 捕获 panic，记录堆栈并返回统一 500 错误，避免进程崩溃。
func Recovery() gin.HandlerFunc {
	return gin.CustomRecovery(func(c *gin.Context, recovered interface{}) {
		logx.WithContext(c.Request.Context()).Errorf("panic recovered: %v", recovered)
		common.ErrorResponse(c, http.StatusInternalServerError, "internal server error", nil)
	})
}
