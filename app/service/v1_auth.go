package service

import (
	"chat2api/app/auth"
	"chat2api/app/middleware"
	"chat2api/app/store"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

func appVersion() string {
	if raw, err := os.ReadFile("version.txt"); err == nil {
		if v := strings.TrimSpace(string(raw)); v != "" {
			return v
		}
	}
	return "v1.1.0"
}

// Health 健康检查（对齐 sub2api /health）。
func Health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// SetupStatus 初始化状态（自动引导模式下固定返回已完成）。
func SetupStatus(c *gin.Context) {
	RespSuccess(c, gin.H{
		"needs_setup": false,
		"step":        "completed",
	})
}

// GetPublicSettings 返回公开站点及注册表单配置（无需认证）。
func GetPublicSettings(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	RespSuccess(c, st.GetSystemSettings().Public(appVersion()))
}

func emailMatchesSuffixWhitelist(email string, whitelist []string) bool {
	if len(whitelist) == 0 {
		return true
	}
	parts := strings.Split(strings.ToLower(strings.TrimSpace(email)), "@")
	if len(parts) != 2 {
		return false
	}
	domain := parts[1]
	for _, allowed := range whitelist {
		allowed = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(allowed)), "@")
		if allowed == "" {
			continue
		}
		if domain == allowed || strings.HasSuffix(domain, "."+allowed) {
			return true
		}
	}
	return false
}

