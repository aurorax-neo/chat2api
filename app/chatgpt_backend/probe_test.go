package chatgpt_backend

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProbeAccountWithOptions_BlocksLoopbackByDefault(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "")
	ok, err := ProbeAccountWithOptions("tok-probe-test", ProbeOptions{
		BaseURL: "http://127.0.0.1:8080",
	})
	if ok || err == nil || !strings.Contains(strings.ToLower(err.Error()), "blocked") {
		t.Fatalf("expected SSRF block on loopback BaseURL by default, got ok=%v err=%v", ok, err)
	}
}

func TestProbeAccountWithOptions_BrowserHeadersAndModelsEndpoint(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	var capturedPath, capturedQuery string
	var capturedHeaders http.Header
	var capturedCookies []*http.Cookie

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		capturedQuery = r.URL.RawQuery
		capturedHeaders = r.Header.Clone()
		capturedCookies = r.Cookies()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[{"slug":"auto"}]}`))
	}))
	defer srv.Close()

	ok, err := ProbeAccountWithOptions("tok-probe-test", ProbeOptions{
		BaseURL:  srv.URL,
		DeviceID: "dev-fixed-1234",
		PUID:     "puid-val-9",
		Locale:   "zh-CN",
	})
	if err != nil || !ok {
		t.Fatalf("expected probe ok=true err=nil, got ok=%v err=%v", ok, err)
	}
	if capturedPath != "/backend-api/models" {
		t.Fatalf("expected probe path /backend-api/models (avoiding /backend-api/me), got %q", capturedPath)
	}
	if !strings.Contains(capturedQuery, "iim=false") {
		t.Fatalf("expected standard web query params, got %q", capturedQuery)
	}
	if capturedHeaders.Get("Origin") != "" {
		t.Fatalf("GET probe must NOT send Origin header, got %q", capturedHeaders.Get("Origin"))
	}
	if capturedHeaders.Get("Authorization") != "Bearer tok-probe-test" {
		t.Fatalf("unexpected authorization: %q", capturedHeaders.Get("Authorization"))
	}
	if capturedHeaders.Get("Oai-Device-Id") != "dev-fixed-1234" || capturedHeaders.Get("Oai-Did") != "dev-fixed-1234" {
		t.Fatalf("expected preserved device_id headers, got oai-device-id=%q oai-did=%q", capturedHeaders.Get("Oai-Device-Id"), capturedHeaders.Get("Oai-Did"))
	}
	if capturedHeaders.Get("Sec-Ch-Ua") == "" || capturedHeaders.Get("Sec-Fetch-Site") != "same-origin" {
		t.Fatalf("expected browser sec-* headers, got sec-ch-ua=%q sec-fetch-site=%q", capturedHeaders.Get("Sec-Ch-Ua"), capturedHeaders.Get("Sec-Fetch-Site"))
	}
	if capturedHeaders.Get("Chatgpt-Account-Id") != "" {
		t.Fatalf("personal account probe must not send chatgpt-account-id, got %q", capturedHeaders.Get("Chatgpt-Account-Id"))
	}
	cookieMap := map[string]string{}
	for _, c := range capturedCookies {
		cookieMap[c.Name] = c.Value
	}
	if cookieMap["oai-did"] != "dev-fixed-1234" || cookieMap["_puid"] != "puid-val-9" {
		t.Fatalf("expected oai-did and _puid cookies, got %+v", cookieMap)
	}
}

func TestProbeAccountWithOptions_ParsesRevokedErrorBody(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"Encountered invalidated oauth token for user, failing request","type":null,"code":"token_revoked","param":null},"status":401}`))
	}))
	defer srv.Close()

	ok, err := ProbeAccountWithOptions("tok-revoked", ProbeOptions{BaseURL: srv.URL})
	if ok || err == nil {
		t.Fatalf("expected probe failure, got ok=%v err=%v", ok, err)
	}
	var perr *ProbeError
	if !errors.As(err, &perr) {
		t.Fatalf("expected *ProbeError, got %T: %v", err, err)
	}
	if perr.StatusCode != 401 || perr.Code != "token_revoked" || !perr.IsAuthError() || !perr.IsRevoked() {
		t.Fatalf("unexpected ProbeError fields: %+v", perr)
	}
	if !strings.Contains(err.Error(), "token_revoked") {
		t.Fatalf("expected error message to include token_revoked, got %q", err.Error())
	}
}
