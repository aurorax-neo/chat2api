// Package translator 提供平台原生响应 → 标准 Responses API 的通用转换器。
//
// 参考 CLIProxyAPI 的 translator 设计：未来接 OpenAI Chat Completions 兼容平台时，
// 只需调用上游拿到 ChatCompletion / SSE chunk，再经此包转换为标准 Responses 对象/事件。
package translator

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"chat2api/app/types/responses"
)

type chatCompletionChoice struct {
	Index        int     `json:"index"`
	FinishReason *string `json:"finish_reason"`
	Message      *struct {
		Role      string      `json:"role"`
		Content   interface{} `json:"content"`
		ToolCalls []struct {
			ID       string `json:"id"`
			Type     string `json:"type"`
			Function struct {
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			} `json:"function"`
		} `json:"tool_calls"`
	} `json:"message"`
	Delta *struct {
		Role      string `json:"role"`
		Content   string `json:"content"`
		ToolCalls []struct {
			Index    int    `json:"index"`
			ID       string `json:"id"`
			Type     string `json:"type"`
			Function struct {
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			} `json:"function"`
		} `json:"tool_calls"`
	} `json:"delta"`
}

type chatCompletionResponse struct {
	ID      string                 `json:"id"`
	Object  string                 `json:"object"`
	Created int64                  `json:"created"`
	Model   string                 `json:"model"`
	Choices []chatCompletionChoice `json:"choices"`
	Usage   *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

func contentText(content interface{}) string {
	switch v := content.(type) {
	case string:
		return v
	case []interface{}:
		var b strings.Builder
		for _, part := range v {
			if m, ok := part.(map[string]interface{}); ok {
				if text, ok := m["text"].(string); ok {
					b.WriteString(text)
				}
			}
		}
		return b.String()
	default:
		return ""
	}
}

// ChatCompletionToResponse 把非流式 Chat Completions JSON 转换为标准 Responses Response。
func ChatCompletionToResponse(id, model string, raw []byte) (*responses.Response, error) {
	var cc chatCompletionResponse
	if err := json.Unmarshal(raw, &cc); err != nil {
		return nil, err
	}
	if len(cc.Choices) == 0 {
		return nil, fmt.Errorf("chat completion has no choices")
	}
	choice := cc.Choices[0]
	var items []responses.OutputItem
	if choice.Message != nil {
		if text := contentText(choice.Message.Content); text != "" {
			items = append(items, responses.TextOutputItem(responses.MessageID(), text, "completed"))
		}
		for _, call := range choice.Message.ToolCalls {
			items = append(items, responses.FunctionCallOutputItem(responses.MessageID(), call.ID, call.Function.Name, call.Function.Arguments, "completed"))
		}
	}
	created := cc.Created
	if created == 0 {
		created = time.Now().Unix()
	}
	respID := id
	if respID == "" {
		respID = responses.ResponseID()
	}
	resp := responses.CompletedEvent(respID, firstNonEmpty(model, cc.Model), created, items).Response
	if cc.Usage != nil {
		u := &responses.ResponseUsage{InputTokens: cc.Usage.PromptTokens, OutputTokens: cc.Usage.CompletionTokens, TotalTokens: cc.Usage.TotalTokens}
		if u.TotalTokens == 0 {
			u.TotalTokens = u.InputTokens + u.OutputTokens
		}
		resp.Usage = u
	}
	return resp, nil
}

// ChatStreamConverter 把 Chat Completions 的 SSE data payload 转换为标准 Responses 事件流。
type ChatStreamConverter struct {
	ResponseID string
	ItemID     string
	Model      string
	Created    int64
	started    bool
	text       strings.Builder
	tools      map[int]*toolCallState
}

type toolCallState struct {
	itemID string
	id     string
	name   string
	args   strings.Builder
	added  bool
}

func NewChatStreamConverter(model string) *ChatStreamConverter {
	created := time.Now().Unix()
	return &ChatStreamConverter{
		ResponseID: responses.ResponseID(),
		ItemID:     responses.MessageID(),
		Model:      model,
		Created:    created,
		tools:      map[int]*toolCallState{},
	}
}

// Start 返回 response.created / in_progress 事件（流开始时调用一次）。
func (c *ChatStreamConverter) Start() []responses.Event {
	return []responses.Event{
		responses.CreatedEvent(c.ResponseID, c.Model, c.Created),
		responses.InProgressEvent(c.ResponseID, c.Model, c.Created),
	}
}

// Convert 处理单个 SSE data payload（非 [DONE]），返回对应的标准 Responses 事件。
func (c *ChatStreamConverter) Convert(payload []byte) ([]responses.Event, error) {
	var chunk chatCompletionResponse
	if err := json.Unmarshal(payload, &chunk); err != nil {
		return nil, err
	}
	var events []responses.Event
	for _, choice := range chunk.Choices {
		if choice.Delta == nil {
			continue
		}
		if choice.Delta.Content != "" {
			if !c.started {
				c.started = true
				startedItem := responses.TextOutputItemStarted(c.ItemID)
				events = append(events, responses.OutputItemAddedEvent(c.ResponseID, 0, &startedItem))
			}
			c.text.WriteString(choice.Delta.Content)
			events = append(events, responses.Event{EventID: responses.EventID(), Type: "response.output_text.delta", ResponseID: c.ResponseID, ItemID: c.ItemID, OutputIndex: 0, ContentIndex: 0, Delta: choice.Delta.Content})
		}
		for _, tc := range choice.Delta.ToolCalls {
			st, ok := c.tools[tc.Index]
			if !ok {
				st = &toolCallState{itemID: responses.MessageID(), id: tc.ID, name: tc.Function.Name}
				c.tools[tc.Index] = st
			}
			if st.id == "" {
				st.id = tc.ID
			}
			if st.name == "" {
				st.name = tc.Function.Name
			}
			if !st.added && st.name != "" {
				st.added = true
				idx := c.toolsOutputIndex(tc.Index)
				item := responses.FunctionCallOutputItem(st.itemID, st.id, st.name, "", "in_progress")
				events = append(events, responses.OutputItemAddedEvent(c.ResponseID, idx, &item))
			}
			st.args.WriteString(tc.Function.Arguments)
			if tc.Function.Arguments != "" {
				events = append(events, responses.Event{EventID: responses.EventID(), Type: "response.function_call_arguments.delta", ResponseID: c.ResponseID, ItemID: st.itemID, OutputIndex: c.toolsOutputIndex(tc.Index), Delta: tc.Function.Arguments})
			}
		}
	}
	return events, nil
}

func (c *ChatStreamConverter) toolsOutputIndex(toolIdx int) int {
	base := 0
	if c.started {
		base = 1
	}
	return base + toolIdx
}

// Finish 在流结束时输出 done/done-item/response.completed 事件。
func (c *ChatStreamConverter) Finish(finishReason string) []responses.Event {
	var events []responses.Event
	var output []responses.OutputItem
	if c.started {
		text := c.text.String()
		donePart := responses.ContentPart{Type: "output_text", Text: text, Annotations: []interface{}{}}
		events = append(events,
			responses.Event{EventID: responses.EventID(), Type: "response.output_text.done", ResponseID: c.ResponseID, ItemID: c.ItemID, OutputIndex: 0, ContentIndex: 0, Text: text},
			responses.ContentPartDoneEvent(c.ResponseID, c.ItemID, 0, 0, donePart),
		)
		item := responses.TextOutputItem(c.ItemID, text, "completed")
		events = append(events, responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: c.ResponseID, OutputIndex: 0, Item: &item})
		output = append(output, item)
	}
	for idx := 0; idx < len(c.tools); idx++ {
		st, ok := c.tools[idx]
		if !ok {
			continue
		}
		args := st.args.String()
		outIdx := c.toolsOutputIndex(idx)
		if !st.added {
			inProg := responses.FunctionCallOutputItem(st.itemID, st.id, st.name, "", "in_progress")
			events = append(events, responses.OutputItemAddedEvent(c.ResponseID, outIdx, &inProg))
		}
		events = append(events, responses.Event{EventID: responses.EventID(), Type: "response.function_call_arguments.done", ResponseID: c.ResponseID, ItemID: st.itemID, OutputIndex: outIdx, Arguments: args})
		done := responses.FunctionCallOutputItem(st.itemID, st.id, st.name, args, "completed")
		events = append(events, responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: c.ResponseID, OutputIndex: outIdx, Item: &done})
		output = append(output, done)
	}
	completed := responses.CompletedEvent(c.ResponseID, c.Model, c.Created, output).Response
	events = append(events, responses.Event{EventID: responses.EventID(), Type: "response.completed", Response: completed})
	return events
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
