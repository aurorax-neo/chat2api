// Package platform 定义多平台适配层。
//
// 当前仅内置 chatgpt（走现有 ChatGPT Web 管线），其余平台（OpenAI / Anthropic /
// Gemini 等）通过 Adapter + Translator 接口预留接入点：所有平台统一暴露标准
// Responses API（/v1/responses）语义，参考 CLIProxyAPI 的 translator 结构。
package platform

import (
	"chat2api/app/types/responses"
	"context"
	"strings"
	"sync"
)

type Kind string

const (
	ChatGPT   Kind = "chatgpt"
	OpenAI    Kind = "openai"
	Anthropic Kind = "anthropic"
	Gemini    Kind = "gemini"
)

type Descriptor struct {
	Kind        Kind   `json:"kind"`
	DisplayName string `json:"display_name"`
	Enabled     bool   `json:"enabled"`
	BuiltIn     bool   `json:"built_in"`
	Description string `json:"description"`
}

var descriptors = []Descriptor{
	{Kind: ChatGPT, DisplayName: "ChatGPT (Web)", Enabled: true, BuiltIn: true, Description: "ChatGPT Web / Codex 账号池（内置适配，统一 /v1/responses 与 /v1/chat/completions）"},
	{Kind: OpenAI, DisplayName: "OpenAI API", Enabled: false, BuiltIn: false, Description: "OpenAI Responses API 直连（原生即标准 Responses 格式，支持 wire_api=chat_completions 转换）"},
	{Kind: Anthropic, DisplayName: "Anthropic Claude", Enabled: false, BuiltIn: false, Description: "Claude Messages API → 标准 Responses API 转换适配器（/v1/messages 映射）"},
	{Kind: Gemini, DisplayName: "Google Gemini", Enabled: false, BuiltIn: false, Description: "Gemini generateContent / streamGenerateContent → 标准 Responses API 转换适配器"},
}

// Descriptors 返回全部平台描述（含禁用/预留平台）。
func Descriptors() []Descriptor {
	out := make([]Descriptor, len(descriptors))
	copy(out, descriptors)
	return out
}

func IsKnown(kind Kind) bool {
	for _, d := range descriptors {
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

// Adapter 是平台接入契约：统一接收标准 Responses API 请求，输出标准 Responses 事件/响应。
type Adapter interface {
	Kind() Kind
	// Responses 执行一次标准 Responses API 请求。stream=true 时通过 emit 发出事件，
	// 同时返回完整 Response 供非流式或聚合使用。
	Responses(ctx context.Context, req *responses.ApiReq, creds *Credentials, stream bool, emit func(responses.Event) error) (*responses.Response, error)
	// Models 返回该平台账号可用模型列表。
	Models(ctx context.Context, creds *Credentials) ([]Model, error)
}

// RequestTranslator 把标准 Responses API 请求转换为平台原生请求体（参考 CLIProxyAPI translator）。
type RequestTranslator interface {
	ToPlatformRequest(req *responses.ApiReq) ([]byte, error)
}

// ResponseTranslator 把平台原生响应（JSON 或 SSE data）转换为标准 Responses API 对象/事件。
type ResponseTranslator interface {
	ToResponsesResponse(native []byte) (*responses.Response, error)
	ToResponsesEvents(native []byte) ([]responses.Event, error)
}

// Translator 组合请求转换 + 响应转换，供非 chatgpt 平台实现。
type Translator interface {
	Kind() Kind
	RequestTranslator() RequestTranslator
	ResponseTranslator() ResponseTranslator
}

var (
	regMu       sync.RWMutex
	adapters    = map[Kind]Adapter{}
	translators = map[Kind]Translator{}
)

func RegisterAdapter(a Adapter) {
	if a == nil {
		return
	}
	regMu.Lock()
	defer regMu.Unlock()
	adapters[a.Kind()] = a
	for i := range descriptors {
		if descriptors[i].Kind == a.Kind() {
			descriptors[i].Enabled = true
		}
	}
}

func GetAdapter(kind Kind) Adapter {
	regMu.RLock()
	defer regMu.RUnlock()
	return adapters[kind]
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

func RegisterTranslator(t Translator) {
	if t == nil {
		return
	}
	regMu.Lock()
	defer regMu.Unlock()
	translators[t.Kind()] = t
}

func GetTranslator(kind Kind) Translator {
	regMu.RLock()
	defer regMu.RUnlock()
	return translators[kind]
}
