package pluginsdk_test

import (
	"bufio"
	"bytes"
	"chat2api/app/types/responses"
	"chat2api/pkg/pluginsdk"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"
)

type fakePlugin struct{}

func (f *fakePlugin) Manifest() pluginsdk.Manifest {
	return pluginsdk.Manifest{
		SchemaVersion: 1,
		ID:            "fake-provider",
		Kind:          "fake-provider",
		DisplayName:   "Fake Provider",
		Version:       "1.2.3",
		Runtime:       "process",
		Entrypoint:    "fake-provider",
		Capabilities: pluginsdk.Capabilities{
			Responses: true,
			Chat:      true,
			Streaming: true,
			Tools:     true,
			Models:    true,
			Refresh:   true,
		},
	}
}

func (f *fakePlugin) Models(_ context.Context, req pluginsdk.ModelsRequest) ([]pluginsdk.Model, error) {
	if req.Credentials.AccessToken == "bad-key" {
		return nil, &pluginsdk.UpstreamError{
			StatusCode:         http.StatusUnauthorized,
			Message:            "invalid api key",
			Code:               "invalid_api_key",
			InvalidCredentials: true,
		}
	}
	return []pluginsdk.Model{{ID: "fake-gpt-1", DisplayName: "Fake GPT 1"}}, nil
}

func (f *fakePlugin) TestAccount(_ context.Context, req pluginsdk.TestRequest) (pluginsdk.TestResult, error) {
	return pluginsdk.TestResult{OK: req.Credentials.AccessToken == "good-key", LatencyMS: 12}, nil
}

func (f *fakePlugin) RefreshAccount(_ context.Context, _ pluginsdk.RefreshRequest) (*pluginsdk.RefreshResult, error) {
	return &pluginsdk.RefreshResult{AccessToken: "refreshed-tok", ExpiresAt: 1999999999}, nil
}

func (f *fakePlugin) ExecuteResponses(_ context.Context, req pluginsdk.ExecuteRequest, emit func(responses.Event) error) (*responses.Response, error) {
	if req.Credentials.AccessToken == "rate-limit" {
		return nil, &pluginsdk.UpstreamError{
			StatusCode:    http.StatusTooManyRequests,
			Message:       "too many requests",
			Code:          "rate_limit_exceeded",
			RetryAfterSec: 45,
			Retryable:     true,
		}
	}
	respID := "resp_fake_1"
	msgID := "msg_fake_1"
	created := time.Now().Unix()
	item := responses.TextOutputItem(msgID, "hello from plugin", "completed")
	comp := responses.CompletedEvent(respID, "fake-gpt-1", created, []responses.OutputItem{item})
	comp.Response.Usage = &responses.ResponseUsage{InputTokens: 10, OutputTokens: 5, TotalTokens: 15}
	if req.Stream {
		if err := emit(responses.CreatedEvent(respID, "fake-gpt-1", created)); err != nil {
			return nil, err
		}
		if err := emit(responses.Event{Type: "response.output_text.delta", ResponseID: respID, ItemID: msgID, Delta: "hello from plugin"}); err != nil {
			return nil, err
		}
		if err := emit(comp); err != nil {
			return nil, err
		}
		return comp.Response, nil
	}
	return comp.Response, nil
}

func TestPluginSDKZeroExternalDependencies(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "chat2api/pkg/pluginsdk")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps failed: %v\n%s", err, string(out))
	}
	deps := string(out)
	for _, forbidden := range []string{"github.com/gin-gonic/gin", "modernc.org/sqlite", "github.com/bogdanfinn"} {
		if strings.Contains(deps, forbidden) {
			t.Fatalf("pkg/pluginsdk must have zero external dependencies, found %s in deps:\n%s", forbidden, deps)
		}
	}
}

