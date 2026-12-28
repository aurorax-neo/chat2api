// Package platform 定义多平台适配层与注册表。
//
// 当前仅内置并启用 chatgpt 平台，其余平台（openai / anthropic / gemini）
// 保持预留禁用状态（Enabled=false, Status="planned"）。后续接入新平台只需：
//  1. 在 app/translator/<platform>/responses 注册 FormatOpenAIResponse <-> Format<Platform> 转换器；
//  2. 实现 Adapter 接口（统一消费标准 Responses API 请求、输出标准 Responses 事件/对象）；
//  3. 调用 platform.RegisterAdapter(...) 注册启用。
package platform

import (
	"chat2api/app/types/responses"
	"context"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

type Kind string

const (
	ChatGPT   Kind = "chatgpt"
	OpenAI    Kind = "openai"
	Anthropic Kind = "anthropic"
	Gemini    Kind = "gemini"
)

// ToolStreamMode 控制流式请求包含 tools 时的上游输出策略：
//   - ToolStreamBufferAndRetry: 缓冲整轮并保留工具拒答自动重试（/v1/responses，兼容 Codex CLI）
//   - ToolStreamIncremental: 增量流式输出并保留 MAX_CONTINUE_COUNT 自动续写（/v1/chat/completions）
type ToolStreamMode string

const (
	ToolStreamBufferAndRetry ToolStreamMode = "buffer_and_retry"
	ToolStreamIncremental    ToolStreamMode = "incremental"
)

type ExecutionOptions struct {
	ToolStreamMode ToolStreamMode
	GinContext     *gin.Context
	Credentials    *Credentials
}

type Descriptor struct {
	Kind        Kind   `json:"kind"`
	DisplayName string `json:"display_name"`
	Enabled     bool   `json:"enabled"`
	BuiltIn     bool   `json:"built_in"`
	Status      string `json:"status"` // active | planned
	Description string `json:"description"`
}

var baseDescriptors = []Descriptor{
	{
		Kind:        ChatGPT,
		DisplayName: "ChatGPT (Web)",
		Enabled:     true,
		BuiltIn:     true,
		Status:      "active",
		Description: "ChatGPT Web / Codex 账号池（内置启用，统一经 CPA 转换层提供 /v1/responses 与 /v1/chat/completions）",
	},
	{
		Kind:        OpenAI,
		DisplayName: "OpenAI API",
		Enabled:     false,
		BuiltIn:     false,
		Status:      "planned",
		Description: "预留扩展口子：OpenAI 官方 / 兼容 API → 标准 Responses API（暂未启用）",
	},
	{
		Kind:        Anthropic,
		DisplayName: "Anthropic Claude",
		Enabled:     false,
		BuiltIn:     false,
		Status:      "planned",
		Description: "预留扩展口子：Claude Messages API → 标准 Responses API 转换适配器（暂未启用）",
	},
	{
		Kind:        Gemini,
		DisplayName: "Google Gemini",
		Enabled:     false,
		BuiltIn:     false,
		Status:      "planned",
		Description: "预留扩展口子：Gemini generateContent → 标准 Responses API 转换适配器（暂未启用）",
	},
}

// Credentials 是单个上游账号的平台无关凭证。
type Credentials struct {
	AccountID         int64             `json:"account_id,omitempty"`
	Name              string            `json:"name,omitempty"`
	Platform          string            `json:"platform,omitempty"`
	AccessToken       string            `json:"access_token,omitempty"`
	RefreshToken      string            `json:"refresh_token,omitempty"`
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
	ContextWindow     int    `json:"context_window,omitempty"`
	SupportsReasoning bool   `json:"supports_reasoning,omitempty"`
}

// Adapter 是平台接入契约：统一消费标准 Responses API 原始 JSON，输出标准 Responses 事件/响应。
type Adapter interface {
	Kind() Kind
	ExecuteResponses(ctx context.Context, rawResponsesReq []byte, opts ExecutionOptions, emit func(responses.Event) error) (*responses.Response, error)
	Models(ctx context.Context, creds *Credentials) ([]Model, error)
}

var (
	regMu    sync.RWMutex
	adapters = map[Kind]Adapter{}
)

func RegisterAdapter(a Adapter) {
	regMu.Lock()
	defer regMu.Unlock()
	if a == nil {
		return
	}
	adapters[a.Kind()] = a
}

func UnregisterAdapter(kind Kind) {
	regMu.Lock()
	defer regMu.Unlock()
	delete(adapters, kind)
}

func GetAdapter(kind Kind) Adapter {
	regMu.RLock()
	defer regMu.RUnlock()
	return adapters[kind]
}

func IsEnabled(kind Kind) bool {
	regMu.RLock()
	defer regMu.RUnlock()
	return adapters[kind] != nil
}

func RegisteredAdapters() []Kind {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]Kind, 0, len(adapters))
	for k := range adapters {
		out = append(out, k)
	}
	return out
}

func Descriptors() []Descriptor {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]Descriptor, len(baseDescriptors))
	for i, d := range baseDescriptors {
		if adapters[d.Kind] != nil {
			d.Enabled = true
			d.Status = "active"
		} else {
			d.Enabled = false
			d.Status = "planned"
		}
		out[i] = d
	}
	return out
}

func IsKnown(kind Kind) bool {
	for _, d := range baseDescriptors {
		if d.Kind == kind {
			return true
		}
	}
	return false
}

func NormalizeKind(kind string) Kind {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		return ChatGPT
	}
	return Kind(kind)
}
