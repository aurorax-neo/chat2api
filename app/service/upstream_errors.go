package service

import (
	"chat2api/app/token_pool"
	"errors"
	"net/http"
)

// upstreamErrorStatus 把账号池冷却等错误映射为更准确的上游错误状态码。
func upstreamErrorStatus(err error) int {
	var cooldown *token_pool.CooldownError
	if errors.As(err, &cooldown) {
		return http.StatusTooManyRequests
	}
	return http.StatusBadGateway
}
