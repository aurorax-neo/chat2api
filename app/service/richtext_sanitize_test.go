package service

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSanitizeInternalMarkupUTF8AndProseSafety(t *testing.T) {
	// Multi-byte case-folding runes (İ 2B->1B, K 3B->1B) before an unclosed <badge
	inUTF8 := "İstanbul Kelvin <badge color=\"info\">进行中"
	gotUTF8 := sanitizeInternalMarkup(inUTF8)
	if !utf8.ValidString(gotUTF8) {
		t.Fatalf("sanitizeInternalMarkup produced invalid UTF-8: %x", gotUTF8)
	}
	if gotUTF8 != "İstanbul Kelvin " {
		t.Fatalf("got %q, want %q", gotUTF8, "İstanbul Kelvin ")
	}

	// Normal prose mentioning `<badge` and `color` must NEVER be truncated!
	prose := "在 Vue 组件库中可以使用 `<badge` 标签并通过 `color` 属性控制颜色，例如红色或绿色。"
	if got := sanitizeInternalMarkup(prose); got != prose {
		t.Fatalf("prose mentioning <badge and color was truncated: got %q, want %q", got, prose)
	}
}

func TestSanitizeInternalMarkupBadge(t *testing.T) {
	cases := map[string]string{
		`<badge color="success">已创建</badge>`:              "已创建",
		`<badge color="success">创建成功</badge>`:             "创建成功",
		`<badge color="success">已创建</badge>` + "\n\n文件：a": "已创建\n\n文件：a",
		`hello`:                      "hello",
		`<badge color="success">已创建`: "",        // 分片未闭合：暂扣
		`<badge color="suc`:          "",        // 不完整的前缀：暂扣
		`<badge>`:                    "<badge>", // 无 color 属性不当作内部徽章
	}
	for in, want := range cases {
		if got := sanitizeInternalMarkup(in); got != want {
			t.Fatalf("sanitizeInternalMarkup(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStreamStripsBadgeAcrossChunks(t *testing.T) {
	// 模拟上游把 badge 标签拆成多个分片下发
	chunks := []string{"<badge color=\"succ", "ess\">已创", "建</badge>\n\n文件："}
	var sse strings.Builder
	sse.WriteString(`data: {"conversation_id":"c1"}` + "\n")
	for i := range chunks {
		raw, _ := json.Marshal(map[string]interface{}{
			"v": map[string]interface{}{
				"message": map[string]interface{}{
					"id":     "m1",
					"author": map[string]interface{}{"role": "assistant"},
					"content": map[string]interface{}{
						"content_type": "text",
						"parts":        []interface{}{strings.Join(chunks[:i+1], "")},
					},
				},
			},
			"c": 1,
		})
		sse.WriteString("data: " + string(raw) + "\n")
	}
	sse.WriteString(`data: {"type":"message_marker","message_id":"m1","marker":"final_channel_token"}` + "\n")
	sse.WriteString("data: [DONE]\n")

	resp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(sse.String()))}
	var emitted strings.Builder
	res, err := handleChatStream(resp, func(ev chatStreamEvent) error {
		emitted.WriteString(ev.Delta)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Content != "已创建\n\n文件：" {
		t.Fatalf("content = %q, want %q", res.Content, "已创建\n\n文件：")
	}
	if strings.Contains(emitted.String(), "<badge") || strings.Contains(emitted.String(), "</badge>") {
		t.Fatalf("raw badge tag leaked into deltas: %q", emitted.String())
	}
}