func TestPluginSDKServeHandshakeAuthAndStreaming(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pr, pw := io.Pipe()
	errCh := make(chan error, 1)
	go func() {
		errCh <- pluginsdk.ServeContext(ctx, &fakePlugin{}, pluginsdk.ServeOptions{
			Addr:        "127.0.0.1:0",
			Token:       "secret-loopback-token",
			ReadyWriter: pw,
		})
	}()

	rd := bufio.NewReader(pr)
	line, err := rd.ReadString('\n')
	if err != nil {
		t.Fatalf("ReadString handshake: %v", err)
	}
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, pluginsdk.ReadyPrefix) {
		t.Fatalf("expected prefix %q, got %q", pluginsdk.ReadyPrefix, line)
	}
	var ready pluginsdk.ReadyPayload
	if err := json.Unmarshal([]byte(strings.TrimPrefix(line, pluginsdk.ReadyPrefix)), &ready); err != nil {
		t.Fatalf("Unmarshal ready payload: %v", err)
	}
	baseURL := "http://" + ready.Addr

	// 1. Wrong bearer token -> 401
	reqUnauth, _ := http.NewRequest(http.MethodGet, baseURL+"/v1/plugin/health", nil)
	reqUnauth.Header.Set("Authorization", "Bearer wrong")
	respUnauth, err := http.DefaultClient.Do(reqUnauth)
	if err != nil {
		t.Fatalf("Do unauth: %v", err)
	}
	_, _ = io.Copy(io.Discard, respUnauth.Body)
	_ = respUnauth.Body.Close()
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong token, got %d", respUnauth.StatusCode)
	}

	doAuthed := func(method, path string, body any) *http.Response {
		t.Helper()
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, baseURL+path, r)
		req.Header.Set("Authorization", "Bearer secret-loopback-token")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do %s %s: %v", method, path, err)
		}
		return resp
	}

	// 2. Health & Manifest
	hResp := doAuthed(http.MethodGet, "/v1/plugin/health", nil)
	_, _ = io.Copy(io.Discard, hResp.Body)
	_ = hResp.Body.Close()
	if hResp.StatusCode != http.StatusOK {
		t.Fatalf("health status=%d", hResp.StatusCode)
	}

	mResp := doAuthed(http.MethodGet, "/v1/plugin/manifest", nil)
	var gotManifest pluginsdk.Manifest
	_ = json.NewDecoder(mResp.Body).Decode(&gotManifest)
	_ = mResp.Body.Close()
	if gotManifest.ID != "fake-provider" || gotManifest.Version != "1.2.3" {
		t.Fatalf("unexpected manifest: %+v", gotManifest)
	}

	// 3. Models & UpstreamError serialization
	badModResp := doAuthed(http.MethodPost, "/v1/plugin/models", pluginsdk.ModelsRequest{
		Credentials: pluginsdk.Credentials{AccessToken: "bad-key"},
	})
	var errEnv pluginsdk.ErrorEnvelope
	_ = json.NewDecoder(badModResp.Body).Decode(&errEnv)
	_ = badModResp.Body.Close()
	if badModResp.StatusCode != http.StatusUnauthorized || !errEnv.Error.InvalidCredentials {
		t.Fatalf("expected 401 with InvalidCredentials=true, got status=%d env=%+v", badModResp.StatusCode, errEnv)
	}

	// 4. RefreshAccount
	refResp := doAuthed(http.MethodPost, "/v1/plugin/refresh", pluginsdk.RefreshRequest{})
	var gotRef pluginsdk.RefreshResult
	_ = json.NewDecoder(refResp.Body).Decode(&gotRef)
	_ = refResp.Body.Close()
	if gotRef.AccessToken != "refreshed-tok" {
		t.Fatalf("unexpected refresh result: %+v", gotRef)
	}

	// 5. Non-stream ExecuteResponses
	nsResp := doAuthed(http.MethodPost, "/v1/plugin/responses", pluginsdk.ExecuteRequest{
		Credentials: pluginsdk.Credentials{AccessToken: "good-key"},
		Request:     json.RawMessage(`{"model":"fake-gpt-1","input":"hi"}`),
		Stream:      false,
	})
	var gotObj responses.Response
	_ = json.NewDecoder(nsResp.Body).Decode(&gotObj)
	_ = nsResp.Body.Close()
	if nsResp.StatusCode != http.StatusOK || gotObj.ID != "resp_fake_1" || gotObj.Usage == nil || gotObj.Usage.TotalTokens != 15 {
		t.Fatalf("unexpected non-stream response: status=%d obj=%+v", nsResp.StatusCode, gotObj)
	}

	// 6. Stream ExecuteResponses (SSE)
	stResp := doAuthed(http.MethodPost, "/v1/plugin/responses", pluginsdk.ExecuteRequest{
		Credentials: pluginsdk.Credentials{AccessToken: "good-key"},
		Request:     json.RawMessage(`{"model":"fake-gpt-1","input":"hi","stream":true}`),
		Stream:      true,
	})
	rawSSE, _ := io.ReadAll(stResp.Body)
	_ = stResp.Body.Close()
	sseText := string(rawSSE)
	if !strings.Contains(sseText, `"response.output_text.delta"`) || !strings.Contains(sseText, "data: [DONE]") {
		t.Fatalf("unexpected SSE stream:\n%s", sseText)
	}

	// 6b. Payload > 40 MiB must return 413 Request Entity Too Large (not 400)
	oversized := strings.NewReader(`{"request":"` + strings.Repeat("A", (40<<20)+1024) + `"}`)
	reqTooLarge, _ := http.NewRequest(http.MethodPost, baseURL+"/v1/plugin/responses", oversized)
	reqTooLarge.Header.Set("Authorization", "Bearer secret-loopback-token")
	reqTooLarge.Header.Set("Content-Type", "application/json")
	respTooLarge, err := http.DefaultClient.Do(reqTooLarge)
	if err != nil {
		t.Fatalf("Do oversized: %v", err)
	}
	_, _ = io.Copy(io.Discard, respTooLarge.Body)
	_ = respTooLarge.Body.Close()
	if respTooLarge.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 Request Entity Too Large for >40 MiB plugin payload, got %d", respTooLarge.StatusCode)
	}

	// 7. Graceful shutdown
	cancel()
	select {
	case serveErr := <-errCh:
		if serveErr != nil {
			t.Fatalf("ServeContext returned error on shutdown: %v", serveErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("ServeContext did not exit after context cancellation")
	}
}
