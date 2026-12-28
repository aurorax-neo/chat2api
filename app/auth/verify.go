package auth

import (
	"chat2api/app/store"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"time"
)

const (
	verifyCodeCooldown = 60 * time.Second
	verifyCodeTTL      = 10 * time.Minute
)

var sendMailFunc = SendSMTPMail

func hashVerifyCode(code string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(code)))
	return hex.EncodeToString(sum[:])
}

func generateSixDigitCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return fmt.Sprintf("%06d", time.Now().UnixNano()%1000000)
	}
	return fmt.Sprintf("%06d", n.Int64())
}

func GenerateAndSendVerifyCode(st *store.Store, email, purpose string) (int, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || !strings.Contains(email, "@") {
		return 0, fmt.Errorf("invalid email address")
	}
	if last := st.LastVerifyCodeTime(email, purpose); !last.IsZero() {
		if elapsed := time.Since(last); elapsed < verifyCodeCooldown {
			rem := int((verifyCodeCooldown - elapsed).Seconds()) + 1
			return rem, fmt.Errorf("please wait %d seconds before requesting another code", rem)
		}
	}
	code := generateSixDigitCode()
	cfg := st.GetSystemSettings()
	siteName := cfg.SiteName
	if strings.TrimSpace(siteName) == "" {
		siteName = "Chat2API"
	}
	subject := fmt.Sprintf("[%s] 邮箱验证码", siteName)
	action := "注册账号"
	if purpose == "reset_password" {
		action = "重置密码"
	}
	body := fmt.Sprintf("您好，\r\n\r\n您正在 %s 进行%s操作，您的验证码为：\r\n\r\n%s\r\n\r\n验证码 10 分钟内有效，请勿泄露给他人。", siteName, action, code)
	if err := sendMailFunc(cfg, email, subject, body); err != nil {
		return 0, err
	}
	if err := st.SaveVerifyCode(email, purpose, hashVerifyCode(code), time.Now().Add(verifyCodeTTL)); err != nil {
		return 0, err
	}
	return int(verifyCodeCooldown.Seconds()), nil
}

func VerifyAndConsumeCode(st *store.Store, email, purpose, code string) bool {
	if st == nil || strings.TrimSpace(code) == "" {
		return false
	}
	return st.ConsumeVerifyCode(email, purpose, hashVerifyCode(code))
}
