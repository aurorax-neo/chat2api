// Package anthropic 实现 Anthropic Claude Messages API 平台适配器：
// 把标准 Responses API 请求转换为 /v1/messages，并把响应/流式事件转换回标准 Responses 格式。
package anthropic

import (
	"bufio"
	"bytes"
	"chat2api/app/common"
	"chat2api/app/platform"
	"chat2api/app/types/responses"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aurorax-neo/tls_client_httpi"
	"github.com/aurorax-neo/tls_client_httpi/tls_client"
	"github.com/google/uuid"
)

const (
	defaultBaseURL   = "https://api.anthropic.com"
	anthropicVersion = "2023-06-01"
	defaultMaxTokens = 4096
)

func init() { platform.RegisterAdapter(&Adapter{}) }

type Adapter struct{}

func (a *Adapter) Kind() platform.Kind { return platform.Anthropic }

func baseURL(creds *platform.Credentials) string {
	if creds != nil && strings.TrimSpace(creds.BaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(creds.BaseURL), "/")
	}
	return defaultBaseURL
}

func newClient(creds *platform.Credentials) (tls_client_httpi.TCHI, error) {
	client := tls_client.NewClient(tls_client.NewClientOptions(300, common.GetClientProfile()))
	if client == nil {
		return nil, fmt.Errorf("http client is nil")
	}
	if creds != nil && strings.TrimSpace(creds.ProxyURL) != "" {
		if err := client.SetProxy(strings.TrimSpace(creds.ProxyURL)); err != nil {
			return nil, err
		}
	}
	return client, nil
}

func headers(creds *platform.Credentials, accept string) tls_client_httpi.Headers {
	h := tls_client_httpi.Headers{}
	h.Set("content-type", "application/json")
	h.Set("accept", accept)
	h.Set("anthropic-version", anthropicVersion)
	h.Set("user-agent", common.GetUa())
	if creds != nil {
		if key := strings.TrimSpace(creds.AccessToken); key != "" {
			h.Set("x-api-key", key)
		}
	}
	return h
}

// ─── 请求转换：标准 Responses -> Anthropic Messages ─────────────────────────

type anthropicMessage struct {
	Role    string      `json:"role"`
	Content interface{} `json:"content"`
}

type anthropicTool struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	InputSchema map[string]interface{} `json:"input_schema"`
}

type anthropicRequest struct {
	Model       string             `json:"model"`
	MaxTokens   int                `json:"max_tokens"`
	System      string             `json:"system,omitempty"`
	Messages    []anthropicMessage `json:"messages"`
	Tools       []anthropicTool    `json:"tools,omitempty"`
	ToolChoice  interface{}        `json:"tool_choice,omitempty"`
	Temperature *float64           `json:"temperature,omitempty"`
	TopP        *float64           `json:"top_p,omitempty"`
	Stream      bool               `json:"stream,omitempty"`
}

func textOf(content interface{}) string {
	switch v := content.(type) {
	case nil:
		return ""
	case string:
		return v
	case []interface{}:
		var b strings.Builder
		for _, item := range v {
			if m, ok := item.(map[string]interface{}); ok {
				if t, ok := m["text"].(string); ok {
					b.WriteString(t)
				}
			}
		}
		return b.String()
	case map[string]interface{}:
		if t, ok := v["text"].(string); ok {
			return t
		}
	}
	return ""
}

