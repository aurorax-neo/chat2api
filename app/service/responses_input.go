package service

import (
	"chat2api/app/types/completions"
	"chat2api/app/types/responses"
	"encoding/json"
	"strings"
)

func completionMessagesFromResponse(req *responses.ApiReq) []completions.ApiMessage {
	messages := make([]completions.ApiMessage, 0)
	if strings.TrimSpace(req.Instructions) != "" {
		messages = append(messages, completions.ApiMessage{Role: "system", Content: strings.TrimSpace(req.Instructions)})
	}
	return append(messages, completionMessagesFromResponseInput(req.Input)...)
}

func completionMessagesFromResponseInput(input interface{}) []completions.ApiMessage {
	switch v := input.(type) {
	case string:
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return []completions.ApiMessage{{Role: "user", Content: strings.TrimSpace(v)}}
	case map[string]interface{}:
		if msg, ok := apiMessageFromResponseItem(v); ok {
			return []completions.ApiMessage{msg}
		}
		return nil
	case []interface{}:
		messages := make([]completions.ApiMessage, 0, len(v))
		for _, item := range v {
			if part, ok := item.(map[string]interface{}); ok {
				if msg, ok := apiMessageFromResponseItem(part); ok {
					messages = append(messages, msg)
				}
			}
		}
		return messages
	default:
		return nil
	}
}

// apiMessageFromResponseItem 把 Responses API 的 input item 转为 Chat Completions 消息。
// 支持普通消息、function_call（assistant tool_calls）和 function_call_output（role=tool）。
func apiMessageFromResponseItem(item map[string]interface{}) (completions.ApiMessage, bool) {
	itemType := strings.TrimSpace(responseStringValue(item["type"], ""))
	switch itemType {
	case "function_call":
		name := strings.TrimSpace(responseStringValue(item["name"], ""))
		if name == "" {
			return completions.ApiMessage{}, false
		}
		callID := strings.TrimSpace(responseStringValue(item["call_id"], responseStringValue(item["id"], "")))
		arguments := responseStringValue(item["arguments"], "")
		return completions.ApiMessage{
			Role: "assistant",
			ToolCalls: []completions.ToolCall{{
				ID:   callID,
				Type: "function",
				Function: completions.ToolCallFunction{
					Name:      name,
					Arguments: arguments,
				},
			}},
		}, true
	case "function_call_output":
		callID := strings.TrimSpace(responseStringValue(item["call_id"], ""))
		if callID == "" {
			return completions.ApiMessage{}, false
		}
		output := ""
		if value, ok := item["output"]; ok {
			output = responseItemOutputText(value)
		}
		return completions.ApiMessage{
			Role:       "tool",
			Name:       strings.TrimSpace(responseStringValue(item["name"], "")),
			ToolCallID: callID,
			Content:    output,
		}, true
	case "reasoning", "compaction", "compaction_trigger", "context_compaction", "web_search_call", "local_shell_call", "local_shell_call_output":
		return completions.ApiMessage{}, false
	}
	if itemType != "" && itemType != "message" {
		return completions.ApiMessage{}, false
	}
	role := responseStringValue(item["role"], "user")
	if strings.TrimSpace(role) == "" {
		role = "user"
	}
	content := responseMessageContent(item)
	if !responseContentHasValue(content) {
		return completions.ApiMessage{}, false
	}
	return completions.ApiMessage{Role: role, Content: content}, true
}

func responseItemOutputText(value interface{}) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	default:
		data, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		return string(data)
	}
}

func responseMessageContent(item map[string]interface{}) interface{} {
	if content, ok := item["content"].([]interface{}); ok {
		return content
	}
	return responseMessageContentText(item)
}

func responseContentHasValue(content interface{}) bool {
	switch v := content.(type) {
	case string:
		return strings.TrimSpace(v) != ""
	case []interface{}:
		return len(v) > 0
	default:
		return v != nil
	}
}

