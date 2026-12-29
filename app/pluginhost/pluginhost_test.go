package pluginhost_test

import (
	"archive/zip"
	"bytes"
	"chat2api/app/platform"
	_ "chat2api/app/platform/chatgpt"
	"chat2api/app/pluginhost"
	"chat2api/app/store"
	"chat2api/app/types/responses"
	"chat2api/pkg/pluginsdk"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func makeZipArchive(t *testing.T, files map[string][]byte, modes map[string]os.FileMode) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		hdr := &zip.FileHeader{
			Name:   name,
			Method: zip.Deflate,
		}
		if mode, ok := modes[name]; ok {
			hdr.SetMode(mode)
		} else {
			hdr.SetMode(0644)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("CreateHeader %s: %v", name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("Write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zw.Close: %v", err)
	}
	return buf.Bytes()
}

func buildTestEchoPluginZip(t *testing.T, version string) []byte {
	t.Helper()
	srcDir := t.TempDir()
	pluginSrc := `package main

import (
	"chat2api/app/types/responses"
	"chat2api/pkg/pluginsdk"
	"context"
	"fmt"
	"os"
	"time"
)

type echoPlugin struct{}

func (e *echoPlugin) Manifest() pluginsdk.Manifest {
	return pluginsdk.Manifest{
		SchemaVersion:  1,
		ID:             "echo-plugin",
		Kind:           "echo-plugin",
		DisplayName:    "Echo Plugin",
		Version:        "` + version + `",
		Runtime:        "process",
		Entrypoint:     "echo-plugin",
		MinHostVersion: "1.0.0",
		Capabilities: pluginsdk.Capabilities{
			Responses: true,
			Chat:      true,
			Streaming: true,
			Tools:     true,
			Refresh:   true,
			Models:    true,
		},
		ConfigSchema: []pluginsdk.SchemaField{
			{Key: "greeting", Label: "Greeting", Type: "text", Default: "hi"},
			{Key: "master_secret", Label: "Master Secret", Type: "password", Secret: true},
		},
		CredentialSchema: []pluginsdk.SchemaField{
			{Key: "access_token", Label: "API Key", Type: "password", Required: true, Secret: true, Target: "access_token"},
		},
	}
}

func (e *echoPlugin) Models(_ context.Context, req pluginsdk.ModelsRequest) ([]pluginsdk.Model, error) {
	leaked := os.Getenv("CHAT2API_HOST_SECRET_DO_NOT_LEAK")
	greet, _ := req.Config["greeting"].(string)
	sec, _ := req.Config["master_secret"].(string)
	return []pluginsdk.Model{
		{ID: fmt.Sprintf("echo-1|leak=%s|greet=%s|sec=%s", leaked, greet, sec), DisplayName: "Echo 1"},
	}, nil
}

func (e *echoPlugin) TestAccount(_ context.Context, req pluginsdk.TestRequest) (pluginsdk.TestResult, error) {
	if req.Credentials.AccessToken == "bad" {
		return pluginsdk.TestResult{OK: false, LatencyMS: 3, Error: "invalid token"}, nil
	}
	return pluginsdk.TestResult{OK: true, LatencyMS: 5}, nil
}

func (e *echoPlugin) RefreshAccount(_ context.Context, _ pluginsdk.RefreshRequest) (*pluginsdk.RefreshResult, error) {
	return &pluginsdk.RefreshResult{AccessToken: "new-echo-tok", ExpiresAt: 1999999999}, nil
}

func (e *echoPlugin) ExecuteResponses(_ context.Context, req pluginsdk.ExecuteRequest, emit func(responses.Event) error) (*responses.Response, error) {
	fmt.Fprintln(os.Stderr, "echo-plugin handling ExecuteResponses")
	respID := "resp_echo_1"
	msgID := "msg_echo_1"
	now := time.Now().Unix()
	txt := "echo:" + req.Credentials.AccessToken
	item := responses.TextOutputItem(msgID, txt, "completed")
	comp := responses.CompletedEvent(respID, "echo-1", now, []responses.OutputItem{item})
	comp.Response.Usage = &responses.ResponseUsage{InputTokens: 4, OutputTokens: 6, TotalTokens: 10}
	if req.Stream && emit != nil {
		_ = emit(responses.CreatedEvent(respID, "echo-1", now))
		_ = emit(responses.Event{Type: "response.output_text.delta", ResponseID: respID, ItemID: msgID, Delta: txt})
		_ = emit(comp)
	}
	return comp.Response, nil
}

func main() {
	if err := pluginsdk.Serve(&echoPlugin{}); err != nil {
		os.Exit(1)
	}
}
`
	mainFile := filepath.Join(srcDir, "main.go")
	if err := os.WriteFile(mainFile, []byte(pluginSrc), 0600); err != nil {
		t.Fatalf("WriteFile main.go: %v", err)
	}
	binName := "echo-plugin"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(srcDir, binName)
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("Abs repoRoot: %v", err)
	}
	cmd := exec.Command("go", "build", "-o", binPath, mainFile)
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build echo-plugin failed: %v\n%s", err, string(out))
	}
	binBytes, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatalf("ReadFile bin: %v", err)
	}
	manifest := pluginsdk.Manifest{
		SchemaVersion:  1,
		ID:             "echo-plugin",
		Kind:           "echo-plugin",
		DisplayName:    "Echo Plugin",
		Version:        version,
		Runtime:        "process",
		Entrypoint:     binName,
		MinHostVersion: "1.0.0",
		Capabilities: pluginsdk.Capabilities{
			Responses: true,
			Chat:      true,
			Streaming: true,
			Tools:     true,
			Refresh:   true,
			Models:    true,
		},
		ConfigSchema: []pluginsdk.SchemaField{
			{Key: "greeting", Label: "Greeting", Type: "text", Default: "hi"},
			{Key: "master_secret", Label: "Master Secret", Type: "password", Secret: true},
		},
		CredentialSchema: []pluginsdk.SchemaField{
			{Key: "access_token", Label: "API Key", Type: "password", Required: true, Secret: true, Target: "access_token"},
		},
	}
	manifestBytes, _ := json.Marshal(manifest)
	return makeZipArchive(t, map[string][]byte{
		"plugin.json": manifestBytes,
		binName:       binBytes,
	}, map[string]os.FileMode{
		binName: 0755,
	})
}

