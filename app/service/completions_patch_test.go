package service

import "testing"

func TestApplyAssistantTextPatchTopLevelListWithoutOp(t *testing.T) {
	// 上游新格式：后续 delta 省略顶层 "o":"patch"，直接 {"v":[{p,o,v},...]}。
	event := map[string]interface{}{
		"v": []interface{}{
			map[string]interface{}{"p": "/message/content/parts/0", "o": "append", "v": "世界"},
			map[string]interface{}{"p": "/message/metadata/model_dil_v2/constants", "o": "append", "v": map[string]interface{}{"0": "你好世界"}},
		},
	}
	got, ok := applyAssistantTextPatch(event, "你好")
	if !ok || got != "你好世界" {
		t.Fatalf("got=%q ok=%v", got, ok)
	}
}

func TestApplyAssistantTextPatchWithTopLevelPatchOp(t *testing.T) {
	event := map[string]interface{}{
		"o": "patch",
		"v": []interface{}{
			map[string]interface{}{"p": "/message/content/parts/0", "o": "append", "v": "!"},
		},
	}
	got, ok := applyAssistantTextPatch(event, "hello")
	if !ok || got != "hello!" {
		t.Fatalf("got=%q ok=%v", got, ok)
	}
}

func TestApplyAssistantTextPatchIgnoresMetadataOnlyPatch(t *testing.T) {
	event := map[string]interface{}{
		"v": []interface{}{
			map[string]interface{}{"p": "/message/status", "o": "replace", "v": "finished_successfully"},
			map[string]interface{}{"p": "/message/end_turn", "o": "replace", "v": true},
		},
	}
	if got, ok := applyAssistantTextPatch(event, "abc"); ok {
		t.Fatalf("metadata-only patch should not change text, got=%q", got)
	}
}

func TestApplyAssistantTextPatchReplace(t *testing.T) {
	event := map[string]interface{}{
		"v": []interface{}{
			map[string]interface{}{"p": "/message/content/parts/0", "o": "replace", "v": "new"},
		},
	}
	got, ok := applyAssistantTextPatch(event, "old")
	if !ok || got != "new" {
		t.Fatalf("got=%q ok=%v", got, ok)
	}
}

func TestExtractPatchFinishReason(t *testing.T) {
	event := map[string]interface{}{
		"v": []interface{}{
			map[string]interface{}{"p": "/message/status", "o": "replace", "v": "finished_successfully"},
			map[string]interface{}{
				"p": "/message/metadata",
				"o": "append",
				"v": map[string]interface{}{
					"finish_details": map[string]interface{}{"type": "max_tokens"},
				},
			},
		},
	}
	if got := extractPatchFinishReason(event); got != "max_tokens" {
		t.Fatalf("got %q", got)
	}
	if got := normalizeFinishReason("max_tokens"); got != "length" {
		t.Fatalf("normalize got %q", got)
	}
	other := map[string]interface{}{
		"v": []interface{}{
			map[string]interface{}{"p": "/message/content/parts/0", "o": "append", "v": "x"},
		},
	}
	if got := extractPatchFinishReason(other); got != "" {
		t.Fatalf("unexpected reason %q", got)
	}
}

func TestNormalizeEscapedContent(t *testing.T) {
	cases := []struct{ in, want string }{
		{"<escape>hello</escape>", "hello"},
		{"<escape>hello", "hello"},
		{"hello", "hello"},
		{"<", ""},
		{"", ""},
		{"<escape>a</esc", "a"},
	}
	for _, tc := range cases {
		if got := normalizeEscapedContent(tc.in); got != tc.want {
			t.Fatalf("in=%q got=%q want=%q", tc.in, got, tc.want)
		}
	}
}
