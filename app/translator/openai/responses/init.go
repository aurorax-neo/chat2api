package responses

import "chat2api/app/translator"

func init() {
	// 入站请求：OpenAI Chat Completions -> 标准 OpenAI Responses API
	translator.Register(
		translator.FormatOpenAIChat,
		translator.FormatOpenAIResponse,
		ConvertChatCompletionsRequestToResponses,
		translator.ResponseTransform{},
	)
	// 出站响应：标准 OpenAI Responses API -> OpenAI Chat Completions（流式与非流式）
	translator.Register(
		translator.FormatOpenAIResponse,
		translator.FormatOpenAIChat,
		nil,
		translator.ResponseTransform{
			Stream:    ConvertResponsesStreamToChatCompletions,
			NonStream: ConvertResponsesNonStreamToChatCompletions,
		},
	)
}
