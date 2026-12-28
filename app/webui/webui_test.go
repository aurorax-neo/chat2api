package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestWebUISPAAndSecurityBoundaries(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	RegisterSPA(engine)

	// 1. SPA root and client-side History routes return 200 text/html containing <div id="app">
	for _, route := range []string{"/", "/admin/accounts", "/register", "/dashboard"} {
		req := httptest.NewRequest(http.MethodGet, route, nil)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s: expected 200, got %d body=%s", route, w.Code, w.Body.String())
		}
		if !strings.Contains(strings.ToLower(w.Header().Get("Content-Type")), "text/html") {
			t.Fatalf("GET %s: expected text/html, got %q", route, w.Header().Get("Content-Type"))
		}
		if !strings.Contains(w.Body.String(), `<div id="app">`) {
			t.Fatalf("GET %s: expected <div id=\"app\"> in HTML", route)
		}
	}

	// 2. Unknown /api/v1/* and /v1/* return JSON 404 (never HTML fallback)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/nonexistent"},
		{http.MethodPost, "/v1/nonexistent"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s %s: expected 404, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
		if !strings.Contains(strings.ToLower(w.Header().Get("Content-Type")), "application/json") {
			t.Fatalf("%s %s: expected application/json, got %q", tc.method, tc.path, w.Header().Get("Content-Type"))
		}
		if strings.HasPrefix(tc.path, "/v1/") && !strings.Contains(w.Body.String(), `"error"`) {
			t.Fatalf("%s %s: expected OpenAI error envelope with \"error\" field, got %s", tc.method, tc.path, w.Body.String())
		}
	}

	// 3. Path traversal under /assets/ returns 404
	reqTrav := httptest.NewRequest(http.MethodGet, "/assets/../../etc/passwd", nil)
	wTrav := httptest.NewRecorder()
	engine.ServeHTTP(wTrav, reqTrav)
	if wTrav.Code != http.StatusNotFound {
		t.Fatalf("traversal expected 404, got %d body=%s", wTrav.Code, wTrav.Body.String())
	}
}
