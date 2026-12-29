package pluginhost

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var pluginIDRegexp = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

type ConflictError struct {
	Message string
}

func (e *ConflictError) Error() string { return e.Message }

type NotFoundError struct {
	Message string
}

func (e *NotFoundError) Error() string { return e.Message }

func IsValidPluginID(s string) bool {
	return pluginIDRegexp.MatchString(strings.ToLower(strings.TrimSpace(s)))
}

// NormalizeVersion 剥离 release- / v 前缀及 -preview / +build 后缀，提取主次修订三段版本号。
func NormalizeVersion(raw string) ([3]int, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "release-")
	s = strings.TrimPrefix(s, "v")
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	if s == "" {
		return [3]int{}, false
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return [3]int{}, false
	}
	var out [3]int
	for i := 0; i < len(parts); i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}

// CompareSemver 比较两个版本：a < b 返回 -1，a == b 返回 0，a > b 返回 1。
func CompareSemver(aRaw, bRaw string) (int, bool) {
	a, okA := NormalizeVersion(aRaw)
	b, okB := NormalizeVersion(bRaw)
	if !okA || !okB {
		return 0, false
	}
	for i := 0; i < 3; i++ {
		if a[i] < b[i] {
			return -1, true
		}
		if a[i] > b[i] {
			return 1, true
		}
	}
	return 0, true
}

func CheckMinHostVersion(hostVersion, minHostVersion string) error {
	minV := strings.TrimSpace(minHostVersion)
	if minV == "" {
		return nil
	}
	if _, ok := NormalizeVersion(minV); !ok {
		return &ValidationError{Message: fmt.Sprintf("invalid min_host_version %q in plugin.json", minHostVersion)}
	}
	cmp, ok := CompareSemver(hostVersion, minV)
	if !ok {
		return nil
	}
	if cmp < 0 {
		return &ValidationError{
			Message: fmt.Sprintf("plugin requires host version >= %s (current host version is %s)", minV, hostVersion),
		}
	}
	return nil
}
