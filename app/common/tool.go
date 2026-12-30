package common

import (
	"chat2api/app/constant"
	"sync/atomic"

	"github.com/bogdanfinn/tls-client/profiles"
)

// FixedUserAgent 对齐 aurora/util.FixedUserAgent（桌面 Chrome 148）。
const FixedUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36"

// ClientBuildNumber 保留兼容字段；2026-12 起浏览器不再发送 oai-client-build-number。
const ClientBuildNumber = "7823760"

var (
	clientProfile   = profiles.Chrome_154
	ua              = FixedUserAgent
	updateThreshold atomic.Int64
)

func init() {
	updateThreshold.Store(int64(constant.ReTry))
}

func SubUpdateThreshold() {
	updateThreshold.Add(-1)
}

// GetClientProfile 固定桌面 Chrome TLS 画像，避免与 UA/sec-ch-ua 互相打架。
// 当前依赖链 tls-client@v1.7.5 最高可用 Chrome_124。
func GetClientProfile() profiles.ClientProfile {
	return clientProfile
}

// GetUa 返回固定桌面 Chrome UA。
func GetUa() string {
	return ua
}
