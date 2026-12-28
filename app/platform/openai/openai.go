// Package openai 实现 OpenAI 兼容平台适配器：
//   - wire_api=responses（默认）：直接透传标准 Responses API（OpenAI 官方 /responses）
//   - wire_api=chat_completions：调用 /chat/completions，并通过 app/platform/translator 转成标准 Responses 格式
//
// 通过 init() 自动注册到 app/platform 注册表。
package openai

import (
	"bufio"
	"bytes"
	"chat2api/app/common"
	"chat2api/app/platform"
	"chat2api/app/platform/translator"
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
)

const defaultBaseURL = "https://api.openai.com/v1"

func init() {
	platform.RegisterAdapter(&Adapter{})
}

type Adapter struct{}

func (a *Adapter) Kind() platform.Kind { return platform.OpenAI }

func newHTTPClient(proxy string) (tls_client_httpi.TCHI, error) {
	client := tls_client.NewClient(tls_client.NewClientOptions(300, common.GetClientProfile()))
	if client == nil {
		return nil, fmt.Errorf("http client is nil")
	}
	if strings.TrimSpace(proxy) != "" {
		if err := client.SetProxy(strings.TrimSpace(proxy)); err != nil {
			return nil, err
		}
	}
	return client, nil
}

func baseURL(creds *platform.Credentials) string {
	if creds != nil && strings.TrimSpace(creds.BaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(creds.BaseURL), "/")
	}
	return defaultBaseURL
}

func authHeaders(creds *platform.Credentials, contentType string) tls_client_httpi.Headers {
	h := tls_client_httpi.Headers{}
	h.Set("accept", "*/*")
	h.Set("content-type", contentType)
	h.Set("user-agent", common.GetUa())
	if creds != nil && strings.TrimSpace(creds.AccessToken) != "" {
		h.Set("authorization", "Bearer "+strings.TrimSpace(creds.AccessToken))
	}
	return h
}

func wireAPI(creds *platform.Credentials) string {
	if creds != nil && creds.Extra != nil {
		if v := strings.ToLower(strings.TrimSpace(creds.Extra["wire_api"])); v != "" {
			return v
		}
	}
	return "responses"
}

// Models 调用上游 /models 并把结果转换为平台无关模型列表。
func (a *Adapter) Models(ctx context.Context, creds *platform.Credentials) ([]platform.Model, error) {
	client, err := newHTTPClient(proxyOf(creds))
	if err != nil {
		return nil, err
	}
	resp, err := client.Request(tls_client_httpi.GET, baseURL(creds)+"/models", authHeaders(creds, "application/json"), nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("openai models failed: status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(body))[:min(len(strings.TrimSpace(string(body))), 300)])
	}
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]platform.Model, 0, len(parsed.Data))
	for _, item := range parsed.Data {
		if strings.TrimSpace(item.ID) != "" {
			out = append(out, platform.Model{ID: item.ID, DisplayName: item.ID, SupportsReasoning: true})
		}
	}
	return out, nil
}

func proxyOf(creds *platform.Credentials) string {
	if creds == nil {
		return ""
	}
	return creds.ProxyURL
}

// Responses 执行标准 Responses API 请求；wire_api=chat_completions 时自动翻译 Chat Completions。
func (a *Adapter) Responses(ctx context.Context, req *responses.ApiReq, creds *platform.Credentials, stream bool, emit func(responses.Event) error) (*responses.Response, error) {
	if req == nil {
		return nil, fmt.Errorf("nil request")
	}
	if wireAPI(creds) == "chat_completions" {
		return a.responsesViaChatCompletions(ctx, req, creds, stream, emit)
	}
	return a.responsesNative(ctx, req, creds, stream, emit)
}

