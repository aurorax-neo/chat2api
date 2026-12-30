package translator

import (
	"context"
	"testing"
)

func TestRegistryRegisterAndLookup(t *testing.T) {
	reg := NewRegistry()

	if reg.HasRequestTransformer(FormatOpenAIChat, FormatOpenAIResponse) {
		t.Fatalf("empty registry should not have transformer")
	}

	// Passthrough when from == to
	same, err := reg.TranslateRequest(FormatOpenAIResponse, FormatOpenAIResponse, "gpt-6", []byte(`{"a":1}`), false)
	if err != nil || string(same) != `{"a":1}` {
		t.Fatalf("expected passthrough, got %q err=%v", string(same), err)
	}

	// Missing pair returns error
	if _, err := reg.TranslateRequest(FormatClaude, FormatOpenAIResponse, "claude", []byte(`{}`), false); err == nil {
		t.Fatalf("expected error for unregistered format pair")
	}

	reg.Register(
		FormatOpenAIChat,
		FormatOpenAIResponse,
		func(model string, rawJSON []byte, stream bool) ([]byte, error) {
			return []byte(`{"translated":"` + model + `"}`), nil
		},
		ResponseTransform{
			Stream: func(ctx context.Context, model string, origReq, translatedReq, rawChunk []byte, state *any) [][]byte {
				return [][]byte{rawChunk}
			},
			NonStream: func(ctx context.Context, model string, origReq, translatedReq, rawResp []byte, state *any) []byte {
				return rawResp
			},
		},
	)

	if !reg.HasRequestTransformer(FormatOpenAIChat, FormatOpenAIResponse) {
		t.Fatalf("expected request transformer registered")
	}
	if !reg.HasResponseTransformer(FormatOpenAIChat, FormatOpenAIResponse) {
		t.Fatalf("expected response transformer registered")
	}

	out, err := reg.TranslateRequest(FormatOpenAIChat, FormatOpenAIResponse, "gpt-6", []byte(`{}`), true)
	if err != nil || string(out) != `{"translated":"gpt-6"}` {
		t.Fatalf("unexpected translated request: %q err=%v", string(out), err)
	}
	var st any
	chunks := reg.TranslateStream(context.Background(), FormatOpenAIChat, FormatOpenAIResponse, "gpt-6", nil, nil, []byte(`chunk1`), &st)
	if len(chunks) != 1 || string(chunks[0]) != "chunk1" {
		t.Fatalf("unexpected stream chunks: %v", chunks)
	}
	nonStream := reg.TranslateNonStream(context.Background(), FormatOpenAIChat, FormatOpenAIResponse, "gpt-6", nil, nil, []byte(`resp1`), &st)
	if string(nonStream) != "resp1" {
		t.Fatalf("unexpected non-stream: %q", string(nonStream))
	}
}
