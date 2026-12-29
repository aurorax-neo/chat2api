package so

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

func encodeSODX(t *testing.T, reqToken string, queue []any) string {
	t.Helper()
	plain, err := json.Marshal(queue)
	if err != nil {
		t.Fatalf("marshal queue: %v", err)
	}
	return latin1Base64Encode(xorString(string(plain), reqToken))
}

func TestSOVMBoundsRecursionAndCallsWindowMocksAsVMFunc(t *testing.T) {
	reqToken := "gAAAAACtestkey~S"

	// 1. Self-recursive callback in SO VM must fail cleanly without stack overflow
	recSolver := newSOSolver()
	recDX := encodeSODX(t, reqToken, []any{
		[]any{30, 42, 0, []any{}, []any{[]any{7, 42}}},
		[]any{7, 42},
	})
	if res, err := recSolver.run(reqToken, recDX, false); err == nil {
		t.Fatalf("expected self-recursive SO bytecode to return step/depth error, got %q", res)
	}

	// 2. Window mocks (btoa, atob, document.createElement, localStorage) must be callable via vmFunc!
	mockSolver := newSOSolver()
	// Bytecode:
	// [2, 100, "btoa"]          -> reg[100] = "btoa"
	// [24, 101, 10, 100]        -> reg[101] = window["btoa"]
	// [2, 102, "hi"]            -> reg[102] = "hi"
	// [8, 103, 101, 102]        -> check how SO opcode calls fn and stores return value!
	// Let's test callFn directly on buildWindow() properties to verify exact vmFunc compatibility:
	win := mockSolver.buildWindow()

	btoaOut, err := mockSolver.callFn(win["btoa"], "hi")
	if err != nil || btoaOut != "aGk=" {
		t.Fatalf("expected window.btoa('hi') == 'aGk=', got %v (err=%v)", btoaOut, err)
	}
	atobOut, err := mockSolver.callFn(win["atob"], "aGk=")
	if err != nil || atobOut != "hi" {
		t.Fatalf("expected window.atob('aGk=') == 'hi', got %v (err=%v)", atobOut, err)
	}
	doc := win["document"].(map[string]any)
	elem, err := mockSolver.callFn(doc["createElement"], "canvas")
	if err != nil || elem == nil {
		t.Fatalf("expected document.createElement('canvas') to return element via callFn, got %v (err=%v)", elem, err)
	}
	ls := win["localStorage"].(map[string]any)
	if _, err := mockSolver.callFn(ls["setItem"], "k1", "val1"); err != nil {
		t.Fatalf("localStorage.setItem failed: %v", err)
	}
	gotLS, err := mockSolver.callFn(ls["getItem"], "k1")
	if err != nil || gotLS != "val1" {
		t.Fatalf("expected localStorage.getItem('k1') == 'val1', got %v (err=%v)", gotLS, err)
	}
	_ = base64.StdEncoding
}
