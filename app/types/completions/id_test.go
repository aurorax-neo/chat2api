package completions

import (
	"strings"
	"testing"
)

func TestGenerateCompletionIDUniqueAndFormatted(t *testing.T) {
	seen := make(map[string]struct{}, 1000)
	for i := 0; i < 1000; i++ {
		id := GenerateCompletionID(24)
		if !strings.HasPrefix(id, "chatcmpl-") || len(id) != len("chatcmpl-")+24 {
			t.Fatalf("unexpected completion ID format: %q", id)
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate completion ID generated: %q", id)
		}
		seen[id] = struct{}{}
	}
}
