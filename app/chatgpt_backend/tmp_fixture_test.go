package chatgpt_backend

import (
	"os"
	"strings"
	"testing"

	"chat2api/app/turnstile"
)

func TestCapturedChallengeFixture(t *testing.T) {
	dx, err := os.ReadFile("../turnstile/testdata/har_dx_20261218.b64")
	if err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile("../turnstile/testdata/har_reqtoken_20261218.b64")
	if err != nil {
		t.Fatal(err)
	}
	out, err := turnstile.SolveDX(strings.TrimSpace(string(key)), strings.TrimSpace(string(dx)))
	if err != nil || out == "" {
		t.Fatalf("solve failed: %v len=%d", err, len(out))
	}
	t.Logf("solved len=%d", len(out))
}
