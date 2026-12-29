package responses

import (
	"encoding/json"
	"fmt"
	"strings"
)

type chatReqPayload struct {
	Model               string                   `json:"model"`
	Messages            []map[string]any         `json:"messages"`
	Stream              bool                     `json:"stream"`
	Tools               []map[string]any         `json:"tools"`
	Functions           []map[string]any         `json:"functions"`
	ToolChoice          any                      `json:"tool_choice"`
	FunctionCall        any                      `json:"function_call"`
	Temperature         *float64                 `json:"temperature"`
	TopP                *float64                 `json:"top_p"`
	Stop                any                      `json:"stop"`
	MaxTokens           *int                     `json:"max_tokens"`
	MaxCompletionTokens *int                     `json:"max_completion_tokens"`
	ResponseFormat      map[string]any           `json:"response_format"`
	ReasoningEffort     string                   `json:"reasoning_effort"`
	User                string                   `json:"user"`
	Metadata            map[string]any           `json:"metadata"`
	Store               *bool                    `json:"store"`
	ConversationID      string                   `json:"conversation_id"`
	ParentMessageID     string                   `json:"parent_message_id"`
	StreamOptions       map[string]any           `json:"stream_options"`
}

// ConvertChatCompletionsRequestToResponses 将 OpenAI Chat Completions 请求转换为标准 Responses API JSON。
func ConvertChatCompletionsRequestToResponses(model string, rawJSON []byte, stream bool) ([]byte, error) {
	var src chatReqPayload
	if err := json.Unmarshal(rawJSON, &src); err != nil {
		return nil, fmt.Errorf("invalid chat completions json: %w", err)
	}
	if strings.TrimSpace(model) == "" {
		model = src.Model
	}
	out := map[string]any{
		"model":  model,
		"stream": stream,
	}

	var instructions []string
	input := make([]any, 0, len(src.Messages))

	for _, msg := range src.Messages {
		role := strings.ToLower(strings.TrimSpace(strVal(msg["role"])))
		switch role {
		case "system", "developer":
			if txt := extractPlainText(msg["content"]); txt != "" {
				instructions = append(instructions, txt)
			}
		case "tool", "function":
			callID := strings.TrimSpace(strVal(msg["tool_call_id"]))
			if callID == "" {
				callID = strings.TrimSpace(strVal(msg["name"]))
			}
			input = append(input, map[string]any{
				"type":    "function_call_output",
				"call_id": callID,
				"output":  extractPlainText(msg["content"]),
			})
		case "assistant":
			if content := convertMessageContent(msg["content"], "output_text"); content != nil {
				if s, ok := content.(string); !ok || strings.TrimSpace(s) != "" {
					input = append(input, map[string]any{
						"type":    "message",
						"role":    "assistant",
						"content": content,
					})
				}
			}
			if tcs, ok := msg["tool_calls"].([]any); ok {
				for _, rawTC := range tcs {
					tc, ok := rawTC.(map[string]any)
					if !ok {
						continue
					}
					fn, _ := tc["function"].(map[string]any)
					callID := strings.TrimSpace(strVal(tc["id"]))
					name := strings.TrimSpace(strVal(fn["name"]))
					args := strVal(fn["arguments"])
					if name == "" {
						continue
					}
					input = append(input, map[string]any{
						"type":      "function_call",
						"call_id":   callID,
						"name":      name,
						"arguments": args,
					})
				}
			}
			if fc, ok := msg["function_call"].(map[string]any); ok {
				if name := strings.TrimSpace(strVal(fc["name"])); name != "" {
					input = append(input, map[string]any{
						"type":      "function_call",
						"call_id":   "call_" + name,
						"name":      name,
						"arguments": strVal(fc["arguments"]),
					})
				}
			}
		default:
			if role == "" {
				role = "user"
			}
			input = append(input, map[string]any{
				"type":    "message",
				"role":    role,
				"content": convertMessageContent(msg["content"], "input_text"),
			})
		}
	}

	if len(instructions) > 0 {
		out["instructions"] = strings.Join(instructions, "\n\n")
	}
	out["input"] = input

	// Tools + legacy functions
	tools := make([]any, 0, len(src.Tools)+len(src.Functions))
	for _, t := range src.Tools {
		ttype := strings.ToLower(strings.TrimSpace(strVal(t["type"])))
		if ttype == "function" {
			if fn, ok := t["function"].(map[string]any); ok {
				item := map[string]any{
					"type":        "function",
					"name":        strVal(fn["name"]),
					"description": strVal(fn["description"]),
					"parameters":  fn["parameters"],
				}
				if strict, exists := fn["strict"]; exists {
					item["strict"] = strict
				}
				tools = append(tools, item)
				continue
			}
		}
		tools = append(tools, t)
	}
	for _, fn := range src.Functions {
		name := strings.TrimSpace(strVal(fn["name"]))
		if name == "" {
			continue
		}
		tools = append(tools, map[string]any{
			"type":        "function",
			"name":        name,
			"description": strVal(fn["description"]),
			"parameters":  fn["parameters"],
		})
	}
	if len(tools) > 0 {
		out["tools"] = tools
	}

	// Tool choice + legacy function_call
	if src.ToolChoice != nil {
		out["tool_choice"] = convertToolChoice(src.ToolChoice)
	} else if src.FunctionCall != nil {
		out["tool_choice"] = convertLegacyFunctionCall(src.FunctionCall)
	}

	if src.Temperature != nil {
		out["temperature"] = *src.Temperature
	}
	if src.TopP != nil {
		out["top_p"] = *src.TopP
	}
	if src.Stop != nil {
		out["stop"] = src.Stop
	}
	if src.MaxCompletionTokens != nil {
		out["max_output_tokens"] = *src.MaxCompletionTokens
	} else if src.MaxTokens != nil {
		out["max_output_tokens"] = *src.MaxTokens
	}
	if len(src.ResponseFormat) > 0 {
		out["text"] = map[string]any{"format": src.ResponseFormat}
	}
	if eff := strings.TrimSpace(src.ReasoningEffort); eff != "" {
		out["reasoning"] = map[string]any{"effort": eff}
	}
	if src.User != "" {
		out["user"] = src.User
	}
	if len(src.Metadata) > 0 {
		out["metadata"] = src.Metadata
	}
	if src.Store != nil {
		out["store"] = *src.Store
	}
	if strings.TrimSpace(src.ConversationID) != "" {
		out["conversation_id"] = strings.TrimSpace(src.ConversationID)
	}
	if strings.TrimSpace(src.ParentMessageID) != "" {
		out["parent_message_id"] = strings.TrimSpace(src.ParentMessageID)
	}

	return json.Marshal(out)
}

