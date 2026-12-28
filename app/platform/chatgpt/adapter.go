// Package chatgpt 注册内置的 ChatGPT Web 平台适配器。
package chatgpt

import (
	"chat2api/app/platform"
	"chat2api/app/types/responses"
	"context"
	"fmt"
	"sync"
)

// ExecutorFn 由业务管线注入实际 ChatGPT Web 上游执行器，避免包循环依赖。
type ExecutorFn func(ctx context.Context, rawResponsesReq []byte, opts platform.ExecutionOptions, emit func(responses.Event) error) (*responses.Response, error)
type ModelsFn func(ctx context.Context, creds *platform.Credentials) ([]platform.Model, error)

var (
	execMu   sync.RWMutex
	executor ExecutorFn
	modelsFn ModelsFn
)

func init() {
	platform.RegisterAdapter(&Adapter{})
}

func SetExecutor(fn ExecutorFn, listModels ModelsFn) {
	execMu.Lock()
	executor = fn
	modelsFn = listModels
	execMu.Unlock()
}

type Adapter struct{}

func (a *Adapter) Kind() platform.Kind { return platform.ChatGPT }

func (a *Adapter) ExecuteResponses(ctx context.Context, rawResponsesReq []byte, opts platform.ExecutionOptions, emit func(responses.Event) error) (*responses.Response, error) {
	execMu.RLock()
	fn := executor
	execMu.RUnlock()
	if fn == nil {
		return nil, fmt.Errorf("chatgpt executor not initialized")
	}
	return fn(ctx, rawResponsesReq, opts, emit)
}

func (a *Adapter) Models(ctx context.Context, creds *platform.Credentials) ([]platform.Model, error) {
	execMu.RLock()
	fn := modelsFn
	execMu.RUnlock()
	if fn == nil {
		return []platform.Model{{ID: "auto", DisplayName: "Auto", SupportsReasoning: true}}, nil
	}
	return fn(ctx, creds)
}
