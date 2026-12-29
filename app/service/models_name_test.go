package service

import (
	"chat2api/app/chatgpt_backend"
	"encoding/json"
	"testing"
)

func TestModelFullName(t *testing.T) {
	cases := []struct {
		slug  string
		title string
		want  string
	}{
		{"auto", "Auto", "Auto"},
		{"gpt-6", "GPT-6", "GPT-6"},
		{"gpt-6-mini", "GPT-6", "GPT-6 Mini"},
		{"gpt-6-t-mini", "GPT-6", "GPT-6 Thinking Mini"},
		{"gpt-6-t-mini-mini", "GPT-6", "GPT-6 Thinking Mini (Mini)"},
		{"gpt-5-6-mini", "GPT-5.6 Luna", "GPT-5.6 Luna Mini"},
		{"gpt-5-6-t-mini", "GPT-5.6 Luna", "GPT-5.6 Luna Thinking Mini"},
		{"gpt-5-6-t-mini-mini", "GPT-5.6 Luna", "GPT-5.6 Luna Thinking Mini (Mini)"},
		{"gpt-6-t-mini", "", "gpt-6-t-mini Thinking Mini"},
		{"unknown-model", "Unknown", "Unknown"},
	}
	for _, tc := range cases {
		got := modelFullName(tc.slug, chatgpt_backend.UpstreamModel{Slug: tc.slug, Title: tc.title})
		if got != tc.want {
			t.Fatalf("modelFullName(%q, %q) = %q, want %q", tc.slug, tc.title, got, tc.want)
		}
	}
}

func TestModelItemFromUpstreamFullMetadata(t *testing.T) {
	m := chatgpt_backend.UpstreamModel{
		Slug:          "gpt-6-t-mini",
		Title:         "GPT-6",
		Description:   "我们最新、最高级的模型",
		MaxTokens:     262144,
		ReasoningType: "reasoning",
	}
	item := modelItemFromUpstream(m.Slug, m)
	if item.ID != "gpt-6-t-mini" || item.DisplayName != "GPT-6 Thinking Mini" || item.Name != "GPT-6 Thinking Mini" {
		t.Fatalf("unexpected names: %+v", item)
	}
	if item.ContextWindow != 262144 || item.Description == "" {
		t.Fatalf("unexpected metadata: %+v", item)
	}
	if item.Reasoning == nil || !*item.Reasoning || len(item.ReasoningLevels) != 5 {
		t.Fatalf("reasoning metadata wrong: %+v", item)
	}
	raw, _ := json.Marshal(item)
	var obj map[string]interface{}
	_ = json.Unmarshal(raw, &obj)
	if obj["display_name"] != "GPT-6 Thinking Mini" {
		t.Fatalf("json display_name missing: %s", string(raw))
	}

	// 非推理模型不应带 reasoning=true
	instant := modelItemFromUpstream("gpt-5-6-mini", chatgpt_backend.UpstreamModel{
		Slug: "gpt-5-6-mini", Title: "GPT-5.6 Luna", MaxTokens: 34834, ReasoningType: "none",
	})
	if instant.DisplayName != "GPT-5.6 Luna Mini" || instant.Reasoning != nil {
		t.Fatalf("instant model metadata wrong: %+v", instant)
	}
	if instant.ContextWindow != 34834 {
		t.Fatalf("context window wrong: %+v", instant)
	}
}

func TestCodexCatalogUsesFullNameAndContext(t *testing.T) {
	m := chatgpt_backend.UpstreamModel{
		Slug: "gpt-6-t-mini", Title: "GPT-6", Description: "desc", MaxTokens: 262144, ReasoningType: "reasoning",
	}
	entry := codexCatalogModel(m.Slug, m, 1000)
	if entry["display_name"] != "GPT-6 Thinking Mini" {
		t.Fatalf("catalog display_name = %v", entry["display_name"])
	}
	if entry["context_window"] != 262144 || entry["max_context_window"] != 262144 {
		t.Fatalf("catalog context = %v / %v", entry["context_window"], entry["max_context_window"])
	}
	// 兜底：没有上游 max_tokens 时保持旧默认值
	fallback := codexCatalogModel("gpt-6", chatgpt_backend.UpstreamModel{Slug: "gpt-6", Title: "GPT-6"}, 1001)
	if fallback["context_window"] != 200000 {
		t.Fatalf("fallback context = %v", fallback["context_window"])
	}
}