// V1AuthRegister 邮箱注册（完全对齐 sub2api：开关、后缀白名单、Turnstile、邮箱验证码、邀请码、优惠码）。
func V1AuthRegister(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	cfg := st.GetSystemSettings()
	if !cfg.RegistrationEnabled {
		RespError(c, http.StatusForbidden, "registration is currently disabled")
		return
	}
	var req struct {
		Email          string `json:"email"`
		Username       string `json:"username"`
		Password       string `json:"password"`
		VerifyCode     string `json:"verify_code"`
		InvitationCode string `json:"invitation_code"`
		PromoCode      string `json:"promo_code"`
		TurnstileToken string `json:"turnstile_token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	email, err := auth.ValidateEmail(req.Email)
	if err != nil {
		RespError(c, http.StatusBadRequest, "valid email is required")
		return
	}
	if len(req.Password) < 6 || len(req.Password) > 72 {
		RespError(c, http.StatusBadRequest, "password must be between 6 and 72 bytes")
		return
	}
	if !emailMatchesSuffixWhitelist(email, cfg.RegistrationEmailSuffixWhitelist) {
		RespError(c, http.StatusBadRequest, "email domain is not allowed for registration")
		return
	}
	if cfg.TurnstileEnabled {
		if err := auth.VerifyTurnstile(c.Request.Context(), cfg.TurnstileSecretKey, req.TurnstileToken, c.ClientIP()); err != nil {
			RespError(c, http.StatusBadRequest, err.Error())
			return
		}
	}
	// 先校验邮箱唯一性、邀请码和优惠码有效性，避免输入错误时提前烧毁 6 位邮箱验证码。
	if st.FindUserByEmail(email) != nil {
		RespError(c, http.StatusConflict, "email already registered")
		return
	}
	if cfg.InvitationCodeEnabled {
		if _, ierr := st.ValidateInvitationCode(req.InvitationCode); ierr != nil {
			RespError(c, http.StatusBadRequest, ierr.Error())
			return
		}
	}
	if cfg.PromoCodeEnabled && strings.TrimSpace(req.PromoCode) != "" {
		if _, perr := st.ValidatePromoCode(req.PromoCode); perr != nil {
			RespError(c, http.StatusBadRequest, perr.Error())
			return
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		RespError(c, http.StatusBadRequest, "invalid password")
		return
	}
	if cfg.EmailVerifyEnabled {
		if !auth.VerifyAndConsumeCode(st, email, "register", req.VerifyCode) {
			RespError(c, http.StatusBadRequest, "invalid or expired verification code")
			return
		}
	}
	username := strings.TrimSpace(req.Username)
	if username == "" {
		if idx := strings.IndexByte(email, '@'); idx > 0 {
			username = email[:idx]
		}
	}

	tx, err := st.DB().Begin()
	if err != nil {
		RespError(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = tx.Rollback() }()

	promoBonus := 0.0
	if cfg.PromoCodeEnabled && strings.TrimSpace(req.PromoCode) != "" {
		bonus, perr := st.ConsumePromoCodeTx(tx, req.PromoCode)
		if perr != nil {
			RespError(c, http.StatusBadRequest, perr.Error())
			return
		}
		promoBonus = bonus
	}

	now := time.Now().Unix()
	initBalance := cfg.DefaultBalance + promoBonus
	concurrency := cfg.DefaultConcurrency
	if concurrency < 0 {
		concurrency = 5
	}
	res, err := tx.Exec(
		`INSERT INTO users(email, username, password_hash, role, status, balance, concurrency, allowed_groups, token_version, notes, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, '[]', 1, '', ?, ?)`,
		email, username, string(hash), store.RoleUser, store.StatusActive, initBalance, concurrency, now, now,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			RespError(c, http.StatusConflict, "email already registered")
			return
		}
		RespError(c, http.StatusInternalServerError, err.Error())
		return
	}
	userID, _ := res.LastInsertId()

	if cfg.InvitationCodeEnabled {
		if err := st.ConsumeInvitationCodeTx(tx, req.InvitationCode, userID); err != nil {
			RespError(c, http.StatusBadRequest, err.Error())
			return
		}
	}

	if err := tx.Commit(); err != nil {
		RespError(c, http.StatusInternalServerError, err.Error())
		return
	}

	user := st.GetUser(userID)
	pair, err := auth.IssueTokenPair(st, user)
	if err != nil {
		RespError(c, http.StatusInternalServerError, err.Error())
		return
	}
	RespSuccess(c, gin.H{
		"access_token":  pair.AccessToken,
		"refresh_token": pair.RefreshToken,
		"expires_in":    pair.ExpiresIn,
		"token_type":    pair.TokenType,
		"user":          user,
	})
}

// V1AuthLogin 邮箱 + 密码登录（禁止 API Key 登录控制台）。
func V1AuthLogin(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req struct {
		Email          string `json:"email"`
		Password       string `json:"password"`
		TurnstileToken string `json:"turnstile_token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	cfg := st.GetSystemSettings()
	if cfg.TurnstileEnabled {
		if err := auth.VerifyTurnstile(c.Request.Context(), cfg.TurnstileSecretKey, req.TurnstileToken, c.ClientIP()); err != nil {
			RespError(c, http.StatusBadRequest, err.Error())
			return
		}
	}
	user, err := st.AuthenticateEmail(req.Email, req.Password)
	if err != nil {
		RespError(c, http.StatusUnauthorized, err.Error())
		return
	}
	pair, err := auth.IssueTokenPair(st, user)
	if err != nil {
		RespError(c, http.StatusInternalServerError, err.Error())
		return
	}
	RespSuccess(c, gin.H{
		"access_token":  pair.AccessToken,
		"refresh_token": pair.RefreshToken,
		"expires_in":    pair.ExpiresIn,
		"token_type":    pair.TokenType,
		"user":          user,
	})
}

// V1AuthRefresh 使用 Refresh Token 轮换签发新 Token 对。
func V1AuthRefresh(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.RefreshToken) == "" {
		RespError(c, http.StatusBadRequest, "refresh_token is required")
		return
	}
	pair, user, err := auth.RotateRefreshToken(st, req.RefreshToken)
	if err != nil {
		RespError(c, http.StatusUnauthorized, err.Error())
		return
	}
	RespSuccess(c, gin.H{
		"access_token":  pair.AccessToken,
		"refresh_token": pair.RefreshToken,
		"expires_in":    pair.ExpiresIn,
		"token_type":    pair.TokenType,
		"user":          user,
	})
}

// V1AuthLogout 撤销 Refresh Token。
func V1AuthLogout(c *gin.Context) {
	st := store.Get()
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	_ = c.ShouldBindJSON(&req)
	if st != nil && strings.TrimSpace(req.RefreshToken) != "" {
		auth.RevokeRefreshToken(st, req.RefreshToken)
	}
	RespSuccess(c, gin.H{"ok": true})
}

