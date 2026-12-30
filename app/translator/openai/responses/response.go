package responses

import (
	"chat2api/app/types/responses"
	"context"
	"encoding/json"
	"strings"
	"time"
)

type streamToChatState struct {
	ID              string
	Model           string
	Created         int64
	IncludeUsage    bool
	SentRole        bool
	HasToolCalls    bool
	Terminated      bool
	ToolIdxByItem   map[string]int
	ToolCallIDs     map[string]string
	ToolNames       map[string]string
	EmittedToolArgs map[string]bool
	NextToolIdx     int
}

func parseStreamIncludeUsage(origReq []byte) bool {
	if len(strings.TrimSpace(string(origReq))) == 0 {
		return true
	}
	var payload struct {
		StreamOptions struct {
			IncludeUsage bool `json:"include_usage"`
		} `json:"stream_options"`
	}
	if err := json.Unmarshal(origReq, &payload); err != nil {
		return false
	}
	return payload.StreamOptions.IncludeUsage
}

func ensureStreamState(state *any, model string, origReq []byte) *streamToChatState {
	if state != nil {
		if s, ok := (*state).(*streamToChatState); ok && s != nil {
			return s
		}
	}
	s := &streamToChatState{
		ID:              "chatcmpl-" + strings.TrimPrefix(responses.ResponseID(), "resp_"),
		Model:           model,
		Created:         time.Now().Unix(),
		IncludeUsage:    parseStreamIncludeUsage(origReq),
		ToolIdxByItem:   make(map[string]int),
		ToolCallIDs:     make(map[string]string),
		ToolNames:       make(map[string]string),
		EmittedToolArgs: make(map[string]bool),
	}
	if state != nil {
		*state = s
	}
	return s
}

func sseChunk(payload any) []byte {
	b, _ := json.Marshal(payload)
	return append(append([]byte("data: "), b...), []byte("\n\n")...)
}

func (s *streamToChatState) deltaChunk(delta map[string]any, finishReason any, usage any) []byte {
	if !s.SentRole && delta != nil {
		if _, hasRole := delta["role"]; !hasRole {
			delta["role"] = "assistant"
		}
		s.SentRole = true
	}
	choice := map[string]any{
		"index":         0,
		"delta":         delta,
		"finish_reason": finishReason,
	}
	if delta == nil {
		choice["delta"] = map[string]any{}
	}
	obj := map[string]any{
		"id":      s.ID,
		"object":  "chat.completion.chunk",
		"created": s.Created,
		"model":   s.Model,
		"choices": []any{choice},
	}
	if usage != nil {
		obj["usage"] = usage
	}
	return sseChunk(obj)
}

func (s *streamToChatState) usageOnlyChunk(usage any) []byte {
	return sseChunk(map[string]any{
		"id":      s.ID,
		"object":  "chat.completion.chunk",
		"created": s.Created,
		"model":   s.Model,
		"choices": []any{},
		"usage":   usage,
	})
}

func (s *streamToChatState) toolIndex(itemID string) int {
	if idx, ok := s.ToolIdxByItem[itemID]; ok {
		return idx
	}
	idx := s.NextToolIdx
	s.NextToolIdx++
	s.ToolIdxByItem[itemID] = idx
	return idx
}

