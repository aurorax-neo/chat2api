package main

import (
	"bufio"
	"bytes"
	"chat2api/app/types/responses"
	"chat2api/pkg/netguard"
	"chat2api/pkg/pluginsdk"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed plugin.json
var embeddedManifestJSON []byte

const maxCachedTransports = 128

type OpenAICompatPlugin struct {
	manifest       pluginsdk.Manifest
	transportMu    sync.Mutex
	transports     map[string]*http.Transport
	transportOrder []string
}

func NewPlugin() *OpenAICompatPlugin {
	var m pluginsdk.Manifest
	if err := json.Unmarshal(embeddedManifestJSON, &m); err != nil {
		panic("invalid embedded plugin.json: " + err.Error())
	}
	return &OpenAICompatPlugin{
		manifest:   m,
		transports: make(map[string]*http.Transport),
	}
}

func (p *OpenAICompatPlugin) Manifest() pluginsdk.Manifest {
	return p.manifest
}

func (p *OpenAICompatPlugin) Models(ctx context.Context, req pluginsdk.ModelsRequest) ([]pluginsdk.Model, error) {
	baseURL, err := resolveUpstreamBaseURL(req.Credentials, req.Config)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	applyAuthAndHeaders(httpReq, req.Credentials)

	client, err := p.httpClient(req.Credentials.ProxyURL, 30*time.Second)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, &pluginsdk.UpstreamError{
			StatusCode: http.StatusBadGateway,
			Message:    fmt.Sprintf("upstream /models request failed: %v", err),
			Retryable:  true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseUpstreamHTTPError(resp)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}

	var list struct {
		Data []struct {
			ID            string `json:"id"`
			DisplayName   string `json:"display_name"`
			Name          string `json:"name"`
			ContextWindow int    `json:"context_window"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("invalid upstream /models JSON: %w", err)
	}
	out := make([]pluginsdk.Model, 0, len(list.Data))
	for _, item := range list.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		display := strings.TrimSpace(item.DisplayName)
		if display == "" {
			display = strings.TrimSpace(item.Name)
		}
		if display == "" {
			display = id
		}
		lower := strings.ToLower(id)
		supportsReasoning := strings.HasPrefix(lower, "o1") ||
			strings.HasPrefix(lower, "o3") ||
			strings.HasPrefix(lower, "o4") ||
			strings.Contains(lower, "reason") ||
			strings.Contains(lower, "thinking") ||
			strings.Contains(lower, "deepseek-r1")
		out = append(out, pluginsdk.Model{
			ID:                id,
			DisplayName:       display,
			ContextWindow:     item.ContextWindow,
			SupportsReasoning: supportsReasoning,
		})
	}
	return out, nil
}

func (p *OpenAICompatPlugin) TestAccount(ctx context.Context, req pluginsdk.TestRequest) (pluginsdk.TestResult, error) {
	start := time.Now()
	_, err := p.Models(ctx, pluginsdk.ModelsRequest{
		Credentials: req.Credentials,
		Config:      req.Config,
	})
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return pluginsdk.TestResult{
			OK:        false,
			LatencyMS: latency,
			Error:     err.Error(),
		}, nil
	}
	return pluginsdk.TestResult{
		OK:        true,
		LatencyMS: latency,
	}, nil
}

func (p *OpenAICompatPlugin) ExecuteResponses(ctx context.Context, req pluginsdk.ExecuteRequest, emit func(responses.Event) error) (*responses.Response, error) {
	baseURL, err := resolveUpstreamBaseURL(req.Credentials, req.Config)
	if err != nil {
		return nil, err
	}
	wireMode := resolveWireMode(req.Credentials, req.Config)
	timeout := resolveTimeout(req.Config, req.Stream)
	client, err := p.httpClient(req.Credentials.ProxyURL, timeout)
	if err != nil {
		return nil, err
	}

	if wireMode == "responses" {
		return p.executeNativeResponses(ctx, client, baseURL, req, emit)
	}
	return p.executeChatCompletions(ctx, client, baseURL, req, emit)
}

func (p *OpenAICompatPlugin) executeNativeResponses(
	ctx context.Context,
	client *http.Client,
	baseURL string,
	req pluginsdk.ExecuteRequest,
	emit func(responses.Event) error,
) (*responses.Response, error) {
	var bodyMap map[string]any
	if err := json.Unmarshal(req.Request, &bodyMap); err != nil {
		return nil, &pluginsdk.UpstreamError{
			StatusCode: http.StatusBadRequest,
			Message:    "invalid responses JSON payload: " + err.Error(),
		}
	}
	sanitizeNativeResponsesBody(bodyMap)
	bodyMap["stream"] = req.Stream
	outBytes, err := json.Marshal(bodyMap)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/responses", bytes.NewReader(outBytes))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if req.Stream {
		httpReq.Header.Set("Accept", "text/event-stream")
	} else {
		httpReq.Header.Set("Accept", "application/json")
	}
	applyAuthAndHeaders(httpReq, req.Credentials)

	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, &pluginsdk.UpstreamError{
			StatusCode: http.StatusBadGateway,
			Message:    fmt.Sprintf("upstream /responses unreachable: %v", err),
			Retryable:  true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseUpstreamHTTPError(resp)
	}

	if !req.Stream {
		data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		if err != nil {
			return nil, err
		}
		var out responses.Response
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, fmt.Errorf("decode upstream /responses JSON: %w", err)
		}
		return &out, nil
	}

	br := bufio.NewReaderSize(resp.Body, 64*1024)
	var finalResp *responses.Response
	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "data:") {
				payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
				if payload == "[DONE]" {
					break
				}
				if payload != "" {
					var ev responses.Event
					if json.Unmarshal([]byte(payload), &ev) == nil {
						if (ev.Type == "response.completed" || ev.Type == "response.incomplete") && ev.Response != nil {
							finalResp = ev.Response
						}
						if emit != nil {
							if emitErr := emit(ev); emitErr != nil {
								return finalResp, emitErr
							}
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
		finalResp = &responses.Response{Object: "response", Status: "completed"}
	}
	return finalResp, nil
}

func (p *OpenAICompatPlugin) executeChatCompletions(
	ctx context.Context,
	client *http.Client,
	baseURL string,
	req pluginsdk.ExecuteRequest,
	emit func(responses.Event) error,
) (*responses.Response, error) {
	chatBytes, model, err := buildChatCompletionsPayload(req.Request, req.Stream)
	if err != nil {
		return nil, &pluginsdk.UpstreamError{
			StatusCode: http.StatusBadRequest,
			Message:    err.Error(),
		}
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(chatBytes))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if req.Stream {
		httpReq.Header.Set("Accept", "text/event-stream")
	} else {
		httpReq.Header.Set("Accept", "application/json")
	}
	applyAuthAndHeaders(httpReq, req.Credentials)

	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, &pluginsdk.UpstreamError{
			StatusCode: http.StatusBadGateway,
			Message:    fmt.Sprintf("upstream /chat/completions unreachable: %v", err),
			Retryable:  true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseUpstreamHTTPError(resp)
	}

	if !req.Stream {
		data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		if err != nil {
			return nil, err
		}
		return convertChatCompletionNonStreamToResponse(data, model)
	}
	return streamChatCompletionToResponses(resp.Body, model, emit)
}

func (p *OpenAICompatPlugin) httpClient(proxyRaw string, timeout time.Duration) (*http.Client, error) {
	proxyKey := strings.TrimSpace(proxyRaw)
	p.transportMu.Lock()
	defer p.transportMu.Unlock()

	tr, ok := p.transports[proxyKey]
	if !ok {
		baseDialer := &net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}
		tr = &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           netguard.SafeDialContext(baseDialer),
			MaxIdleConns:          64,
			MaxIdleConnsPerHost:   16,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 120 * time.Second,
		}
		if proxyKey != "" {
			if err := netguard.ConfigureTransportProxy(tr, proxyKey); err != nil {
				return nil, &pluginsdk.UpstreamError{
					StatusCode: http.StatusBadRequest,
					Message:    fmt.Sprintf("invalid proxy configuration: %v", err),
				}
			}
		}
		if len(p.transports) >= maxCachedTransports && len(p.transportOrder) > 0 {
			oldestKey := p.transportOrder[0]
			p.transportOrder = p.transportOrder[1:]
			if oldTr, exists := p.transports[oldestKey]; exists {
				oldTr.CloseIdleConnections()
				delete(p.transports, oldestKey)
			}
		}
		p.transports[proxyKey] = tr
		p.transportOrder = append(p.transportOrder, proxyKey)
	}

	return &http.Client{
		Transport:     netguard.WrapRoundTripper(tr),
		CheckRedirect: netguard.SafeCheckRedirect,
		Timeout:       timeout,
	}, nil
}

func sanitizeNativeResponsesBody(bodyMap map[string]any) {
	if bodyMap == nil {
		return
	}
	for _, k := range []string{"tools", "tool_choice", "reasoning", "text", "metadata"} {
		if val, exists := bodyMap[k]; exists && val == nil {
			delete(bodyMap, k)
		}
	}
	if inst, ok := bodyMap["instructions"].(string); ok && strings.TrimSpace(inst) == "" {
		delete(bodyMap, "instructions")
	}
	// 剥离 Chat2API 内部扩展字段，避免严格校验的官方 OpenAI /v1/responses 返回 400 Unknown parameter
	delete(bodyMap, "parent_message_id")
	delete(bodyMap, "client_metadata")
	if cid, ok := bodyMap["conversation_id"].(string); ok && strings.TrimSpace(cid) == "" {
		delete(bodyMap, "conversation_id")
	}
}

func resolveUpstreamBaseURL(creds pluginsdk.Credentials, cfg map[string]any) (string, error) {
	raw := strings.TrimSpace(creds.BaseURL)
	if raw == "" && cfg != nil {
		if v, ok := cfg["default_base_url"]; ok && v != nil {
			raw = strings.TrimSpace(fmt.Sprint(v))
		}
	}
	if raw == "" {
		raw = "https://api.openai.com/v1"
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", &pluginsdk.UpstreamError{
			StatusCode: http.StatusBadRequest,
			Message:    fmt.Sprintf("invalid upstream base_url %q", raw),
		}
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/v1"
	}
	cleaned := strings.TrimRight(u.String(), "/")
	if _, serr := netguard.ValidateURLForSSRF(context.Background(), cleaned); serr != nil {
		return "", &pluginsdk.UpstreamError{
			StatusCode: http.StatusBadRequest,
			Message:    serr.Error(),
		}
	}
	return cleaned, nil
}

func resolveWireMode(creds pluginsdk.Credentials, cfg map[string]any) string {
	if creds.Extra != nil {
		if m := strings.ToLower(strings.TrimSpace(creds.Extra["wire_mode"])); m == "responses" || m == "chat_completions" {
			return m
		}
	}
	if cfg != nil {
		if v, ok := cfg["default_wire_mode"]; ok && v != nil {
			if m := strings.ToLower(strings.TrimSpace(fmt.Sprint(v))); m == "responses" || m == "chat_completions" {
				return m
			}
		}
	}
	return "chat_completions"
}

func resolveTimeout(cfg map[string]any, stream bool) time.Duration {
	if stream {
		return 0 // 流式由 context 与 ResponseHeaderTimeout 控制
	}
	sec := 180
	if cfg != nil {
		if v, ok := cfg["timeout_sec"]; ok && v != nil {
			switch n := v.(type) {
			case float64:
				if int(n) > 0 {
					sec = int(n)
				}
			case int:
				if n > 0 {
					sec = n
				}
			case string:
				if parsed, err := strconv.Atoi(strings.TrimSpace(n)); err == nil && parsed > 0 {
					sec = parsed
				}
			}
		}
	}
	return time.Duration(sec) * time.Second
}

func applyAuthAndHeaders(req *http.Request, creds pluginsdk.Credentials) {
	tok := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(creds.AccessToken), "Bearer "))
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if creds.Extra == nil {
		return
	}
	if org := strings.TrimSpace(creds.Extra["organization"]); org != "" {
		req.Header.Set("OpenAI-Organization", org)
	}
	if rawHdrs := strings.TrimSpace(creds.Extra["extra_headers_json"]); rawHdrs != "" {
		var hdrMap map[string]string
		if json.Unmarshal([]byte(rawHdrs), &hdrMap) == nil {
			for k, v := range hdrMap {
				cleanK := strings.TrimSpace(k)
				if cleanK == "" || strings.EqualFold(cleanK, "authorization") || strings.EqualFold(cleanK, "host") || strings.EqualFold(cleanK, "content-length") {
					continue
				}
				req.Header.Set(cleanK, v)
			}
		}
	}
}

func parseUpstreamHTTPError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	msg := strings.TrimSpace(string(body))
	code := ""
	var parsed struct {
		Error struct {
			Message string `json:"message"`
			Code    any    `json:"code"`
			Type    string `json:"type"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &parsed) == nil {
		if strings.TrimSpace(parsed.Error.Message) != "" {
			msg = strings.TrimSpace(parsed.Error.Message)
		} else if strings.TrimSpace(parsed.Message) != "" {
			msg = strings.TrimSpace(parsed.Message)
		}
		if parsed.Error.Code != nil {
			code = strings.TrimSpace(fmt.Sprint(parsed.Error.Code))
		}
		if code == "" {
			code = strings.TrimSpace(parsed.Error.Type)
		}
	}
	if msg == "" {
		msg = fmt.Sprintf("upstream returned HTTP %d", resp.StatusCode)
	} else if len(msg) > 512 {
		msg = msg[:512] + "..."
	}
	retrySec := 0
	if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
		if n, err := strconv.Atoi(ra); err == nil && n > 0 {
			retrySec = n
		}
	}
	if resp.StatusCode == http.StatusTooManyRequests && retrySec <= 0 {
		retrySec = 60
	}
	return &pluginsdk.UpstreamError{
		StatusCode:         resp.StatusCode,
		Message:            msg,
		Code:               code,
		RetryAfterSec:      retrySec,
		InvalidCredentials: resp.StatusCode == http.StatusUnauthorized,
		Retryable:          resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 502,
	}
}

func main() {
	if err := pluginsdk.Serve(NewPlugin()); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "openai-compat plugin exited with error: %v\n", err)
		os.Exit(1)
	}
}
