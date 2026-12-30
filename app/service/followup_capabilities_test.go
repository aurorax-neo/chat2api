package service

import (
	"chat2api/app/types/chat"
	"encoding/json"
	"strings"
	"testing"

	"chat2api/app/browserfp"
)

func TestApplyFConversationPayloadDefaultsFollowupCapabilities(t *testing.T) {
	req := &chat.Request{Model: "auto"}
	applyFConversationPayloadDefaults(nil, req)
	if req.LocalFunctionNames == nil || len(req.LocalFunctionNames) != 1 || req.LocalFunctionNames[0] != "local.continue_in_work" {
		t.Fatalf("local_function_names = %v", req.LocalFunctionNames)
	}
	if req.FollowupCapabilities == nil {
		t.Fatal("followup_capabilities missing")
	}
	if req.FollowupCapabilities["action_client"] != "merge_web_link_v4" {
		t.Fatalf("action_client = %v", req.FollowupCapabilities["action_client"])
	}
	hints, _ := req.FollowupCapabilities["supported_system_hints"].([]string)
	if strings.Join(hints, ",") != "picture_v2,search,reason,tatertot" {
		t.Fatalf("supported_system_hints = %v", hints)
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]interface{}
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatal(err)
	}
	if _, ok := obj["followup_capabilities"]; !ok {
		t.Fatalf("followup_capabilities missing from wire json: %s", string(raw))
	}
	if _, ok := obj["local_function_names"]; !ok {
		t.Fatalf("local_function_names missing from wire json: %s", string(raw))
	}
	// 旧字段仍不应出现在线路上
	for _, removed := range []string{"thinking_effort", "conversation_mode", "paragen_cot_summary_display_override", "force_parallel_switch"} {
		if _, ok := obj[removed]; ok {
			t.Fatalf("legacy field %q should not be sent", removed)
		}
	}
	_ = browserfp.Get()
}
