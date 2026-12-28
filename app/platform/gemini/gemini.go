// Package gemini 实现 Google Gemini API 平台适配器：
// 把标准 Responses API 请求转换为 /v1beta/models/{model}:generateContent / :streamGenerateContent，
// 并把响应/流式事件转换回标准 Responses API 格式。
package gemini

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

const defaultBaseURL = "https://generativelanguage.googleapis.com"

func init() { platform.RegisterAdapter(&Adapter{}) }

type Adapter struct{}

func (a *Adapter) Kind() platform.Kind { return platform.Gemini }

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

func geminiHeaders(creds *platform.Credentials, accept string) tls_client_httpi.Headers {
	h := tls_client_httpi.Headers{}
	h.Set("content-type", "application/json")
	h.Set("accept", accept)
	h.Set("user-agent", common.GetUa())
	if creds != nil && strings.TrimSpace(creds.AccessToken) != "" {
		h.Set("x-goog-api-key", strings.TrimSpace(creds.AccessToken))
	}
	return h
}

// ─── 请求转换 ───────────────────────────────────────────────────────────────

type geminiPart map[string]interface{}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiFunctionDecl struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	Parameters  map[string]interface{} `json:"parameters,omitempty"`
}

type geminiRequest struct {
	Contents          []geminiContent          `json:"contents"`
	SystemInstruction *geminiContent           `json:"systemInstruction,omitempty"`
	Tools             []map[string]interface{} `json:"tools,omitempty"`
	GenerationConfig  map[string]interface{}   `json:"generationConfig,omitempty"`
}

func extractText(content interface{}) string {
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

func buildRequest(req *responses.ApiReq) (*geminiRequest, error) {
	out := &geminiRequest{}
	if s := strings.TrimSpace(req.Instructions); s != "" {
		out.SystemInstruction = &geminiContent{Parts: []geminiPart{{"text": s}}}
	}
	callNames := map[string]string{}
	addContent := func(role string, parts ...geminiPart) {
		if len(parts) == 0 {
			return
		}
		if n := len(out.Contents); n > 0 && out.Contents[n-1].Role == role {
			out.Contents[n-1].Parts = append(out.Contents[n-1].Parts, parts...)
			return
		}
		out.Contents = append(out.Contents, geminiContent{Role: role, Parts: parts})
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
			if name != "" && callID != "" {
				callNames[callID] = name
			}
			args := map[string]interface{}{}
			if strings.TrimSpace(argsStr) != "" {
				_ = json.Unmarshal([]byte(argsStr), &args)
			}
			addContent("model", geminiPart{"functionCall": map[string]interface{}{"name": name, "args": args}})
		case "function_call_output":
			callID, _ := m["call_id"].(string)
			name, _ := m["name"].(string)
			if name == "" {
				name = callNames[callID]
			}
			if name == "" {
				name = callID
			}
			addContent("user", geminiPart{"functionResponse": map[string]interface{}{"name": name, "response": map[string]interface{}{"result": extractText(m["output"])}}})
		case "reasoning", "compaction", "compaction_trigger", "context_compaction", "web_search_call", "local_shell_call", "local_shell_call_output":
			return
		case "", "message":
			role, _ := m["role"].(string)
			text := extractText(m["content"])
			if role == "system" || role == "developer" {
				if text != "" {
					if out.SystemInstruction == nil {
						out.SystemInstruction = &geminiContent{Parts: []geminiPart{{"text": text}}}
					} else {
						out.SystemInstruction.Parts = append(out.SystemInstruction.Parts, geminiPart{"text": text})
					}
				}
				return
			}
			gemRole := "user"
			if role == "assistant" {
				gemRole = "model"
			}
			if text != "" {
				addContent(gemRole, geminiPart{"text": text})
			}
		}
	}
	switch v := req.Input.(type) {
	case string:
		addContent("user", geminiPart{"text": v})
	case []interface{}:
		for _, item := range v {
			if m, ok := item.(map[string]interface{}); ok {
				handleItem(m)
			}
		}
	case map[string]interface{}:
		handleItem(v)
	}
	if len(out.Contents) == 0 {
		out.Contents = append(out.Contents, geminiContent{Role: "user", Parts: []geminiPart{{"text": ""}}})
	}
	var decls []geminiFunctionDecl
	for _, t := range req.Tools {
		if t.Type != "function" || strings.TrimSpace(t.Name) == "" {
			continue
		}
		decls = append(decls, geminiFunctionDecl{Name: t.Name, Description: t.Description, Parameters: t.Parameters})
	}
	if len(decls) > 0 {
		out.Tools = []map[string]interface{}{{"functionDeclarations": decls}}
	}
	gen := map[string]interface{}{}
	if req.Temperature != nil {
		gen["temperature"] = *req.Temperature
	}
	if req.TopP != nil {
		gen["topP"] = *req.TopP
	}
	if req.MaxOutputTokens != nil && *req.MaxOutputTokens > 0 {
		gen["maxOutputTokens"] = *req.MaxOutputTokens
	}
	if len(gen) > 0 {
		out.GenerationConfig = gen
	}
	return out, nil
}

