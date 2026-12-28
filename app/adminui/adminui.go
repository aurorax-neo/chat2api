// Package adminui 提供服务内置的 React 管理控制台静态资源（go:embed，构建产物来自 web/admin）。
package adminui

import (
	"embed"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
)

//go:embed static/*
var staticFS embed.FS

// Index 返回控制台单页应用入口。
func Index(c *gin.Context) {
	data, err := staticFS.ReadFile("static/index.html")
	if err != nil {
		c.String(http.StatusInternalServerError, "admin ui missing")
		return
	}
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, "text/html; charset=utf-8", data)
}

// Asset 返回 vite 构建产物（app.js / app.css 等）。
func Asset(c *gin.Context) {
	name := path.Base(strings.TrimSpace(c.Param("file")))
	if name == "" || name == "." || name == "/" {
		c.Status(http.StatusNotFound)
		return
	}
	data, err := staticFS.ReadFile("static/" + name)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	ctype := "application/octet-stream"
	switch path.Ext(name) {
	case ".js":
		ctype = "application/javascript; charset=utf-8"
	case ".css":
		ctype = "text/css; charset=utf-8"
	case ".html":
		ctype = "text/html; charset=utf-8"
	case ".svg":
		ctype = "image/svg+xml"
	}
	// vite 产物文件名带内容 hash（app.js 为固定名，开发期禁用缓存）
	if name == "app.js" || name == "app.css" {
		c.Header("Cache-Control", "no-cache")
	} else {
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
	}
	c.Data(http.StatusOK, ctype, data)
}
