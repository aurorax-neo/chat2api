package service

import (
	"chat2api/app/types/completions"
	"strings"
	"testing"
)

func testTools() []completions.Tool {
	return []completions.Tool{{
		Type: "function",
		Function: completions.ToolFunction{
			Name:        "exec_command",
			Description: "run a command",
			Parameters: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{"cmd": map[string]interface{}{"type": "string"}},
				"required":   []interface{}{"cmd"},
			},
		},
	}}
}

func TestPrepareFunctionCallingRequestContinuesCompactly(t *testing.T) {
	fullPrompt, err := completions.BuildFunctionPrompt(testTools(), nil)
	if err != nil {
		t.Fatal(err)
	}
	compact := completions.BuildFunctionPromptContinuation(testTools())
	if compact == "" || len(compact) >= len(fullPrompt)/2 {
		t.Fatalf("continuation prompt should be much shorter: compact=%d full=%d", len(compact), len(fullPrompt))
	}

	// 首轮：注入完整 system 模板；提示合并进最后一条 user 消息，不再追加额外消息。
	first := &completions.ApiReq{
		Model:    "gpt-6-t-mini",
		Messages: []completions.ApiMessage{{Role: "user", Content: "列出文件"}},
		Tools:    testTools(),
	}
	if err := prepareFunctionCallingRequest(first); err != nil {
		t.Fatal(err)
	}
	if len(first.Messages) != 2 {
		t.Fatalf("first turn messages = %d, want 2 (system + merged user)", len(first.Messages))
	}
	if first.Messages[0].Role != "system" || !strings.Contains(contentToTextForTest(first.Messages[0].Content), "TOOL CALL TRANSLATOR") {
		t.Fatalf("first turn system template missing: %+v", first.Messages[0])
	}
	if !strings.Contains(contentToTextForTest(first.Messages[1].Content), completions.ToolifyTriggerSignal) {
		t.Fatalf("first turn user nudge missing")
	}

	// 续轮（已有会话 + 工具结果）：不新增 system/新消息，只把精简提醒与 nudge 合并进工具结果消息。
	cont := &completions.ApiReq{
		Model:          "gpt-6-t-mini",
		ConversationId: "conv-1",
		Messages: []completions.ApiMessage{
			{Role: "assistant", Content: "working", ToolCalls: []completions.ToolCall{{
				ID: "call_1", Type: "function",
				Function: completions.ToolCallFunction{Name: "exec_command", Arguments: `{"cmd":"ls"}`},
			}}},
			{Role: "tool", ToolCallID: "call_1", Content: "file1\nfile2"},
		},
		Tools: testTools(),
	}
	if err := prepareFunctionCallingRequest(cont); err != nil {
		t.Fatal(err)
	}
	if len(cont.Messages) != 2 {
		t.Fatalf("continuation messages = %d, want 2 (assistant + merged tool result)", len(cont.Messages))
	}
	last := contentToTextForTest(cont.Messages[1].Content)
	if !strings.Contains(last, "TOOL PROTOCOL REMINDER") || !strings.Contains(last, "[SYSTEM INSTRUCTION — TOOL RESULT]") {
		t.Fatalf("continuation last message missing reminder/nudge: %s", last)
	}
	if strings.Contains(last, "TOOL CALL TRANSLATOR") {
		t.Fatalf("continuation should not repeat full tool template")
	}
}

func contentToTextForTest(content interface{}) string {
	switch v := content.(type) {
	case string:
		return v
	case []interface{}:
		parts := make([]string, 0, len(v))
		for _, item := range v {
			parts = append(parts, contentToTextForTest(item))
		}
		return strings.Join(parts, "")
	case map[string]interface{}:
		if s, ok := v["text"].(string); ok {
			return s
		}
		if s, ok := v["content"].(string); ok {
			return s
		}
	}
	return ""
}

func TestPrepareFunctionCallingRequestFreshWithToolResultsKeepsFullTemplate(t *testing.T) {
	fresh := &completions.ApiReq{
		Model: "gpt-6-t-mini",
		Messages: []completions.ApiMessage{
			{Role: "assistant", Content: "working", ToolCalls: []completions.ToolCall{{
				ID: "call_1", Type: "function",
				Function: completions.ToolCallFunction{Name: "exec_command", Arguments: `{"cmd":"ls"}`},
			}}},
			{Role: "tool", ToolCallID: "call_1", Content: "file1"},
		},
		Tools: testTools(),
	}
	if err := prepareFunctionCallingRequest(fresh); err != nil {
		t.Fatal(err)
	}
	if fresh.Messages[0].Role != "system" || !strings.Contains(contentToTextForTest(fresh.Messages[0].Content), "TOOL CALL TRANSLATOR") {
		t.Fatalf("fresh request with tool results must keep full tool template: %+v", fresh.Messages[0])
	}
}