// ─── 响应转换 ───────────────────────────────────────────────────────────────

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Role  string `json:"role"`
			Parts []struct {
				Text         string `json:"text"`
				FunctionCall *struct {
					Name string                 `json:"name"`
					Args map[string]interface{} `json:"args"`
				} `json:"functionCall"`
			} `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	UsageMetadata *struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
		TotalTokenCount      int `json:"totalTokenCount"`
	} `json:"usageMetadata"`
}

func convertResponse(gr *geminiResponse, model string, responseID string) *responses.Response {
	items := make([]responses.OutputItem, 0)
	if len(gr.Candidates) > 0 {
		for _, part := range gr.Candidates[0].Content.Parts {
			if strings.TrimSpace(part.Text) != "" {
				items = append(items, responses.TextOutputItem(responses.MessageID(), part.Text, "completed"))
			}
			if part.FunctionCall != nil {
				args, _ := json.Marshal(part.FunctionCall.Args)
				items = append(items, responses.FunctionCallOutputItem(responses.MessageID(), "call_"+strings.ReplaceAll(uuid.NewString(), "-", ""), part.FunctionCall.Name, string(args), "completed"))
			}
		}
	}
	if responseID == "" {
		responseID = responses.ResponseID()
	}
	resp := responses.CompletedEvent(responseID, model, time.Now().Unix(), items).Response
	if gr.UsageMetadata != nil {
		resp.Usage = &responses.ResponseUsage{InputTokens: gr.UsageMetadata.PromptTokenCount, OutputTokens: gr.UsageMetadata.CandidatesTokenCount, TotalTokens: gr.UsageMetadata.TotalTokenCount}
	}
	return resp
}

func (a *Adapter) Models(ctx context.Context, creds *platform.Credentials) ([]platform.Model, error) {
	client, err := newClient(creds)
	if err != nil {
		return nil, err
	}
	resp, err := client.Request(tls_client_httpi.GET, baseURL(creds)+"/v1beta/models", geminiHeaders(creds, "application/json"), nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gemini models failed: status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(body))[:min(len(strings.TrimSpace(string(body))), 300)])
	}
	var parsed struct {
		Models []struct {
			Name        string `json:"name"`
			DisplayName string `json:"displayName"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]platform.Model, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		id := strings.TrimPrefix(strings.TrimSpace(m.Name), "models/")
		if id == "" {
			continue
		}
		dn := m.DisplayName
		if dn == "" {
			dn = id
		}
		out = append(out, platform.Model{ID: id, DisplayName: dn, SupportsReasoning: strings.Contains(id, "pro") || strings.Contains(id, "thinking")})
	}
	return out, nil
}

