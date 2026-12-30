// Package translator 提供参考 CLIProxyAPI (sdk/translator) 设计的格式对转换注册表。
//
// 所有入站端点与出站平台均以 FormatOpenAIResponse（标准 Responses API）为核心规范格式。
package translator

import "strings"

type Format string

const (
	// FormatOpenAIResponse 核心规范格式：标准 OpenAI Responses API (/v1/responses)。
	FormatOpenAIResponse Format = "openai-response"
	// FormatOpenAIChat OpenAI Chat Completions API (/v1/chat/completions)。
	FormatOpenAIChat Format = "openai"
	// FormatChatGPTWeb ChatGPT Web 后端协议 (/backend-api/f/conversation)。
	FormatChatGPTWeb Format = "chatgpt-web"

	// 预留后续平台格式标识（当前不激活对应平台，扩展时只需注册转换器与平台适配器）。
	FormatClaude Format = "claude"
	FormatGemini Format = "gemini"
	FormatCodex  Format = "codex"
)

func FromString(s string) Format {
	return Format(strings.ToLower(strings.TrimSpace(s)))
}
