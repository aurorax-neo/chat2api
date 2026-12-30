package pluginsdk

import (
	"chat2api/app/types/responses"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type ServeOptions struct {
	Addr        string
	Token       string
	ReadyWriter io.Writer
}

// ParseEnvConfig 解析宿主通过 CHAT2API_PLUGIN_CONFIG 注入的初始插件全局配置。
func ParseEnvConfig() map[string]any {
	raw := strings.TrimSpace(os.Getenv(EnvPluginConfig))
	if raw == "" {
		return map[string]any{}
	}
	out := map[string]any{}
	_ = json.Unmarshal([]byte(raw), &out)
	if out == nil {
		out = map[string]any{}
	}
	return out
}

// Serve 从命令行参数（--addr / --token）与环境变量启动插件 HTTP+SSE 服务，监听 SIGINT/SIGTERM 优雅退出。
func Serve(p Plugin) error {
	fs := flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	addrFlag := fs.String("addr", "127.0.0.1:0", "listen address (default 127.0.0.1:0)")
	tokenFlag := fs.String("token", "", "optional shared bearer token override")
	_ = fs.Parse(os.Args[1:])

	tok := strings.TrimSpace(*tokenFlag)
	if tok == "" {
		tok = strings.TrimSpace(os.Getenv(EnvPluginToken))
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return ServeContext(ctx, p, ServeOptions{
		Addr:        *addrFlag,
		Token:       tok,
		ReadyWriter: os.Stdout,
	})
}

// ServeContext 在指定上下文中运行插件 HTTP+SSE 服务端。
func ServeContext(ctx context.Context, p Plugin, opts ServeOptions) error {
	if p == nil {
		return fmt.Errorf("plugin implementation is nil")
	}
	addr := strings.TrimSpace(opts.Addr)
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("plugin listen %s failed: %w", addr, err)
	}
	defer ln.Close()

	manifest := p.Manifest()
	if manifest.SchemaVersion <= 0 {
		manifest.SchemaVersion = 1
	}
	token := strings.TrimSpace(opts.Token)
	handler := NewHTTPHandler(p, manifest, token)

	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	readyWriter := opts.ReadyWriter
	if readyWriter == nil {
		readyWriter = os.Stdout
	}
	readyBytes, _ := json.Marshal(ReadyPayload{
		Addr:    ln.Addr().String(),
		Version: manifest.Version,
	})
	_, _ = fmt.Fprintf(readyWriter, "%s%s\n", ReadyPrefix, string(readyBytes))

	errCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			_ = srv.Close()
		}
		return <-errCh
	case serveErr := <-errCh:
		return serveErr
	}
}

