package pluginhost

import (
	"bufio"
	"bytes"
	"chat2api/app/common"
	"chat2api/app/platform"
	"chat2api/app/types/responses"
	"chat2api/pkg/pluginsdk"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type endpointResolver func() (baseURL string, token string, config map[string]any, err error)

// HTTPAdapter 将本地受管子进程或远程 HTTP 插件桥接为宿主标准 platform.Adapter + AccountTester + AccountRefresher。
type HTTPAdapter struct {
	kind     platform.Kind
	resolve  endpointResolver
	client   *http.Client
	rtClient *http.Client
}

func newHTTPAdapter(kind platform.Kind, resolve endpointResolver) *HTTPAdapter {
	return &HTTPAdapter{
		kind:    kind,
		resolve: resolve,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		rtClient: &http.Client{
			// 流式请求由上游 context 控制生命周期，不设固定硬截止截断长思考流
			Timeout: 0,
		},
	}
}

func newRemoteHTTPAdapter(kind platform.Kind, resolve endpointResolver) *HTTPAdapter {
	safeShort, err := common.NewSafeHTTPClient(30*time.Second, "")
	if err != nil {
		return newHTTPAdapter(kind, resolve)
	}
	safeStream, err := common.NewSafeHTTPClient(0, "")
	if err != nil {
		return newHTTPAdapter(kind, resolve)
	}
	return &HTTPAdapter{
		kind:     kind,
		resolve:  resolve,
		client:   safeShort,
		rtClient: safeStream,
	}
}

func (a *HTTPAdapter) Kind() platform.Kind { return a.kind }

func (a *HTTPAdapter) Models(ctx context.Context, creds *platform.Credentials) ([]platform.Model, error) {
	var c pluginsdk.Credentials
	if creds != nil {
		c = *creds
	}
	var out pluginsdk.ModelsResponse
	err := a.postJSON(ctx, "/v1/plugin/models", func(cfg map[string]any) any {
		return pluginsdk.ModelsRequest{Credentials: c, Config: cfg}
	}, &out)
	if err != nil {
		return nil, err
	}
	return out.Models, nil
}

func (a *HTTPAdapter) TestAccount(ctx context.Context, creds *platform.Credentials) (platform.TestResult, error) {
	var c pluginsdk.Credentials
	if creds != nil {
		c = *creds
	}
	var out pluginsdk.TestResult
	err := a.postJSON(ctx, "/v1/plugin/test", func(cfg map[string]any) any {
		return pluginsdk.TestRequest{Credentials: c, Config: cfg}
	}, &out)
	if err != nil {
		return platform.TestResult{OK: false, Error: err.Error()}, err
	}
	return out, nil
}

func (a *HTTPAdapter) RefreshAccount(ctx context.Context, creds *platform.Credentials) (*platform.RefreshResult, error) {
	var c pluginsdk.Credentials
	if creds != nil {
		c = *creds
	}
	var out pluginsdk.RefreshResult
	err := a.postJSON(ctx, "/v1/plugin/refresh", func(cfg map[string]any) any {
		return pluginsdk.RefreshRequest{Credentials: c, Config: cfg}
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (a *HTTPAdapter) ExecuteResponses(ctx context.Context, rawResponsesReq []byte, opts platform.ExecutionOptions, emit func(responses.Event) error) (*responses.Response, error) {
	baseURL, token, cfg, err := a.resolve()
	if err != nil {
		return nil, err
	}
	var creds pluginsdk.Credentials
	if opts.Credentials != nil {
		creds = *opts.Credentials
	}
	isStream := emit != nil
	if !isStream {
		var probe struct {
			Stream bool `json:"stream"`
		}
		_ = json.Unmarshal(rawResponsesReq, &probe)
		isStream = false
	}

	payload := pluginsdk.ExecuteRequest{
		Credentials:    creds,
		Config:         cfg,
		Request:        json.RawMessage(rawResponsesReq),
		Stream:         isStream,
		ToolStreamMode: string(opts.ToolStreamMode),
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+"/v1/plugin/responses", bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if isStream {
		req.Header.Set("Accept", "text/event-stream")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := a.rtClient.Do(req)
	if err != nil {
		return nil, &pluginsdk.UpstreamError{
			StatusCode: http.StatusBadGateway,
			Message:    fmt.Sprintf("plugin %s unreachable: %v", a.kind, err),
			Retryable:  true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, decodeUpstreamError(resp)
	}

	if !isStream {
		var respObj responses.Response
		data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &respObj); err != nil {
			return nil, fmt.Errorf("invalid plugin response JSON: %w", err)
		}
		return &respObj, nil
	}

	br := bufio.NewReaderSize(resp.Body, 64*1024)
	var finalResp *responses.Response
	for {
		line, err := readBoundedPluginSSELine(br, maxPluginSSELineBytes)
		if len(line) > 0 {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "data:") {
				dataPart := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
				if dataPart == "[DONE]" {
					break
				}
				if dataPart != "" {
					var ev responses.Event
					if uerr := json.Unmarshal([]byte(dataPart), &ev); uerr == nil {
						if (ev.Type == "response.completed" || ev.Type == "response.incomplete") && ev.Response != nil {
							finalResp = ev.Response
						}
						if ev.Type == "response.failed" && ev.Response != nil && ev.Response.Error != nil {
							if emitErr := emit(ev); emitErr != nil {
								return finalResp, emitErr
							}
							errMsg, errCode := extractResponseError(ev.Response.Error)
							return finalResp, &pluginsdk.UpstreamError{
								StatusCode: http.StatusBadGateway,
								Message:    errMsg,
								Code:       errCode,
							}
						}
						if emitErr := emit(ev); emitErr != nil {
							return finalResp, emitErr
						}
					}
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			return finalResp, err
		}
	}
	if finalResp == nil {
		finalResp = &responses.Response{Status: "completed"}
	}
	return finalResp, nil
}

const maxPluginSSELineBytes = 8 << 20

func readBoundedPluginSSELine(br *bufio.Reader, maxBytes int) (string, error) {
	var buf bytes.Buffer
	for {
		frag, err := br.ReadSlice('\n')
		if buf.Len()+len(frag) > maxBytes {
			return "", fmt.Errorf("plugin SSE line exceeds %d MiB limit", maxBytes>>20)
		}
		buf.Write(frag)
		if err != bufio.ErrBufferFull {
			return buf.String(), err
		}
	}
}

func (a *HTTPAdapter) postJSON(ctx context.Context, path string, makeBody func(cfg map[string]any) any, dst any) error {
	baseURL, token, cfg, err := a.resolve()
	if err != nil {
		return err
	}
	b, err := json.Marshal(makeBody(cfg))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return &pluginsdk.UpstreamError{
			StatusCode: http.StatusBadGateway,
			Message:    err.Error(),
			Retryable:  true,
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return decodeUpstreamError(resp)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if dst != nil && len(data) > 0 {
		return json.Unmarshal(data, dst)
	}
	return nil
}

func extractResponseError(errVal any) (string, string) {
	switch v := errVal.(type) {
	case map[string]any:
		msg, _ := v["message"].(string)
		code, _ := v["code"].(string)
		if msg == "" {
			msg = "upstream stream failed"
		}
		return msg, code
	case string:
		return v, ""
	default:
		return fmt.Sprint(v), ""
	}
}

func decodeUpstreamError(resp *http.Response) error {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var env pluginsdk.ErrorEnvelope
	if json.Unmarshal(data, &env) == nil && (env.Error.Message != "" || env.Error.StatusCode != 0) {
		up := env.Error
		if up.StatusCode < 400 {
			up.StatusCode = resp.StatusCode
		}
		if up.StatusCode == http.StatusUnauthorized && !up.InvalidCredentials {
			up.InvalidCredentials = true
		}
		return &up
	}
	return &pluginsdk.UpstreamError{
		StatusCode:         resp.StatusCode,
		Message:            strings.TrimSpace(string(data)),
		InvalidCredentials: resp.StatusCode == http.StatusUnauthorized,
		Retryable:          resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 502,
	}
}
