package store

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"
)

const settingJWTSecret = "jwt_secret"

var defaultSettingsMap = map[string]string{
	"site_name":                           "Chat2API",
	"site_subtitle":                       "AI Subscription to Standard Responses API Gateway",
	"site_logo":                           "",
	"api_base_url":                        "",
	"contact_info":                        "",
	"doc_url":                             "",
	"registration_enabled":                "false",
	"email_verify_enabled":                "false",
	"invitation_code_enabled":             "false",
	"promo_code_enabled":                  "false",
	"password_reset_enabled":              "false",
	"registration_email_suffix_whitelist": "[]",
	"turnstile_enabled":                   "false",
	"turnstile_site_key":                  "",
	"turnstile_secret_key":                "",
	"default_balance":                     "0",
	"default_concurrency":                 "5",
	"default_input_price_per_1m":          "0",
	"default_output_price_per_1m":         "0",
	"image_price_usd":                     "0",
	"smtp_host":                           "",
	"smtp_port":                           "587",
	"smtp_username":                       "",
	"smtp_password":                       "",
	"smtp_from_email":                     "",
	"smtp_from_name":                      "Chat2API",
	"smtp_use_tls":                        "true",
	"plugin_store_url":                    "",
}

func (s *Store) ensureDefaultSettings() error {
	now := time.Now().Unix()
	for k, v := range defaultSettingsMap {
		if _, err := s.db.Exec(`INSERT OR IGNORE INTO settings(key, value, updated_at) VALUES(?, ?, ?)`, k, v, now); err != nil {
			return err
		}
	}
	var secret string
	_ = s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, settingJWTSecret).Scan(&secret)
	if len(strings.TrimSpace(secret)) < 32 {
		envSecret := strings.TrimSpace(os.Getenv("CHAT2API_JWT_SECRET"))
		if len(envSecret) < 32 {
			envSecret = RandomToken(32)
		}
		if _, err := s.db.Exec(`INSERT OR REPLACE INTO settings(key, value, updated_at) VALUES(?, ?, ?)`, settingJWTSecret, envSecret, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) GetJWTSecret() []byte {
	if env := strings.TrimSpace(os.Getenv("CHAT2API_JWT_SECRET")); len(env) >= 32 {
		return []byte(env)
	}
	var secret string
	_ = s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, settingJWTSecret).Scan(&secret)
	return []byte(strings.TrimSpace(secret))
}

func (s *Store) readSettingsMap() map[string]string {
	out := make(map[string]string, len(defaultSettingsMap))
	for k, v := range defaultSettingsMap {
		out[k] = v
	}
	rows, err := s.db.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			out[k] = v
		}
	}
	return out
}

func (s *Store) GetSystemSettings() SystemSettings {
	m := s.readSettingsMap()
	var suffixWL []string
	_ = json.Unmarshal([]byte(m["registration_email_suffix_whitelist"]), &suffixWL)
	if suffixWL == nil {
		suffixWL = []string{}
	}
	return SystemSettings{
		SiteName:                         m["site_name"],
		SiteSubtitle:                     m["site_subtitle"],
		SiteLogo:                         m["site_logo"],
		APIBaseURL:                       m["api_base_url"],
		ContactInfo:                      m["contact_info"],
		DocURL:                           m["doc_url"],
		RegistrationEnabled:              parseBool(m["registration_enabled"]),
		EmailVerifyEnabled:               parseBool(m["email_verify_enabled"]),
		InvitationCodeEnabled:            parseBool(m["invitation_code_enabled"]),
		PromoCodeEnabled:                 parseBool(m["promo_code_enabled"]),
		PasswordResetEnabled:             parseBool(m["password_reset_enabled"]),
		RegistrationEmailSuffixWhitelist: suffixWL,
		TurnstileEnabled:                 parseBool(m["turnstile_enabled"]),
		TurnstileSiteKey:                 m["turnstile_site_key"],
		TurnstileSecretKey:               m["turnstile_secret_key"],
		DefaultBalance:                   parseFloat(m["default_balance"]),
		DefaultConcurrency:               parseInt(m["default_concurrency"], 5),
		DefaultInputPricePer1M:           parseFloat(m["default_input_price_per_1m"]),
		DefaultOutputPricePer1M:          parseFloat(m["default_output_price_per_1m"]),
		ImagePriceUSD:                    parseFloat(m["image_price_usd"]),
		SMTPHost:                         m["smtp_host"],
		SMTPPort:                         parseInt(m["smtp_port"], 587),
		SMTPUsername:                     m["smtp_username"],
		SMTPPassword:                     m["smtp_password"],
		SMTPFromEmail:                    m["smtp_from_email"],
		SMTPFromName:                     m["smtp_from_name"],
		SMTPUseTLS:                       parseBool(m["smtp_use_tls"]),
		PluginStoreURL:                   strings.TrimSpace(m["plugin_store_url"]),
	}
}

func (s *Store) UpdateSystemSettings(updates map[string]string) (SystemSettings, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return SystemSettings{}, err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().Unix()
	for k, v := range updates {
		if _, allowed := defaultSettingsMap[k]; !allowed {
			continue
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO settings(key, value, updated_at) VALUES(?, ?, ?)`, k, v, now); err != nil {
			return SystemSettings{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return SystemSettings{}, err
	}
	return s.GetSystemSettings(), nil
}

func parseBool(s string) bool {
	b, err := strconv.ParseBool(strings.TrimSpace(s))
	return err == nil && b
}

func parseFloat(s string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || !IsFiniteFloat(f) || f < 0 {
		return 0
	}
	return f
}

func parseInt(s string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return fallback
	}
	return n
}
