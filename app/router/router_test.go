package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUnknownAPIAndV1RoutesReturnJSON404(t *testing.T) {
	engine := NewEngine()

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/does-not-exist"},
		{http.MethodPost, "/v1/does-not-exist"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s %s: expected 404, got %d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
		ct := strings.ToLower(w.Header().Get("Content-Type"))
		if !strings.Contains(ct, "application/json") {
			t.Fatalf("%s %s: expected application/json Content-Type, got %q body=%s", tc.method, tc.path, ct, w.Body.String())
		}
	}
}
