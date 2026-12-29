package sseparser

import (
	"fmt"
	"strings"
)

// CiteState 跟踪正文引用标记 (U+E200..U+E201) 对应的 content_references patch。
//
// 新版 SSE 先输出正文中的私有区标记（如 citeturn0search0），
// 随后通过 /message/metadata/content_references 系列 patch 下发：
//   - matched_text：标记全文（可能分多帧 append 拼接）
//   - alt：可读的 Markdown 链接
//
// CiteState 维护 matched_text → alt 映射，供 ReplaceCiteMarkers / CiteStreamPipeline 使用。
type CiteState struct {
	Alts       map[string]string
	nextRefIdx int
}

// NewCiteState 创建一个空的引用状态。
func NewCiteState() *CiteState {
	return &CiteState{Alts: make(map[string]string)}
}

func (s *CiteState) ensure() {
	if s.Alts == nil {
		s.Alts = make(map[string]string)
	}
}

// ResetMessage 丢弃当前消息的引用记录（新旧消息切换时调用），保留跨消息稳定的映射。
func (s *CiteState) ResetMessage() {
	if s == nil {
		return
	}
	s.ensure()
	for key := range s.Alts {
		if strings.HasPrefix(key, "ref:") {
			delete(s.Alts, key)
		}
	}
	s.nextRefIdx = 0
}

// ApplyEvent 从一个 SSE 事件对象中提取并应用所有 content_references patch。
// 支持三种帧形态：顶层 p/o/v、顶层 v 操作数组、{"p":"","o":"patch","v":[...]}。
func (s *CiteState) ApplyEvent(raw map[string]interface{}) bool {
	if s == nil || len(raw) == 0 {
		return false
	}
	s.ensure()
	applied := false
	if path, _ := raw["p"].(string); strings.HasPrefix(path, "/message/metadata/content_references") {
		op, _ := raw["o"].(string)
		if s.applyOp(path, op, raw["v"]) {
			applied = true
		}
	}
	if ops, ok := raw["v"].([]interface{}); ok {
		for _, item := range ops {
			opMap, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			path, _ := opMap["p"].(string)
			if !strings.HasPrefix(path, "/message/metadata/content_references") {
				continue
			}
			op, _ := opMap["o"].(string)
			if s.applyOp(path, op, opMap["v"]) {
				applied = true
			}
		}
	}
	return applied
}

func (s *CiteState) applyOp(path, operation string, value interface{}) bool {
	switch {
	case path == "/message/metadata/content_references":
		if operation == "replace" {
			s.nextRefIdx = 0
		}
		switch v := value.(type) {
		case map[string]interface{}:
			s.recordRefObject(v)
			return true
		case []interface{}:
			for _, item := range v {
				if obj, ok := item.(map[string]interface{}); ok {
					s.recordRefObject(obj)
				}
			}
			return true
		}
	case strings.HasSuffix(path, "/matched_text"):
		idx := contentRefIndex(path)
		if idx < 0 {
			return false
		}
		text, ok := value.(string)
		if !ok {
			return false
		}
		key := fmt.Sprintf("ref:%d:matched", idx)
		if operation == "append" {
			s.Alts[key] += text
		} else {
			s.Alts[key] = text
		}
		if alt := s.Alts[fmt.Sprintf("ref:%d:alt", idx)]; alt != "" {
			s.Alts[s.Alts[key]] = alt
		}
		return true
	case strings.HasSuffix(path, "/alt"):
		idx := contentRefIndex(path)
		if idx < 0 {
			return false
		}
		text, ok := value.(string)
		if !ok || text == "" {
			return false
		}
		s.Alts[fmt.Sprintf("ref:%d:alt", idx)] = text
		if matched := s.Alts[fmt.Sprintf("ref:%d:matched", idx)]; matched != "" {
			s.Alts[matched] = text
		}
		return true
	default:
		if obj, ok := value.(map[string]interface{}); ok {
			s.recordRefObject(obj)
			return true
		}
	}
	return false
}

func (s *CiteState) recordRefObject(obj map[string]interface{}) {
	idx := s.nextRefIdx
	s.nextRefIdx++
	matched, _ := obj["matched_text"].(string)
	alt, _ := obj["alt"].(string)
	if matched != "" {
		s.Alts[fmt.Sprintf("ref:%d:matched", idx)] = matched
	}
	if alt != "" {
		s.Alts[fmt.Sprintf("ref:%d:alt", idx)] = alt
	}
	if matched != "" && alt != "" {
		s.Alts[matched] = alt
	}
}

func contentRefIndex(path string) int {
	const prefix = "/message/metadata/content_references/"
	rest := strings.TrimPrefix(path, prefix)
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end == 0 {
		return -1
	}
	n := 0
	for _, c := range rest[:end] {
		n = n*10 + int(c-'0')
	}
	return n
}
