package router

import (
	"chat2api/app/conf"
	"chat2api/app/middleware"
	"chat2api/app/service"
	"chat2api/app/webui"
	"chat2api/pkg/logx"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type routerRuntime struct {
	mu     sync.Mutex
	Engine *gin.Engine
	Server *http.Server
}

var runtime = &routerRuntime{}

const defaultHTTPShutdownTimeout = 10 * time.Second

func Init(ctx context.Context) func(ctx context.Context) {
	runtime.Engine = NewEngine()
	appConf := conf.GetApp()

	runtime.Server = &http.Server{
		Addr:              fmt.Sprintf("%v:%v", appConf.Bind, appConf.Port),
		Handler:           runtime.Engine,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		logx.WithContext(ctx).Infof("httpServer started on http://%v:%v", appConf.Bind, appConf.Port)
		err := runtime.Server.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logx.WithContext(ctx).Fatalf("httpServer start error: %v", err)
		}
	}()

	return func(ctx context.Context) {
		logx.WithContext(ctx).Infof("http server is shutting down...")
		server := runtime.Server
		if server != nil {
			shutdownCtx, cancel := context.WithTimeout(ctx, defaultHTTPShutdownTimeout)
			defer cancel()
			if err := server.Shutdown(shutdownCtx); err != nil &&
				!errors.Is(err, http.ErrServerClosed) &&
				!errors.Is(err, context.Canceled) {
				logx.WithContext(ctx).Errorf("http server shutdown error: %v", err)
			}
		}
		runtime.Server = nil
		logx.WithContext(ctx).Infof("http server is shutting down complete")
		runtime.Engine = nil
	}
}

func sanitizeTrustedProxies(raw []string) []string {
	valid := make([]string, 0, len(raw))
	for _, entry := range raw {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			if _, _, err := net.ParseCIDR(entry); err != nil {
				logx.WithContext(context.Background()).Warnf("ignoring invalid trusted_proxies CIDR %q: %v", entry, err)
				continue
			}
		} else if net.ParseIP(entry) == nil {
			logx.WithContext(context.Background()).Warnf("ignoring invalid trusted_proxies IP %q", entry)
			continue
		}
		valid = append(valid, entry)
	}
	return valid
}