func buildRequest(req *responses.ApiReq) (*anthropicRequest, error) {
	out := &anthropicRequest{Model: req.Model, Stream: req.Stream, Temperature: req.Temperature, TopP: req.TopP}
	if req.MaxOutputTokens != nil && *req.MaxOutputTokens > 0 {
		out.MaxTokens = *req.MaxOutputTokens
	} else {
		out.MaxTokens = defaultMaxTokens
	}
	if s := strings.TrimSpace(req.Instructions); s != "" {
		out.System = s
	}
	callNames := map[string]string{}
	var messages []anthropicMessage
	appendMsg := func(role, text string) {
		text = strings.TrimSpace(text)
		if text == "" {
			return
		}
		if n := len(messages); n > 0 && messages[n-1].Role == role {
			// 相邻同角色合并为 content blocks 保持文本顺序
			prev := textOf(messages[n-1].Content)
			messages[n-1].Content = prev + "\n" + text
			return
		}
		messages = append(messages, anthropicMessage{Role: role, Content: text})
	}
	handleItem := func(m map[string]interface{}) {
		itemType, _ := m["type"].(string)
		switch itemType {
		case "function_call":
			callID, _ := m["call_id"].(string)
			if callID == "" {
				callID, _ = m["id"].(string)
			}
			name, _ := m["name"].(string)
			argsStr, _ := m["arguments"].(string)
			if callID != "" && name != "" {
				callNames[callID] = name
			}
			args := map[string]interface{}{}
			if strings.TrimSpace(argsStr) != "" {
				_ = json.Unmarshal([]byte(argsStr), &args)
			}
			block := map[string]interface{}{"type": "tool_use", "id": callID, "name": name, "input": args}
			messages = append(messages, anthropicMessage{Role: "assistant", Content: []interface{}{block}})
		case "function_call_output":
			callID, _ := m["call_id"].(string)
			name, _ := m["name"].(string)
			if name == "" {
				name = callNames[callID]
			}
			if name == "" {
				name = callID
			}
			block := map[string]interface{}{"type": "tool_result", "tool_use_id": callID, "content": textOf(m["output"])}
			messages = append(messages, anthropicMessage{Role: "user", Content: []interface{}{block}})
		case "reasoning", "compaction", "compaction_trigger", "context_compaction", "web_search_call", "local_search_call", "local_shell_call", "local_shell_call_output":
			return
		case "", "message":
			role, _ := m["role"].(string)
			if role == "system" || role == "developer" {
				if s := textOf(m["content"]); s != "" {
					if out.System != "" {
						out.System += "\n\n" + s
					} else {
						out.System = s
					}
				}
				return
			}
			if role == "assistant" {
				role = "assistant"
			} else {
				role = "user"
			}
			appendMsg(role, textOf(m["content"]))
		}
	}
	switch v := req.Input.(type) {
	case string:
		appendMsg("user", v)
	case []interface{}:
		for _, item := range v {
			if m, ok := item.(map[string]interface{}); ok {
				handleItem(m)
			}
		}
	case map[string]interface{}:
		handleItem(v)
	}
	if len(messages) == 0 {
		messages = append(messages, anthropicMessage{Role: "user", Content: ""})
	}
	out.Messages = messages
	for _, t := range req.Tools {
		if t.Type != "function" || strings.TrimSpace(t.Name) == "" {
			continue
		}
		schema := t.Parameters
		if schema == nil {
			schema = map[string]interface{}{"type": "object", "properties": map[string]interface{}{}}
		}
		out.Tools = append(out.Tools, anthropicTool{Name: t.Name, Description: t.Description, InputSchema: schema})
	}
	if len(out.Tools) > 0 && req.ToolChoice != nil {
		switch tc := req.ToolChoice.(type) {
		case string:
			switch strings.ToLower(strings.TrimSpace(tc)) {
			case "none":
				out.ToolChoice = map[string]interface{}{"type": "none"}
			case "required":
				out.ToolChoice = map[string]interface{}{"type": "any"}
			case "auto", "":
				out.ToolChoice = map[string]interface{}{"type": "auto"}
			}
		case map[string]interface{}:
			name, _ := tc["name"].(string)
			if name == "" {
				if fn, ok := tc["function"].(map[string]interface{}); ok {
					name, _ = fn["name"].(string)
				}
			}
			if name != "" {
				out.ToolChoice = map[string]interface{}{"type": "tool", "name": name}
			}
		}
	}
	return out, nil
}

// ─── 响应转换：Anthropic -> 标准 Responses ────────────────────────────────────

type anthropicContentBlock struct {
	Type  string                 `json:"type"`
	Text  string                 `json:"text,omitempty"`
	ID    string                 `json:"id,omitempty"`
	Name  string                 `json:"name,omitempty"`
	Input map[string]interface{} `json:"input,omitempty"`
}

