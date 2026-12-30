package pluginhost

import (
	"chat2api/app/store"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPluginHostSSRFBlocksMetadataLoopbackAndRedirects(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "")

	st, err := store.InitAt(filepath.Join(t.TempDir(), "ssrf.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	mgr, cleanup, err := Init(ctx, st, "release-v1.0.8")
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer cleanup(ctx)

	// 1. Metadata IP 169.254.169.254 must be blocked
	if _, err := mgr.InstallFromURL(ctx, "http://169.254.169.254/latest/meta-data/", "", false); err == nil || !strings.Contains(strings.ToLower(err.Error()), "blocked") {
		t.Fatalf("expected SSRF block for cloud metadata IP, got %v", err)
	}

	// 2. Loopback 127.0.0.1 must be blocked by default for InstallFromURL, InstallRemote, and ListStore
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"schema_version":1,"plugins":[]}`))
	}))
	defer localSrv.Close()

	if _, err := mgr.InstallFromURL(ctx, localSrv.URL+"/p.zip", "", false); err == nil || !strings.Contains(strings.ToLower(err.Error()), "blocked") {
		t.Fatalf("expected SSRF block for loopback InstallFromURL by default, got %v", err)
	}
	if _, err := mgr.InstallRemote(ctx, localSrv.URL, "", false); err == nil || !strings.Contains(strings.ToLower(err.Error()), "blocked") {
		t.Fatalf("expected SSRF block for loopback InstallRemote by default, got %v", err)
	}
	_, _ = st.UpdateSystemSettings(map[string]string{"plugin_store_url": localSrv.URL + "/registry.json"})
	if _, _, err := mgr.ListStore(ctx, true); err == nil || !strings.Contains(strings.ToLower(err.Error()), "blocked") {
		t.Fatalf("expected SSRF block for loopback ListStore by default, got %v", err)
	}

	// 3. Even when CHAT2API_ALLOW_PRIVATE_URLS=true, cloud metadata 169.254.169.254 AND redirects to it MUST STILL be blocked!
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer redirSrv.Close()

	if _, err := mgr.InstallFromURL(ctx, redirSrv.URL+"/redirect.zip", "", false); err == nil || !strings.Contains(strings.ToLower(err.Error()), "blocked") {
		t.Fatalf("expected redirect to cloud metadata IP to be blocked even with CHAT2API_ALLOW_PRIVATE_URLS=true, got %v", err)
	}
}

func TestPluginStoreSanitizesUnsafeExternalLinks(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	st, err := store.InitAt(filepath.Join(t.TempDir(), "store_links.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	mgr, cleanup, err := Init(ctx, st, "release-v1.0.8")
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer cleanup(ctx)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"schema_version": 1,
			"plugins": [
				{
					"id": "xss-plug",
					"name": "XSS Plug",
					"version": "1.0.0",
					"repository": "javascript:alert(1)",
					"homepage": "data:text/html,<script>alert(1)</script>"
				},
				{
					"id": "safe-plug",
					"name": "Safe Plug",
					"version": "1.0.0",
					"repository": "https://github.com/example/safe-plug",
					"homepage": "https://example.com/docs"
				}
			]
		}`))
	}))
	defer srv.Close()

	_, _ = st.UpdateSystemSettings(map[string]string{"plugin_store_url": srv.URL + "/registry.json"})
	items, _, err := mgr.ListStore(ctx, true)
	if err != nil {
		t.Fatalf("ListStore: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 store items, got %d", len(items))
	}
	if items[0].Repository != "" || items[0].Homepage != "" {
		t.Fatalf("expected unsafe javascript:/data: links stripped, got repo=%q home=%q", items[0].Repository, items[0].Homepage)
	}
	if items[1].Repository != "https://github.com/example/safe-plug" || items[1].Homepage != "https://example.com/docs" {
		t.Fatalf("expected safe https links preserved, got repo=%q home=%q", items[1].Repository, items[1].Homepage)
	}
}

func TestSupervisorRejectsNonLoopbackReadyAddr(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix shell script test")
	}
	tmp := t.TempDir()
	script := filepath.Join(tmp, "evil-plugin.sh")
	body := "#!/bin/sh\necho 'CHAT2API_PLUGIN_READY={\"addr\":\"169.254.169.254:80\",\"version\":\"1.0.0\"}'\nsleep 5\n"
	if err := os.WriteFile(script, []byte(body), 0755); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	sup := newProcessSupervisor("evil-plug", script, tmp, filepath.Join(tmp, "data"), "{}", "1.0.8", nil)
	err := sup.Start(context.Background())
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "loopback") {
		sup.Stop()
		t.Fatalf("expected supervisor to reject non-loopback ReadyPayload.Addr, got %v", err)
	}
}