func TestPluginHostInstallerSecurityGuards(t *testing.T) {
	st, err := store.InitAt(filepath.Join(t.TempDir(), "sec.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	mgr, cleanup, err := pluginhost.Init(ctx, st, "release-v1.0.8")
	if err != nil {
		t.Fatalf("pluginhost.Init: %v", err)
	}
	defer cleanup(ctx)

	// 1. Zip Slip rejected
	zipSlip := makeZipArchive(t, map[string][]byte{
		"../escaped.txt": []byte("pwned"),
		"plugin.json":    []byte(`{"schema_version":1,"id":"p1","kind":"p1","runtime":"process","entrypoint":"p1"}`),
	}, nil)
	if _, err := mgr.InstallFromZip(ctx, zipSlip, "upload", "", false); err == nil {
		t.Fatalf("expected Zip Slip archive to be rejected")
	}

	// 2. Symlink rejected
	symlinkZip := makeZipArchive(t, map[string][]byte{
		"link":        []byte("/etc/passwd"),
		"plugin.json": []byte(`{"schema_version":1,"id":"p2","kind":"p2","runtime":"process","entrypoint":"link"}`),
	}, map[string]os.FileMode{
		"link": os.ModeSymlink | 0777,
	})
	if _, err := mgr.InstallFromZip(ctx, symlinkZip, "upload", "", false); err == nil {
		t.Fatalf("expected symlink entry to be rejected")
	}

	// 3. Reserved chatgpt ID/kind rejected
	reservedZip := makeZipArchive(t, map[string][]byte{
		"plugin.json": []byte(`{"schema_version":1,"id":"chatgpt","kind":"chatgpt","runtime":"process","entrypoint":"bin"}`),
		"bin":         []byte("fake"),
	}, nil)
	if _, err := mgr.InstallFromZip(ctx, reservedZip, "upload", "", false); err == nil {
		t.Fatalf("expected reserved chatgpt id/kind to be rejected")
	}

	// 4. min_host_version higher than release-v1.0.8 rejected
	futureVerZip := makeZipArchive(t, map[string][]byte{
		"plugin.json": []byte(`{"schema_version":1,"id":"p3","kind":"p3","version":"1.0.0","min_host_version":"9.0.0","runtime":"process","entrypoint":"bin"}`),
		"bin":         []byte("fake"),
	}, nil)
	if _, err := mgr.InstallFromZip(ctx, futureVerZip, "upload", "", false); err == nil {
		t.Fatalf("expected incompatible min_host_version 9.0.0 to be rejected on host release-v1.0.8")
	}

	// 5. SHA-256 mismatch rejected
	validLooking := makeZipArchive(t, map[string][]byte{
		"plugin.json": []byte(`{"schema_version":1,"id":"p4","kind":"p4","version":"1.0.0","runtime":"process","entrypoint":"bin"}`),
		"bin":         []byte("fake"),
	}, nil)
	if _, err := mgr.InstallFromZip(ctx, validLooking, "upload", "0000000000000000000000000000000000000000000000000000000000000000", false); err == nil {
		t.Fatalf("expected SHA-256 mismatch to be rejected")
	}
}

func TestPluginHostSubprocessLifecycleStoreAndRemote(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	t.Setenv("CHAT2API_HOST_SECRET_DO_NOT_LEAK", "TOP_SECRET_JWT_KEY_999")

	st, err := store.InitAt(filepath.Join(t.TempDir(), "lifecycle.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	mgr, cleanup, err := pluginhost.Init(ctx, st, "release-v1.0.8")
	if err != nil {
		t.Fatalf("pluginhost.Init: %v", err)
	}
	defer cleanup(ctx)

	zipV1 := buildTestEchoPluginZip(t, "1.0.0")
	view, err := mgr.InstallFromZip(ctx, zipV1, "upload", "", true)
	if err != nil {
		t.Fatalf("InstallFromZip: %v", err)
	}
	defer platform.UnregisterPlugin("echo-plugin")

	if !view.Enabled || view.Status != "active" || view.PID <= 0 {
		t.Fatalf("expected active running plugin with PID>0, got %+v", view)
	}
	if !platform.IsEnabled("echo-plugin") {
		t.Fatalf("expected platform.IsEnabled(echo-plugin)=true")
	}

	// Update config with secret field, then update non-secret leaving secret empty -> secret must be preserved!
	viewCfg1, err := mgr.UpdateConfig(ctx, "echo-plugin", map[string]any{
		"greeting":      "hello",
		"master_secret": "s3cr3t",
	})
	if err != nil {
		t.Fatalf("UpdateConfig 1: %v", err)
	}
	if len(viewCfg1.SecretFieldsConfigured) != 1 || viewCfg1.SecretFieldsConfigured[0] != "master_secret" {
		t.Fatalf("expected master_secret listed in SecretFieldsConfigured, got %+v", viewCfg1.SecretFieldsConfigured)
	}
	if v, exists := viewCfg1.Config["master_secret"]; exists && v != "" {
		t.Fatalf("UpdateConfig leaked plaintext master_secret in PluginView: %+v", viewCfg1.Config)
	}

	if _, err := mgr.UpdateConfig(ctx, "echo-plugin", map[string]any{
		"greeting":      "updated-hi",
		"master_secret": "", // leave blank -> preserve "s3cr3t"
	}); err != nil {
		t.Fatalf("UpdateConfig 2: %v", err)
	}

	adapter := platform.GetAdapter("echo-plugin")
	if adapter == nil {
		t.Fatalf("GetAdapter(echo-plugin) returned nil")
	}

	// 1. Models must confirm zero host env leak AND preserved master_secret
	models, err := adapter.Models(ctx, &platform.Credentials{AccessToken: "k1"})
	if err != nil || len(models) != 1 {
		t.Fatalf("adapter.Models failed: err=%v models=%+v", err, models)
	}
	if models[0].ID != "echo-1|leak=|greet=updated-hi|sec=s3cr3t" {
		t.Fatalf("unexpected model ID (env leak or config secret lost): %q", models[0].ID)
	}

	// 2. AccountTester & AccountRefresher
	tester, ok := adapter.(platform.AccountTester)
	if !ok {
		t.Fatalf("HTTPAdapter must implement platform.AccountTester")
	}
	tr, err := tester.TestAccount(ctx, &platform.Credentials{AccessToken: "k1"})
	if err != nil || !tr.OK {
		t.Fatalf("TestAccount failed: err=%v res=%+v", err, tr)
	}
	refresher, ok := adapter.(platform.AccountRefresher)
	if !ok {
		t.Fatalf("HTTPAdapter must implement platform.AccountRefresher")
	}
	rr, err := refresher.RefreshAccount(ctx, &platform.Credentials{AccessToken: "k1"})
	if err != nil || rr.AccessToken != "new-echo-tok" {
		t.Fatalf("RefreshAccount failed: err=%v res=%+v", err, rr)
	}

	// 3. Streaming ExecuteResponses + Logs capture
	var streamed strings.Builder
	finalResp, err := adapter.ExecuteResponses(ctx, []byte(`{"model":"echo-1","input":"hi","stream":true}`), platform.ExecutionOptions{
		Credentials: &platform.Credentials{AccessToken: "tok-stream"},
	}, func(ev responses.Event) error {
		if ev.Type == "response.output_text.delta" {
			streamed.WriteString(ev.Delta)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("ExecuteResponses stream: %v", err)
	}
	if streamed.String() != "echo:tok-stream" || finalResp == nil || finalResp.Usage == nil || finalResp.Usage.TotalTokens != 10 {
		t.Fatalf("unexpected stream output=%q finalResp=%+v", streamed.String(), finalResp)
	}

	logs, err := mgr.Logs("echo-plugin")
	if err != nil || !strings.Contains(strings.Join(logs, "\n"), "echo-plugin handling ExecuteResponses") {
		t.Fatalf("expected stderr log captured in ring buffer, got err=%v logs=%v", err, logs)
	}

	// 4. Store registry.json upgrade to 1.1.0 with SHA-256 verification
	zipV2 := buildTestEchoPluginZip(t, "1.1.0")
	sum := sha256.Sum256(zipV2)
	shaHex := hex.EncodeToString(sum[:])
	osArch := runtime.GOOS + "_" + runtime.GOARCH

	var storeSrv *httptest.Server
	storeSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/registry.json":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"schema_version": 1,
				"plugins": []map[string]any{
					{
						"id":          "echo-plugin",
						"name":        "Echo Plugin",
						"version":     "1.1.0",
						"description": "Upgraded from store",
						"author":      "chat2api",
						"assets": map[string]any{
							osArch: map[string]any{
								"url":    storeSrv.URL + "/echo-plugin_1.1.0.zip",
								"sha256": shaHex,
							},
						},
					},
				},
			})
		case "/echo-plugin_1.1.0.zip":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(zipV2)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer storeSrv.Close()

	_, _ = st.UpdateSystemSettings(map[string]string{"plugin_store_url": storeSrv.URL + "/registry.json"})
	storeItems, _, err := mgr.ListStore(ctx, true)
	if err != nil || len(storeItems) != 1 || !storeItems[0].Installed || !storeItems[0].HasUpdate {
		t.Fatalf("expected store listing to detect installed v1.0.0 has update v1.1.0, got err=%v items=%+v", err, storeItems)
	}
	upgradedView, err := mgr.InstallFromStore(ctx, "echo-plugin")
	if err != nil || upgradedView.Version != "1.1.0" || !upgradedView.Enabled {
		t.Fatalf("InstallFromStore upgrade failed: err=%v view=%+v", err, upgradedView)
	}

	// 5. Uninstall blocked by bound group (409 ConflictError), succeeds after group deletion
	grp, err := st.CreateGroup(store.GroupInput{Name: "echo-grp", Platform: "echo-plugin"})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	var conflictErr *pluginhost.ConflictError
	if err := mgr.Uninstall(ctx, "echo-plugin"); !errors.As(err, &conflictErr) {
		t.Fatalf("expected ConflictError uninstalling plugin with bound group, got %v", err)
	}
	if err := st.DeleteGroup(grp.ID); err != nil {
		t.Fatalf("DeleteGroup: %v", err)
	}
	if err := mgr.Uninstall(ctx, "echo-plugin"); err != nil {
		t.Fatalf("Uninstall after unbinding: %v", err)
	}
	if platform.IsEnabled("echo-plugin") || platform.IsKnown("echo-plugin") {
		t.Fatalf("expected echo-plugin completely removed from platform registry")
	}
}