// V1AuthSendVerifyCode 发送注册/重置密码邮箱验证码。
func V1AuthSendVerifyCode(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req struct {
		Email          string `json:"email"`
		Purpose        string `json:"purpose"`
		TurnstileToken string `json:"turnstile_token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	cfg := st.GetSystemSettings()
	if cfg.TurnstileEnabled {
		if err := auth.VerifyTurnstile(c.Request.Context(), cfg.TurnstileSecretKey, req.TurnstileToken, c.ClientIP()); err != nil {
			RespError(c, http.StatusBadRequest, err.Error())
			return
		}
	}
	cleanEmail, err := auth.ValidateEmail(req.Email)
	if err != nil {
		RespError(c, http.StatusBadRequest, "valid email is required")
		return
	}
	purpose := strings.TrimSpace(req.Purpose)
	if purpose == "reset_password" {
		if !cfg.PasswordResetEnabled {
			RespError(c, http.StatusForbidden, "password reset is disabled")
			return
		}
		// 异步发送重置验证码以消除已注册/未注册邮箱的响应时序侧信道
		if st.FindUserByEmail(cleanEmail) != nil {
			go func(target string) {
				_, _ = auth.GenerateAndSendVerifyCode(st, target, "reset_password")
			}(cleanEmail)
		}
		RespSuccess(c, gin.H{"message": "if the email is registered, a verification code has been sent", "countdown": 60})
		return
	}
	purpose = "register"
	if !cfg.RegistrationEnabled || !cfg.EmailVerifyEnabled {
		RespError(c, http.StatusForbidden, "email verification is not enabled")
		return
	}
	if !emailMatchesSuffixWhitelist(cleanEmail, cfg.RegistrationEmailSuffixWhitelist) {
		RespError(c, http.StatusBadRequest, "email domain is not allowed for registration")
		return
	}
	if st.FindUserByEmail(cleanEmail) != nil {
		RespError(c, http.StatusConflict, "email already registered")
		return
	}
	cd, err := auth.GenerateAndSendVerifyCode(st, cleanEmail, purpose)
	if err != nil {
		RespError(c, http.StatusBadRequest, err.Error())
		return
	}
	RespSuccess(c, gin.H{"message": "verification code sent", "countdown": cd})
}

func V1AuthValidatePromoCode(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	p, err := st.ValidatePromoCode(req.Code)
	if err != nil {
		RespError(c, http.StatusBadRequest, err.Error())
		return
	}
	RespSuccess(c, gin.H{"valid": true, "code": p.Code, "bonus_amount": p.BonusAmount})
}

func V1AuthValidateInvitationCode(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	rc, err := st.ValidateInvitationCode(req.Code)
	if err != nil {
		RespError(c, http.StatusBadRequest, err.Error())
		return
	}
	RespSuccess(c, gin.H{"valid": true, "code": rc.Code})
}

func V1AuthForgotPassword(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	cfg := st.GetSystemSettings()
	if !cfg.PasswordResetEnabled {
		RespError(c, http.StatusForbidden, "password reset is disabled")
		return
	}
	var req struct {
		Email          string `json:"email"`
		TurnstileToken string `json:"turnstile_token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if cfg.TurnstileEnabled {
		if err := auth.VerifyTurnstile(c.Request.Context(), cfg.TurnstileSecretKey, req.TurnstileToken, c.ClientIP()); err != nil {
			RespError(c, http.StatusBadRequest, err.Error())
			return
		}
	}
	cleanEmail, err := auth.ValidateEmail(req.Email)
	if err != nil {
		RespError(c, http.StatusBadRequest, "valid email is required")
		return
	}
	if st.FindUserByEmail(cleanEmail) != nil {
		// 异步发信并静默返回通用成功，防止通过响应耗时枚举注册邮箱
		go func(target string) {
			_, _ = auth.GenerateAndSendVerifyCode(st, target, "reset_password")
		}(cleanEmail)
	}
	RespSuccess(c, gin.H{"message": "if the email is registered, a verification code has been sent"})
}

func V1AuthResetPassword(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	cfg := st.GetSystemSettings()
	if !cfg.PasswordResetEnabled {
		RespError(c, http.StatusForbidden, "password reset is disabled")
		return
	}
	var req struct {
		Email          string `json:"email"`
		VerifyCode     string `json:"verify_code"`
		NewPassword    string `json:"new_password"`
		TurnstileToken string `json:"turnstile_token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if cfg.TurnstileEnabled {
		if err := auth.VerifyTurnstile(c.Request.Context(), cfg.TurnstileSecretKey, req.TurnstileToken, c.ClientIP()); err != nil {
			RespError(c, http.StatusBadRequest, err.Error())
			return
		}
	}
	if len(req.NewPassword) < 6 || len(req.NewPassword) > 72 {
		RespError(c, http.StatusBadRequest, "password must be between 6 and 72 bytes")
		return
	}
	if !auth.VerifyAndConsumeCode(st, req.Email, "reset_password", req.VerifyCode) {
		RespError(c, http.StatusBadRequest, "invalid or expired verification code")
		return
	}
	if err := st.ResetPasswordByEmail(req.Email, req.NewPassword); err != nil {
		RespStoreError(c, err)
		return
	}
	RespSuccess(c, gin.H{"message": fmt.Sprintf("password reset for %s", strings.ToLower(strings.TrimSpace(req.Email)))})
}

func V1AuthMe(c *gin.Context) {
	user := middleware.StoreUserFromContext(c)
	if user == nil {
		RespError(c, http.StatusUnauthorized, "not authenticated")
		return
	}
	RespSuccess(c, user)
}
