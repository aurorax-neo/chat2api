package sseparser

import (
	"strings"
	"testing"
)

func TestCiteStateAndMarkers(t *testing.T) {
	st := NewCiteState()
	full := "\ue200cite\ue202turn543019search0\ue202turn543019search1\ue201"
	// matched_text 分两帧 append 抵达
	if !st.ApplyEvent(map[string]interface{}{
		"p": "", "o": "patch", "v": []interface{}{
			map[string]interface{}{"p": "/message/metadata/content_references", "o": "append", "v": []interface{}{
				map[string]interface{}{"matched_text": full[:len(full)-7]},
			}},
		},
	}) {
		t.Fatal("apply content_references append failed")
	}
	if !st.ApplyEvent(map[string]interface{}{
		"v": []interface{}{
			map[string]interface{}{"p": "/message/metadata/content_references/0/matched_text", "o": "append", "v": full[len(full)-7:]},
			map[string]interface{}{"p": "/message/metadata/content_references/0/alt", "o": "replace", "v": "([x](https://x.test))"},
		},
	}) {
		t.Fatal("apply matched/alt failed")
	}
	if got := st.Alts[full]; got != "([x](https://x.test))" {
		t.Fatalf("alt mapping = %q, alts=%#v", got, st.Alts)
	}
	text := "前文" + full + "尾" + "\ue200image_group\ue202{}\ue201"
	if got := ReplaceCiteMarkers(text, st.Alts); got != "前文([x](https://x.test))尾" {
		t.Fatalf("ReplaceCiteMarkers = %q", got)
	}
}

func TestCiteStreamHoldBack(t *testing.T) {
	st := NewCiteState()
	var p CiteStreamPipeline
	full := "\ue200cite\ue202turn1\ue201"
	out1 := p.Feed(st.Alts, "看"+full[:5])
	if strings.ContainsRune(out1, '\ue200') || out1 != "看" {
		t.Fatalf("unclosed marker leaked: %q", out1)
	}
	out2 := p.Feed(st.Alts, full[5:])
	if out2 != "" {
		t.Fatalf("marker complete but alt missing should hold, got %q", out2)
	}
	st.Alts[full] = "[1]"
	out3 := p.Feed(st.Alts, "")
	if out3 != "[1]" {
		t.Fatalf("alt should replace held marker, got %q", out3)
	}
	if tail := p.Flush(st.Alts); tail != "" {
		t.Fatalf("unexpected tail %q", tail)
	}
}

func TestCiteStreamEntityDoesNotFreezeAndOverflowPreservesUnclosedPrefix(t *testing.T) {
	st := NewCiteState()
	var p CiteStreamPipeline
	entity := "\ue200entity\ue202[\"company\",\"OpenAI\",\"AI Lab\"]\ue201"
	// entity markers never get content_references alt; Feed must immediately emit "OpenAI后文" without freezing!
	got := p.Feed(st.Alts, "前文"+entity+"后文")
	if got != "前文OpenAI后文" {
		t.Fatalf("expected entity marker released immediately on Feed, got %q", got)
	}

	// Overflow > MaxCiteHoldBytes with an unclosed trailing marker must NOT flush the unclosed prefix
	var p2 CiteStreamPipeline
	unresolvedCite := "\ue200cite\ue202turn0search99\ue201"
	padding := strings.Repeat("字", 1500) // 4500 bytes > MaxCiteHoldBytes
	unclosedTail := "\ue200cite\ue202turn0"
	flushed := p2.Feed(st.Alts, unresolvedCite+padding+unclosedTail)
	if strings.ContainsRune(flushed, '\ue200') || strings.ContainsRune(flushed, '\ue201') {
		t.Fatalf("overflow leaked raw PUA control char: %q", flushed)
	}
	// When the rest of unclosedTail arrives with its alt, it should still match cleanly!
	fullTail := unclosedTail + "search1\ue201"
	st.Alts[fullTail] = "[ref1]"
	next := p2.Feed(st.Alts, "search1\ue201")
	if next != "[ref1]" {
		t.Fatalf("expected preserved unclosed tail to resolve to [ref1], got %q", next)
	}
}

func TestCiteStateEmptyMatchedTextPreservesRefIndex(t *testing.T) {
	st := NewCiteState()
	marker1 := "\ue200cite\ue202turn1search1\ue201"
	// Element 0 has empty matched_text initially, Element 1 has marker1
	st.ApplyEvent(map[string]interface{}{
		"p": "/message/metadata/content_references",
		"o": "replace",
		"v": []interface{}{
			map[string]interface{}{"matched_text": "", "alt": ""},
			map[string]interface{}{"matched_text": marker1},
		},
	})
	st.ApplyEvent(map[string]interface{}{
		"p": "/message/metadata/content_references/1/alt",
		"o": "replace",
		"v": "[link1](https://example.com/1)",
	})
	if got := st.Alts[marker1]; got != "[link1](https://example.com/1)" {
		t.Fatalf("expected ref index 1 aligned despite empty element 0, got %q (alts=%#v)", got, st.Alts)
	}
}
