package router

import (
	"chat2api/app/auth"
	"chat2api/app/store"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestRouterDoesNotTrustSpoofedXForwardedForByDefault(t *testing.T) {
	st, err := store.InitAt(filepath.Join(t.TempDir(), "xff.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	admin := st.FindUserByEmail("admin@chat2api.local")
	grp := st.ListAllGroups()[0]
	key, err := st.CreateAPIKey(store.APIKeyInput{
		UserID:      admin.ID,
		GroupID:     grp.ID,
		Name:        "ip-locked",
		IPWhitelist: []string{"10.0.0.1"},
	})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	engine := NewEngine()
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.RemoteAddr = "198.51.100.77:54321"
	req.Header.Set("Authorization", "Bearer "+key.Key)
	req.Header.Set("X-Forwarded-For", "10.0.0.1")

	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 rejecting spoofed X-Forwarded-For from untrusted peer, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestAdminRoutesRejectNonAdminUserWithoutSideEffects(t *testing.T) {
	st, err := store.InitAt(filepath.Join(t.TempDir(), "admin_rbac.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	member, err := st.CreateUser(store.UserInput{
		Email:    "normal@chat2api.local",
		Username: "normal",
		Password: "normal-password",
		Role:     store.RoleUser,
		Status:   store.StatusActive,
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	userTok, err := auth.SignAccessToken(st.GetJWTSecret(), member, time.Hour)
	if err != nil {
		t.Fatalf("SignAccessToken: %v", err)
	}

	engine := NewEngine()
	body := `{"email":"pwned@chat2api.local","username":"pwned","password":"password123","role":"admin"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+userTok)

	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for non-admin POST /api/v1/admin/users, got %d body=%s", w.Code, w.Body.String())
	}
	if created := st.FindUserByEmail("pwned@chat2api.local"); created != nil {
		t.Fatalf("CRITICAL: non-admin user created an admin account despite AdminAuth middleware: %+v", created)
	}
}

