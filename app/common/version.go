package common

import (
	"os"
	"strings"
)

const DefaultAppVersion = "release-v2.0.1"

// AppVersion 返回当前宿主版本（优先读取工作目录或容器内 /app/version.txt，缺失时回退 DefaultAppVersion）。
func AppVersion() string {
	for _, p := range []string{"version.txt", "/app/version.txt"} {
		if raw, err := os.ReadFile(p); err == nil {
			if v := strings.TrimSpace(string(raw)); v != "" {
				return v
			}
		}
	}
	return DefaultAppVersion
}
