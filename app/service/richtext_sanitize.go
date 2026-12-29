package service

import (
	"regexp"
	"strings"
)

// ChatGPT 网页版会下发一些内部富文本标签（例如 <badge color="success">已创建</badge>），
// 网页前端会把它们渲染成徽章，但 OpenAI 兼容 API 的客户端只看到原始标签文本。
// 这里把这些内部标签转成纯文本（保留标签内文字），并安全处理流式分片导致的未闭合标签。

var (
	badgeCompleteRE      = regexp.MustCompile(`(?is)<badge\b[^>]*\bcolor\s*=\s*([^>]+)>(.*?)</badge>`)
	badgeSelfCloseRE     = regexp.MustCompile(`(?is)<badge\b[^>]*\bcolor\s*=[^>]*/>`)
	badgeOrphanCloseRE   = regexp.MustCompile(`(?i)</badge>`)
	badgeOpenedPendingRE = regexp.MustCompile(`(?i)^<badge\s+[^>]*\bcolor\s*=\s*["']?[^"'>\r\n]+["']?\s*>[^\r\n]{0,120}$`)
)

// lastIndexASCIIFold 在不改变 UTF-8 字节偏移的前提下查找纯 ASCII needle 的最后一次大小写无关出现位置。
// 避免 strings.ToLower 改变 İ / K / Å 等多字节字符长度后切坏 UTF-8 字符边界。
func lastIndexASCIIFold(s, asciiLowerNeedle string) int {
	n := len(asciiLowerNeedle)
	if n == 0 || len(s) < n {
		return -1
	}
	for i := len(s) - n; i >= 0; i-- {
		match := true
		for j := 0; j < n; j++ {
			c := s[i+j]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != asciiLowerNeedle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func isPendingBadgeTail(tail string) bool {
	if len(tail) < len("<badge") {
		return false
	}
	if len(tail) == len("<badge") {
		return true
	}
	next := tail[len("<badge")]
	// 紧跟反引号、字母、数字等（例如 Markdown 代码 `<badge`）绝不是内部 badge 标签。
	if next != ' ' && next != '\t' {
		return false
	}
	if !strings.Contains(tail, ">") {
		// 尚未闭合 `>` 的开标签前缀：不含换行与反引号，且长度合理
		if len(tail) > 96 || strings.ContainsAny(tail, "\r\n`") {
			return false
		}
		attr := strings.TrimLeft(tail[len("<badge"):], " \t")
		if attr == "" {
			return true
		}
		attrLower := strings.ToLower(attr)
		const target = "color"
		if len(attrLower) < len(target) {
			return strings.HasPrefix(target, attrLower)
		}
		return strings.HasPrefix(attrLower, target) || strings.Contains(attrLower, " color")
	}
	return badgeOpenedPendingRE.MatchString(tail)
}

// sanitizeInternalMarkup 清理上游内部富文本标签，返回客户端可见的纯文本。
func sanitizeInternalMarkup(text string) string {
	if text == "" || lastIndexASCIIFold(text, "<badge") < 0 && lastIndexASCIIFold(text, "</badge>") < 0 {
		return text
	}
	out := badgeCompleteRE.ReplaceAllString(text, "$2")
	out = badgeSelfCloseRE.ReplaceAllString(out, "")
	// 去掉残留的闭合标签（例如分片错位导致完整标签已被切开的边界情况）
	out = badgeOrphanCloseRE.ReplaceAllString(out, "")
	// 处理流式分片中尚未闭合的 <badge color="...">... 标签：
	// 直接使用原字符串上的精确 ASCII 字节偏移，避免破坏多字节 UTF-8 或误伤讨论 `<badge` 的正常正文。
	if idx := lastIndexASCIIFold(out, "<badge"); idx >= 0 {
		tail := out[idx:]
		if lastIndexASCIIFold(tail, "</badge>") < 0 && isPendingBadgeTail(tail) {
			out = out[:idx]
		}
	}
	return out
}
