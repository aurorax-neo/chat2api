package middleware

import (
	"chat2api/app/auth"
	"chat2api/app/store"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func initMiddlewareTestStore(t *testing.T) (*store.Store, *store.User, *store.User) {
	t.Helper()
	t.Setenv("CHAT2API_ADMIN_EMAIL", "admin@test.local")
	t.Setenv("CHAT2API_ADMIN_PASSWORD", "admin-pass-123")
	st, err := store.InitAt(filepath.Join(t.TempDir(), "auth_admin.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	admin := st.FindUserByEmail("admin@test.local")
	if admin == nil {
		t.Fatalf("bootstrap admin not found")
	}
	regularUser, err := st.CreateUser(store.UserInput{
		Email:    "member@test.local",
		Username: "member",
		Password: "user-pass-123",
		Role:     store.RoleUser,
		Status:   store.StatusActive,
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	return st, admin, regularUser
}

func mintTestAccessToken(t *testing.T, st *store.Store, u *store.User) string {
	t.Helper()
	tok, err := auth.SignAccessToken(st.GetJWTSecret(), u, time.Hour)
	if err != nil {
		t.Fatalf("SignAccessToken: %v", err)
	}
	return tok
}

func TestAdminAuthBlocksNonAdminBeforeHandlerExecution(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, _, regularUser := initMiddlewareTestStore(t)
	userTok := mintTestAccessToken(t, st, regularUser)

	executed := false
	r := gin.New()
	adm := r.Group("/api/v1/admin")
	adm.Use(AdminAuth)
	adm.Use(AdminAudit)
	adm.POST("/secret", func(c *gin.Context) {
		executed = true
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "mutated"})
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/secret", nil)
	req.Header.Set("Authorization", "Bearer "+userTok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if executed {
		t.Fatalf("CRITICAL: downstream admin handler executed for non-admin user (CWE-862 bypass)")
	}
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected HTTP 403 Forbidden, got %d body=%s", w.Code, w.Body.String())
	}
	var env struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("expected single clean JSON error body, got unmarshal error %v body=%q", err, w.Body.String())
	}
	if env.Code != http.StatusForbidden {
		t.Fatalf("expected JSON code=403, got %+v", env)
	}
}

func TestAdminAuthBlocksUnauthenticatedAndAPIKeyBeforeHandlerExecution(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, _, _ = initMiddlewareTestStore(t)

	execCount := 0
	r := gin.New()
	r.POST("/api/v1/admin/secret", AdminAuth, func(c *gin.Context) {
		execCount++
		c.JSON(http.StatusOK, gin.H{"code": 0})
	})

	cases := []struct {
		name string
		auth string
	}{
		{"missing header", ""},
		{"sk api key", "Bearer sk-1234567890"},
		{"invalid jwt", "Bearer not.a.valid.jwt"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/secret", nil)
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s: expected 401, got %d body=%s", tc.name, w.Code, w.Body.String())
		}
	}
	if execCount != 0 {
		t.Fatalf("expected downstream handler not to execute, execCount=%d", execCount)
	}
}

func TestAdminAuthAllowsActiveAdminAndExecutesHandlerOnce(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, admin, _ := initMiddlewareTestStore(t)
	adminTok := mintTestAccessToken(t, st, admin)

	execCount := 0
	r := gin.New()
	adm := r.Group("/api/v1/admin")
	adm.Use(AdminAuth)
	adm.Use(AdminAudit)
	adm.POST("/secret", func(c *gin.Context) {
		execCount++
		u := StoreUserFromContext(c)
		if u == nil || u.ID != admin.ID {
			t.Errorf("expected admin user in context, got %+v", u)
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "ok"})
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/secret", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200 for active admin, got %d body=%s", w.Code, w.Body.String())
	}
	if execCount != 1 {
		t.Fatalf("expected downstream handler to execute exactly once, got %d", execCount)
	}
}

func TestJWTAuthAllowsActiveUserAndBlocksInvalidToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, _, regularUser := initMiddlewareTestStore(t)
	userTok := mintTestAccessToken(t, st, regularUser)

	execCount := 0
	r := gin.New()
	r.GET("/api/v1/user/profile", JWTAuth, func(c *gin.Context) {
		execCount++
		u := StoreUserFromContext(c)
		if u == nil || u.ID != regularUser.ID {
			t.Errorf("expected regular user in context, got %+v", u)
		}
		c.JSON(http.StatusOK, gin.H{"code": 0})
	})

	// Unauthorized request must not reach handler
	wUnauth := httptest.NewRecorder()
	r.ServeHTTP(wUnauth, httptest.NewRequest(http.MethodGet, "/api/v1/user/profile", nil))
	if wUnauth.Code != http.StatusUnauthorized || execCount != 0 {
		t.Fatalf("unauthenticated request: code=%d execCount=%d", wUnauth.Code, execCount)
	}

	// Authorized user request succeeds once
	req := httptest.NewRequest(http.MethodGet, "/api/v1/user/profile", nil)
	req.Header.Set("Authorization", "Bearer "+userTok)
	wOK := httptest.NewRecorder()
	r.ServeHTTP(wOK, req)
	if wOK.Code != http.StatusOK || execCount != 1 {
		t.Fatalf("authenticated request: code=%d execCount=%d body=%s", wOK.Code, execCount, wOK.Body.String())
	}
}