// NewHTTPHandler 构造插件标准 HTTP+SSE 路由处理器（同时便于测试中直接使用 httptest.Server）。
func NewHTTPHandler(p Plugin, manifest Manifest, expectedToken string) http.Handler {
	mux := http.NewServeMux()

	checkAuth := func(w http.ResponseWriter, r *http.Request) bool {
		if expectedToken == "" {
			return true
		}
		got := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if len(got) != len(expectedToken) || subtle.ConstantTimeCompare([]byte(got), []byte(expectedToken)) != 1 {
			writePluginError(w, &UpstreamError{
				StatusCode: http.StatusUnauthorized,
				Message:    "unauthorized plugin request",
				Code:       "plugin_unauthorized",
			})
			return false
		}
		return true
	}

	mux.HandleFunc("/v1/plugin/health", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		writeJSON(w, http.StatusOK, HealthResponse{Status: "ok", Version: manifest.Version})
	})

	mux.HandleFunc("/v1/plugin/manifest", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		writeJSON(w, http.StatusOK, manifest)
	})

	mux.HandleFunc("/v1/plugin/models", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writePluginError(w, &UpstreamError{StatusCode: http.StatusMethodNotAllowed, Message: "method not allowed"})
			return
		}
		var req ModelsRequest
		if err := decodeJSONBody(r.Body, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
		req.Config = mergeEnvConfig(req.Config)
		models, err := p.Models(r.Context(), req)
		if err != nil {
			writeErr(w, err)
			return
		}
		if models == nil {
			models = []Model{}
		}
		writeJSON(w, http.StatusOK, ModelsResponse{Models: models})
	})

	mux.HandleFunc("/v1/plugin/test", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writePluginError(w, &UpstreamError{StatusCode: http.StatusMethodNotAllowed, Message: "method not allowed"})
			return
		}
		var req TestRequest
		if err := decodeJSONBody(r.Body, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
		req.Config = mergeEnvConfig(req.Config)
		res, err := p.TestAccount(r.Context(), req)
		if err != nil {
			if res.Error == "" {
				res.Error = err.Error()
			}
			res.OK = false
			writeJSON(w, http.StatusOK, res)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/v1/plugin/refresh", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writePluginError(w, &UpstreamError{StatusCode: http.StatusMethodNotAllowed, Message: "method not allowed"})
			return
		}
		rp, ok := p.(RefreshablePlugin)
		if !ok {
			writePluginError(w, &UpstreamError{StatusCode: http.StatusNotImplemented, Message: "account refresh is not supported by this plugin"})
			return
		}
		var req RefreshRequest
		if err := decodeJSONBody(r.Body, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
		req.Config = mergeEnvConfig(req.Config)
		res, err := rp.RefreshAccount(r.Context(), req)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/v1/plugin/responses", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writePluginError(w, &UpstreamError{StatusCode: http.StatusMethodNotAllowed, Message: "method not allowed"})
			return
		}
		var req ExecuteRequest
		if err := decodeJSONBody(r.Body, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
		req.Config = mergeEnvConfig(req.Config)

		if !req.Stream {
			respObj, err := p.ExecuteResponses(r.Context(), req, nil)
			if err != nil {
				writeErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, respObj)
			return
		}

		flusher, _ := w.(http.Flusher)
		var mu sync.Mutex
		wroteHeaders := false
		sawCompleted := false

		emit := func(ev responses.Event) error {
			mu.Lock()
			defer mu.Unlock()
			if !wroteHeaders {
				w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
				w.Header().Set("Cache-Control", "no-cache")
				w.Header().Set("Connection", "keep-alive")
				w.WriteHeader(http.StatusOK)
				wroteHeaders = true
			}
			if ev.Type == "response.completed" || ev.Type == "response.incomplete" {
				sawCompleted = true
			}
			payload, err := json.Marshal(ev)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", string(payload)); err != nil {
				return err
			}
			if flusher != nil {
				flusher.Flush()
			}
			return nil
		}

		finalResp, err := p.ExecuteResponses(r.Context(), req, emit)
		mu.Lock()
		alreadyStreaming := wroteHeaders
		completedEmitted := sawCompleted
		mu.Unlock()

		if err != nil {
			if !alreadyStreaming {
				writeErr(w, err)
				return
			}
			errEv := responses.FailedEvent("", "", time.Now().Unix(), "upstream_error", err.Error())
			_ = emit(errEv)
			mu.Lock()
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			mu.Unlock()
			return
		}

		if !completedEmitted && finalResp != nil {
			_ = emit(responses.Event{
				Type:     "response.completed",
				Response: finalResp,
			})
		} else if !alreadyStreaming {
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			w.WriteHeader(http.StatusOK)
		}
		mu.Lock()
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		mu.Unlock()
	})

	return mux
}

func mergeEnvConfig(in map[string]any) map[string]any {
	base := ParseEnvConfig()
	for k, v := range in {
		base[k] = v
	}
	return base
}

const maxPluginRequestBytes = 40 << 20

type payloadTooLargeError struct {
	limit int64
}

func (e *payloadTooLargeError) Error() string {
	return fmt.Sprintf("plugin request payload exceeds %d MiB limit", e.limit>>20)
}

func decodeJSONBody(r io.Reader, dst any) error {
	defer func() {
		if c, ok := r.(io.Closer); ok {
			_ = c.Close()
		}
	}()
	data, err := io.ReadAll(io.LimitReader(r, maxPluginRequestBytes+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > maxPluginRequestBytes {
		return &payloadTooLargeError{limit: maxPluginRequestBytes}
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	return json.Unmarshal(data, dst)
}

func writeDecodeError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	code := "invalid_request"
	var tooLarge *payloadTooLargeError
	if errors.As(err, &tooLarge) {
		status = http.StatusRequestEntityTooLarge
		code = "payload_too_large"
	}
	writePluginError(w, &UpstreamError{
		StatusCode: status,
		Message:    err.Error(),
		Code:       code,
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	b, _ := json.Marshal(payload)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func writeErr(w http.ResponseWriter, err error) {
	var upErr *UpstreamError
	if errors.As(err, &upErr) && upErr != nil {
		cp := *upErr
		if cp.StatusCode == http.StatusUnauthorized && !cp.InvalidCredentials {
			cp.InvalidCredentials = true
		}
		if (cp.StatusCode == http.StatusTooManyRequests || cp.StatusCode >= 502) && !cp.Retryable {
			cp.Retryable = true
		}
		writePluginError(w, &cp)
		return
	}
	writePluginError(w, &UpstreamError{
		StatusCode: http.StatusBadGateway,
		Message:    err.Error(),
		Code:       "plugin_execution_error",
	})
}

func writePluginError(w http.ResponseWriter, upErr *UpstreamError) {
	status := upErr.HTTPStatus()
	cp := *upErr
	cp.StatusCode = status
	writeJSON(w, status, ErrorEnvelope{Error: cp})
}