func (a *Adapter) responsesNative(ctx context.Context, req *responses.ApiReq, creds *platform.Credentials, stream bool, emit func(responses.Event) error) (*responses.Response, error) {
	payload := map[string]interface{}{
		"model":                req.Model,
		"input":                req.Input,
		"instructions":         req.Instructions,
		"stream":               stream,
		"tools":                req.Tools,
		"tool_choice":          req.ToolChoice,
		"temperature":          req.Temperature,
		"top_p":                req.TopP,
		"max_output_tokens":    req.MaxOutputTokens,
		"reasoning":            req.Reasoning,
		"text":                 req.Text,
		"store":                req.Store,
		"user":                 req.User,
		"metadata":             req.Metadata,
		"previous_response_id": req.PreviousResponseID,
	}
	if req.ConversationID != "" {
		payload["conversation_id"] = req.ConversationID
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	client, err := newHTTPClient(proxyOf(creds))
	if err != nil {
		return nil, err
	}
	headers := authHeaders(creds, "application/json")
	if stream {
		headers.Set("accept", "text/event-stream")
	}
	resp, err := client.Request(tls_client_httpi.POST, baseURL(creds)+"/responses", headers, nil, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024))
		return nil, fmt.Errorf("openai responses failed: status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}
	if !stream {
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if err != nil {
			return nil, err
		}
		var out responses.Response
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, err
		}
		return &out, nil
	}
	return readResponsesStream(resp.Body, emit)
}

// readResponsesStream 读取标准 Responses SSE 事件并转发；返回 response.completed 里的 Response。
func readResponsesStream(body io.Reader, emit func(responses.Event) error) (*responses.Response, error) {
	reader := bufio.NewReader(body)
	var completed *responses.Response
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if err == io.EOF {
				break
			}
			return completed, err
		}
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var ev responses.Event
		if json.Unmarshal([]byte(payload), &ev) != nil {
			continue
		}
		if ev.Type == "response.completed" && ev.Response != nil {
			completed = ev.Response
		}
		if ev.Type == "" {
			continue
		}
		if emit != nil {
			if err := emit(ev); err != nil {
				return completed, err
			}
		}
	}
	return completed, nil
}

// ─── Chat Completions 兼容模式（经 translator 转标准 Responses） ──────────────

type chatMessage struct {
	Role       string         `json:"role"`
	Content    interface{}    `json:"content,omitempty"`
	ToolCalls  []chatToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
	Name       string         `json:"name,omitempty"`
}

type chatToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func chatMessagesFromInput(input interface{}, instructions string) []chatMessage {
	out := make([]chatMessage, 0)
	if strings.TrimSpace(instructions) != "" {
		out = append(out, chatMessage{Role: "system", Content: instructions})
	}
	switch v := input.(type) {
	case string:
		out = append(out, chatMessage{Role: "user", Content: v})
	case []interface{}:
		for _, item := range v {
			m, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			itemType, _ := m["type"].(string)
			switch itemType {
			case "function_call":
				callID, _ := m["call_id"].(string)
				if callID == "" {
					callID, _ = m["id"].(string)
				}
				name, _ := m["name"].(string)
				args, _ := m["arguments"].(string)
				tc := chatToolCall{ID: callID, Type: "function"}
				tc.Function.Name = name
				tc.Function.Arguments = args
				out = append(out, chatMessage{Role: "assistant", ToolCalls: []chatToolCall{tc}})
			case "function_call_output":
				callID, _ := m["call_id"].(string)
				out = append(out, chatMessage{Role: "tool", ToolCallID: callID, Content: contentText(m["output"])})
			case "", "message":
				role, _ := m["role"].(string)
				if role == "" {
					role = "user"
				}
				out = append(out, chatMessage{Role: role, Content: chatContentValue(m["content"])})
			}
		}
	case map[string]interface{}:
		role, _ := v["role"].(string)
		if role == "" {
			role = "user"
		}
		out = append(out, chatMessage{Role: role, Content: chatContentValue(v["content"])})
	}
	return out
}

func chatContentValue(content interface{}) interface{} {
	switch v := content.(type) {
	case string:
		return v
	case []interface{}:
		parts := make([]map[string]interface{}, 0, len(v))
		for _, p := range v {
			m, ok := p.(map[string]interface{})
			if !ok {
				continue
			}
			t, _ := m["type"].(string)
			text, _ := m["text"].(string)
			switch t {
			case "input_text", "output_text", "text":
				parts = append(parts, map[string]interface{}{"type": "text", "text": text})
			case "input_image":
				url, _ := m["image_url"].(string)
				parts = append(parts, map[string]interface{}{"type": "image_url", "image_url": map[string]string{"url": url}})
			}
		}
		if len(parts) == 1 && parts[0]["type"] == "text" {
			return parts[0]["text"]
		}
		return parts
	default:
		return contentText(content)
	}
}

