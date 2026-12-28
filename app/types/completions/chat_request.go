package completions

import (
	"fmt"
	"strings"

	"chat2api/app/browserfp"
	"chat2api/app/types/chat"

	"github.com/google/uuid"
)

func BuildChatRequest(apiReq *ApiReq) *chat.Request {
	messages := make([]chat.Message, 0, len(apiReq.Messages)+4)
	systemHints := make([]string, 0)
	if hint := responseFormatHint(apiReq.ResponseFormat); hint != "" {
		systemHints = append(systemHints, hint)
	}
	if hint := stopHint(apiReq.Stop); hint != "" {
		systemHints = append(systemHints, hint)
	}
	if hint := maxTokenHint(apiReq); hint != "" {
		systemHints = append(systemHints, hint)
	}
	if len(systemHints) > 0 {
		messages = append(messages, chat.Message{
			Id:      uuid.New().String(),
			Author:  chat.Author{Role: "system"},
			Content: chat.Content{ContentType: "text", Parts: []interface{}{strings.Join(systemHints, "\n\n")}},
		})
	}
	for _, apiMessage := range apiReq.Messages {
		content := chatContentFromOpenAI(apiMessage.Content)
		messages = append(messages, chat.Message{
			Id: uuid.New().String(),
			Author: chat.Author{
				Role: apiMessage.Role,
			},
			Content: content,
		})
	}
	parentMessageId := strings.TrimSpace(apiReq.ParentMessageId)
	if parentMessageId == "" {
		parentMessageId = "client-created-root"
	}

	model := normalizeModel(apiReq.Model)
	reasonHints := make([]string, 0)
	if usesReasonSystemHint(model, apiReq.ReasoningEffort) {
		// 2026-12 线上协议: 思考模式通过 model=auto + system_hints:["reason"] 触发。
		model = "auto"
		reasonHints = append(reasonHints, "reason")
	}

	return &chat.Request{
		Action:                  "next",
		Messages:                messages,
		ConversationId:          strings.TrimSpace(apiReq.ConversationId),
		ParentMessageId:         parentMessageId,
		Model:                   model,
		ClientPrepareState:      "success",
		Timezone:                "Asia/Shanghai",
		TimeZoneOffsetMin:       -480,
		TurnAttribution:         map[string]string{"turn_trigger": "composer"},
		IsDoNotRemember:         false,
		SystemHints:             reasonHints,
		SupportedEncodings:      []string{"v1"},
		BrowserContext:          map[string]string{"instance_id": browserfp.BrowserInstanceID()},
		GenuiStateSnapshots:     []interface{}{},
		SupportsBazaarBottom:    true,
		SupportsBazaarAdFollows: true,
		ClientContextualInfo: chat.ClientContextualInfo{
			IsDarkMode:                      false,
			TimeSinceLoaded:                 120,
			PageHeight:                      1014,
			PageWidth:                       1055,
			PixelRatio:                      1,
			ScreenHeight:                    1080,
			ScreenWidth:                     1920,
			AppName:                         "chatgpt.com",
			AppSurface:                      "codex_browser",
			SupportsPreciseLocationDeferral: true,
			HasWebPushCapabilities:          true,
			SupportedBeaconActions:          []string{"open_plan_pricing", "open_dot_with_draft"},
			WebPushNotificationPermission:   "default",
		},
		ThinkingEffort: normalizeThinkingEffort(apiReq.ReasoningEffort),
	}
}

// usesReasonSystemHint 判断是否应向上游注入 system_hints:["reason"] 开启思考模式。
func usesReasonSystemHint(model string, reasoningEffort string) bool {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "gpt-5-6-t-mini", "gpt-5-6-thinking":
		return true
	}
	switch strings.ToLower(strings.TrimSpace(reasoningEffort)) {
	case "medium", "extended", "high", "xhigh", "max":
		return true
	}
	return false
}

func responseFormatHint(format *ResponseFormat) string {
	if format == nil {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(format.Type)) {
	case "json_object":
		return "You must respond in valid JSON format only. Do not include any text outside the JSON object."
	case "json_schema":
		return "You must respond in valid JSON format only, following the specified schema."
	default:
		return ""
	}
}

func stopHint(stop *StopParam) string {
	if stop == nil || len(stop.Values) == 0 {
		return ""
	}
	parts := make([]string, 0, len(stop.Values))
	for _, value := range stop.Values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("%q", value))
	}
	if len(parts) == 0 {
		return ""
	}
	return "Stop generating when you reach any of these sequences: " + strings.Join(parts, " or ") + "."
}

func maxTokenHint(apiReq *ApiReq) string {
	if apiReq.MaxCompletionTokens != nil && *apiReq.MaxCompletionTokens > 0 {
		return fmt.Sprintf("Limit your response to at most %d tokens.", *apiReq.MaxCompletionTokens)
	}
	if apiReq.MaxTokens != nil && *apiReq.MaxTokens > 0 {
		return fmt.Sprintf("Limit your response to at most %d tokens.", *apiReq.MaxTokens)
	}
	return ""
}

func normalizeThinkingEffort(effort string) string {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "minimal", "none", "low":
		return "low"
	case "high", "xhigh", "max":
		return "high"
	case "medium", "standard", "":
		return "standard"
	default:
		return "standard"
	}
}

func chatContentFromOpenAI(content interface{}) chat.Content {
	textParts := make([]string, 0)
	imageParts := make([]interface{}, 0)
	collectOpenAIContent(content, &textParts, &imageParts)
	text := strings.TrimSpace(strings.Join(textParts, ""))
	if len(imageParts) == 0 {
		return chat.Content{ContentType: "text", Parts: []interface{}{text}}
	}
	parts := make([]interface{}, 0, len(imageParts)+1)
	parts = append(parts, imageParts...)
	if text != "" {
		parts = append(parts, text)
	}
	return chat.Content{ContentType: "multimodal_text", Parts: parts}
}

func collectOpenAIContent(value interface{}, textParts *[]string, imageParts *[]interface{}) {
	switch v := value.(type) {
	case string:
		*textParts = append(*textParts, v)
	case []interface{}:
		for _, item := range v {
			collectOpenAIContent(item, textParts, imageParts)
		}
	case map[string]interface{}:
		partType := strings.TrimSpace(stringValue(v["type"]))
		switch partType {
		case "text", "input_text", "output_text":
			*textParts = append(*textParts, stringValue(v["text"]))
		case "image_url", "input_image", "image":
			if image := imageValue(v); image != "" {
				*imageParts = append(*imageParts, map[string]interface{}{"type": "input_image", "image_url": image})
			}
		default:
			if content, ok := v["content"]; ok {
				collectOpenAIContent(content, textParts, imageParts)
			}
		}
	}
}

func stringValue(value interface{}) string {
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

func imageValue(item map[string]interface{}) string {
	for _, key := range []string{"image_url", "url", "base64", "b64_json"} {
		value, ok := item[key]
		if !ok {
			continue
		}
		if text := stringValue(value); text != "" {
			return strings.TrimSpace(text)
		}
		if obj, ok := value.(map[string]interface{}); ok {
			for _, nested := range []string{"url", "image_url", "base64", "b64_json"} {
				if text := stringValue(obj[nested]); text != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	if source, ok := item["source"].(map[string]interface{}); ok && stringValue(source["type"]) == "base64" {
		return strings.TrimSpace(stringValue(source["data"]))
	}
	return ""
}

func normalizeModel(model string) string {
	model = strings.TrimSpace(model)
	if model == "" {
		return "auto"
	}
	return model
}