func (a *Adapter) Responses(ctx context.Context, req *responses.ApiReq, creds *platform.Credentials, stream bool, emit func(responses.Event) error) (*responses.Response, error) {
	greq, err := buildRequest(req)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(greq)
	if err != nil {
		return nil, err
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = "gemini-2.0-flash"
	}
	action := "generateContent"
	accept := "application/json"
	if stream {
		action = "streamGenerateContent?alt=sse"
		accept = "text/event-stream"
	}
	url := fmt.Sprintf("%s/v1beta/models/%s:%s", baseURL(creds), model, action)
	client, err := newClient(creds)
	if err != nil {
		return nil, err
	}
	resp, err := client.Request(tls_client_httpi.POST, url, geminiHeaders(creds, accept), nil, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024))
		return nil, fmt.Errorf("gemini request failed: status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}
	if !stream {
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if err != nil {
			return nil, err
		}
		var gr geminiResponse
		if err := json.Unmarshal(raw, &gr); err != nil {
			return nil, err
		}
		return convertResponse(&gr, model, ""), nil
	}
	return readStream(resp.Body, model, emit)
}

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
		args   string
		idx    int
	}
	var tools []*toolState
	ensureMessage := func() {
		if messageStarted {
			return
		}
		messageStarted = true
		item := responses.TextOutputItemStarted(messageItemID)
		_ = send(responses.OutputItemAddedEvent(responseID, 0, &item))
		part := responses.ContentPart{Type: "output_text", Text: "", Annotations: []interface{}{}}
		_ = send(responses.ContentPartAddedEvent(responseID, messageItemID, 0, 0, part))
	}
	var usage *responses.ResponseUsage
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
		var gr geminiResponse
		if json.Unmarshal([]byte(payload), &gr) != nil {
			continue
		}
		if gr.UsageMetadata != nil {
			usage = &responses.ResponseUsage{InputTokens: gr.UsageMetadata.PromptTokenCount, OutputTokens: gr.UsageMetadata.CandidatesTokenCount, TotalTokens: gr.UsageMetadata.TotalTokenCount}
		}
		if len(gr.Candidates) == 0 {
			continue
		}
		for _, part := range gr.Candidates[0].Content.Parts {
			if part.Text != "" {
				ensureMessage()
				textBuf.WriteString(part.Text)
				_ = send(responses.Event{EventID: responses.EventID(), Type: "response.output_text.delta", ResponseID: responseID, ItemID: messageItemID, OutputIndex: 0, ContentIndex: 0, Delta: part.Text})
			}
			if part.FunctionCall != nil {
				args, _ := json.Marshal(part.FunctionCall.Args)
				st := &toolState{itemID: responses.MessageID(), callID: "call_" + strings.ReplaceAll(uuid.NewString(), "-", ""), name: part.FunctionCall.Name, args: string(args), idx: len(tools) + 1}
				if messageStarted {
					st.idx = len(tools) + 2
				}
				tools = append(tools, st)
				item := responses.FunctionCallOutputItem(st.itemID, st.callID, st.name, st.args, "completed")
				_ = send(responses.Event{EventID: responses.EventID(), Type: "response.output_item.added", ResponseID: responseID, OutputIndex: st.idx, Item: &responses.OutputItem{ID: st.itemID, Type: "function_call", Status: "in_progress", CallID: st.callID, Name: st.name}})
				_ = send(responses.Event{EventID: responses.EventID(), Type: "response.function_call_arguments.delta", ResponseID: responseID, ItemID: st.itemID, OutputIndex: st.idx, Delta: st.args})
				_ = send(responses.Event{EventID: responses.EventID(), Type: "response.function_call_arguments.done", ResponseID: responseID, ItemID: st.itemID, OutputIndex: st.idx, Arguments: st.args})
				_ = send(responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: responseID, OutputIndex: st.idx, Item: &item})
			}
		}
	}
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
	for _, st := range tools {
		item := responses.FunctionCallOutputItem(st.itemID, st.callID, st.name, st.args, "completed")
		output = append(output, item)
	}
	completed := responses.CompletedEvent(responseID, model, created, output).Response
	completed.Usage = usage
	_ = send(responses.Event{EventID: responses.EventID(), Type: "response.completed", Response: completed})
	return completed, nil
}