func contentText(value interface{}) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case []interface{}:
		var b strings.Builder
		for _, item := range v {
			b.WriteString(contentText(item))
		}
		return b.String()
	case map[string]interface{}:
		if text, ok := v["text"].(string); ok {
			return text
		}
		if text, ok := v["content"].(string); ok {
			return text
		}
		data, _ := json.Marshal(v)
		return string(data)
	default:
		data, _ := json.Marshal(v)
		return string(data)
	}
}

func chatToolsFromResponses(tools []responses.Tool) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(tools))
	for _, t := range tools {
		if t.Type != "function" || strings.TrimSpace(t.Name) == "" {
			continue
		}
		fn := map[string]interface{}{
			"name":        t.Name,
			"description": t.Description,
			"parameters":  t.Parameters,
		}
		if t.Strict != nil {
			fn["strict"] = *t.Strict
		}
		out = append(out, map[string]interface{}{"type": "function", "function": fn})
	}
	return out
}

func (a *Adapter) responsesViaChatCompletions(ctx context.Context, req *responses.ApiReq, creds *platform.Credentials, stream bool, emit func(responses.Event) error) (*responses.Response, error) {
	payload := map[string]interface{}{
		"model":    req.Model,
		"messages": chatMessagesFromInput(req.Input, req.Instructions),
		"stream":   stream,
	}
	if len(req.Tools) > 0 {
		if tools := chatToolsFromResponses(req.Tools); len(tools) > 0 {
			payload["tools"] = tools
		}
	}
	if req.ToolChoice != nil {
		payload["tool_choice"] = req.ToolChoice
	}
	if req.Temperature != nil {
		payload["temperature"] = req.Temperature
	}
	if req.TopP != nil {
		payload["top_p"] = req.TopP
	}
	if req.MaxOutputTokens != nil {
		payload["max_tokens"] = req.MaxOutputTokens
	}
	if stream {
		payload["stream_options"] = map[string]interface{}{"include_usage": true}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	client, err := newHTTPClient(proxyOf(creds))
	if err != nil {
		return nil, err
	}
	headers := authHeaders(creds, "application/json")
	if stream {
		headers.Set("accept", "text/event-stream")
	}
	resp, err := client.Request(tls_client_httpi.POST, baseURL(creds)+"/chat/completions", headers, nil, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024))
		return nil, fmt.Errorf("openai chat completions failed: status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}
	if !stream {
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if err != nil {
			return nil, err
		}
		return translator.ChatCompletionToResponse("", req.Model, raw)
	}
	conv := translator.NewChatStreamConverter(req.Model)
	for _, ev := range conv.Start() {
		if emit != nil {
			if err := emit(ev); err != nil {
				return nil, err
			}
		}
	}
	reader := bufio.NewReader(resp.Body)
	finishReason := "stop"
	var completed *responses.Response
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if err == io.EOF {
				break
			}
			return completed, err
		}
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payloadStr := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payloadStr == "" {
			continue
		}
		if payloadStr == "[DONE]" {
			break
		}
		evs, cerr := conv.Convert([]byte(payloadStr))
		if cerr != nil {
			continue
		}
		for _, ev := range evs {
			if ev.Type == "response.output_item.done" && ev.Item != nil && ev.Item.Type == "function_call" {
				finishReason = "tool_calls"
			}
			if emit != nil {
				if err := emit(ev); err != nil {
					return nil, err
				}
			}
		}
	}
	for _, ev := range conv.Finish(finishReason) {
		if ev.Type == "response.completed" && ev.Response != nil {
			completed = ev.Response
		}
		if emit != nil {
			if err := emit(ev); err != nil {
				return completed, err
			}
		}
	}
	return completed, nil
}

var _ = time.Now
