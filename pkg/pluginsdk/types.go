// Package pluginsdk 提供零第三方依赖的 Chat2API 外部平台插件契约与本地回环 HTTP+SSE 服务端。
package pluginsdk

import (
	"chat2api/app/types/responses"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

const (
	ReadyPrefix = "CHAT2API_PLUGIN_READY="

	EnvPluginToken       = "CHAT2API_PLUGIN_TOKEN"
	EnvPluginDataDir     = "CHAT2API_PLUGIN_DATA_DIR"
	EnvPluginConfig      = "CHAT2API_PLUGIN_CONFIG"
	EnvPluginHostVersion = "CHAT2API_PLUGIN_HOST_VERSION"
)

type Capabilities struct {
	Responses bool `json:"responses"`
	Chat      bool `json:"chat"`
	Streaming bool `json:"streaming"`
	Tools     bool `json:"tools"`
	Images    bool `json:"images"`
	Refresh   bool `json:"refresh"`
	Models    bool `json:"models"`
}

type SchemaOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type SchemaField struct {
	Key         string         `json:"key"`
	Label       string         `json:"label"`
	Type        string         `json:"type"` // text | password | url | number | boolean | select | textarea
	Required    bool           `json:"required,omitempty"`
	Secret      bool           `json:"secret,omitempty"`
	Default     any            `json:"default,omitempty"`
	Placeholder string         `json:"placeholder,omitempty"`
	Description string         `json:"description,omitempty"`
	Target      string         `json:"target,omitempty"` // access_token | refresh_token | session_token | base_url | email | account_id | team_user_id | extra
	Options     []SchemaOption `json:"options,omitempty"`
}

type Manifest struct {
	SchemaVersion    int           `json:"schema_version"`
	ID               string        `json:"id"`
	Kind             string        `json:"kind"`
	DisplayName      string        `json:"display_name"`
	Version          string        `json:"version"`
	Description      string        `json:"description,omitempty"`
	Author           string        `json:"author,omitempty"`
	Homepage         string        `json:"homepage,omitempty"`
	Repository       string        `json:"repository,omitempty"`
	License          string        `json:"license,omitempty"`
	Runtime          string        `json:"runtime"` // builtin | process | remote
	Entrypoint       string        `json:"entrypoint,omitempty"`
	MinHostVersion   string        `json:"min_host_version,omitempty"`
	Capabilities     Capabilities  `json:"capabilities"`
	ConfigSchema     []SchemaField `json:"config_schema,omitempty"`
	CredentialSchema []SchemaField `json:"credential_schema,omitempty"`
}

// Credentials 是单个上游账号的平台无关凭证。
type Credentials struct {
	AccountID         int64             `json:"account_id,omitempty"`
	Name              string            `json:"name,omitempty"`
	Platform          string            `json:"platform,omitempty"`
	AccessToken       string            `json:"access_token,omitempty"`
	RefreshToken      string            `json:"refresh_token,omitempty"`
	SessionToken      string            `json:"session_token,omitempty"`
	IDToken           string            `json:"id_token,omitempty"`
	UpstreamAccountID string            `json:"upstream_account_id,omitempty"`
	TeamUserID        string            `json:"team_user_id,omitempty"`
	PUID              string            `json:"puid,omitempty"`
	ProxyURL          string            `json:"proxy_url,omitempty"`
	BaseURL           string            `json:"base_url,omitempty"`
	Extra             map[string]string `json:"extra,omitempty"`
}

type Model struct {
	ID                string `json:"id"`
	DisplayName       string `json:"display_name,omitempty"`
	Description       string `json:"description,omitempty"`
	ContextWindow     int    `json:"context_window,omitempty"`
	MaxOutputTokens   int    `json:"max_output_tokens,omitempty"`
	SupportsReasoning bool   `json:"supports_reasoning,omitempty"`
}

type TestResult struct {
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

type RefreshResult struct {
	AccessToken  string            `json:"access_token,omitempty"`
	RefreshToken string            `json:"refresh_token,omitempty"`
	SessionToken string            `json:"session_token,omitempty"`
	IDToken      string            `json:"id_token,omitempty"`
	ExpiresAt    int64             `json:"expires_at,omitempty"`
	Extra        map[string]string `json:"extra,omitempty"`
}

type ModelsRequest struct {
	Credentials Credentials    `json:"credentials"`
	Config      map[string]any `json:"config,omitempty"`
}

type ModelsResponse struct {
	Models []Model `json:"models"`
}

type TestRequest struct {
	Credentials Credentials    `json:"credentials"`
	Config      map[string]any `json:"config,omitempty"`
}

type RefreshRequest struct {
	Credentials Credentials    `json:"credentials"`
	Config      map[string]any `json:"config,omitempty"`
}

type ExecuteRequest struct {
	Credentials    Credentials     `json:"credentials"`
	Config         map[string]any  `json:"config,omitempty"`
	Request        json.RawMessage `json:"request"`
	Stream         bool            `json:"stream"`
	ToolStreamMode string          `json:"tool_stream_mode,omitempty"`
}

type ReadyPayload struct {
	Addr    string `json:"addr"`
	Version string `json:"version,omitempty"`
}

type HealthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version,omitempty"`
}

type UpstreamError struct {
	StatusCode         int    `json:"status_code,omitempty"`
	Message            string `json:"message"`
	Code               string `json:"code,omitempty"`
	RetryAfterSec      int    `json:"retry_after_sec,omitempty"`
	InvalidCredentials bool   `json:"invalid_credentials,omitempty"`
	Retryable          bool   `json:"retryable,omitempty"`
}

func (e *UpstreamError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("upstream plugin error (status=%d)", e.HTTPStatus())
}

func (e *UpstreamError) HTTPStatus() int {
	if e == nil || e.StatusCode < 400 {
		return http.StatusBadGateway
	}
	return e.StatusCode
}

type ErrorEnvelope struct {
	Error UpstreamError `json:"error"`
}

type Plugin interface {
	Manifest() Manifest
	Models(ctx context.Context, req ModelsRequest) ([]Model, error)
	TestAccount(ctx context.Context, req TestRequest) (TestResult, error)
	ExecuteResponses(ctx context.Context, req ExecuteRequest, emit func(responses.Event) error) (*responses.Response, error)
}

type RefreshablePlugin interface {
	RefreshAccount(ctx context.Context, req RefreshRequest) (*RefreshResult, error)
}
