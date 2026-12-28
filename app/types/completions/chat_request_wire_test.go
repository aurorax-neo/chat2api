package completions

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBuildChatRequestWireShape2026_12(t *testing.T) {
	apiReq := &ApiReq{
		Model: "auto",
		Messages: []ApiMessage{
			{Role: "user", Content: "你好"},
		},
	}
	req := BuildChatRequest(apiReq)
	req.Timezone = "Asia/Shanghai"
	req.TimeZoneOffsetMin = -480
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)

	// 旧版已移除字段不得出现在线路请求体中
	for _, removed := range []string{"thinking_effort", "conversation_mode", "enable_message_followups", "supports_buffering", "paragen_cot_summary_display_override", "force_parallel_switch", "history_and_training_disabled", "suggestions", "variant_purpose", "websocket_request_id"} {
		if strings.Contains(body, `"`+removed+`"`) {
			t.Fatalf("removed wire field %q still sent: %s", removed, body)
		}
	}
	// 新版字段必须存在
	for _, required := range []string{"turn_attribution", "is_do_not_remember", "client_contextual_info", "supported_encodings", "browser_context", "genui_state_snapshots", "supports_bazaar_bottom_staging", "supports_bazaar_ad_follow_ups", "client_prepare_state"} {
		if !strings.Contains(body, `"`+required+`"`) {
			t.Fatalf("missing wire field %q: %s", required, body)
		}
	}
	if req.ParentMessageId != "client-created-root" {
		t.Fatalf("parent_message_id=%q", req.ParentMessageId)
	}

	var decoded struct {
		Messages []map[string]interface{} `json:"messages"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Messages) != 1 {
		t.Fatalf("messages=%d", len(decoded.Messages))
	}
	msg := decoded.Messages[0]
	for _, key := range []string{"author", "channel", "content", "create_time", "end_turn", "id", "metadata", "recipient", "status", "update_time", "weight"} {
		if _, ok := msg[key]; !ok {
			t.Fatalf("wire message missing %q: %v", key, msg)
		}
	}
	if msg["recipient"] != "all" || msg["status"] != "finished_successfully" {
		t.Fatalf("unexpected message defaults: %v", msg)
	}
	author, _ := msg["author"].(map[string]interface{})
	if _, ok := author["metadata"]; !ok {
		t.Fatalf("author.metadata missing: %v", author)
	}
	metadata, _ := msg["metadata"].(map[string]interface{})
	if _, ok := metadata["automation_creation_attribution"]; !ok {
		t.Fatalf("user automation_creation_attribution missing: %v", metadata)
	}
}

func TestBuildChatRequestReasoningSystemHint(t *testing.T) {
	req := BuildChatRequest(&ApiReq{
		Model:           "auto",
		ReasoningEffort: "xhigh",
		Messages:        []ApiMessage{{Role: "user", Content: "hi"}},
	})
	if req.Model != "auto" || len(req.SystemHints) != 1 || req.SystemHints[0] != "reason" {
		t.Fatalf("reasoning hint mapping wrong: model=%q hints=%v", req.Model, req.SystemHints)
	}
	req2 := BuildChatRequest(&ApiReq{
		Model:    "auto",
		Messages: []ApiMessage{{Role: "user", Content: "hi"}},
	})
	if len(req2.SystemHints) != 0 {
		t.Fatalf("no reasoning effort should not set system_hints: %v", req2.SystemHints)
	}
}
