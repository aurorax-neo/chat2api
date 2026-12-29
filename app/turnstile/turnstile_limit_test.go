package turnstile

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

func makeSyntheticTurnstileReqToken(t *testing.T) string {
	t.Helper()
	fields := []any{
		3000, "Thu Dec 29 2026 17:00:00 GMT+0800", 4294705152, 1,
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36",
		"https://chatgpt.com/cdn/sdk.js", "prod-build", "en-US", "en-US,en", 0.5,
		"vendor−Google Inc.", "location", "window", 123.4, "dev-id-1", "", 8, 1798000000000.0,
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal fields: %v", err)
	}
	return "gAAAAAC" + base64.StdEncoding.EncodeToString(raw) + "~S"
}

func encodeTurnstileDX(t *testing.T, reqToken string, queue []any) string {
	t.Helper()
	plain, err := json.Marshal(queue)
	if err != nil {
		t.Fatalf("marshal queue: %v", err)
	}
	return latin1Base64Encode(xorString(string(plain), reqToken))
}

func TestTurnstileVMBoundsSelfRecursiveCallbackAndCircularJSONStringify(t *testing.T) {
	// 1. Circular map (like window["0"] = window) must NOT cause stack overflow in jsJSONStringify
	cyc := map[string]any{"a": "ok"}
	cyc["self"] = cyc
	if _, err := jsJSONStringify(cyc); err == nil {
		t.Fatalf("expected jsJSONStringify on circular map to return depth/cycle error")
	}

	// 2. Self-recursive callback via turnstileCallbackReg (30):
	// [30, 42, 0, [], [[7, 42]]] defines reg 42 to call reg 42, then [7, 42] invokes it.
	// Without pre-call step/depth accounting, this triggers fatal runtime stack overflow.
	reqToken := makeSyntheticTurnstileReqToken(t)
	recursiveQueue := []any{
		[]any{30, 42, 0, []any{}, []any{[]any{7, 42}}},
		[]any{7, 42},
	}
	dx := encodeTurnstileDX(t, reqToken, recursiveQueue)
	if tok, err := SolveDX(reqToken, dx); err == nil {
		t.Fatalf("expected self-recursive turnstile bytecode to fail cleanly, got token=%q", tok)
	}
}
