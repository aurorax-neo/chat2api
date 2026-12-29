// Package platform 定义多平台适配层与动态插件注册表。
//
// 默认仅内置并启用 chatgpt 平台（BuiltIn=true）；外部平台通过 app/pluginhost
// 安装外部插件包或接入远程插件服务后，调用 RegisterPlugin / UpdatePluginDescriptor /
// UnregisterPlugin 在运行时动态注册，无需修改或重新编译宿主代码。
package platform

import (
	"chat2api/app/types/responses"
	"chat2api/pkg/pluginsdk"
	"context"
	"sort"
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

// 复用零外部依赖的 pkg/pluginsdk 契约类型，保持现有调用方 100% 类型兼容。
type (
	PluginManifest = pluginsdk.Manifest
	Capabilities   = pluginsdk.Capabilities
	SchemaField    = pluginsdk.SchemaField
	SchemaOption   = pluginsdk.SchemaOption
	Credentials    = pluginsdk.Credentials
	Model          = pluginsdk.Model
	TestResult     = pluginsdk.TestResult
	RefreshResult  = pluginsdk.RefreshResult
	UpstreamError  = pluginsdk.UpstreamError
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
	ID               string        `json:"id"`
	Kind             Kind          `json:"kind"`
	DisplayName      string        `json:"display_name"`
	Version          string        `json:"version,omitempty"`
	Author           string        `json:"author,omitempty"`
	Homepage         string        `json:"homepage,omitempty"`
	Repository       string        `json:"repository,omitempty"`
	Runtime          string        `json:"runtime,omitempty"` // builtin | process | remote
	Enabled          bool          `json:"enabled"`
	BuiltIn          bool          `json:"built_in"`
	Status           string        `json:"status"` // active | disabled | error
	Description      string        `json:"description"`
	Capabilities     Capabilities  `json:"capabilities"`
	ConfigSchema     []SchemaField `json:"config_schema,omitempty"`
	CredentialSchema []SchemaField `json:"credential_schema,omitempty"`
}

func builtinChatGPTDescriptor() Descriptor {
	return Descriptor{
		ID:          string(ChatGPT),
		Kind:        ChatGPT,
		DisplayName: "ChatGPT (Web)",
		Version:     "builtin",
		Author:      "chat2api",
		Runtime:     "builtin",
		Enabled:     true,
		BuiltIn:     true,
		Status:      "active",
		Description: "ChatGPT Web / Codex 内置账号池（支持 Session / OAuth 自动续期、生图与 CPA 协议转换）",
		Capabilities: Capabilities{
			Responses: true,
			Chat:      true,
			Streaming: true,
			Tools:     true,
			Images:    true,
			Refresh:   true,
			Models:    true,
		},
	}
}

// Adapter 是平台接入核心契约：统一消费标准 Responses API 原始 JSON，输出标准 Responses 事件/响应。
type Adapter interface {
	Kind() Kind
	ExecuteResponses(ctx context.Context, rawResponsesReq []byte, opts ExecutionOptions, emit func(responses.Event) error) (*responses.Response, error)
	Models(ctx context.Context, creds *Credentials) ([]Model, error)
}

// AccountTester 是可选账号测活契约。
type AccountTester interface {
	TestAccount(ctx context.Context, creds *Credentials) (TestResult, error)
}

// AccountRefresher 是可选账号续期契约。
type AccountRefresher interface {
	RefreshAccount(ctx context.Context, creds *Credentials) (*RefreshResult, error)
}

var (
	regMu       sync.RWMutex
	adapters    = map[Kind]Adapter{}
	descriptors = map[Kind]Descriptor{
		ChatGPT: builtinChatGPTDescriptor(),
	}
)

func RegisterAdapter(a Adapter) {
	regMu.Lock()
	defer regMu.Unlock()
	if a == nil {
		return
	}
	kind := a.Kind()
	adapters[kind] = a
	if d, ok := descriptors[kind]; ok {
		d.Enabled = true
		d.Status = "active"
		descriptors[kind] = d
	} else {
		descriptors[kind] = Descriptor{
			ID:          string(kind),
			Kind:        kind,
			DisplayName: string(kind),
			Runtime:     "process",
			Enabled:     true,
			Status:      "active",
		}
	}
}

func RegisterPlugin(desc Descriptor, a Adapter) {
	regMu.Lock()
	defer regMu.Unlock()
	kind := NormalizeKind(string(desc.Kind))
	if kind == ChatGPT && desc.ID != string(ChatGPT) {
		return
	}
	desc.Kind = kind
	if desc.ID == "" {
		desc.ID = string(kind)
	}
	if a != nil {
		adapters[kind] = a
		desc.Enabled = true
		if desc.Status == "" {
			desc.Status = "active"
		}
	} else {
		delete(adapters, kind)
		desc.Enabled = false
		if desc.Status == "" || desc.Status == "active" {
			desc.Status = "disabled"
		}
	}
	descriptors[kind] = desc
}

func UpdatePluginDescriptor(desc Descriptor) {
	regMu.Lock()
	defer regMu.Unlock()
	kind := NormalizeKind(string(desc.Kind))
	desc.Kind = kind
	if desc.ID == "" {
		desc.ID = string(kind)
	}
	if !desc.Enabled {
		delete(adapters, kind)
	}
	descriptors[kind] = desc
}

func UnregisterAdapter(kind Kind) {
	regMu.Lock()
	defer regMu.Unlock()
	delete(adapters, kind)
	if d, ok := descriptors[kind]; ok && !d.BuiltIn {
		d.Enabled = false
		if d.Status == "active" {
			d.Status = "disabled"
		}
		descriptors[kind] = d
	}
}

func UnregisterPlugin(kind Kind) {
	regMu.Lock()
	defer regMu.Unlock()
	if kind == ChatGPT {
		return
	}
	delete(adapters, kind)
	delete(descriptors, kind)
}

func GetAdapter(kind Kind) Adapter {
	regMu.RLock()
	defer regMu.RUnlock()
	return adapters[kind]
}

func GetDescriptor(kind Kind) (Descriptor, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	d, ok := descriptors[kind]
	if !ok {
		return Descriptor{}, false
	}
	if adapters[kind] != nil {
		d.Enabled = true
		if d.Status == "" || d.Status == "disabled" {
			d.Status = "active"
		}
	}
	return d, true
}

func IsEnabled(kind Kind) bool {
	regMu.RLock()
	defer regMu.RUnlock()
	return adapters[kind] != nil
}

func EnabledKinds() []Kind {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]Kind, 0, len(adapters))
	for k := range adapters {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i] == ChatGPT {
			return true
		}
		if out[j] == ChatGPT {
			return false
		}
		return out[i] < out[j]
	})
	return out
}

func RegisteredAdapters() []Kind {
	return EnabledKinds()
}

func Descriptors() []Descriptor {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]Descriptor, 0, len(descriptors))
	for k, d := range descriptors {
		if adapters[k] != nil {
			d.Enabled = true
			if d.Status == "" || d.Status == "disabled" {
				d.Status = "active"
			}
		} else {
			d.Enabled = false
			if d.Status == "" || d.Status == "active" {
				d.Status = "disabled"
			}
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].BuiltIn != out[j].BuiltIn {
			return out[i].BuiltIn
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

func IsKnown(kind Kind) bool {
	regMu.RLock()
	defer regMu.RUnlock()
	_, ok := descriptors[kind]
	return ok
}

func NormalizeKind(kind string) Kind {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		return ChatGPT
	}
	return Kind(kind)
}
