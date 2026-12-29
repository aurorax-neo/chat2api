package auth

import (
	"chat2api/app/common"
	"chat2api/app/store"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// ValidateEmail 校验纯邮箱地址并拒绝任何控制字符（防 SMTP 头注入）。
func ValidateEmail(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\x00") {
		return "", fmt.Errorf("invalid email address")
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || !strings.EqualFold(addr.Address, trimmed) || !strings.Contains(addr.Address, "@") {
		return "", fmt.Errorf("invalid email address")
	}
	return strings.ToLower(addr.Address), nil
}

func containsHeaderInjection(s string) bool {
	return strings.ContainsAny(s, "\r\n\x00")
}

func SendSMTPMail(cfg store.SystemSettings, to, subject, body string) error {
	cleanTo, err := ValidateEmail(to)
	if err != nil {
		return err
	}
	if containsHeaderInjection(subject) || containsHeaderInjection(cfg.SMTPFromName) {
		return fmt.Errorf("invalid email header characters")
	}
	host := strings.TrimSpace(cfg.SMTPHost)
	if host == "" {
		return fmt.Errorf("SMTP host is not configured")
	}
	port := cfg.SMTPPort
	if port <= 0 {
		port = 587
	}
	fromEmail := strings.TrimSpace(cfg.SMTPFromEmail)
	if fromEmail == "" {
		fromEmail = strings.TrimSpace(cfg.SMTPUsername)
	}
	fromEmail, err = ValidateEmail(fromEmail)
	if err != nil {
		return fmt.Errorf("invalid SMTP from email")
	}
	to = cleanTo
	fromHeader := fromEmail
	if name := strings.TrimSpace(cfg.SMTPFromName); name != "" {
		fromHeader = fmt.Sprintf("%s <%s>", name, fromEmail)
	}
	msg := strings.Join([]string{
		"From: " + fromHeader,
		"To: " + to,
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		body,
	}, "\r\n")

	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	var auth smtp.Auth
	if strings.TrimSpace(cfg.SMTPUsername) != "" {
		auth = smtp.PlainAuth("", cfg.SMTPUsername, cfg.SMTPPassword, host)
	}

	dialer := &net.Dialer{Timeout: 10 * time.Second}
	safeDial := common.SafeDialContext(dialer)
	dialCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var client *smtp.Client
	if port == 465 && cfg.SMTPUseTLS {
		rawConn, err := safeDial(dialCtx, "tcp", addr)
		if err != nil {
			return fmt.Errorf("smtp tls dial failed: %w", err)
		}
		tlsConn := tls.Client(rawConn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
		if err := tlsConn.HandshakeContext(dialCtx); err != nil {
			_ = rawConn.Close()
			return fmt.Errorf("smtp tls handshake failed: %w", err)
		}
		client, err = smtp.NewClient(tlsConn, host)
		if err != nil {
			_ = tlsConn.Close()
			return err
		}
	} else {
		conn, err := safeDial(dialCtx, "tcp", addr)
		if err != nil {
			return fmt.Errorf("smtp dial failed: %w", err)
		}
		client, err = smtp.NewClient(conn, host)
		if err != nil {
			_ = conn.Close()
			return err
		}
		if cfg.SMTPUseTLS {
			ok, _ := client.Extension("STARTTLS")
			if !ok {
				_ = client.Close()
				return fmt.Errorf("smtp server does not support STARTTLS while smtp_use_tls is enabled")
			}
			if err := client.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
				_ = client.Close()
				return fmt.Errorf("smtp starttls failed: %w", err)
			}
		}
	}
	defer func() { _ = client.Close() }()

	if auth != nil {
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth failed: %w", err)
		}
	}
	if err := client.Mail(fromEmail); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(msg)); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}
