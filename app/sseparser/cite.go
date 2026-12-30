// Package sseparser 解析 chatgpt.com 新版 SSE 流中的协议细节（cite 标记、content_references patch、增量文本）。
//
// 对齐 2026-08/2026-12 抓包：
//   - 正文中的私有区标记 typepayload（U+E200..U+E201）由 content_references patch 提供
//     matched_text → alt 映射替换为可读 Markdown 链接；无映射的内部标记（image_group 等）丢弃。
//   - alt 往往比正文晚 1~2 帧到达，流式输出必须对未完成/未解析的标记做 hold-back。
package sseparser

import (
	"encoding/json"
	"strings"
)

// ReplaceCiteMarkers 把正文中的 cite/entity 等私有区标记转换为可读文本。
// 处理规则:
//   - 有 alt 映射的标记(搜索引用) -> 替换为 Markdown 链接;
//   - entity 标记(人物/公司卡片) -> 提取显示名(数组第 2 个元素);
//   - 其余无 alt 的标记(cite 残留/image_group 等) -> 删除;
//   - 未闭合的残缺标记(流式截断产生) -> 删除。
//
// 标记格式: typepayload... (私有区控制符包裹)。
func ReplaceCiteMarkers(text string, citeAlts map[string]string) string {
	if text == "" || !strings.ContainsRune(text, '') {
		return text
	}
	var b strings.Builder
	i := 0
	runes := []rune(text)
	for i < len(runes) {
		if runes[i] == '' {
			// 找结束符 
			j := i + 1
			for j < len(runes) && runes[j] != '' {
				j++
			}
			if j >= len(runes) {
				// 未闭合的残缺标记: 直接丢弃,不透传私有区乱码
				break
			}
			marker := string(runes[i : j+1])
			if alt, ok := citeAlts[marker]; ok && alt != "" {
				b.WriteString(alt)
			} else if fallback := markerFallback(marker); fallback != "" {
				b.WriteString(fallback)
			}
			// 其余无 alt 的标记丢弃
			i = j + 1
			continue
		}
		b.WriteRune(runes[i])
		i++
	}
	return b.String()
}

// markerFallback 为无 alt 的标记提供兜底文本。
// entity 卡片携带 ["类型","显示名","描述"] 数组,显示名对用户可读,应保留;
// 其他类型(cite 引用残留、image_group 图片指令等)内容是内部协议,删除。
func markerFallback(marker string) string {
	runes := []rune(marker)
	if len(runes) < 3 {
		return ""
	}
	inner := string(runes[1 : len(runes)-1]) // 去掉首尾控制符(按 rune,PUA 是多字节)
	if !strings.HasPrefix(inner, "entity") {
		return ""
	}
	payload := inner[len("entity"):]
	arrStart := strings.Index(payload, "[")
	arrEnd := strings.LastIndex(payload, "]")
	if arrStart < 0 || arrEnd <= arrStart {
		return ""
	}
	var arr []interface{}
	if json.Unmarshal([]byte(payload[arrStart:arrEnd+1]), &arr) != nil {
		return ""
	}
	if len(arr) >= 2 {
		if name, ok := arr[1].(string); ok && name != "" {
			return name
		}
	}
	return ""
}

// ── 流式 cite 处理管道 ──

// MaxCiteHoldBytes 暂存区字节上限: 超过后强制放行(未解析标记由 ReplaceCiteMarkers 删除),
// 兜底防止 alt 迟迟不到导致正文被无限期扣住。
const MaxCiteHoldBytes = 4096

// CiteStreamPipeline 流式输出时的 cite 标记 hold-back 缓冲。
//
// 新版 SSE (2026-08) 中 cite 标记会被切到两帧到达、且 alt 链接
// 晚于正文 1~2 帧。逐帧直接替换会导致:
//  1. 半截标记当帧透传(私有区乱码);
//  2. 完整但 alt 未到的标记被误删,链接永久丢失。
//
// 因此未解析完成的尾部必须暂存,等闭合且 alt 到达后再输出。
type CiteStreamPipeline struct {
	hold string
}

// Feed 追加一段原始增量,返回当前可安全输出的替换后文本。
// citeAlts 每次传入最新映射(alt 可能随新 patch 到达)。
func (p *CiteStreamPipeline) Feed(citeAlts map[string]string, delta string) string {
	if delta != "" {
		p.hold += delta
	}
	flush, remain := SplitCiteHold(p.hold, citeAlts)
	p.hold = remain
	if flush == "" {
		return ""
	}
	return ReplaceCiteMarkers(flush, citeAlts)
}

// Flush 流结束时冲刷剩余暂存: 有 alt 替换,无 alt 删除。
func (p *CiteStreamPipeline) Flush(citeAlts map[string]string) string {
	if p.hold == "" {
		return ""
	}
	text := ReplaceCiteMarkers(p.hold, citeAlts)
	p.hold = ""
	return text
}

// markerExpectsAlt 判断已闭合的 PUA 标记是否需要等待 content_references 下发 alt。
// entity 卡片与 image_group 等内部标记不会下发 alt，闭合后应立即放行给 ReplaceCiteMarkers 处理，避免卡住流式输出。
func markerExpectsAlt(marker string) bool {
	runes := []rune(marker)
	if len(runes) < 3 {
		return false
	}
	inner := string(runes[1 : len(runes)-1])
	if strings.HasPrefix(inner, "entity") || strings.HasPrefix(inner, "image_group") {
		return false
	}
	return true
}

// SplitCiteHold 把待发文本切成 (可立即处理部分, 继续暂存尾部)。
// 暂存规则:
//  1. 未闭合的 ... 区间: 从标记起点开始暂存;
//  2. 已闭合且预期会有 alt 但 alt 未到的标记: 暂存等待后续 alt patch;
//  3. entity / image_group 等无 alt 标记闭合后直接放行;
//  4. 暂存量超过 MaxCiteHoldBytes 时强制冲刷前面的已闭合部分，但保留末尾短小的未闭合标记前缀。
func SplitCiteHold(text string, citeAlts map[string]string) (string, string) {
	if !strings.ContainsRune(text, '') {
		return text, ""
	}
	runes := []rune(text)
	holdStart := -1
	lastUnclosedStart := -1
	for i := 0; i < len(runes); {
		if runes[i] != '' {
			i++
			continue
		}
		j := i + 1
		for j < len(runes) && runes[j] != '' {
			j++
		}
		if j >= len(runes) {
			lastUnclosedStart = i
			if holdStart < 0 {
				holdStart = i
			}
			break
		}
		marker := string(runes[i : j+1])
		if citeAlts[marker] == "" && markerExpectsAlt(marker) && holdStart < 0 {
			holdStart = i
		}
		i = j + 1
	}
	if holdStart < 0 {
		return text, ""
	}
	headBytes := len(string(runes[:holdStart]))
	if len(text)-headBytes > MaxCiteHoldBytes {
		if lastUnclosedStart >= 0 {
			unclosedTail := string(runes[lastUnclosedStart:])
			if len(unclosedTail) <= MaxCiteHoldBytes {
				return string(runes[:lastUnclosedStart]), unclosedTail
			}
		}
		return text, ""
	}
	return string(runes[:holdStart]), string(runes[holdStart:])
}

// NormalizeContentDelta 规范化 OpenAI content delta。
func NormalizeContentDelta(currentText string, incoming string) string {
	if incoming == "" {
		return ""
	}
	if currentText == "" {
		return incoming
	}
	if strings.HasPrefix(incoming, currentText) {
		return incoming[len(currentText):]
	}
	return incoming
}
