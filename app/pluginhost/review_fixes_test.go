package pluginhost

import (
	"chat2api/app/store"
	"chat2api/app/types/responses"
	"chat2api/pkg/pluginsdk"
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func TestPluginHostErroredPluginPreservesEnabledAndRemoteConflict(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	st, err := store.InitAt(filepath.Join(t.TempDir(), "ph_rev.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	mgr, cleanup, err := Init(context.Background(), st, "release-v1.0.8")
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() { cleanup(context.Background()) })

	m1 := pluginsdk.Manifest{
		SchemaVersion: 1,
		ID:            "remote-one",
		Kind:          "shared-kind",
		DisplayName:   "Remote One",
		Version:       "1.0.0",
		Runtime:       "remote",
		Capabilities:  pluginsdk.Capabilities{Responses: true},
	}
	srv1 := httptest.NewServer(pluginsdk.NewHTTPHandler(&noopSDKPlugin{m: m1}, m1, ""))
	_, err = mgr.InstallRemote(context.Background(), srv1.URL, "", true)
	if err != nil {
		srv1.Close()
		t.Fatalf("InstallRemote r1: %v", err)
	}

	// Attempt to install a second remote plugin with colliding kind -> must return *ConflictError
	m2 := m1
	m2.ID = "remote-two"
	srv2 := httptest.NewServer(pluginsdk.NewHTTPHandler(&noopSDKPlugin{m: m2}, m2, ""))
	defer srv2.Close()
	_, err = mgr.InstallRemote(context.Background(), srv2.URL, "", true)
	var conflictErr *ConflictError
	if !errors.As(err, &conflictErr) {
		srv1.Close()
		t.Fatalf("expected *ConflictError on colliding remote kind, got %T: %v", err, err)
	}

	// Shut down srv1 and Reload -> status becomes "error", but Enabled MUST remain true so UI switch can disable it!
	srv1.Close()
	_, _ = mgr.Reload(context.Background(), "remote-one")
	view, err := mgr.GetView("remote-one")
	if err != nil {
		t.Fatalf("GetView: %v", err)
	}
	if view.Status != "error" || !view.Enabled {
		t.Fatalf("expected Status=error and Enabled=true on errored enabled plugin, got Status=%q Enabled=%v", view.Status, view.Enabled)
	}
}

func TestSupervisorStopAwaitsSigtermIgnoringChildWithoutDoubleWait(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix signal test")
	}
	origGrace := supervisorKillGrace
	supervisorKillGrace = 150 * time.Millisecond
	defer func() { supervisorKillGrace = origGrace }()

	tmp := t.TempDir()
	srcPath := filepath.Join(tmp, "stubborn.go")
	binPath := filepath.Join(tmp, "stubborn")
	src := `package main
import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
)
func main() {
	signal.Ignore(syscall.SIGTERM, syscall.SIGINT)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil { os.Exit(1) }
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/plugin/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("{\"status\":\"ok\"}"))
	})
	go http.Serve(ln, mux)
	b, _ := json.Marshal(map[string]string{"addr": ln.Addr().String(), "version": "1.0.0"})
	fmt.Printf("CHAT2API_PLUGIN_READY=%s\n", string(b))
	select {}
}
`
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatalf("write stubborn.go: %v", err)
	}
	if out, err := exec.Command("go", "build", "-o", binPath, srcPath).CombinedOutput(); err != nil {
		t.Fatalf("build stubborn binary: %v\n%s", err, string(out))
	}

	sup := newProcessSupervisor("stubborn", binPath, tmp, filepath.Join(tmp, "data"), "{}", "1.0.8", nil)
	if err := sup.Start(context.Background()); err != nil {
		t.Fatalf("sup.Start: %v", err)
	}
	pid, _, running, _ := sup.RuntimeStats()
	if !running || pid <= 0 {
		t.Fatalf("expected running pid > 0, got pid=%d running=%v", pid, running)
	}

	// Stop() must send SIGTERM, wait supervisorKillGrace, send SIGKILL, and await cmd.Wait() completion BEFORE returning.
	sup.Stop()

	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("expected child process %d to be fully reaped (ESRCH) immediately after Stop(), got %v", pid, err)
	}

	// Also test spawnOnce initial health failure on a SIGTERM-ignoring child that writes its PID to a file:
	// Start() must not return until the SIGKILL'd child has been reaped (no concurrent Wait race or orphan PID).
	pidFile := filepath.Join(tmp, "unhealthy.pid")
	unhealthySrc := filepath.Join(tmp, "unhealthy.go")
	unhealthyBin := filepath.Join(tmp, "unhealthy")
	uCode := `package main
import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
)
func main() {
	signal.Ignore(syscall.SIGTERM, syscall.SIGINT)
	_ = os.WriteFile(` + "`" + pidFile + "`" + `, []byte(strconv.Itoa(os.Getpid())), 0644)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil { os.Exit(1) }
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/plugin/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
	})
	go http.Serve(ln, mux)
	b, _ := json.Marshal(map[string]string{"addr": ln.Addr().String(), "version": "1.0.0"})
	fmt.Printf("CHAT2API_PLUGIN_READY=%s\n", string(b))
	select {}
}
`
	if err := os.WriteFile(unhealthySrc, []byte(uCode), 0644); err != nil {
		t.Fatalf("write unhealthy.go: %v", err)
	}
	if out, err := exec.Command("go", "build", "-o", unhealthyBin, unhealthySrc).CombinedOutput(); err != nil {
		t.Fatalf("build unhealthy binary: %v\n%s", err, string(out))
	}
	supBad := newProcessSupervisor("unhealthy", unhealthyBin, tmp, filepath.Join(tmp, "data2"), "{}", "1.0.8", nil)
	if err := supBad.Start(context.Background()); err == nil {
		supBad.Stop()
		t.Fatalf("expected unhealthy plugin Start() to fail")
	}
	rawPid, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read unhealthy pidFile: %v", err)
	}
	var badPid int
	_, _ = fmt.Sscanf(string(rawPid), "%d", &badPid)
	if badPid <= 0 {
		t.Fatalf("invalid badPid=%d", badPid)
	}
	if err := syscall.Kill(badPid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("expected failed-start child %d to be fully reaped (ESRCH) before Start() returns, got %v", badPid, err)
	}
}

type noopSDKPlugin struct {
	m pluginsdk.Manifest
}

func (n *noopSDKPlugin) Manifest() pluginsdk.Manifest { return n.m }
func (n *noopSDKPlugin) Models(context.Context, pluginsdk.ModelsRequest) ([]pluginsdk.Model, error) {
	return nil, nil
}
func (n *noopSDKPlugin) TestAccount(context.Context, pluginsdk.TestRequest) (pluginsdk.TestResult, error) {
	return pluginsdk.TestResult{OK: true}, nil
}
func (n *noopSDKPlugin) ExecuteResponses(context.Context, pluginsdk.ExecuteRequest, func(responses.Event) error) (*responses.Response, error) {
	return nil, nil
}