// ConvertResponsesStreamToChatCompletions 有状态地把标准 Responses 事件 JSON 转换为 OpenAI Chat Completions SSE 块。
func ConvertResponsesStreamToChatCompletions(_ context.Context, model string, origReq, _, rawChunk []byte, state *any) [][]byte {
	s := ensureStreamState(state, model, origReq)
	var ev responses.Event
	if err := json.Unmarshal(rawChunk, &ev); err != nil {
		return nil
	}
	if ev.Response != nil {
		if ev.Response.ID != "" {
			s.ID = "chatcmpl-" + strings.TrimPrefix(ev.Response.ID, "resp_")
		}
		if ev.Response.Model != "" {
			s.Model = ev.Response.Model
		}
		if ev.Response.CreatedAt > 0 {
			s.Created = ev.Response.CreatedAt
		}
	}

	switch ev.Type {
	case "response.created":
		if !s.SentRole {
			return [][]byte{s.deltaChunk(map[string]any{"role": "assistant", "content": ""}, nil, nil)}
		}
		return nil

	case "response.reasoning_summary_text.delta":
		if ev.Delta == "" {
			return nil
		}
		return [][]byte{s.deltaChunk(map[string]any{"reasoning_content": ev.Delta}, nil, nil)}

	case "response.output_text.delta":
		if ev.Delta == "" {
			return nil
		}
		return [][]byte{s.deltaChunk(map[string]any{"content": ev.Delta}, nil, nil)}

	case "response.output_item.added":
		if ev.Item == nil || ev.Item.Type != "function_call" {
			return nil
		}
		itemKey := ev.Item.ID
		if itemKey == "" {
			itemKey = ev.Item.CallID
		}
		idx := s.toolIndex(itemKey)
		s.HasToolCalls = true
		callID := ev.Item.CallID
		if callID == "" {
			callID = itemKey
		}
		s.ToolCallIDs[itemKey] = callID
		s.ToolNames[itemKey] = ev.Item.Name
		tc := map[string]any{
			"index": idx,
			"id":    callID,
			"type":  "function",
			"function": map[string]any{
				"name":      ev.Item.Name,
				"arguments": "",
			},
		}
		return [][]byte{s.deltaChunk(map[string]any{"tool_calls": []any{tc}}, nil, nil)}

	case "response.function_call_arguments.delta":
		if ev.Delta == "" {
			return nil
		}
		itemKey := ev.ItemID
		if itemKey == "" {
			itemKey = ev.CallID
		}
		idx := s.toolIndex(itemKey)
		s.HasToolCalls = true
		s.EmittedToolArgs[itemKey] = true
		fn := map[string]any{"arguments": ev.Delta}
		tc := map[string]any{
			"index":    idx,
			"function": fn,
		}
		return [][]byte{s.deltaChunk(map[string]any{"tool_calls": []any{tc}}, nil, nil)}

	case "response.output_item.done":
		if ev.Item == nil || ev.Item.Type != "function_call" || ev.Item.Arguments == "" {
			return nil
		}
		itemKey := ev.Item.ID
		if itemKey == "" {
			itemKey = ev.Item.CallID
		}
		if s.EmittedToolArgs[itemKey] {
			return nil
		}
		idx := s.toolIndex(itemKey)
		s.HasToolCalls = true
		s.EmittedToolArgs[itemKey] = true
		tc := map[string]any{
			"index": idx,
			"function": map[string]any{
				"arguments": ev.Item.Arguments,
			},
		}
		return [][]byte{s.deltaChunk(map[string]any{"tool_calls": []any{tc}}, nil, nil)}

	case "response.completed", "response.incomplete":
		if s.Terminated {
			return nil
		}
		s.Terminated = true
		finishReason := "stop"
		if ev.Type == "response.incomplete" || (ev.Response != nil && ev.Response.Status == "incomplete") {
			finishReason = incompleteFinishReason(ev.Response)
		} else if s.HasToolCalls || responseHasToolCalls(ev.Response) {
			finishReason = "tool_calls"
		}
		var out [][]byte
		out = append(out, s.deltaChunk(nil, finishReason, nil))
		if s.IncludeUsage && ev.Response != nil && ev.Response.Usage != nil {
			out = append(out, s.usageOnlyChunk(buildChatCompletionsUsage(ev.Response.Usage)))
		}
		out = append(out, []byte("data: [DONE]\n\n"))
		return out

	case "response.failed":
		if s.Terminated {
			return nil
		}
		s.Terminated = true
		errMsg := "upstream response failed"
		errCode := "server_error"
		if ev.Response != nil && ev.Response.Error != nil {
			if m, ok := ev.Response.Error.(map[string]any); ok {
				if msg, _ := m["message"].(string); strings.TrimSpace(msg) != "" {
					errMsg = strings.TrimSpace(msg)
				}
				if code, _ := m["code"].(string); strings.TrimSpace(code) != "" {
					errCode = strings.TrimSpace(code)
				}
			}
		}
		errFrame := sseChunk(map[string]any{
			"error": map[string]any{
				"message": errMsg,
				"type":    "server_error",
				"code":    errCode,
			},
		})
		return [][]byte{errFrame, []byte("data: [DONE]\n\n")}
	}
	return nil
}

