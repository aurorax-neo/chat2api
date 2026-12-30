package store

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func IsFiniteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

const (
	RoleAdmin = "admin"
	RoleUser  = "user"

	StatusActive   = "active"
	StatusInactive = "inactive"
	StatusDisabled = "disabled"
	StatusError    = "error"

	SubTypeStandard     = "standard"
	SubTypeSubscription = "subscription"

	PlatformChatGPT = "chatgpt"
)

var (
	ErrNotFound     = errors.New("not found")
	ErrConflict     = errors.New("conflict")
	ErrInvalidInput = errors.New("invalid input")
)

// ─── 分页参数与响应 ──────────────────────────────────────────────────────────

type PageParams struct {
	Page      int
	PageSize  int
	Search    string
	Status    string
	Role      string
	Platform  string
	Type      string
	SortBy    string
	SortOrder string
	GroupID   int64
	UserID    int64
}

func (p PageParams) Normalize() (page, pageSize, offset int) {
	page = p.Page
	if page < 1 {
		page = 1
	}
	pageSize = p.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}
	offset = (page - 1) * pageSize
	return
}

type PageResult[T any] struct {
	Items    []T   `json:"items"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Pages    int   `json:"pages"`
}

func NewPageResult[T any](items []T, total int64, page, pageSize int) PageResult[T] {
	if items == nil {
		items = make([]T, 0)
	}
	pages := int((total + int64(pageSize) - 1) / int64(pageSize))
	if pages < 1 {
		pages = 1
	}
	return PageResult[T]{
		Items:    items,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
		Pages:    pages,
	}
}

// ─── 核心实体模型 ────────────────────────────────────────────────────────────

type User struct {
	ID            int64     `json:"id"`
	Email         string    `json:"email"`
	Username      string    `json:"username"`
	PasswordHash  string    `json:"-"`
	Role          string    `json:"role"`
	Status        string    `json:"status"`
	Balance       float64   `json:"balance"`
	BalanceTokens int64     `json:"balance_tokens,omitempty"`
	UsedTokens    int64     `json:"used_tokens"`
	Concurrency   int       `json:"concurrency"`
	AllowedGroups []int64   `json:"allowed_groups"`
	TokenVersion  int       `json:"-"`
	Notes         string    `json:"notes"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type UserInput struct {
	Email         string  `json:"email"`
	Username      string  `json:"username"`
	Password      string  `json:"password"`
	Role          string  `json:"role"`
	Status        string  `json:"status"`
	Balance       float64 `json:"balance"`
	Concurrency   *int    `json:"concurrency"`
	AllowedGroups []int64 `json:"allowed_groups"`
	Notes         string  `json:"notes"`
}

type UserUpdate struct {
	Email         *string  `json:"email"`
	Username      *string  `json:"username"`
	Password      *string  `json:"password"`
	Role          *string  `json:"role"`
	Status        *string  `json:"status"`
	Balance       *float64 `json:"balance"`
	Concurrency   *int     `json:"concurrency"`
	AllowedGroups *[]int64 `json:"allowed_groups"`
	Notes         *string  `json:"notes"`
}

type RefreshToken struct {
	ID        int64     `json:"id"`
	TokenHash string    `json:"-"`
	UserID    int64     `json:"user_id"`
	FamilyID  string    `json:"family_id"`
	ExpiresAt time.Time `json:"expires_at"`
	RevokedAt time.Time `json:"revoked_at,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type VerifyCode struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	Purpose   string    `json:"purpose"`
	CodeHash  string    `json:"-"`
	ExpiresAt time.Time `json:"expires_at"`
	UsedAt    time.Time `json:"used_at,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Proxy struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Protocol    string     `json:"protocol"`
	Host        string     `json:"host"`
	Port        int        `json:"port"`
	Username    string     `json:"username,omitempty"`
	Password    string     `json:"-"`
	HasPassword bool       `json:"has_password"`
	URL         string     `json:"url"`
	Status      string     `json:"status"`
	LastCheckAt *time.Time `json:"last_check_at,omitempty"`
	LastOK      bool       `json:"last_ok"`
	LatencyMS   int64      `json:"latency_ms"`
	ExitIP      string     `json:"exit_ip,omitempty"`
	ExitCountry string     `json:"exit_country,omitempty"`
	LastError   string     `json:"last_error,omitempty"`
	AccountCnt  int64      `json:"account_count,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func (p *Proxy) BuildURL() string {
	if p == nil {
		return ""
	}
	proto := strings.ToLower(strings.TrimSpace(p.Protocol))
	host := strings.TrimSpace(p.Host)
	if host == "" {
		return strings.TrimSpace(p.URL)
	}
	if proto == "" {
		proto = "http"
	}
	u := &url.URL{
		Scheme: proto,
		Host:   host,
	}
	if p.Port > 0 {
		u.Host = fmt.Sprintf("%s:%d", host, p.Port)
	}
	if p.Username != "" || p.Password != "" {
		if p.Password != "" {
			u.User = url.UserPassword(p.Username, p.Password)
		} else {
			u.User = url.User(p.Username)
		}
	}
	return u.String()
}

// RedactedURL 返回隐藏明文密码的代理地址（供管理 API JSON 展示使用）。
func (p *Proxy) RedactedURL() string {
	if p == nil {
		return ""
	}
	proto := strings.ToLower(strings.TrimSpace(p.Protocol))
	host := strings.TrimSpace(p.Host)
	if host == "" {
		raw := strings.TrimSpace(p.URL)
		if raw == "" {
			return ""
		}
		if u, err := url.Parse(raw); err == nil && u.User != nil {
			if _, hasPass := u.User.Password(); hasPass {
				user := u.User.Username()
				u.User = nil
				base := strings.TrimPrefix(u.String(), u.Scheme+"://")
				return fmt.Sprintf("%s://%s:******@%s", u.Scheme, url.User(user).String(), base)
			}
		}
		return raw
	}
	if proto == "" {
		proto = "http"
	}
	hostPort := host
	if p.Port > 0 {
		hostPort = fmt.Sprintf("%s:%d", host, p.Port)
	}
	if p.Password != "" {
		return fmt.Sprintf("%s://%s:******@%s", proto, url.User(p.Username).String(), hostPort)
	}
	if p.Username != "" {
		return fmt.Sprintf("%s://%s@%s", proto, url.User(p.Username).String(), hostPort)
	}
	return fmt.Sprintf("%s://%s", proto, hostPort)
}

type ProxyInput struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
	URL      string `json:"url"`
	Status   string `json:"status"`
}

type ProxyUpdate struct {
	Name          *string `json:"name"`
	Protocol      *string `json:"protocol"`
	Host          *string `json:"host"`
	Port          *int    `json:"port"`
	Username      *string `json:"username"`
	Password      *string `json:"password"`
	ClearPassword *bool   `json:"clear_password"`
	URL           *string `json:"url"`
	Status        *string `json:"status"`
}

type ProxyCheckResult struct {
	OK          bool   `json:"ok"`
	LatencyMS   int64  `json:"latency_ms"`
	ExitIP      string `json:"exit_ip,omitempty"`
	ExitCountry string `json:"exit_country,omitempty"`
	Error       string `json:"error,omitempty"`
}

func ParseProxyURL(raw string) (ProxyInput, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ProxyInput{}, fmt.Errorf("%w: proxy url is required", ErrInvalidInput)
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return ProxyInput{}, fmt.Errorf("%w: invalid proxy url %q", ErrInvalidInput, raw)
	}
	proto := strings.ToLower(strings.TrimSpace(u.Scheme))
	switch proto {
	case "http", "https", "socks5", "socks5h":
	default:
		return ProxyInput{}, fmt.Errorf("%w: unsupported proxy protocol %q", ErrInvalidInput, proto)
	}
	port := 0
	if ps := u.Port(); ps != "" {
		p, err := strconv.Atoi(ps)
		if err != nil || p <= 0 || p > 65535 {
			return ProxyInput{}, fmt.Errorf("%w: invalid proxy port %q", ErrInvalidInput, ps)
		}
		port = p
	} else {
		switch proto {
		case "https":
			port = 443
		case "socks5", "socks5h":
			port = 1080
		default:
			port = 80
		}
	}
	user := ""
	pass := ""
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	return ProxyInput{
		Name:     fmt.Sprintf("%s:%d", u.Hostname(), port),
		Protocol: proto,
		Host:     u.Hostname(),
		Port:     port,
		Username: user,
		Password: pass,
		Status:   StatusActive,
	}, nil
}

type Group struct {
	ID               int64     `json:"id"`
	Name             string    `json:"name"`
	Description      string    `json:"description"`
	Platform         string    `json:"platform"`
	RateMultiplier   float64   `json:"rate_multiplier"`
	IsExclusive      bool      `json:"is_exclusive"`
	SubscriptionType string    `json:"subscription_type"`
	DailyLimitUSD    *float64  `json:"daily_limit_usd"`
	WeeklyLimitUSD   *float64  `json:"weekly_limit_usd"`
	MonthlyLimitUSD  *float64  `json:"monthly_limit_usd"`
	ModelAllowlist   []string  `json:"model_allowlist"`
	RPMLimit         int       `json:"rpm_limit"`
	Status           string    `json:"status"`
	SortOrder        int       `json:"sort_order"`
	AccountCount     int64     `json:"account_count,omitempty"`
	ActiveAccounts   int64     `json:"active_account_count,omitempty"`
	KeyCount         int64     `json:"key_count,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

func (g *Group) AllowsModel(model string) bool {
	if g == nil || len(g.ModelAllowlist) == 0 {
		return true
	}
	model = strings.TrimSpace(model)
	for _, item := range g.ModelAllowlist {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if item == "*" || strings.EqualFold(item, model) {
			return true
		}
	}
	return false
}

type GroupInput struct {
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	Platform         string   `json:"platform"`
	RateMultiplier   float64  `json:"rate_multiplier"`
	IsExclusive      bool     `json:"is_exclusive"`
	SubscriptionType string   `json:"subscription_type"`
	DailyLimitUSD    *float64 `json:"daily_limit_usd"`
	WeeklyLimitUSD   *float64 `json:"weekly_limit_usd"`
	MonthlyLimitUSD  *float64 `json:"monthly_limit_usd"`
	ModelAllowlist   []string `json:"model_allowlist"`
	RPMLimit         int      `json:"rpm_limit"`
	Status           string   `json:"status"`
	SortOrder        int      `json:"sort_order"`
}

type GroupUpdate struct {
	Name             *string   `json:"name"`
	Description      *string   `json:"description"`
	Platform         *string   `json:"platform"`
	RateMultiplier   *float64  `json:"rate_multiplier"`
	IsExclusive      *bool     `json:"is_exclusive"`
	SubscriptionType *string   `json:"subscription_type"`
	DailyLimitUSD    *float64  `json:"daily_limit_usd"`
	ClearDailyLimit  bool      `json:"clear_daily_limit,omitempty"`
	WeeklyLimitUSD   *float64  `json:"weekly_limit_usd"`
	ClearWeeklyLimit bool      `json:"clear_weekly_limit,omitempty"`
	MonthlyLimitUSD  *float64  `json:"monthly_limit_usd"`
	ClearMonthlyLim  bool      `json:"clear_monthly_limit,omitempty"`
	ModelAllowlist   *[]string `json:"model_allowlist"`
	RPMLimit         *int      `json:"rpm_limit"`
	Status           *string   `json:"status"`
	SortOrder        *int      `json:"sort_order"`
}

type AccountCredentials struct {
	AccessToken  string `json:"access_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	IDToken      string `json:"id_token,omitempty"`
	SessionToken string `json:"session_token,omitempty"`
	AccountID    string `json:"account_id,omitempty"`
	TeamUserID   string `json:"team_user_id,omitempty"`
	PUID         string `json:"puid,omitempty"`
	Email        string `json:"email,omitempty"`
	BaseURL      string `json:"base_url,omitempty"`
}

type Account struct {
	ID               int64             `json:"id"`
	Name             string            `json:"name"`
	Notes            string            `json:"notes"`
	Platform         string            `json:"platform"`
	Type             string            `json:"type"`
	GroupID          int64             `json:"group_id,omitempty"`
	GroupIDs         []int64           `json:"group_ids"`
	GroupNames       []string          `json:"group_names,omitempty"`
	AccessToken      string            `json:"-"`
	RefreshToken     string            `json:"-"`
	IDToken          string            `json:"-"`
	SessionToken     string            `json:"-"`
	AccountID        string            `json:"account_id,omitempty"`
	TeamUserID       string            `json:"team_user_id,omitempty"`
	PUID             string            `json:"puid,omitempty"`
	Email            string            `json:"email,omitempty"`
	BaseURL          string            `json:"base_url,omitempty"`
	Extra            map[string]string `json:"extra,omitempty"`
	ProxyID          int64             `json:"proxy_id"`
	ProxyName        string            `json:"proxy_name,omitempty"`
	ProxyURL         string            `json:"-"`
	Concurrency      int               `json:"concurrency"`
	Priority         int               `json:"priority"`
	RateMultiplier   float64           `json:"rate_multiplier"`
	Schedulable      bool              `json:"schedulable"`
	Status           string            `json:"status"`
	ErrorMessage     string            `json:"error_message,omitempty"`
	ExpiresAt        int64             `json:"expires_at,omitempty"`
	RateLimitedUntil int64             `json:"rate_limited_until,omitempty"`
	LastUsedAt       *time.Time        `json:"last_used_at,omitempty"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

type AccountInput struct {
	Name           string            `json:"name"`
	Notes          string            `json:"notes"`
	Platform       string            `json:"platform"`
	Type           string            `json:"type"`
	GroupID        int64             `json:"group_id"`
	GroupIDs       []int64           `json:"group_ids"`
	AccessToken    string            `json:"access_token"`
	RefreshToken   string            `json:"refresh_token"`
	IDToken        string            `json:"id_token"`
	SessionToken   string            `json:"session_token"`
	AccountID      string            `json:"account_id"`
	TeamUserID     string            `json:"team_user_id"`
	PUID           string            `json:"puid"`
	Email          string            `json:"email"`
	BaseURL        string            `json:"base_url"`
	Extra          map[string]string `json:"extra"`
	ProxyID        int64             `json:"proxy_id"`
	Concurrency    int               `json:"concurrency"`
	Priority       int               `json:"priority"`
	RateMultiplier float64           `json:"rate_multiplier"`
	Schedulable    *bool             `json:"schedulable"`
	Status         string            `json:"status"`
	ExpiresAt      int64             `json:"expires_at"`
}

type AccountUpdate struct {
	Name           *string           `json:"name"`
	Notes          *string           `json:"notes"`
	Platform       *string           `json:"platform"`
	Type           *string           `json:"type"`
	GroupID        *int64            `json:"group_id"`
	GroupIDs       *[]int64          `json:"group_ids"`
	AccessToken    *string           `json:"access_token"`
	RefreshToken   *string           `json:"refresh_token"`
	IDToken        *string           `json:"id_token"`
	SessionToken   *string           `json:"session_token"`
	AccountID      *string           `json:"account_id"`
	TeamUserID     *string           `json:"team_user_id"`
	PUID           *string           `json:"puid"`
	Email          *string           `json:"email"`
	BaseURL        *string           `json:"base_url"`
	Extra          map[string]string `json:"extra"`
	ProxyID        *int64            `json:"proxy_id"`
	Concurrency    *int              `json:"concurrency"`
	Priority       *int              `json:"priority"`
	RateMultiplier *float64          `json:"rate_multiplier"`
	Schedulable    *bool             `json:"schedulable"`
	Status         *string           `json:"status"`
	ExpiresAt      *int64            `json:"expires_at"`
}

type AccountBatchUpdate struct {
	GroupIDs    *[]int64 `json:"group_ids"`
	ProxyID     *int64   `json:"proxy_id"`
	Priority    *int     `json:"priority"`
	Concurrency *int     `json:"concurrency"`
	Schedulable *bool    `json:"schedulable"`
	Status      *string  `json:"status"`
}

type APIKey struct {
	ID          int64      `json:"id"`
	UserID      int64      `json:"user_id"`
	Username    string     `json:"username,omitempty"`
	UserEmail   string     `json:"user_email,omitempty"`
	GroupID     int64      `json:"group_id"`
	GroupName   string     `json:"group_name,omitempty"`
	Name        string     `json:"name"`
	Key         string     `json:"key"`
	Status      string     `json:"status"`
	IPWhitelist []string   `json:"ip_whitelist"`
	IPBlacklist []string   `json:"ip_blacklist"`
	Quota       float64    `json:"quota"`
	QuotaUsed   float64    `json:"quota_used"`
	QuotaTokens int64      `json:"quota_tokens"`
	UsedTokens  int64      `json:"used_tokens"`
	RateLimit5h float64    `json:"rate_limit_5h"`
	RateLimit1d float64    `json:"rate_limit_1d"`
	RateLimit7d float64    `json:"rate_limit_7d"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type APIKeyInput struct {
	Name          string     `json:"name"`
	UserID        int64      `json:"user_id"`
	GroupID       int64      `json:"group_id"`
	CustomKey     string     `json:"custom_key"`
	Status        string     `json:"status"`
	IPWhitelist   []string   `json:"ip_whitelist"`
	IPBlacklist   []string   `json:"ip_blacklist"`
	Quota         float64    `json:"quota"`
	QuotaTokens   int64      `json:"quota_tokens"`
	RateLimit5h   float64    `json:"rate_limit_5h"`
	RateLimit1d   float64    `json:"rate_limit_1d"`
	RateLimit7d   float64    `json:"rate_limit_7d"`
	ExpiresAt     *time.Time `json:"expires_at"`
	ExpiresInDays int        `json:"expires_in_days"`
}

type APIKeyUpdate struct {
	Name        *string    `json:"name"`
	GroupID     *int64     `json:"group_id"`
	Status      *string    `json:"status"`
	IPWhitelist *[]string  `json:"ip_whitelist"`
	IPBlacklist *[]string  `json:"ip_blacklist"`
	Quota       *float64   `json:"quota"`
	QuotaTokens *int64     `json:"quota_tokens"`
	RateLimit5h *float64   `json:"rate_limit_5h"`
	RateLimit1d *float64   `json:"rate_limit_1d"`
	RateLimit7d *float64   `json:"rate_limit_7d"`
	ExpiresAt   *time.Time `json:"expires_at"`
	ClearExpiry *bool      `json:"clear_expiry"`
	ResetQuota  *bool      `json:"reset_quota"`
	ResetUsage  *bool      `json:"reset_usage"`
}

type SystemSettings struct {
	// Site info
	SiteName     string `json:"site_name"`
	SiteSubtitle string `json:"site_subtitle"`
	SiteLogo     string `json:"site_logo"`
	APIBaseURL   string `json:"api_base_url"`
	ContactInfo  string `json:"contact_info"`
	DocURL       string `json:"doc_url"`

	// Registration & Security
	RegistrationEnabled              bool     `json:"registration_enabled"`
	EmailVerifyEnabled               bool     `json:"email_verify_enabled"`
	InvitationCodeEnabled            bool     `json:"invitation_code_enabled"`
	PromoCodeEnabled                 bool     `json:"promo_code_enabled"`
	PasswordResetEnabled             bool     `json:"password_reset_enabled"`
	RegistrationEmailSuffixWhitelist []string `json:"registration_email_suffix_whitelist"`
	TurnstileEnabled                 bool     `json:"turnstile_enabled"`
	TurnstileSiteKey                 string   `json:"turnstile_site_key"`
	TurnstileSecretKey               string   `json:"turnstile_secret_key,omitempty"`

	// Defaults & Pricing
	DefaultBalance          float64 `json:"default_balance"`
	DefaultConcurrency      int     `json:"default_concurrency"`
	DefaultInputPricePer1M  float64 `json:"default_input_price_per_1m"`
	DefaultOutputPricePer1M float64 `json:"default_output_price_per_1m"`
	ImagePriceUSD           float64 `json:"image_price_usd"`

	// SMTP
	SMTPHost      string `json:"smtp_host"`
	SMTPPort      int    `json:"smtp_port"`
	SMTPUsername  string `json:"smtp_username"`
	SMTPPassword  string `json:"smtp_password,omitempty"`
	SMTPFromEmail string `json:"smtp_from_email"`
	SMTPFromName  string `json:"smtp_from_name"`
	SMTPUseTLS    bool   `json:"smtp_use_tls"`

	// Plugin Store
	PluginStoreURL string `json:"plugin_store_url"`
}

type PluginRecord struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	DisplayName  string    `json:"display_name"`
	Version      string    `json:"version"`
	Runtime      string    `json:"runtime"`
	Source       string    `json:"source"`
	EndpointURL  string    `json:"endpoint_url,omitempty"`
	AuthToken    string    `json:"-"`
	HasAuthToken bool      `json:"has_auth_token"`
	BinaryPath   string    `json:"binary_path,omitempty"`
	InstallDir   string    `json:"install_dir,omitempty"`
	SHA256       string    `json:"sha256,omitempty"`
	ManifestJSON string    `json:"manifest_json"`
	ConfigJSON   string    `json:"-"`
	Enabled      bool      `json:"enabled"`
	Status       string    `json:"status"`
	LastError    string    `json:"last_error,omitempty"`
	InstalledAt  time.Time `json:"installed_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type PluginUpsertInput struct {
	ID           string
	Kind         string
	DisplayName  string
	Version      string
	Runtime      string
	Source       string
	EndpointURL  string
	AuthToken    *string
	BinaryPath   string
	InstallDir   string
	SHA256       string
	ManifestJSON string
	ConfigJSON   string
	Enabled      bool
	Status       string
	LastError    string
}

type PublicSettings struct {
	SiteName                         string   `json:"site_name"`
	SiteSubtitle                     string   `json:"site_subtitle"`
	SiteLogo                         string   `json:"site_logo"`
	APIBaseURL                       string   `json:"api_base_url"`
	ContactInfo                      string   `json:"contact_info"`
	DocURL                           string   `json:"doc_url"`
	RegistrationEnabled              bool     `json:"registration_enabled"`
	EmailVerifyEnabled               bool     `json:"email_verify_enabled"`
	InvitationCodeEnabled            bool     `json:"invitation_code_enabled"`
	PromoCodeEnabled                 bool     `json:"promo_code_enabled"`
	PasswordResetEnabled             bool     `json:"password_reset_enabled"`
	RegistrationEmailSuffixWhitelist []string `json:"registration_email_suffix_whitelist"`
	TurnstileEnabled                 bool     `json:"turnstile_enabled"`
	TurnstileSiteKey                 string   `json:"turnstile_site_key"`
	Version                          string   `json:"version"`
}

func (s SystemSettings) Public(version string) PublicSettings {
	wl := s.RegistrationEmailSuffixWhitelist
	if wl == nil {
		wl = []string{}
	}
	return PublicSettings{
		SiteName:                         s.SiteName,
		SiteSubtitle:                     s.SiteSubtitle,
		SiteLogo:                         s.SiteLogo,
		APIBaseURL:                       s.APIBaseURL,
		ContactInfo:                      s.ContactInfo,
		DocURL:                           s.DocURL,
		RegistrationEnabled:              s.RegistrationEnabled,
		EmailVerifyEnabled:               s.EmailVerifyEnabled,
		InvitationCodeEnabled:            s.InvitationCodeEnabled,
		PromoCodeEnabled:                 s.PromoCodeEnabled,
		PasswordResetEnabled:             s.PasswordResetEnabled,
		RegistrationEmailSuffixWhitelist: wl,
		TurnstileEnabled:                 s.TurnstileEnabled,
		TurnstileSiteKey:                 s.TurnstileSiteKey,
		Version:                          version,
	}
}