func NewEngine() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()
	if trusted := sanitizeTrustedProxies(conf.GetApp().EffectiveTrustedProxies()); len(trusted) > 0 {
		_ = engine.SetTrustedProxies(trusted)
	} else {
		_ = engine.SetTrustedProxies(nil)
	}
	engine.Use(middleware.Recovery())
	engine.Use(middleware.Logger())
	engine.Use(middleware.V1Cors)

	engine.NoRoute(func(c *gin.Context) {
		service.RespError(c, http.StatusNotFound, "route not found")
	})
	engine.NoMethod(func(c *gin.Context) {
		service.RespError(c, http.StatusMethodNotAllowed, "method not allowed")
	})

	// 公共健康检查与基础端点
	engine.GET("/health", service.Health)
	engine.HEAD("/health", service.Health)
	engine.GET("/ping", Ping)
	engine.GET("/setup/status", service.SetupStatus)
	engine.GET("/favicon.ico", Favicon)
	engine.GET("/favicon.png", Favicon)

	// ─── sub2api 对齐管理 API (/api/v1/*) ─────────────────────────────────────
	apiV1 := engine.Group("/api/v1")
	apiV1.Use(middleware.APIBodyLimit())
	{
		apiV1.GET("/settings/public", service.GetPublicSettings)

		// 认证路由（邮箱+密码 / JWT + Refresh Token，不含 API Key 登录）
		authG := apiV1.Group("/auth")
		{
			authG.POST("/register", middleware.AuthRateLimit("register", 5, time.Minute), service.V1AuthRegister)
			authG.POST("/login", middleware.AuthRateLimit("login", 20, time.Minute), service.V1AuthLogin)
			authG.POST("/refresh", middleware.AuthRateLimit("refresh", 25, time.Minute), service.V1AuthRefresh)
			authG.POST("/logout", service.V1AuthLogout)
			authG.POST("/send-verify-code", middleware.AuthRateLimit("send-verify-code", 5, time.Minute), service.V1AuthSendVerifyCode)
			authG.POST("/validate-promo-code", middleware.AuthRateLimit("validate-promo", 10, time.Minute), service.V1AuthValidatePromoCode)
			authG.POST("/validate-invitation-code", middleware.AuthRateLimit("validate-invite", 10, time.Minute), service.V1AuthValidateInvitationCode)
			authG.POST("/forgot-password", middleware.AuthRateLimit("forgot-password", 5, time.Minute), service.V1AuthForgotPassword)
			authG.POST("/reset-password", middleware.AuthRateLimit("reset-password", 10, time.Minute), service.V1AuthResetPassword)
			authG.GET("/me", middleware.JWTAuth, service.V1AuthMe)
		}

		// 普通登录用户自助 API
		authed := apiV1.Group("")
		authed.Use(middleware.JWTAuth)
		{
			authed.GET("/user/profile", service.V1UserGetProfile)
			authed.PUT("/user/profile", service.V1UserUpdateProfile)
			authed.PUT("/user/password", service.V1UserChangePassword)

			authed.GET("/keys", service.V1UserListKeys)
			authed.GET("/keys/:id", service.V1UserGetKey)
			authed.POST("/keys", service.V1UserCreateKey)
			authed.PUT("/keys/:id", service.V1UserUpdateKey)
			authed.DELETE("/keys/:id", service.V1UserDeleteKey)

			authed.GET("/groups/available", service.V1UserAvailableGroups)

			authed.GET("/usage", service.V1UserUsageList)
			authed.GET("/usage/stats", service.V1UserUsageStats)
			authed.GET("/usage/dashboard/stats", service.V1UserDashboardStats)
			authed.GET("/usage/dashboard/trend", service.V1UserDashboardTrend)
			authed.GET("/usage/dashboard/models", service.V1UserDashboardModels)

			authed.GET("/subscriptions", service.V1UserSubscriptions)
			authed.GET("/subscriptions/active", service.V1UserActiveSubscriptions)
			authed.GET("/subscriptions/summary", service.V1UserSubscriptionSummary)

			authed.POST("/redeem", service.V1UserRedeem)
			authed.GET("/redeem/history", service.V1UserRedeemHistory)
		}

		// 管理员控制台 API (/api/v1/admin/*)
		adm := apiV1.Group("/admin")
		adm.Use(middleware.AdminAuth)
		adm.Use(middleware.AdminAudit)
		{
			// Dashboard
			adm.GET("/dashboard/stats", service.V1AdminDashboardStats)
			adm.GET("/dashboard/realtime", service.V1AdminDashboardRealtime)
			adm.GET("/dashboard/trend", service.V1AdminDashboardTrend)
			adm.GET("/dashboard/models", service.V1AdminDashboardModels)
			adm.GET("/dashboard/groups", service.V1AdminDashboardGroups)
			adm.GET("/dashboard/health", service.V1AdminDashboardHealth)

			// Users
			adm.GET("/users", service.V1AdminListUsers)
			adm.POST("/users", service.V1AdminCreateUser)
			adm.POST("/users/batch-disable", service.V1AdminBatchDisableUsers)
			adm.GET("/users/:id", service.V1AdminGetUser)
			adm.PUT("/users/:id", service.V1AdminUpdateUser)
			adm.DELETE("/users/:id", service.V1AdminDeleteUser)
			adm.POST("/users/:id/balance", service.V1AdminAdjustUserBalance)
			adm.GET("/users/:id/api-keys", service.V1AdminGetUserAPIKeys)
			adm.GET("/users/:id/usage", service.V1AdminGetUserUsage)
			adm.GET("/users/:id/subscriptions", service.V1AdminGetUserSubscriptions)

			// Groups
			adm.GET("/groups", service.V1AdminListGroups)
			adm.GET("/groups/all", service.V1AdminListAllGroups)
			adm.POST("/groups", service.V1AdminCreateGroup)
			adm.PUT("/groups/sort-order", service.V1AdminUpdateGroupSortOrder)
			adm.GET("/groups/:id", service.V1AdminGetGroup)
			adm.PUT("/groups/:id", service.V1AdminUpdateGroup)
			adm.DELETE("/groups/:id", service.V1AdminDeleteGroup)
			adm.GET("/groups/:id/stats", service.V1AdminGroupStats)
			adm.GET("/groups/:id/api-keys", service.V1AdminGroupAPIKeys)

			// Accounts
			adm.GET("/accounts", service.V1AdminListAccounts)
			adm.POST("/accounts", service.V1AdminCreateAccount)
			adm.POST("/accounts/import", service.V1AdminImportAccounts)
			adm.POST("/accounts/batch-delete", service.V1AdminBatchDeleteAccounts)
			adm.POST("/accounts/batch-update", service.V1AdminBatchUpdateAccounts)
			adm.GET("/accounts/:id", service.V1AdminGetAccount)
			adm.PUT("/accounts/:id", service.V1AdminUpdateAccount)
			adm.DELETE("/accounts/:id", service.V1AdminDeleteAccount)
			adm.POST("/accounts/:id/test", service.V1AdminTestAccount)
			adm.POST("/accounts/:id/refresh", service.V1AdminRefreshAccount)
			adm.POST("/accounts/:id/clear-error", service.V1AdminClearAccountError)
			adm.POST("/accounts/:id/clear-rate-limit", service.V1AdminClearAccountRateLimit)
			adm.POST("/accounts/:id/schedulable", service.V1AdminSetAccountSchedulable)

			// Proxies
			adm.GET("/proxies", service.V1AdminListProxies)
			adm.GET("/proxies/all", service.V1AdminListAllProxies)
			adm.POST("/proxies", service.V1AdminCreateProxy)
			adm.POST("/proxies/batch", service.V1AdminBatchCreateProxies)
			adm.POST("/proxies/batch-delete", service.V1AdminBatchDeleteProxies)
			adm.GET("/proxies/:id", service.V1AdminGetProxy)
			adm.PUT("/proxies/:id", service.V1AdminUpdateProxy)
			adm.DELETE("/proxies/:id", service.V1AdminDeleteProxy)
			adm.POST("/proxies/:id/test", service.V1AdminTestProxy)
			adm.GET("/proxies/:id/accounts", service.V1AdminGetProxyAccounts)

			// API Keys
			adm.GET("/api-keys", service.V1AdminListAPIKeys)
			adm.POST("/api-keys", service.V1AdminCreateAPIKey)
			adm.PUT("/api-keys/:id", service.V1AdminUpdateAPIKey)
			adm.DELETE("/api-keys/:id", service.V1AdminDeleteAPIKey)
			adm.POST("/api-keys/:id/reset", service.V1AdminResetAPIKey)

			// Subscriptions
			adm.GET("/subscriptions", service.V1AdminListSubscriptions)
			adm.POST("/subscriptions/assign", service.V1AdminAssignSubscription)
			adm.POST("/subscriptions/:id/extend", service.V1AdminExtendSubscription)
			adm.POST("/subscriptions/:id/reset-quota", service.V1AdminResetSubscriptionQuota)
			adm.POST("/subscriptions/:id/revoke", service.V1AdminRevokeSubscription)
			adm.POST("/subscriptions/:id/restore", service.V1AdminRestoreSubscription)

			// Redeem & Promo Codes
			adm.GET("/redeem-codes", service.V1AdminListRedeemCodes)
			adm.GET("/redeem-codes/stats", service.V1AdminRedeemCodeStats)
			adm.POST("/redeem-codes/generate", service.V1AdminGenerateRedeemCodes)
			adm.GET("/redeem-codes/export", service.V1AdminExportRedeemCodes)
			adm.POST("/redeem-codes/batch-delete", service.V1AdminBatchDeleteRedeemCodes)
			adm.POST("/redeem-codes/:id/expire", service.V1AdminExpireRedeemCode)
			adm.DELETE("/redeem-codes/:id", service.V1AdminDeleteRedeemCode)

			adm.GET("/promo-codes", service.V1AdminListPromoCodes)
			adm.POST("/promo-codes", service.V1AdminCreatePromoCode)
			adm.PUT("/promo-codes/:id", service.V1AdminUpdatePromoCode)
			adm.DELETE("/promo-codes/:id", service.V1AdminDeletePromoCode)

			// Usage, Monitors, Moderation, Audits
			adm.GET("/usage", service.V1AdminListUsage)
			adm.GET("/usage/stats", service.V1AdminUsageStats)

			adm.GET("/monitors", service.V1AdminListMonitors)
			adm.POST("/monitors", service.V1AdminCreateMonitor)
			adm.PUT("/monitors/:id", service.V1AdminUpdateMonitor)
			adm.DELETE("/monitors/:id", service.V1AdminDeleteMonitor)
			adm.POST("/monitors/:id/check", service.V1AdminCheckMonitor)

			adm.GET("/moderation", service.V1AdminListModeration)
			adm.POST("/moderation", service.V1AdminCreateModeration)
			adm.PUT("/moderation/:id", service.V1AdminUpdateModeration)
			adm.DELETE("/moderation/:id", service.V1AdminDeleteModeration)

			adm.GET("/audit-logs", service.V1AdminListAuditLogs)

			// Settings & Platforms
			adm.GET("/settings", service.V1AdminGetSettings)
			adm.PUT("/settings", service.V1AdminUpdateSettings)
			adm.POST("/settings/test-smtp", service.V1AdminTestSMTP)
			adm.GET("/settings/platforms", service.V1AdminGetPlatforms)

			// Platform Plugins & CPA Plugin Store
			adm.GET("/plugins", service.V1AdminListPlugins)
			adm.POST("/plugins/install/upload", service.V1AdminInstallPluginUpload)
			adm.POST("/plugins/install/url", service.V1AdminInstallPluginURL)
			adm.POST("/plugins/install/remote", service.V1AdminInstallPluginRemote)
			adm.POST("/plugins/:id/enable", service.V1AdminEnablePlugin)
			adm.POST("/plugins/:id/disable", service.V1AdminDisablePlugin)
			adm.POST("/plugins/:id/reload", service.V1AdminReloadPlugin)
			adm.PUT("/plugins/:id/config", service.V1AdminUpdatePluginConfig)
			adm.GET("/plugins/:id/logs", service.V1AdminGetPluginLogs)
			adm.DELETE("/plugins/:id", service.V1AdminUninstallPlugin)

			adm.GET("/plugin-store", service.V1AdminListPluginStore)
			adm.POST("/plugin-store/:id/install", service.V1AdminInstallStorePlugin)
		}
	}

	// 兼容旧版免鉴权 token 用量查询
	engine.GET("/api/usage/token", service.TokenUsage)
	engine.GET("/api/usage/token/", service.TokenUsage)

	// ─── AI 网关 (/v1/*) ─────────────────────────────────────────────────────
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

	// 挂载嵌入式 Vue 3 前端 SPA（同时保持 /api/* 与 /v1/* 的 JSON 404）
	webui.RegisterSPA(engine)

	return engine
}

func HandlerGinEngine(w http.ResponseWriter, r *http.Request) {
	runtime.mu.Lock()
	if runtime.Engine == nil {
		runtime.Engine = NewEngine()
	}
	eng := runtime.Engine
	runtime.mu.Unlock()
	eng.ServeHTTP(w, r)
}

func Ping(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message": "pong",
	})
}

func Favicon(c *gin.Context) {
	c.Status(http.StatusNoContent)
}
