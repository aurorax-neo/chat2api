package webui

import (
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

//go:embed all:dist
var distFS embed.FS

func isAPIPath(p string) bool {
	return p == "/api" || strings.HasPrefix(p, "/api/") ||
		p == "/v1" || strings.HasPrefix(p, "/v1/")
}

func isStaticAssetPath(p string) bool {
	return strings.HasPrefix(p, "/assets/") || strings.HasPrefix(p, "/static/")
}

// RegisterSPA 挂载嵌入式 Vue 3 前端静态资源与 HTML5 History 回退路由。
// 保留 /api/* 与 /v1/* 未知路径的 JSON 404 响应，拒绝路径穿越攻击。
func RegisterSPA(engine *gin.Engine) {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return
	}
	indexBytes, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		return
	}

	serveIndex := func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Data(http.StatusOK, "text/html; charset=utf-8", indexBytes)
	}

	serveFile := func(c *gin.Context, rel string, immutable bool) bool {
		if !fs.ValidPath(rel) {
			return false
		}
		info, err := fs.Stat(sub, rel)
		if err != nil || info.IsDir() {
			return false
		}
		data, err := fs.ReadFile(sub, rel)
		if err != nil {
			return false
		}
		ct := mime.TypeByExtension(filepath.Ext(rel))
		if ct == "" {
			ct = http.DetectContentType(data)
		}
		if immutable {
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			c.Header("Cache-Control", "public, max-age=3600")
		}
		c.Data(http.StatusOK, ct, data)
		return true
	}

	engine.GET("/", serveIndex)
	engine.HEAD("/", serveIndex)

	engine.NoRoute(func(c *gin.Context) {
		rawPath := c.Request.URL.Path
		if strings.Contains(rawPath, "..") || strings.Contains(rawPath, "\\") {
			c.JSON(http.StatusNotFound, gin.H{"code": http.StatusNotFound, "message": "not found"})
			return
		}

		clean := path.Clean("/" + rawPath)
		if clean == "/v1" || strings.HasPrefix(clean, "/v1/") {
			c.JSON(http.StatusNotFound, gin.H{
				"error": gin.H{
					"message": "route not found",
					"type":    "invalid_request_error",
					"code":    "not_found",
				},
			})
			return
		}
		if isAPIPath(clean) {
			c.JSON(http.StatusNotFound, gin.H{"code": http.StatusNotFound, "message": "route not found"})
			return
		}

		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			c.JSON(http.StatusNotFound, gin.H{"code": http.StatusNotFound, "message": "route not found"})
			return
		}

		rel := strings.TrimPrefix(clean, "/")
		if rel != "" && rel != "." {
			if serveFile(c, rel, isStaticAssetPath(clean)) {
				return
			}
			// 静态资源路径不存在时返回 404，不回退 HTML
			if isStaticAssetPath(clean) || strings.Contains(path.Base(clean), ".") {
				c.JSON(http.StatusNotFound, gin.H{"code": http.StatusNotFound, "message": "asset not found"})
				return
			}
		}

		serveIndex(c)
	})
}
