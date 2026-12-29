package service

import (
	"chat2api/app/store"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func makeSyntheticChatGPTJWT(email, accountID, planType string, exp int64) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claims := map[string]any{
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": accountID,
			"chatgpt_plan_type":  planType,
			"chatgpt_user_id":    "user-synth-001",
		},
		"https://api.openai.com/profile": map[string]any{
			"email": email,
			"name":  "Test User",
		},
		"exp": exp,
	}
	payloadBytes, _ := json.Marshal(claims)
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	return hdr + "." + payload + ".synthetic-sig"
}

func TestParseChatGPTSessionJSON(t *testing.T) {
	exp := time.Now().Add(7 * 24 * time.Hour).Unix()
	jwt1 := makeSyntheticChatGPTJWT("alice@example.com", "acc-personal-1", "plus", exp)
	rawPersonal := fmt.Sprintf(`{
		"WARNING_BANNER": "DO NOT SHARE",
		"accessToken": %q,
		"account": {"id": "acc-personal-1", "planType": "plus", "structure": "personal"},
		"user": {"id": "user-1", "email": "alice@example.com", "name": "Alice"},
		"authProvider": "openai",
		"expires": "2027-03-28T02:58:16.562Z",
		"sessionToken": "sess-token-personal-xyz",
		"statsigContext": {"locale": "zh-CN", "deviceId": "dev-orig-9999", "country": "SG"}
	}`, jwt1)

	inputs, err := ParseChatGPTSessionJSON(rawPersonal)
	if err != nil {
		t.Fatalf("ParseChatGPTSessionJSON personal failed: %v", err)
	}
	if len(inputs) != 1 {
		t.Fatalf("expected 1 parsed account, got %d", len(inputs))
	}
	in := inputs[0]
	if in.AccessToken != jwt1 {
		t.Fatalf("unexpected access_token")
	}
	if in.SessionToken != "sess-token-personal-xyz" {
		t.Fatalf("expected session_token extracted, got %q", in.SessionToken)
	}
	if in.Email != "alice@example.com" || in.AccountID != "acc-personal-1" {
		t.Fatalf("unexpected email/account_id: %q / %q", in.Email, in.AccountID)
	}
	if in.TeamUserID != "" {
		t.Fatalf("personal account should not set team_user_id, got %q", in.TeamUserID)
	}
	if in.ExpiresAt != exp {
		t.Fatalf("expected JWT exp=%d, got %d", exp, in.ExpiresAt)
	}
	if in.Extra["plan_type"] != "plus" || in.Extra["structure"] != "personal" {
		t.Fatalf("unexpected extra metadata: %+v", in.Extra)
	}
	if in.Extra["device_id"] != "dev-orig-9999" || in.Extra["locale"] != "zh-CN" || in.Extra["country"] != "SG" {
		t.Fatalf("expected statsigContext device_id/locale/country preserved in Extra, got %+v", in.Extra)
	}

	// Workspace / team session should populate TeamUserID
	jwt2 := makeSyntheticChatGPTJWT("bob@example.com", "acc-team-99", "team", exp)
	rawTeam := fmt.Sprintf(`{
		"accessToken": %q,
		"account": {"id": "acc-team-99", "planType": "team", "structure": "workspace"},
		"user": {"email": "bob@example.com"},
		"sessionToken": "sess-team-99"
	}`, jwt2)
	teamInputs, err := ParseChatGPTSessionJSON("[" + rawPersonal + "," + rawTeam + "]")
	if err != nil || len(teamInputs) != 2 {
		t.Fatalf("expected 2 accounts from JSON array, got len=%d err=%v", len(teamInputs), err)
	}
	if teamInputs[1].TeamUserID != "acc-team-99" {
		t.Fatalf("expected workspace account to set team_user_id=acc-team-99, got %q", teamInputs[1].TeamUserID)
	}

	// Codex auth.json format
	codexRaw := fmt.Sprintf(`{"tokens":{"access_token":%q,"refresh_token":"rt-codex-1","id_token":"id-codex-1","account_id":"acc-codex-1"}}`, jwt1)
	codexInputs, err := ParseChatGPTSessionJSON(codexRaw)
	if err != nil || len(codexInputs) != 1 || codexInputs[0].RefreshToken != "rt-codex-1" {
		t.Fatalf("expected codex auth.json parsed, got %+v err=%v", codexInputs, err)
	}
}

