package router

import (
	"chat2api/app/common"
	"chat2api/app/conf"
	"chat2api/app/middleware"
	"chat2api/app/service"
	"fmt"
	"html"
	"net/http"
	"path"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

const vercelPathQueryKey = "__vercel_path"

// NormalizeVercelRequest 兼容 Vercel rewrites 将请求转发到 /api/index?__vercel_path=/... 的路径改写，
// 同时剥离内部查询参数，保留客户端原始查询参数与直接路径透传行为。
func NormalizeVercelRequest(r *http.Request) {
	if r == nil || r.URL == nil {
		return
	}
	isEntryPath := r.URL.Path == "/api/index" || r.URL.Path == "/api/index.go"
	rawQuery := r.URL.RawQuery
	hasInternalParam := strings.Contains(rawQuery, vercelPathQueryKey+"=")

	if isEntryPath {
		target := "/"
		if hasInternalParam {
			q := r.URL.Query()
			if vals := q[vercelPathQueryKey]; len(vals) > 0 {
				if rawTarget := strings.TrimSpace(vals[len(vals)-1]); rawTarget != "" {
					target = path.Clean("/" + strings.TrimPrefix(rawTarget, "/"))
				}
			}
			q.Del(vercelPathQueryKey)
			r.URL.RawQuery = q.Encode()
		}
		r.URL.Path = target
		r.URL.RawPath = ""
		if r.RequestURI != "" {
			r.RequestURI = r.URL.RequestURI()
		}
		return
	}

	if hasInternalParam {
		q := r.URL.Query()
		q.Del(vercelPathQueryKey)
		r.URL.RawQuery = q.Encode()
		if r.RequestURI != "" {
			r.RequestURI = r.URL.RequestURI()
		}
	}
}

var (
	serverlessMu     sync.Mutex
	serverlessEngine *gin.Engine
)

const serverlessDisabledMsg = "management console and /api/v1/* are disabled in Vercel stateless mode; use /v1/* gateway endpoints with AUTH_TOKENS or deploy Docker/binary for full admin management"

func serverlessSecurityHeaders(c *gin.Context) {
	h := c.Writer.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	c.Next()
}

func serverlessHealth(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{
		"status":  "ok",
		"mode":    "vercel-serverless",
		"version": common.AppVersion(),
	})
}

func serverlessAdminDisabled(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusServiceUnavailable, gin.H{
		"code":    http.StatusServiceUnavailable,
		"message": serverlessDisabledMsg,
	})
}

func serverlessIndex(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if conf.HideServerlessIndex() {
		c.JSON(http.StatusNotFound, gin.H{
			"code":    http.StatusNotFound,
			"message": "not found",
		})
		return
	}

	version := common.AppVersion()
	accept := strings.ToLower(c.GetHeader("Accept"))
	if strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html") {
		c.JSON(http.StatusOK, gin.H{
			"service":       "chat2api",
			"mode":          "vercel-serverless",
			"version":       version,
			"admin_console": false,
			"auth_required": true,
			"endpoints": []string{
				"/v1/responses",
				"/v1/chat/completions",
				"/v1/models",
				"/v1/models/catalog",
				"/v1/images/generations",
				"/v1/images/edits",
				"/health",
			},
		})
		return
	}

	page := fmt.Sprintf(`<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width,initial-scale=1" />
  <meta name="robots" content="noindex,nofollow" />
  <title>chat2api · Serverless Gateway</title>
  <style>
    :root { color-scheme: light dark; --bg:#f8fafc; --card:#ffffff; --fg:#0f172a; --muted:#475569; --border:#e2e8f0; --accent:#0f766e; --pill:#ecfdf5; }
    @media (prefers-color-scheme: dark) {
      :root { --bg:#0b1120; --card:#111827; --fg:#f1f5f9; --muted:#94a3b8; --border:#1e293b; --accent:#2dd4bf; --pill:#042f2e; }
    }
    * { box-sizing:border-box; }
    body { margin:0; min-height:100vh; display:flex; align-items:center; justify-content:center; padding:24px; background:var(--bg); color:var(--fg); font:14px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif; }
    .card { width:100%%; max-width:560px; background:var(--card); border:1px solid var(--border); border-radius:16px; padding:28px; box-shadow:0 8px 30px rgba(0,0,0,.06); }
    .head { display:flex; align-items:center; justify-content:space-between; gap:12px; margin-bottom:14px; }
    h1 { margin:0; font-size:20px; letter-spacing:-.02em; }
    .badge { font-size:12px; font-weight:600; color:var(--accent); background:var(--pill); border:1px solid var(--border); border-radius:999px; padding:3px 10px; }
    p { margin:0 0 14px; color:var(--muted); }
    ul { margin:0 0 16px; padding:0; list-style:none; border:1px solid var(--border); border-radius:10px; overflow:hidden; }
    li { padding:9px 14px; border-bottom:1px solid var(--border); font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:13px; display:flex; justify-content:space-between; gap:12px; }
    li:last-child { border-bottom:none; }
    .m { color:var(--accent); font-weight:600; }
    .note { font-size:12px; color:var(--muted); padding-top:12px; border-top:1px solid var(--border); }
    code { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:12px; }
  </style>
</head>
<body>
  <main class="card">
    <div class="head">
      <h1>chat2api</h1>
      <span class="badge">Vercel Stateless · %s</span>
    </div>
    <p>当前实例运行在无状态 Serverless 网关模式，仅开放需 Bearer 鉴权的 AI 网关接口，管理后台已禁用。</p>
    <ul>
      <li><span>/v1/responses</span><span class="m">POST</span></li>
      <li><span>/v1/chat/completions</span><span class="m">POST</span></li>
      <li><span>/v1/models · /v1/models/catalog</span><span class="m">GET</span></li>
      <li><span>/v1/images/generations · /edits</span><span class="m">POST</span></li>
      <li><span>/health</span><span class="m">GET</span></li>
    </ul>
    <div class="note">
      所有 <code>/v1/*</code> 请求均需携带 <code>Authorization: Bearer &lt;AUTH_TOKEN&gt;</code>；未配置 <code>AUTH_TOKENS</code> 时默认拒绝全部请求（Fail-Closed）。如需完整多用户控制台与插件中心，请使用 Docker 或独立二进制部署。
    </div>
  </main>
</body>
</html>`, html.EscapeString(version))

	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(page))
}

