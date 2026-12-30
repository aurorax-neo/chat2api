package responses_test

import (
	"chat2api/app/translator"
	_ "chat2api/app/translator/openai/responses"
	"chat2api/app/types/responses"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestChatCompletionsRequestToResponses(t *testing.T) {
	chatReq := `{
		"model": "gpt-6",
		"stream": true,
		"temperature": 0.7,
		"top_p": 0.9,
		"max_completion_tokens": 2048,
		"reasoning_effort": "high",
		"conversation_id": "conv-123",
		"parent_message_id": "msg-1",
		"response_format": {"type": "json_schema", "json_schema": {"name": "ans", "schema": {"type": "object"}}},
		"messages": [
			{"role": "system", "content": "Be concise."},
			{"role": "user", "content": [
				{"type": "text", "text": "Look at this"},
				{"type": "image_url", "image_url": {"url": "https://example.com/a.png"}}
			]},
			{"role": "assistant", "content": "", "tool_calls": [
				{"id": "call_1", "type": "function", "function": {"name": "get_weather", "arguments": "{\"city\":\"Tokyo\"}"}}
			]},
			{"role": "tool", "tool_call_id": "call_1", "content": "{\"temp\":22}"}
		],
		"tools": [
			{"type": "function", "function": {"name": "get_weather", "description": "Weather lookup", "parameters": {"type": "object"}}}
		],
		"functions": [
			{"name": "legacy_fn", "description": "Legacy", "parameters": {"type": "object"}}
		],
		"tool_choice": {"type": "function", "function": {"name": "get_weather"}}
	}`

	out, err := translator.TranslateRequest(translator.FormatOpenAIChat, translator.FormatOpenAIResponse, "gpt-6", []byte(chatReq), true)
	if err != nil {
		t.Fatalf("TranslateRequest failed: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("unmarshal responses req: %v", err)
	}
	if parsed["instructions"] != "Be concise." {
		t.Fatalf("expected instructions='Be concise.', got %v", parsed["instructions"])
	}
	if parsed["max_output_tokens"] != float64(2048) {
		t.Fatalf("expected max_output_tokens=2048, got %v", parsed["max_output_tokens"])
	}
	if parsed["conversation_id"] != "conv-123" || parsed["parent_message_id"] != "msg-1" {
		t.Fatalf("expected conversation/parent preserved, got %v %v", parsed["conversation_id"], parsed["parent_message_id"])
	}
	reasoning, _ := parsed["reasoning"].(map[string]any)
	if reasoning == nil || reasoning["effort"] != "high" {
		t.Fatalf("expected reasoning.effort=high, got %v", parsed["reasoning"])
	}
	textObj, _ := parsed["text"].(map[string]any)
	formatObj, _ := textObj["format"].(map[string]any)
	if formatObj == nil || formatObj["type"] != "json_schema" {
		t.Fatalf("expected text.format.type=json_schema, got %v", parsed["text"])
	}
	tools, _ := parsed["tools"].([]any)
	if len(tools) != 2 {
		t.Fatalf("expected 2 tools (1 standard + 1 legacy function), got %d: %v", len(tools), tools)
	}
	input, _ := parsed["input"].([]any)
	if len(input) != 3 {
		t.Fatalf("expected 3 input items (user multimodal, function_call, function_call_output), got %d: %s", len(input), string(out))
	}
	firstItem := input[0].(map[string]any)
	parts := firstItem["content"].([]any)
	if len(parts) != 2 || parts[1].(map[string]any)["type"] != "input_image" {
		t.Fatalf("expected input_image part, got %v", parts)
	}
	if input[1].(map[string]any)["type"] != "function_call" || input[2].(map[string]any)["type"] != "function_call_output" {
		t.Fatalf("expected function_call and function_call_output items, got %v", input)
	}
}

func TestResponsesStreamToChatCompletions_ReasoningMultiToolAndIncomplete(t *testing.T) {
	t.Run("reasoning_text_and_two_interleaved_tools", func(t *testing.T) {
		var state any
		var allChunks []string
		feed := func(ev responses.Event) {
			raw, _ := json.Marshal(ev)
			chunks := translator.TranslateStream(context.Background(), translator.FormatOpenAIResponse, translator.FormatOpenAIChat, "gpt-6", nil, nil, raw, &state)
			for _, c := range chunks {
				allChunks = append(allChunks, string(c))
			}
		}

		respID := "resp_123"
		feed(responses.CreatedEvent(respID, "gpt-6", 1700000000))
		feed(responses.Event{Type: "response.reasoning_summary_text.delta", ResponseID: respID, Delta: "Think "})
		feed(responses.Event{Type: "response.reasoning_summary_text.delta", ResponseID: respID, Delta: "step."})
		feed(responses.Event{Type: "response.output_text.delta", ResponseID: respID, Delta: "Hi "})
		feed(responses.Event{Type: "response.output_text.delta", ResponseID: respID, Delta: "there"})

		fc1 := responses.FunctionCallOutputItem("fc_1", "call_a", "tool_a", "", "in_progress")
		fc2 := responses.FunctionCallOutputItem("fc_2", "call_b", "tool_b", "", "in_progress")
		feed(responses.OutputItemAddedEvent(respID, 1, &fc1))
		feed(responses.OutputItemAddedEvent(respID, 2, &fc2))
		feed(responses.Event{Type: "response.function_call_arguments.delta", ResponseID: respID, ItemID: "fc_1", OutputIndex: 1, Delta: `{"x":`})
		feed(responses.Event{Type: "response.function_call_arguments.delta", ResponseID: respID, ItemID: "fc_2", OutputIndex: 2, Delta: `{"y":`})
		feed(responses.Event{Type: "response.function_call_arguments.delta", ResponseID: respID, ItemID: "fc_1", OutputIndex: 1, Delta: `1}`})
		feed(responses.Event{Type: "response.function_call_arguments.delta", ResponseID: respID, ItemID: "fc_2", OutputIndex: 2, Delta: `2}`})

		comp := responses.CompletedEvent(respID, "gpt-6", 1700000000, []responses.OutputItem{
			responses.TextOutputItem("msg_1", "Hi there", "completed"),
			responses.FunctionCallOutputItem("fc_1", "call_a", "tool_a", `{"x":1}`, "completed"),
			responses.FunctionCallOutputItem("fc_2", "call_b", "tool_b", `{"y":2}`, "completed"),
		})
		comp.Response.Usage = &responses.ResponseUsage{InputTokens: 10, OutputTokens: 20, TotalTokens: 30}
		feed(comp)

		var reasoning, content, finishReason string
		toolArgs := map[int]string{}
		toolNames := map[int]string{}
		sawDone := false
		sawUsage := false

		for _, line := range allChunks {
			trimmed := strings.TrimSpace(line)
			if trimmed == "data: [DONE]" {
				sawDone = true
				continue
			}
			payload := strings.TrimPrefix(trimmed, "data: ")
			var chunk map[string]any
			if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
				t.Fatalf("invalid SSE JSON chunk %q: %v", trimmed, err)
			}
			if u, ok := chunk["usage"].(map[string]any); ok && u["total_tokens"] == float64(30) {
				sawUsage = true
			}
			choices, _ := chunk["choices"].([]any)
			if len(choices) == 0 {
				continue
			}
			ch := choices[0].(map[string]any)
			if fr, ok := ch["finish_reason"].(string); ok && fr != "" {
				finishReason = fr
			}
			if delta, ok := ch["delta"].(map[string]any); ok {
				if r, ok := delta["reasoning_content"].(string); ok {
					reasoning += r
				}
				if c, ok := delta["content"].(string); ok {
					content += c
				}
				if tcs, ok := delta["tool_calls"].([]any); ok {
					for _, rawTC := range tcs {
						tc := rawTC.(map[string]any)
						idx := int(tc["index"].(float64))
						fn := tc["function"].(map[string]any)
						if n, ok := fn["name"].(string); ok && n != "" {
							toolNames[idx] = n
						}
						if a, ok := fn["arguments"].(string); ok {
							toolArgs[idx] += a
						}
					}
				}
			}
		}

		if reasoning != "Think step." || content != "Hi there" {
			t.Fatalf("unexpected reasoning=%q content=%q", reasoning, content)
		}
		if toolNames[0] != "tool_a" || toolArgs[0] != `{"x":1}` || toolNames[1] != "tool_b" || toolArgs[1] != `{"y":2}` {
			t.Fatalf("unexpected tools names=%v args=%v", toolNames, toolArgs)
		}
		if finishReason != "tool_calls" || !sawDone || !sawUsage {
			t.Fatalf("expected finish_reason=tool_calls sawDone=true sawUsage=true, got %q %v %v", finishReason, sawDone, sawUsage)
		}
	})

	t.Run("incomplete_max_output_tokens_maps_to_length", func(t *testing.T) {
		var state any
		var lastFinish string
		inc := responses.IncompleteEvent("resp_inc", "gpt-6", 1700000000, "max_output_tokens", []responses.OutputItem{
			responses.TextOutputItem("msg_1", "partial", "incomplete"),
		})
		raw, _ := json.Marshal(inc)
		chunks := translator.TranslateStream(context.Background(), translator.FormatOpenAIResponse, translator.FormatOpenAIChat, "gpt-6", nil, nil, raw, &state)
		for _, c := range chunks {
			s := strings.TrimSpace(string(c))
			if strings.HasPrefix(s, "data: {") {
				var chunk map[string]any
				if json.Unmarshal([]byte(strings.TrimPrefix(s, "data: ")), &chunk) == nil {
					if choices, ok := chunk["choices"].([]any); ok && len(choices) > 0 {
						if fr, ok := choices[0].(map[string]any)["finish_reason"].(string); ok && fr != "" {
							lastFinish = fr
						}
					}
				}
			}
		}
		if lastFinish != "length" {
			t.Fatalf("expected finish_reason=length for max_output_tokens, got %q", lastFinish)
		}
	})
}

func TestResponsesNonStreamToChatCompletions(t *testing.T) {
	resp := &responses.Response{
		ID:             "resp_abc",
		Object:         "response",
		CreatedAt:      1700000000,
		Status:         "completed",
		Model:          "gpt-6",
		ConversationID: "conv-9",
		MessageID:      "msg-9",
		Output: []responses.OutputItem{
			responses.ReasoningOutputItem("rs_1", "deep thought", "completed"),
			responses.TextOutputItem("msg_1", "Answer", "completed"),
			responses.FunctionCallOutputItem("fc_1", "call_9", "lookup", `{"q":"go"}`, "completed"),
		},
		Usage: &responses.ResponseUsage{InputTokens: 12, OutputTokens: 18, TotalTokens: 30},
	}
	raw, _ := json.Marshal(resp)
	var state any
	out := translator.TranslateNonStream(context.Background(), translator.FormatOpenAIResponse, translator.FormatOpenAIChat, "gpt-6", nil, nil, raw, &state)

	var parsed map[string]any
	if err := json.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("invalid chat completion json: %v body=%s", err, string(out))
	}
	if parsed["object"] != "chat.completion" || parsed["conversation_id"] != "conv-9" || parsed["message_id"] != "msg-9" {
		t.Fatalf("unexpected top-level fields: %v", parsed)
	}
	choices := parsed["choices"].([]any)
	ch0 := choices[0].(map[string]any)
	if ch0["finish_reason"] != "tool_calls" {
		t.Fatalf("expected finish_reason=tool_calls, got %v", ch0["finish_reason"])
	}
	msg := ch0["message"].(map[string]any)
	if msg["content"] != "Answer" || msg["reasoning_content"] != "deep thought" {
		t.Fatalf("unexpected message: %v", msg)
	}
	tcs := msg["tool_calls"].([]any)
	if len(tcs) != 1 || tcs[0].(map[string]any)["id"] != "call_9" {
		t.Fatalf("unexpected tool_calls: %v", tcs)
	}
}
