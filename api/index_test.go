package handler

import (
	"chat2api/app/store"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNormalizeVercelRequest(t *testing.T) {
	cases := []struct {
		name      string
		rawURL    string
		wantPath  string
		wantQuery string
	}{
		{
			name:      "rewritten health path",
			rawURL:    "/api/index?__vercel_path=/health",
			wantPath:  "/health",
			wantQuery: "",
		},
		{
			name:      "rewritten v1 path preserves user query params",
			rawURL:    "/api/index.go?__vercel_path=/v1/models&limit=10&foo=bar",
			wantPath:  "/v1/models",
			wantQuery: "foo=bar&limit=10",
		},
		{
			name:      "rewritten root path",
			rawURL:    "/api/index?__vercel_path=/",
			wantPath:  "/",
			wantQuery: "",
		},
		{
			name:      "direct path passthrough strips internal param only",
			rawURL:    "/v1/responses?__vercel_path=/health&stream=true",
			wantPath:  "/v1/responses",
			wantQuery: "stream=true",
		},
		{
			name:      "direct api index without param falls back to root",
			rawURL:    "/api/index",
			wantPath:  "/",
			wantQuery: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.rawURL, nil)
			normalizeVercelRequest(req)
			if req.URL.Path != tc.wantPath {
				t.Fatalf("path: want %q, got %q", tc.wantPath, req.URL.Path)
			}
			if req.URL.RawQuery != tc.wantQuery {
				t.Fatalf("rawQuery: want %q, got %q", tc.wantQuery, req.URL.RawQuery)
			}
		})
	}
}

func TestHandlerSkipsSQLiteAndServesRewrittenHealth(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/index?__vercel_path=/health", nil)
	w := httptest.NewRecorder()
	Handler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for rewritten /health, got %d body=%s", w.Code, w.Body.String())
	}
	if store.Get() != nil {
		t.Fatalf("expected Vercel serverless Handler not to initialize SQLite store")
	}
}