// NewServerlessEngine 构建面向 Vercel 等无状态 Serverless 平台的轻量安全引擎：
// - 不挂载 SQLite 管理后台与 Vue 3 登录页，避免只读文件系统报错与攻击面暴露
// - /v1/* 保持完整 AI 网关能力与 Fail-Closed Bearer 鉴权
// - 统一附加防索引与安全响应头
func NewServerlessEngine() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()
	if trusted := sanitizeTrustedProxies(conf.GetApp().EffectiveTrustedProxies()); len(trusted) > 0 {
		_ = engine.SetTrustedProxies(trusted)
	} else {
		_ = engine.SetTrustedProxies(nil)
	}
	engine.Use(middleware.Recovery())
	engine.Use(middleware.Logger())
	engine.Use(serverlessSecurityHeaders)
	engine.Use(middleware.V1Cors)

	engine.GET("/", serverlessIndex)
	engine.HEAD("/", serverlessIndex)
	engine.GET("/health", serverlessHealth)
	engine.HEAD("/health", serverlessHealth)
	engine.GET("/ping", Ping)
	engine.GET("/favicon.ico", Favicon)
	engine.GET("/favicon.png", Favicon)
	engine.GET("/robots.txt", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte("User-agent: *\nDisallow: /\n"))
	})

	// 显式关闭无状态环境下不可用的管理接口与免鉴权旧端点
	engine.Any("/setup/status", serverlessAdminDisabled)
	engine.Any("/api/usage/token", serverlessAdminDisabled)
	engine.Any("/api/usage/token/", serverlessAdminDisabled)
	engine.Any("/api/v1", serverlessAdminDisabled)
	engine.Any("/api/v1/*any", serverlessAdminDisabled)

	// AI 网关 (/v1/*)
	v1Router := engine.Group("/v1")
	v1Router.Use(middleware.MaxBodyBytes(32 << 20))
	v1Router.Use(middleware.V1Auth)
	{
		v1Router.GET("/accTokens", service.AccTokens)
		v1Router.GET("/usage", service.Usage)
		v1Router.GET("/dashboard/billing/usage", service.Usage)
		v1Router.GET("/dashboard/billing/subscription", service.BillingSubscription)
		v1Router.POST("/images/generations", service.ImagesGenerations)
		v1Router.POST("/images/edits", service.ImagesEdits)
		v1Router.GET("/models", service.Models)
		v1Router.GET("/models/catalog", service.ModelsCodexCatalog)
		v1Router.POST("/chat/completions", service.Completions)
		v1Router.POST("/responses", service.Responses)
	}

	engine.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path
		if p == "/v1" || strings.HasPrefix(p, "/v1/") {
			c.JSON(http.StatusNotFound, gin.H{
				"error": gin.H{
					"message": "route not found",
					"type":    "invalid_request_error",
					"code":    "not_found",
				},
			})
			return
		}
		service.RespError(c, http.StatusNotFound, "route not found")
	})
	engine.NoMethod(func(c *gin.Context) {
		service.RespError(c, http.StatusMethodNotAllowed, "method not allowed")
	})

	return engine
}

// HandlerServerlessGinEngine 供 Vercel Serverless 入口复用单例无状态 Gin 引擎。
func HandlerServerlessGinEngine(w http.ResponseWriter, r *http.Request) {
	serverlessMu.Lock()
	if serverlessEngine == nil {
		serverlessEngine = NewServerlessEngine()
	}
	eng := serverlessEngine
	serverlessMu.Unlock()
	eng.ServeHTTP(w, r)
}