func TestAdminImportAccountsEndpointAndDedupe(t *testing.T) {
	r, st, token := setupAdminTestRouter(t)
	r.POST("/api/v1/admin/accounts/import", V1AdminImportAccounts)

	pr, err := st.CreateProxy(store.ProxyInput{Name: "p1", Protocol: "http", Host: "127.0.0.1", Port: 8080})
	if err != nil {
		t.Fatalf("CreateProxy: %v", err)
	}
	grp := st.ListAllGroups()[0]

	exp1 := time.Now().Add(48 * time.Hour).Unix()
	jwt1 := makeSyntheticChatGPTJWT("import@example.com", "acc-imp-1", "free", exp1)
	sessJSON := fmt.Sprintf(`{
		"accessToken": %q,
		"account": {"id": "acc-imp-1", "planType": "free", "structure": "personal"},
		"user": {"id": "user-imp-1", "email": "import@example.com", "name": "Import User"},
		"sessionToken": "super-secret-session-cookie-123"
	}`, jwt1)

	w1 := doJSONReq(r, http.MethodPost, "/api/v1/admin/accounts/import", token, map[string]any{
		"raw_json":        sessJSON,
		"group_ids":       []int64{grp.ID},
		"proxy_id":        pr.ID,
		"priority":        20,
		"concurrency":     4,
		"update_existing": true,
	})
	if w1.Code != http.StatusOK {
		t.Fatalf("import failed: %d %s", w1.Code, w1.Body.String())
	}
	if strings.Contains(w1.Body.String(), "super-secret-session-cookie-123") || strings.Contains(w1.Body.String(), jwt1) {
		t.Fatalf("secrets leaked in import response: %s", w1.Body.String())
	}
	if !strings.Contains(w1.Body.String(), `"has_session_token":true`) {
		t.Fatalf("expected has_session_token=true in response: %s", w1.Body.String())
	}

	// Re-import same account_id with new accessToken -> updates instead of creating duplicate
	jwt2 := makeSyntheticChatGPTJWT("import@example.com", "acc-imp-1", "plus", exp1+3600)
	sessJSON2 := fmt.Sprintf(`{
		"accessToken": %q,
		"account": {"id": "acc-imp-1", "planType": "plus", "structure": "personal"},
		"user": {"email": "import@example.com"},
		"sessionToken": "super-secret-session-cookie-456"
	}`, jwt2)
	w2 := doJSONReq(r, http.MethodPost, "/api/v1/admin/accounts/import", token, map[string]any{
		"raw_json":        sessJSON2,
		"group_ids":       []int64{grp.ID},
		"proxy_id":        pr.ID,
		"update_existing": true,
	})
	if w2.Code != http.StatusOK {
		t.Fatalf("second import failed: %d %s", w2.Code, w2.Body.String())
	}
	var res2 struct {
		Data struct {
			Created int `json:"created"`
			Updated int `json:"updated"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w2.Body.Bytes(), &res2)
	if res2.Data.Created != 0 || res2.Data.Updated != 1 {
		t.Fatalf("expected created=0 updated=1 on re-import, got %+v", res2.Data)
	}
	allAccs := st.ListAccounts()
	if len(allAccs) != 1 || allAccs[0].AccessToken != jwt2 || allAccs[0].SessionToken != "super-secret-session-cookie-456" {
		t.Fatalf("expected single updated account, got count=%d acc=%+v", len(allAccs), allAccs)
	}
}

func TestAdminRefreshAccountViaSessionToken(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	r, st, token := setupAdminTestRouter(t)

	freshExp := time.Now().Add(72 * time.Hour).Unix()
	freshJWT := makeSyntheticChatGPTJWT("sess@example.com", "acc-sess-1", "plus", freshExp)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/api/auth/session" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		cookie := req.Header.Get("Cookie")
		if !strings.Contains(cookie, "__Secure-next-auth.session-token=sess-cookie-live") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"accessToken":%q,"sessionToken":"sess-cookie-rotated"}`, freshJWT)
	}))
	defer srv.Close()

	acc, err := st.CreateAccount(store.AccountInput{
		Name:         "sess-acc",
		Platform:     store.PlatformChatGPT,
		AccessToken:  "old-expired-token",
		SessionToken: "sess-cookie-live",
		BaseURL:      srv.URL,
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	w := doJSONReq(r, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/refresh", acc.ID), token, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("refresh via sessionToken failed: %d %s", w.Code, w.Body.String())
	}
	updated := st.GetAccount(acc.ID)
	if updated.AccessToken != freshJWT || updated.SessionToken != "sess-cookie-rotated" {
		t.Fatalf("expected refreshed token and rotated sessionToken, got at=%q st=%q", updated.AccessToken, updated.SessionToken)
	}
}

func TestAdminRefreshAccountViaSessionDetectsRefreshAccessTokenError(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	r, st, token := setupAdminTestRouter(t)

	var gotRefreshParam string
	var gotDeviceCookie string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		gotRefreshParam = req.URL.Query().Get("refresh")
		if c, err := req.Cookie("oai-did"); err == nil {
			gotDeviceCookie = c.Value
		}
		w.Header().Set("Content-Type", "application/json")
		// OpenAI returns HTTP 200 with error="RefreshAccessTokenError" and old dead accessToken!
		_, _ = w.Write([]byte(`{"accessToken":"old-revoked-token","error":"RefreshAccessTokenError"}`))
	}))
	defer srv.Close()

	acc, err := st.CreateAccount(store.AccountInput{
		Name:         "revoked-sess",
		Platform:     store.PlatformChatGPT,
		AccessToken:  "old-revoked-token",
		SessionToken: "sess-revoked-cookie",
		BaseURL:      srv.URL,
		Extra:        map[string]string{"device_id": "dev-cookie-77"},
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	w := doJSONReq(r, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/refresh", acc.ID), token, nil)
	if w.Code == http.StatusOK {
		t.Fatalf("expected RefreshAccessTokenError to fail refresh, got 200: %s", w.Body.String())
	}
	if gotRefreshParam != "true" {
		t.Fatalf("expected refresh=true query param on explicit session refresh, got %q", gotRefreshParam)
	}
	if gotDeviceCookie != "dev-cookie-77" {
		t.Fatalf("expected oai-did cookie dev-cookie-77, got %q", gotDeviceCookie)
	}
	if !strings.Contains(w.Body.String(), "RefreshAccessTokenError") {
		t.Fatalf("expected RefreshAccessTokenError in response body, got %s", w.Body.String())
	}
}

func TestAdminTestAccount_AutoRefreshesSessionOn401(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	r, st, token := setupAdminTestRouter(t)

	freshExp := time.Now().Add(48 * time.Hour).Unix()
	freshJWT := makeSyntheticChatGPTJWT("auto@example.com", "acc-auto-1", "free", freshExp)

	probeCalls := 0
	refreshCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/backend-api/models":
			probeCalls++
			if req.Header.Get("Authorization") == "Bearer "+freshJWT {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"models":[{"slug":"auto"}]}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"token_expired","message":"Access token expired"}}`))
		case "/api/auth/session":
			refreshCalls++
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"accessToken":%q,"sessionToken":"sess-rotated-2"}`, freshJWT)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	acc, err := st.CreateAccount(store.AccountInput{
		Name:         "auto-refresh-acc",
		Platform:     store.PlatformChatGPT,
		AccessToken:  "stale-access-token",
		SessionToken: "live-session-cookie",
		BaseURL:      srv.URL,
		Extra:        map[string]string{"device_id": "dev-auto-1"},
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	w := doJSONReq(r, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/test", acc.ID), token, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("test endpoint HTTP error: %d %s", w.Code, w.Body.String())
	}
	var resp struct {
		Data struct {
			OK        bool   `json:"ok"`
			Refreshed bool   `json:"refreshed"`
			Error     string `json:"error"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if !resp.Data.OK || !resp.Data.Refreshed {
		t.Fatalf("expected auto-refresh + re-probe ok=true refreshed=true, got %+v raw=%s", resp.Data, w.Body.String())
	}
	if probeCalls != 2 || refreshCalls != 1 {
		t.Fatalf("expected 2 probes and 1 refresh, got probes=%d refreshes=%d", probeCalls, refreshCalls)
	}
	updated := st.GetAccount(acc.ID)
	if updated.AccessToken != freshJWT || updated.SessionToken != "sess-rotated-2" || updated.Status != store.StatusActive {
		t.Fatalf("expected persisted refreshed credentials and active status, got %+v", updated)
	}
}
