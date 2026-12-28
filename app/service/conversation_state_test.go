package service

import (
	"testing"
	"time"
)

func TestConversationStateStore(t *testing.T) {
	store := &conversationStateStore{
		byConv:   map[string]conversationStateItem{},
		byResp:   map[string]conversationStateItem{},
		maxItems: 10,
		ttl:      time.Hour,
	}
	store.Note("conv-1", "msg-1")
	if got := store.LastMessageID("conv-1"); got != "msg-1" {
		t.Fatalf("got %q", got)
	}
	store.Note("conv-1", "msg-2")
	if got := store.LastMessageID("conv-1"); got != "msg-2" {
		t.Fatalf("got %q", got)
	}
	store.NoteResponse("resp-1", "conv-1", "msg-2")
	conv, msg := store.LookupResponse("resp-1")
	if conv != "conv-1" || msg != "msg-2" {
		t.Fatalf("lookup got conv=%q msg=%q", conv, msg)
	}
	if got := store.LastMessageID("unknown"); got != "" {
		t.Fatalf("unknown conv got %q", got)
	}
	if conv, msg := store.LookupResponse("unknown"); conv != "" || msg != "" {
		t.Fatalf("unknown resp got %q %q", conv, msg)
	}
	// 超量淘汰
	for i := 0; i < 20; i++ {
		store.Note("conv-"+string(rune('a'+i)), "msg")
	}
	if len(store.byConv) > 10 {
		t.Fatalf("trim failed: %d", len(store.byConv))
	}
}

func TestConversationStateStoreExpires(t *testing.T) {
	store := &conversationStateStore{
		byConv:   map[string]conversationStateItem{},
		byResp:   map[string]conversationStateItem{},
		maxItems: 10,
		ttl:      time.Second,
	}
	store.Note("conv-x", "msg-x")
	store.byConv["conv-x"] = conversationStateItem{
		conversationID: "conv-x",
		lastMessageID:  "msg-x",
		updatedAt:      time.Now().Add(-2 * time.Second),
	}
	if got := store.LastMessageID("conv-x"); got != "" {
		t.Fatalf("expired entry returned %q", got)
	}
	if _, ok := store.byConv["conv-x"]; ok {
		t.Fatal("expired entry not deleted")
	}
}
