package so

import (
	"sync"
	"testing"
)

func TestJSGetPropLatin1StringNoOutOfBoundsPanic(t *testing.T) {
	vm := newSOSolver()
	// Latin-1 string containing bytes >= 0x80 represented as U+0080..U+00FF (2 UTF-8 bytes per rune)
	s := string([]rune{0x00C0, 0x00DF, 0x00FE, 'A'}) // 4 runes, 7 UTF-8 bytes
	lengthVal := vm.jsGetProp(s, "length")
	lengthFloat, ok := lengthVal.(float64)
	if !ok || int(lengthFloat) != 4 {
		t.Fatalf("expected rune length 4 for Latin-1 JS string, got %v", lengthVal)
	}
	// Indexing i=4..6 (between rune len 4 and byte len 7) previously panicked out-of-range!
	for i := 0; i < 8; i++ {
		got := vm.jsGetProp(s, float64(i))
		if i < 4 && got == nil {
			t.Fatalf("expected non-nil char at i=%d", i)
		}
		if i >= 4 && got != nil {
			t.Fatalf("expected nil out-of-bounds at i=%d, got %v", i, got)
		}
	}
}

func TestConcurrentSessionSnapshotNoRace(t *testing.T) {
	sess := &Session{
		reqToken:  "key123",
		started:   true,
		finished:  true,
		done:      make(chan struct{}),
		collector: newSOSolver(),
	}
	close(sess.done)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = sess.Snapshot("W10=")
		}()
	}
	wg.Wait()
}

func TestBuildToken(t *testing.T) {
	tok, err := BuildToken("so-result", "chat-token", "device", "flow")
	if err != nil {
		t.Fatal(err)
	}
	if tok == "" {
		t.Fatal("expected non-empty token")
	}
	empty, err := BuildToken("", "c", "id", "flow")
	if err != nil {
		t.Fatal(err)
	}
	if empty != "" {
		t.Fatalf("expected empty token for empty so result, got %q", empty)
	}
}