func convertMessageContent(content any, defaultTextType string) any {
	switch v := content.(type) {
	case nil:
		return ""
	case string:
		return v
	case []any:
		parts := make([]any, 0, len(v))
		for _, raw := range v {
			m, ok := raw.(map[string]any)
			if !ok {
				if s, ok := raw.(string); ok {
					parts = append(parts, map[string]any{"type": defaultTextType, "text": s})
				}
				continue
			}
			pt := strings.ToLower(strings.TrimSpace(strVal(m["type"])))
			switch pt {
			case "text", "input_text", "output_text":
				parts = append(parts, map[string]any{"type": defaultTextType, "text": strVal(m["text"])})
			case "image_url":
				var imgURL, detail string
				switch iv := m["image_url"].(type) {
				case string:
					imgURL = iv
				case map[string]any:
					imgURL = strVal(iv["url"])
					detail = strVal(iv["detail"])
				}
				if imgURL != "" {
					part := map[string]any{"type": "input_image", "image_url": imgURL}
					if detail != "" {
						part["detail"] = detail
					}
					parts = append(parts, part)
				}
			case "input_image":
				parts = append(parts, m)
			default:
				if txt := strVal(m["text"]); txt != "" {
					parts = append(parts, map[string]any{"type": defaultTextType, "text": txt})
				}
			}
		}
		return parts
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}

func convertToolChoice(tc any) any {
	m, ok := tc.(map[string]any)
	if !ok {
		return tc
	}
	if strVal(m["type"]) == "function" {
		if fn, ok := m["function"].(map[string]any); ok {
			return map[string]any{"type": "function", "name": strVal(fn["name"])}
		}
	}
	return tc
}

func convertLegacyFunctionCall(fc any) any {
	switch v := fc.(type) {
	case string:
		return v
	case map[string]any:
		if name := strings.TrimSpace(strVal(v["name"])); name != "" {
			return map[string]any{"type": "function", "name": name}
		}
	}
	return fc
}

func extractPlainText(content any) string {
	switch v := content.(type) {
	case nil:
		return ""
	case string:
		return v
	case []any:
		var b strings.Builder
		for _, item := range v {
			switch it := item.(type) {
			case string:
				b.WriteString(it)
			case map[string]any:
				if t := strVal(it["text"]); t != "" {
					b.WriteString(t)
				}
			}
		}
		return b.String()
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}

func strVal(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}
