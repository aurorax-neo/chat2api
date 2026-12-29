package service

import (
	"strings"
	"testing"
)

func TestSplitSSEDataPayloads(t *testing.T) {
	got := splitSSEDataPayloads(`{"a":1}{"b":2}data: {"c":3}[DONE]`)
	if len(got) != 4 || got[0] != `{"a":1}` || got[1] != `{"b":2}` || got[2] != `{"c":3}` || got[3] != "[DONE]" {
		t.Fatalf("unexpected payloads: %#v", got)
	}
	if got := splitSSEDataPayloads(`  `); len(got) != 0 {
		t.Fatalf("empty payload should return none, got %#v", got)
	}
	if got := splitSSEDataPayloads(`"v1"`); len(got) != 1 || strings.TrimSpace(got[0]) != `"v1"` {
		t.Fatalf("scalar payload: %#v", got)
	}
}
