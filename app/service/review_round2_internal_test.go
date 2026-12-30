package service

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestMaybeDecompressGzipPreservesPlainBodyWhenNotGzipMagic(t *testing.T) {
	want := `{"detail":"plain_error_with_misleading_gzip_header"}`
	rawResp := &http.Response{
		StatusCode: http.StatusBadGateway,
		Header:     http.Header{"Content-Encoding": []string{"gzip"}},
		Body:       io.NopCloser(strings.NewReader(want)),
	}
	wrapped := maybeDecompressGzipResponse(rawResp)
	defer wrapped.Body.Close()

	gotBytes, err := io.ReadAll(wrapped.Body)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if string(gotBytes) != want {
		t.Fatalf("maybeDecompressGzipResponse corrupted non-gzip body!\n got: %q\nwant: %q", string(gotBytes), want)
	}
}

func TestChatWebsocketWriteStopsImmediatelyWhenPipeClosed(t *testing.T) {
	pr, pw := io.Pipe()
	_ = pr.Close() // Simulate client HTTP disconnect closing downstream reader

	done := chatWebsocketWriteEncodedItem(pw, `data: {"message":"chunk"}`)
	if !done {
		t.Fatalf("expected chatWebsocketWriteEncodedItem to return true (stop) when downstream pipe reader is closed")
	}
}

func TestByRespTrimDoesNotEvictLiveConvOwner(t *testing.T) {
	s := &conversationStateStore{
		byConv:     make(map[string]conversationStateItem),
		byResp:     make(map[string]conversationStateItem),
		convOwners: make(map[string]string),
		maxItems:   3,
		ttl:        24 * 3600 * 1e9,
	}
	s.NoteWithAccountScoped("tenantA", "conv-live", "msg-1", 10)
	s.NoteResponseScoped("tenantA", "resp-1", "conv-live", "msg-1")
	// Push 4 more responses so resp-1 gets trimmed from byResp while conv-live is still in byConv!
	for i := 2; i <= 5; i++ {
		s.NoteResponseScoped("tenantA", "resp-extra-"+string(rune('0'+i)), "conv-other", "msg-x")
	}
	if !s.IsOwnedByOtherTenant("tenantB", "conv-live") {
		t.Fatalf("trimming byResp prematurely evicted convOwners for still-live conv-live in byConv!")
	}
}
