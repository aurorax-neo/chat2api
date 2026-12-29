package service

import (
	"chat2api/app/token_pool"
	"chat2api/pkg/pluginsdk"
	"errors"
	"fmt"
	"net/http"
)

type upstreamStatusError struct {
	status    int
	clientMsg string
	cause     error
}

func (e *upstreamStatusError) Error() string {
	if e == nil {
		return ""
	}
	if e.cause != nil {
		return fmt.Sprintf("%s: %v", e.clientMsg, e.cause)
	}
	return e.clientMsg
}

func (e *upstreamStatusError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// upstreamErrorStatus 把账号池冷却或带状态码的上游错误映射为更准确的 HTTP 状态码。
func upstreamErrorStatus(err error) int {
	var stErr *upstreamStatusError
	if errors.As(err, &stErr) && stErr.status >= 400 {
		return stErr.status
	}
	var pErr *pluginsdk.UpstreamError
	if errors.As(err, &pErr) && pErr.StatusCode >= 400 {
		return pErr.StatusCode
	}
	var cooldown *token_pool.CooldownError
	if errors.As(err, &cooldown) {
		return http.StatusTooManyRequests
	}
	return http.StatusBadGateway
}

// sanitizeClientUpstreamError 返回适合向网关调用方展示的干净错误信息，避免泄漏上游 token 片段或内部响应体。
func sanitizeClientUpstreamError(err error) string {
	if err == nil {
		return ""
	}
	var stErr *upstreamStatusError
	if errors.As(err, &stErr) && stErr.clientMsg != "" {
		return stErr.clientMsg
	}
	var cooldown *token_pool.CooldownError
	if errors.As(err, &cooldown) {
		return "upstream account pool rate limited"
	}
	return "upstream request failed"
}