func responseMessageContentText(item map[string]interface{}) string {
	if text := responseStringValue(item["text"], ""); text != "" {
		return text
	}
	if text := responseStringValue(item["content"], ""); text != "" {
		return text
	}
	if content, ok := item["content"].([]interface{}); ok {
		parts := make([]string, 0, len(content))
		for _, raw := range content {
			if part, ok := raw.(map[string]interface{}); ok {
				if text := responseStringValue(part["text"], ""); text != "" {
					parts = append(parts, text)
				}
			}
		}
		return strings.Join(parts, "")
	}
	if isResponsesContentPart(item) {
		return responseStringValue(item["text"], "")
	}
	data, _ := json.Marshal(item)
	return string(data)
}

func isResponsesContentPart(item map[string]interface{}) bool {
	switch responseStringValue(item["type"], "") {
	case "text", "input_text", "output_text":
		return true
	default:
		return false
	}
}

func hasResponsesImageGenerationTool(req *responses.ApiReq) bool {
	if responseToolChoiceType(req.ToolChoice) == "image_generation" {
		return true
	}
	tools := req.Tools
	for _, tool := range tools {
		if strings.TrimSpace(tool.Type) == "image_generation" {
			return true
		}
	}
	return false
}

func completionToolsFromResponses(tools []responses.Tool) []completions.Tool {
	out := make([]completions.Tool, 0, len(tools))
	for _, tool := range tools {
		if strings.TrimSpace(tool.Type) != "function" {
			continue
		}
		out = append(out, completions.Tool{
			Type: "function",
			Function: completions.ToolFunction{
				Name:        strings.TrimSpace(tool.Name),
				Description: tool.Description,
				Parameters:  tool.Parameters,
				Strict:      tool.Strict,
			},
		})
	}
	return out
}

func completionToolChoiceFromResponses(value interface{}) interface{} {
	switch v := value.(type) {
	case map[string]interface{}:
		if strings.TrimSpace(responseStringValue(v["type"], "")) == "function" {
			if _, ok := v["function"]; ok {
				return v
			}
			if name := strings.TrimSpace(responseStringValue(v["name"], "")); name != "" {
				return map[string]interface{}{
					"type":     "function",
					"function": map[string]interface{}{"name": name},
				}
			}
		}
	}
	return value
}

func responseToolChoiceType(value interface{}) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case map[string]interface{}:
		return strings.TrimSpace(responseStringValue(v["type"], ""))
	default:
		return ""
	}
}

func hasResponsesNonImageTools(tools []responses.Tool) bool {
	for _, tool := range tools {
		if strings.TrimSpace(tool.Type) != "" && strings.TrimSpace(tool.Type) != "image_generation" {
			return true
		}
	}
	return false
}

func responseStringValue(value interface{}, fallback string) string {
	if s, ok := value.(string); ok && strings.TrimSpace(s) != "" {
		return s
	}
	return fallback
}

// applyResponseCallNames 给缺少 name 的 tool 消息（来自 function_call_output）补上工具名。
func applyResponseCallNames(messages []completions.ApiMessage, callNames map[string]string) {
	if len(callNames) == 0 {
		return
	}
	for i := range messages {
		if strings.TrimSpace(messages[i].Role) != "tool" {
			continue
		}
		if strings.TrimSpace(messages[i].Name) != "" {
			continue
		}
		if name := callNames[strings.TrimSpace(messages[i].ToolCallID)]; name != "" {
			messages[i].Name = name
		}
	}
}

// toolCallNames 从 ToolCall 列表提取 call_id → name 映射。
func toolCallNames(calls []completions.ToolCall) map[string]string {
	if len(calls) == 0 {
		return nil
	}
	names := make(map[string]string, len(calls))
	for _, call := range calls {
		id := strings.TrimSpace(call.ID)
		name := strings.TrimSpace(call.Function.Name)
		if id != "" && name != "" {
			names[id] = name
		}
	}
	return names
}
