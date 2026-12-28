package responses

import "encoding/json"

type OutputItem struct {
	ID            string        `json:"id"`
	Type          string        `json:"type"`
	Status        string        `json:"status"`
	Role          string        `json:"role,omitempty"`
	Content       []ContentPart `json:"content,omitempty"`
	CallID        string        `json:"call_id,omitempty"`
	Name          string        `json:"name,omitempty"`
	Arguments     string        `json:"arguments,omitempty"`
	Result        string        `json:"result,omitempty"`
	RevisedPrompt string        `json:"revised_prompt,omitempty"`
	Summary       []ContentPart `json:"summary,omitempty"`
}

// MarshalJSON 保证 Codex 客户端能严格解析：
//   - message item 始终带 content（哪怕空数组）
//   - function_call item 始终带 call_id / name / arguments（哪怕空字符串）
//
// Codex 的 ResponseItem 解析对缺失字段很敏感，缺字段会触发
// "failed to parse ResponseItem" 并导致后续 OutputTextDelta 找不到 active item。
func (item OutputItem) MarshalJSON() ([]byte, error) {
	switch item.Type {
	case "message":
		content := item.Content
		if content == nil {
			content = []ContentPart{}
		}
		return json.Marshal(struct {
			ID      string        `json:"id"`
			Type    string        `json:"type"`
			Status  string        `json:"status"`
			Role    string        `json:"role"`
			Content []ContentPart `json:"content"`
		}{ID: item.ID, Type: item.Type, Status: item.Status, Role: item.Role, Content: content})
	case "function_call":
		return json.Marshal(struct {
			ID        string `json:"id"`
			Type      string `json:"type"`
			Status    string `json:"status"`
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}{ID: item.ID, Type: item.Type, Status: item.Status, CallID: item.CallID, Name: item.Name, Arguments: item.Arguments})
	case "reasoning":
		summary := item.Summary
		if summary == nil {
			summary = []ContentPart{}
		}
		return json.Marshal(struct {
			ID      string        `json:"id"`
			Type    string        `json:"type"`
			Status  string        `json:"status"`
			Summary []ContentPart `json:"summary"`
		}{ID: item.ID, Type: item.Type, Status: item.Status, Summary: summary})
	default:
		type alias OutputItem
		return json.Marshal(alias(item))
	}
}

type ContentPart struct {
	Type        string        `json:"type"`
	Text        string        `json:"text"`
	Annotations []interface{} `json:"annotations"`
}

func ImageOutputItem(id string, result string, prompt string) OutputItem {
	return OutputItem{
		ID:            id,
		Type:          "image_generation_call",
		Status:        "completed",
		Result:        result,
		RevisedPrompt: prompt,
	}
}

func TextOutputItem(id string, text string, status string) OutputItem {
	return OutputItem{
		ID:     id,
		Type:   "message",
		Status: status,
		Role:   "assistant",
		Content: []ContentPart{{
			Type:        "output_text",
			Text:        text,
			Annotations: []interface{}{},
		}},
	}
}

func TextOutputItemStarted(id string) OutputItem {
	return OutputItem{
		ID:      id,
		Type:    "message",
		Status:  "in_progress",
		Role:    "assistant",
		Content: []ContentPart{},
	}
}

// ReasoningOutputItem 构造 Responses API 的 reasoning item（summary_text 形态，供 Codex 展示思考摘要）。
func ReasoningOutputItem(id string, text string, status string) OutputItem {
	summary := []ContentPart{}
	if text != "" {
		summary = append(summary, ContentPart{Type: "summary_text", Text: text, Annotations: []interface{}{}})
	}
	return OutputItem{
		ID:      id,
		Type:    "reasoning",
		Status:  status,
		Summary: summary,
	}
}

func FunctionCallOutputItem(id string, callID string, name string, arguments string, status string) OutputItem {
	return OutputItem{
		ID:        id,
		Type:      "function_call",
		Status:    status,
		CallID:    callID,
		Name:      name,
		Arguments: arguments,
	}
}