type anthropicResponse struct {
	ID         string                  `json:"id"`
	Model      string                  `json:"model"`
	Content    []anthropicContentBlock `json:"content"`
	StopReason string                  `json:"stop_reason"`
	Usage      *struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

func stopToFinishReason(reason string) string {
	switch reason {
	case "tool_use":
		return "tool_calls"
	case "max_tokens":
		return "length"
	default:
		return "stop"
	}
}

func convertResponse(ar *anthropicResponse, model string, responseID string) *responses.Response {
	items := make([]responses.OutputItem, 0, len(ar.Content))
	for _, block := range ar.Content {
		switch block.Type {
		case "text":
			if strings.TrimSpace(block.Text) != "" {
				items = append(items, responses.TextOutputItem(responses.MessageID(), block.Text, "completed"))
			}
		case "tool_use":
			args, _ := json.Marshal(block.Input)
			callID := block.ID
			if callID == "" {
				callID = "call_" + strings.ReplaceAll(uuid.NewString(), "-", "")
			}
			items = append(items, responses.FunctionCallOutputItem(responses.MessageID(), callID, block.Name, string(args), "completed"))
		}
	}
	if responseID == "" {
		responseID = responses.ResponseID()
	}
	if model == "" {
		model = ar.Model
	}
	resp := responses.CompletedEvent(responseID, model, time.Now().Unix(), items).Response
	if ar.Usage != nil {
		resp.Usage = &responses.ResponseUsage{InputTokens: ar.Usage.InputTokens, OutputTokens: ar.Usage.OutputTokens, TotalTokens: ar.Usage.InputTokens + ar.Usage.OutputTokens}
	}
	return resp
}

// Models 调用 /v1/models 获取 Claude 模型列表。
func (a *Adapter) Models(ctx context.Context, creds *platform.Credentials) ([]platform.Model, error) {
	client, err := newClient(creds)
	if err != nil {
		return nil, err
	}
	resp, err := client.Request(tls_client_httpi.GET, baseURL(creds)+"/v1/models", headers(creds, "application/json"), nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("anthropic models failed: status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(body))[:min(len(strings.TrimSpace(string(body))), 300)])
	}
	var parsed struct {
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]platform.Model, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		if strings.TrimSpace(m.ID) == "" {
			continue
		}
		dn := m.DisplayName
		if dn == "" {
			dn = m.ID
		}
		out = append(out, platform.Model{ID: m.ID, DisplayName: dn, SupportsReasoning: true})
	}
	return out, nil
}

func (a *Adapter) Responses(ctx context.Context, req *responses.ApiReq, creds *platform.Credentials, stream bool, emit func(responses.Event) error) (*responses.Response, error) {
	areq, err := buildRequest(req)
	if err != nil {
		return nil, err
	}
	areq.Stream = stream
	body, err := json.Marshal(areq)
	if err != nil {
		return nil, err
	}
	client, err := newClient(creds)
	if err != nil {
		return nil, err
	}
	accept := "application/json"
	if stream {
		accept = "text/event-stream"
	}
	resp, err := client.Request(tls_client_httpi.POST, baseURL(creds)+"/v1/messages", headers(creds, accept), nil, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024))
		return nil, fmt.Errorf("anthropic messages failed: status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}
	if !stream {
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if err != nil {
			return nil, err
		}
		var ar anthropicResponse
		if err := json.Unmarshal(raw, &ar); err != nil {
			return nil, err
		}
		return convertResponse(&ar, req.Model, ""), nil
	}
	return readStream(resp.Body, req.Model, emit)
}

// readStream 解析 Anthropic Messages SSE 事件并输出标准 Responses 事件。
func readStream(body io.Reader, model string, emit func(responses.Event) error) (*responses.Response, error) {
	responseID := responses.ResponseID()
	created := time.Now().Unix()
	messageItemID := responses.MessageID()
	send := func(ev responses.Event) error {
		if emit != nil {
			return emit(ev)
		}
		return nil
	}
	_ = send(responses.CreatedEvent(responseID, model, created))
	_ = send(responses.InProgressEvent(responseID, model, created))

	messageStarted := false
	var textBuf strings.Builder
	type toolState struct {
		itemID string
		callID string
		name   string
		args   strings.Builder
		idx    int
	}
	tools := map[int]*toolState{}
	toolOrder := []int{}
	inputTokens, outputTokens := 0, 0
	finishReason := "stop"

	ensureMessage := func() error {
		if messageStarted {
			return nil
		}
		messageStarted = true
		item := responses.TextOutputItemStarted(messageItemID)
		if err := send(responses.OutputItemAddedEvent(responseID, 0, &item)); err != nil {
			return err
		}
		part := responses.ContentPart{Type: "output_text", Text: "", Annotations: []interface{}{}}
		return send(responses.ContentPartAddedEvent(responseID, messageItemID, 0, 0, part))
	}

	reader := bufio.NewReader(body)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var evt struct {
			Type    string `json:"type"`
			Message *struct {
				Usage *struct {
					InputTokens int `json:"input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Index        int `json:"index"`
			ContentBlock *struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
				Text string `json:"text"`
			} `json:"content_block"`
			Delta *struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			Usage *struct {
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(payload), &evt) != nil {
			continue
		}
		switch evt.Type {
		case "message_start":
			if evt.Message != nil && evt.Message.Usage != nil {
				inputTokens = evt.Message.Usage.InputTokens
			}
		case "content_block_start":
			if evt.ContentBlock == nil {
				continue
			}
			if evt.ContentBlock.Type == "text" || evt.ContentBlock.Type == "thinking" {
				if evt.ContentBlock.Type == "text" && evt.ContentBlock.Text != "" {
					if err := ensureMessage(); err == nil {
						textBuf.WriteString(evt.ContentBlock.Text)
						_ = send(responses.Event{EventID: responses.EventID(), Type: "response.output_text.delta", ResponseID: responseID, ItemID: messageItemID, OutputIndex: 0, ContentIndex: 0, Delta: evt.ContentBlock.Text})
					}
				}
			} else if evt.ContentBlock.Type == "tool_use" {
				st := &toolState{itemID: responses.MessageID(), callID: evt.ContentBlock.ID, name: evt.ContentBlock.Name, idx: len(toolOrder) + 1}
				if messageStarted {
					st.idx = len(toolOrder) + 2
				}
				tools[evt.Index] = st
				toolOrder = append(toolOrder, evt.Index)
				item := responses.FunctionCallOutputItem(st.itemID, st.callID, st.name, "", "in_progress")
				_ = send(responses.OutputItemAddedEvent(responseID, st.idx, &item))
			}
		case "content_block_delta":
			if evt.Delta == nil {
				continue
			}
			if evt.Delta.Type == "text_delta" && evt.Delta.Text != "" {
				if err := ensureMessage(); err == nil {
					textBuf.WriteString(evt.Delta.Text)
					_ = send(responses.Event{EventID: responses.EventID(), Type: "response.output_text.delta", ResponseID: responseID, ItemID: messageItemID, OutputIndex: 0, ContentIndex: 0, Delta: evt.Delta.Text})
				}
			} else if evt.Delta.Type == "input_json_delta" && evt.Delta.PartialJSON != "" {
				if st, ok := tools[evt.Index]; ok {
					st.args.WriteString(evt.Delta.PartialJSON)
					_ = send(responses.Event{EventID: responses.EventID(), Type: "response.function_call_arguments.delta", ResponseID: responseID, ItemID: st.itemID, OutputIndex: st.idx, Delta: evt.Delta.PartialJSON})
				}
			}
		case "message_delta":
			if evt.Delta != nil && evt.Delta.StopReason != "" {
				finishReason = stopToFinishReason(evt.Delta.StopReason)
			}
			if evt.Usage != nil {
				outputTokens = evt.Usage.OutputTokens
			}
		}
	}

	// 收尾：输出 done 事件 + completed
	output := make([]responses.OutputItem, 0, 2+len(tools))
	if messageStarted {
		text := textBuf.String()
		_ = send(responses.Event{EventID: responses.EventID(), Type: "response.output_text.done", ResponseID: responseID, ItemID: messageItemID, OutputIndex: 0, ContentIndex: 0, Text: text})
		donePart := responses.ContentPart{Type: "output_text", Text: text, Annotations: []interface{}{}}
		_ = send(responses.ContentPartDoneEvent(responseID, messageItemID, 0, 0, donePart))
		item := responses.TextOutputItem(messageItemID, text, "completed")
		_ = send(responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: responseID, OutputIndex: 0, Item: &item})
		output = append(output, item)
	}
	for _, idx := range toolOrder {
		st := tools[idx]
		args := st.args.String()
		_ = send(responses.Event{EventID: responses.EventID(), Type: "response.function_call_arguments.done", ResponseID: responseID, ItemID: st.itemID, OutputIndex: st.idx, Arguments: args})
		done := responses.FunctionCallOutputItem(st.itemID, st.callID, st.name, args, "completed")
		_ = send(responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: responseID, OutputIndex: st.idx, Item: &done})
		output = append(output, done)
	}
	completed := responses.CompletedEvent(responseID, model, created, output).Response
	if inputTokens > 0 || outputTokens > 0 {
		completed.Usage = &responses.ResponseUsage{InputTokens: inputTokens, OutputTokens: outputTokens, TotalTokens: inputTokens + outputTokens}
	}
	_ = send(responses.Event{EventID: responses.EventID(), Type: "response.completed", Response: completed})
	_ = finishReason
	return completed, nil
}