// ConvertResponsesNonStreamToChatCompletions 把标准 Responses JSON 转换为 OpenAI Chat Completions JSON。
func ConvertResponsesNonStreamToChatCompletions(_ context.Context, model string, _, _, rawResp []byte, _ *any) []byte {
	var resp responses.Response
	if err := json.Unmarshal(rawResp, &resp); err != nil {
		return rawResp
	}
	if resp.Model != "" {
		model = resp.Model
	}
	created := resp.CreatedAt
	if created == 0 {
		created = time.Now().Unix()
	}
	var textBuf, reasonBuf strings.Builder
	toolCalls := make([]map[string]any, 0)
	for _, item := range resp.Output {
		switch item.Type {
		case "reasoning":
			for _, sum := range item.Summary {
				if sum.Text != "" {
					reasonBuf.WriteString(sum.Text)
				}
			}
		case "message":
			for _, part := range item.Content {
				if part.Text != "" {
					textBuf.WriteString(part.Text)
				}
			}
		case "function_call":
			callID := item.CallID
			if callID == "" {
				callID = item.ID
			}
			toolCalls = append(toolCalls, map[string]any{
				"id":   callID,
				"type": "function",
				"function": map[string]any{
					"name":      item.Name,
					"arguments": item.Arguments,
				},
			})
		}
	}

	finishReason := "stop"
	if resp.Status == "incomplete" {
		finishReason = incompleteFinishReason(&resp)
	} else if len(toolCalls) > 0 {
		finishReason = "tool_calls"
	}

	msg := map[string]any{
		"role":    "assistant",
		"content": textBuf.String(),
	}
	if reasonBuf.Len() > 0 {
		msg["reasoning_content"] = reasonBuf.String()
	}
	if len(toolCalls) > 0 {
		msg["tool_calls"] = toolCalls
	}

	out := map[string]any{
		"id":      "chatcmpl-" + strings.TrimPrefix(resp.ID, "resp_"),
		"object":  "chat.completion",
		"created": created,
		"model":   model,
		"choices": []any{
			map[string]any{
				"index":         0,
				"message":       msg,
				"finish_reason": finishReason,
			},
		},
	}
	if resp.ConversationID != "" {
		out["conversation_id"] = resp.ConversationID
	}
	if resp.MessageID != "" {
		out["message_id"] = resp.MessageID
	}
	if resp.Usage != nil {
		out["usage"] = buildChatCompletionsUsage(resp.Usage)
	}
	b, _ := json.Marshal(out)
	return b
}

func buildChatCompletionsUsage(u *responses.ResponseUsage) map[string]any {
	if u == nil {
		return nil
	}
	usage := map[string]any{
		"prompt_tokens":     u.InputTokens,
		"completion_tokens": u.OutputTokens,
		"total_tokens":      u.TotalTokens,
	}
	if u.OutputTokensDetails.ReasoningTokens > 0 {
		usage["completion_tokens_details"] = map[string]any{
			"reasoning_tokens": u.OutputTokensDetails.ReasoningTokens,
		}
	}
	return usage
}

func incompleteFinishReason(resp *responses.Response) string {
	if resp != nil && resp.IncompleteDetails != nil {
		if m, ok := resp.IncompleteDetails.(map[string]any); ok {
			if r, _ := m["reason"].(string); r == "content_filter" {
				return "content_filter"
			}
		}
		if m, ok := resp.IncompleteDetails.(map[string]string); ok {
			if m["reason"] == "content_filter" {
				return "content_filter"
			}
		}
	}
	return "length"
}

func responseHasToolCalls(resp *responses.Response) bool {
	if resp == nil {
		return false
	}
	for _, item := range resp.Output {
		if item.Type == "function_call" {
			return true
		}
	}
	return false
}
