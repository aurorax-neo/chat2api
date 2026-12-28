package service

import (
	"chat2api/app/types/responses"
	"testing"
)

func TestCompletionMessagesFromResponseMultiTurnInput(t *testing.T) {
	req := &responses.ApiReq{
		Instructions: "be helpful",
		Input: []interface{}{
			map[string]interface{}{"role": "user", "content": "我叫小明，记住这个名字"},
			map[string]interface{}{"role": "assistant", "content": []interface{}{map[string]interface{}{"type": "output_text", "text": "好的，小明"}}},
			map[string]interface{}{"role": "user", "content": []interface{}{map[string]interface{}{"type": "input_text", "text": "我叫什么名字？"}}},
		},
	}
	msgs := completionMessagesFromResponse(req)
	if len(msgs) != 4 {
		t.Fatalf("len=%d", len(msgs))
	}
	if msgs[0].Role != "system" || msgs[0].Content != "be helpful" {
		t.Fatalf("system msg=%+v", msgs[0])
	}
	if msgs[1].Role != "user" || msgs[1].Content != "我叫小明，记住这个名字" {
		t.Fatalf("msg1=%+v", msgs[1])
	}
	if msgs[2].Role != "assistant" {
		t.Fatalf("msg2=%+v", msgs[2])
	}
}

func TestCompletionMessagesFromResponseFunctionCallItems(t *testing.T) {
	req := &responses.ApiReq{
		Input: []interface{}{
			map[string]interface{}{"role": "user", "content": "杭州天气？"},
			map[string]interface{}{
				"type":      "function_call",
				"call_id":   "call_1",
				"name":      "get_weather",
				"arguments": `{"city":"杭州"}`,
			},
			map[string]interface{}{
				"type":    "function_call_output",
				"call_id": "call_1",
				"output":  "杭州晴 26℃",
			},
			map[string]interface{}{"type": "message", "role": "user", "content": []interface{}{map[string]interface{}{"type": "input_text", "text": "那明天呢？"}}},
		},
	}
	msgs := completionMessagesFromResponse(req)
	if len(msgs) != 4 {
		t.Fatalf("len=%d msgs=%+v", len(msgs), msgs)
	}
	call := msgs[1]
	if call.Role != "assistant" || len(call.ToolCalls) != 1 || call.ToolCalls[0].ID != "call_1" || call.ToolCalls[0].Function.Name != "get_weather" {
		t.Fatalf("function_call conversion failed: %+v", call)
	}
	out := msgs[2]
	if out.Role != "tool" || out.ToolCallID != "call_1" || out.Content != "杭州晴 26℃" {
		t.Fatalf("function_call_output conversion failed: %+v", out)
	}
	last := msgs[3]
	if last.Role != "user" {
		t.Fatalf("last msg=%+v", last)
	}
	parts, _ := last.Content.([]interface{})
	if len(parts) != 1 {
		t.Fatalf("last content=%+v", last.Content)
	}
	part, _ := parts[0].(map[string]interface{})
	if part["text"] != "那明天呢？" {
		t.Fatalf("last content text=%+v", last.Content)
	}
}

func TestCompletionMessagesFromResponseSkipsReasoning(t *testing.T) {
	req := &responses.ApiReq{
		Input: []interface{}{
			map[string]interface{}{"type": "reasoning", "id": "rs_1", "summary": []interface{}{}},
			map[string]interface{}{"role": "user", "content": "hi"},
		},
	}
	msgs := completionMessagesFromResponse(req)
	if len(msgs) != 1 || msgs[0].Role != "user" {
		t.Fatalf("msgs=%+v", msgs)
	}
}

func TestCompletionMessagesSkipsCompactionAndNonMessageItems(t *testing.T) {
	req := &responses.ApiReq{
		Input: []interface{}{
			map[string]interface{}{"role": "user", "content": "hi"},
			map[string]interface{}{"type": "compaction", "encrypted_content": "enc"},
			map[string]interface{}{"type": "web_search_call", "id": "ws_1"},
			map[string]interface{}{"type": "reasoning", "id": "rs_1", "encrypted_content": "enc"},
			map[string]interface{}{"role": "assistant", "content": []interface{}{map[string]interface{}{"type": "output_text", "text": "hello"}}},
			map[string]interface{}{"role": "user", "content": "again"},
		},
	}
	msgs := completionMessagesFromResponse(req)
	if len(msgs) != 3 {
		t.Fatalf("len=%d msgs=%+v", len(msgs), msgs)
	}
	if msgs[0].Role != "user" || msgs[1].Role != "assistant" || msgs[2].Role != "user" {
		t.Fatalf("unexpected roles: %+v", msgs)
	}
}
