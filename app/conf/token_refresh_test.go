package conf

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeJWT(claims map[string]interface{}) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	payloadBytes, _ := json.Marshal(claims)
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	return header + "." + payload + ".sig"
}

func TestParseJWTExpiry(t *testing.T) {
	token := fakeJWT(map[string]interface{}{"exp": int64(1893456000)})
	if got := ParseJWTExpiry(token); got != 1893456000 {
		t.Fatalf("expiry=%d", got)
	}
	if got := ParseJWTExpiry("Bearer " + token); got != 1893456000 {
		t.Fatalf("bearer expiry=%d", got)
	}
	if got := ParseJWTExpiry("not-a-jwt"); got != 0 {
		t.Fatalf("invalid token should return 0, got %d", got)
	}
}

func TestUpdateAccountTokensRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.dev.yaml")
	content := `auth:
  access_tokens:
    - sk-test
  access_token_prefix: []
chatgpts:
  - access_token: old-access
    refresh_token: old-refresh
    id_token: old-id
    account_id: acc-1
    last_refresh: ""
    expired: ""
`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	prevPath := getActiveConfigPath()
	setActiveConfigPath(path)
	defer setActiveConfigPath(prevPath)

	now := time.Now()
	expired := now.Add(10 * 24 * time.Hour)
	if err := UpdateAccountTokens(0, "new-access", "new-refresh", "new-id", now, expired); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"new-access", "new-refresh", "new-id", "acc-1", now.Format("2006-01-02 15:04:05"), expired.Format("2006-01-02 15:04:05")} {
		if !strings.Contains(text, want) {
			t.Fatalf("config missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "old-access") || strings.Contains(text, "old-refresh") {
		t.Fatalf("old token still present:\n%s", text)
	}
	if err := UpdateAccountTokens(5, "x", "", "", now, expired); err == nil {
		t.Fatal("expected out-of-range error")
	}
}
