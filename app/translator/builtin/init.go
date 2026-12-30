// Package builtin 统一挂载内置协议转换器（参考 CLIProxyAPI/internal/translator/init.go）。
// 后续接入 Claude / Gemini 等平台时，在此追加空白导入对应转换包即可。
package builtin

import (
	_ "chat2api/app/translator/openai/responses"
)
