package service

import (
	"chat2api/app/types/completions"
	"strings"
)

// looksLikeToolRefusal 判断模型是否在“拒绝/声称无法调用工具”，用于触发一次同会话重试。
func looksLikeToolRefusal(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	lower := strings.ToLower(text)
	zhFailure := strings.Contains(text, "无法") || strings.Contains(text, "未能") || strings.Contains(text, "不能") ||
		strings.Contains(text, "失败") || strings.Contains(text, "未成功") || strings.Contains(text, "不可用") ||
		strings.Contains(text, "尚未") || strings.Contains(text, "没能") || strings.Contains(text, "没有成功") ||
		strings.Contains(text, "无法调用") || strings.Contains(text, "无法执行") || strings.Contains(text, "不能执行")
	zhTool := strings.Contains(text, "工具") || strings.Contains(text, "接口") || strings.Contains(text, "命令") ||
		strings.Contains(text, "执行") || strings.Contains(text, "调用") || strings.Contains(text, "会话") ||
		strings.Contains(text, "创建") || strings.Contains(text, "文件")
	if zhFailure && zhTool {
		return true
	}
	enFailure := strings.Contains(lower, "cannot") || strings.Contains(lower, "can't") || strings.Contains(lower, "unable") ||
		strings.Contains(lower, "failed") || strings.Contains(lower, "not available") || strings.Contains(lower, "unavailable") ||
		strings.Contains(lower, "won't") || strings.Contains(lower, "will not")
	enTool := strings.Contains(lower, "tool") || strings.Contains(lower, "command") || strings.Contains(lower, "exec") ||
		strings.Contains(lower, "function") || strings.Contains(lower, "interface") || strings.Contains(lower, "session")
	return enFailure && enTool
}

// looksLikePlaceholderReply 判断工具轮次里模型是否只回了一个占位/示例词（如 hello、ok、pong），
// 这通常是模型照抄示例参数后的退化输出，应当重试而不是把它当成最终回答返回给客户端。
func looksLikePlaceholderReply(text string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimSpace(text), ".,!！。?？")))
	switch trimmed {
	case "hello", "hi", "ok", "okay", "pong", "收到", "好的", "你好":
		return true
	}
	return false
}

// buildToolRetryChatRequest 在上一轮同一会话内追加一条强修正 user 消息，要求模型立刻按 XML 协议发起工具调用。
// 同一会话内只需修正指令本身：完整工具模板已在该会话首轮注入，避免重试把上下文撑爆。
func buildToolRetryChatRequest(apiReq *completions.ApiReq, prev *chatResult) *completions.ApiReq {
	retry := *apiReq
	retry.Messages = nil
	nudge := completions.BuildToolCallRetryNudge(apiReq.Tools)
	if prev != nil && strings.TrimSpace(prev.ConversationId) != "" {
		retry.ConversationId = prev.ConversationId
		retry.ParentMessageId = strings.TrimSpace(prev.MessageId)
		retry.Messages = []completions.ApiMessage{{Role: "user", Content: nudge}}
		return &retry
	}
	base := make([]completions.ApiMessage, 0, 2)
	if prompt := completions.BuildFunctionPromptContinuation(apiReq.Tools); prompt != "" {
		base = append(base, completions.ApiMessage{Role: "system", Content: prompt})
	}
	base = append(base, completions.ApiMessage{Role: "user", Content: nudge})
	retry.Messages = append(append([]completions.ApiMessage(nil), apiReq.Messages...), base...)
	return &retry
}
