package service

import (
	"strings"
	"testing"
)

func TestHandleChatStreamCiteMarkerReplacement(t *testing.T) {
	full := "\ue200cite\ue202turn0search0\ue201"
	runes := []rune(full)
	part1 := string(runes[:6])
	part2 := string(runes[6:])
	resp := sseResponse(
		`{"v":{"message":{"id":"m1","author":{"role":"assistant"},"content":{"content_type":"text","parts":["看"]}}},"c":3}`,
		`{"v":[{"p":"/message/content/parts/0","o":"append","v":"`+part1+`"}],"c":3}`,
		`{"v":[{"p":"/message/metadata/content_references","o":"append","v":[{"matched_text":"`+part1+`"}]}],"c":3}`,
		`{"v":[{"p":"/message/content/parts/0","o":"append","v":"`+part2+`"}],"c":3}`,
		`{"v":[{"p":"/message/metadata/content_references/0/matched_text","o":"append","v":"`+part2+`"}],"c":3}`,
		`{"v":[{"p":"/message/metadata/content_references/0/alt","o":"replace","v":"([s](https://s.test))"},{"p":"/message/content/parts/0","o":"append","v":" 尾"}],"c":3}`,
	)
	var deltas []string
	result, err := handleChatStream(resp, func(event chatStreamEvent) error {
		deltas = append(deltas, event.Delta)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(deltas, "")
	t.Logf("joined=%q content=%q", joined, result.Content)
	if strings.ContainsRune(joined, '\ue200') || strings.ContainsRune(joined, '\ue201') {
		t.Fatalf("cite markers leaked in deltas: %q", joined)
	}
	if !strings.Contains(joined, "([s](https://s.test))") {
		t.Fatalf("alt link missing in deltas: %q", joined)
	}
	if result.Content != "看([s](https://s.test)) 尾" {
		t.Fatalf("final content = %q", result.Content)
	}
}
