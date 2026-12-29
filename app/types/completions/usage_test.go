package completions

import (
	"strings"
	"testing"
	"time"
)

func TestCountTokensUsesTiktoken(t *testing.T) {
	n := CountTokens("hello world")
	if n <= 0 {
		t.Fatalf("expected positive token count, got %d", n)
	}
	// gpt-3.5-turbo usually encodes "hello world" as 2 tokens.
	if n > 8 {
		t.Fatalf("unexpectedly large token count for short text: %d", n)
	}
}

func TestCountTokensLargeTextFastPath(t *testing.T) {
	text := strings.Repeat("新消息", 40000) // 12 万 runes，纯中文
	start := time.Now()
	n := CountTokens(text)
	elapsed := time.Since(start)
	if n < 100000 || n > 500000 {
		t.Fatalf("unexpected token estimate: %d", n)
	}
	if elapsed > time.Second {
		t.Fatalf("large CountTokens too slow: %s", elapsed)
	}
}
