package translator

import (
	"context"
	"fmt"
	"sync"
)

// RequestTransform 将请求 JSON 从 source 格式转换为 target 格式。
type RequestTransform func(model string, rawJSON []byte, stream bool) ([]byte, error)

// ResponseStreamTransform 将单条流式响应 chunk 从 source 格式转换为 target 格式（有状态）。
type ResponseStreamTransform func(ctx context.Context, model string, origReq, translatedReq, rawChunk []byte, state *any) [][]byte

// ResponseNonStreamTransform 将非流式响应体从 source 格式转换为 target 格式。
type ResponseNonStreamTransform func(ctx context.Context, model string, origReq, translatedReq, rawResp []byte, state *any) []byte

// ResponseTransform 组合流式与非流式响应转换函数。
type ResponseTransform struct {
	Stream    ResponseStreamTransform
	NonStream ResponseNonStreamTransform
}

// Registry 管理跨格式对的请求与响应转换器（参考 CLIProxyAPI/sdk/translator/registry.go）。
type Registry struct {
	mu        sync.RWMutex
	requests  map[Format]map[Format]RequestTransform
	responses map[Format]map[Format]ResponseTransform
}

func NewRegistry() *Registry {
	return &Registry{
		requests:  make(map[Format]map[Format]RequestTransform),
		responses: make(map[Format]map[Format]ResponseTransform),
	}
}

var defaultRegistry = NewRegistry()

func Default() *Registry { return defaultRegistry }

func (r *Registry) Register(from, to Format, req RequestTransform, resp ResponseTransform) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if req != nil {
		if _, ok := r.requests[from]; !ok {
			r.requests[from] = make(map[Format]RequestTransform)
		}
		r.requests[from][to] = req
	}
	if resp.Stream != nil || resp.NonStream != nil {
		if _, ok := r.responses[from]; !ok {
			r.responses[from] = make(map[Format]ResponseTransform)
		}
		r.responses[from][to] = resp
	}
}

func (r *Registry) HasRequestTransformer(from, to Format) bool {
	if from == to {
		return true
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	byTo, ok := r.requests[from]
	if !ok {
		return false
	}
	return byTo[to] != nil
}

func (r *Registry) HasResponseTransformer(from, to Format) bool {
	if from == to {
		return true
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	byTo, ok := r.responses[from]
	if !ok {
		return false
	}
	rt := byTo[to]
	return rt.Stream != nil || rt.NonStream != nil
}

func (r *Registry) TranslateRequest(from, to Format, model string, rawJSON []byte, stream bool) ([]byte, error) {
	if from == to {
		return rawJSON, nil
	}
	r.mu.RLock()
	var fn RequestTransform
	if byTo, ok := r.requests[from]; ok {
		fn = byTo[to]
	}
	r.mu.RUnlock()
	if fn == nil {
		return nil, fmt.Errorf("no request translator registered for %s -> %s", from, to)
	}
	return fn(model, rawJSON, stream)
}

func (r *Registry) TranslateStream(ctx context.Context, from, to Format, model string, origReq, translatedReq, rawChunk []byte, state *any) [][]byte {
	if from == to {
		if len(rawChunk) == 0 {
			return nil
		}
		return [][]byte{rawChunk}
	}
	r.mu.RLock()
	var fn ResponseStreamTransform
	if byTo, ok := r.responses[from]; ok {
		fn = byTo[to].Stream
	}
	r.mu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn(ctx, model, origReq, translatedReq, rawChunk, state)
}

func (r *Registry) TranslateNonStream(ctx context.Context, from, to Format, model string, origReq, translatedReq, rawResp []byte, state *any) []byte {
	if from == to {
		return rawResp
	}
	r.mu.RLock()
	var fn ResponseNonStreamTransform
	if byTo, ok := r.responses[from]; ok {
		fn = byTo[to].NonStream
	}
	r.mu.RUnlock()
	if fn == nil {
		return rawResp
	}
	return fn(ctx, model, origReq, translatedReq, rawResp, state)
}

// 包级快捷入口，操作全局 Default() 注册表。

func Register(from, to Format, req RequestTransform, resp ResponseTransform) {
	defaultRegistry.Register(from, to, req, resp)
}

func HasRequestTransformer(from, to Format) bool {
	return defaultRegistry.HasRequestTransformer(from, to)
}

func HasResponseTransformer(from, to Format) bool {
	return defaultRegistry.HasResponseTransformer(from, to)
}

func TranslateRequest(from, to Format, model string, rawJSON []byte, stream bool) ([]byte, error) {
	return defaultRegistry.TranslateRequest(from, to, model, rawJSON, stream)
}

func TranslateStream(ctx context.Context, from, to Format, model string, origReq, translatedReq, rawChunk []byte, state *any) [][]byte {
	return defaultRegistry.TranslateStream(ctx, from, to, model, origReq, translatedReq, rawChunk, state)
}

func TranslateNonStream(ctx context.Context, from, to Format, model string, origReq, translatedReq, rawResp []byte, state *any) []byte {
	return defaultRegistry.TranslateNonStream(ctx, from, to, model, origReq, translatedReq, rawResp, state)
}
