package service

import (
	"chat2api/app/types/chat"
	"fmt"
	"strings"
)

// 上游 413 message_length_exceeds_limit（你提交的消息过长，请修改后重新提交。）恢复策略。
//
// 目标：不把 413 直接抛给客户端（否则 Codex 等客户端当前轮直接失败、会话被打断），
// 而是在服务端按级别压缩出站请求并重试；必要时放弃原上游会话、用完整历史重建一个新会话，
// 让客户端会话（prompt_cache_key / 历史消息）继续无缝推进。

// chat413MaxAttempts 413 恢复最多尝试次数：首次请求 + 每一级压缩各重试一次。
var chat413MaxAttempts = len(chat413Budgets) + 1

type chat413Budget struct {
	maxMessageTokens int  // 单条消息 token 上限
	totalTokens      int  // 全部消息 token 上限
	freshConv        bool // 是否放弃现有上游会话、重建新会话
	fallback         bool // 重建时是否使用 FallbackMessages（完整历史）
	capPercent       int  // 占模型上下文上限的百分比（结合 totalTokens 取较小值）
}

// chat413Budgets 逐级收紧；attempt=0/1 保持原会话只压缩本轮消息，attempt=2/3 换新会话并携带压缩后的历史。
var chat413Budgets = []chat413Budget{
	{maxMessageTokens: 18000, totalTokens: 60000, freshConv: false, capPercent: 100},
	{maxMessageTokens: 12000, totalTokens: 40000, freshConv: false, capPercent: 70},
	{maxMessageTokens: 8000, totalTokens: 24000, freshConv: true, fallback: true, capPercent: 85},
	{maxMessageTokens: 4000, totalTokens: 12000, freshConv: true, fallback: true, capPercent: 40},
}

// isUpstreamPayloadTooLargeBody 判断上游响应体是否是「消息过长」类错误。
func isUpstreamPayloadTooLargeBody(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	text := string(body)
	lower := strings.ToLower(text)
	if strings.Contains(lower, "message_length_exceeds_limit") {
		return true
	}
	if strings.Contains(text, "消息过长") || strings.Contains(text, "内容过长") {
		return true
	}
	return strings.Contains(lower, "message too long") || strings.Contains(lower, "payload too large")
}

// isUpstreamPayloadTooLargeText 判断 prepare 阶段返回的 error 文本是否来自 413 消息过长。
func isUpstreamPayloadTooLargeText(errText string) bool {
	if errText == "" {
		return false
	}
	lower := strings.ToLower(errText)
	if !strings.Contains(lower, "413") {
		return false
	}
	return isUpstreamPayloadTooLargeBody([]byte(errText))
}

// isUpstreamUnusualActivityBody 判断上游 403 是否是 ChatGPT 风控的
// "Unusual activity has been detected from your device. Try again later. (<uuid>)"。
// 常见于连续超长请求（413 重试）后触发；此时换新会话并压缩上下文重试往往可以恢复。
func isUpstreamUnusualActivityBody(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	lower := strings.ToLower(string(body))
	return strings.Contains(lower, "unusual activity has been detected from your device") ||
		strings.Contains(string(body), "检测到异常活动")
}

// isUpstreamUnusualActivityText 判断 prepare 阶段错误文本是否来自风控 403。
func isUpstreamUnusualActivityText(errText string) bool {
	if errText == "" {
		return false
	}
	lower := strings.ToLower(errText)
	if !strings.Contains(lower, "403") {
		return false
	}
	return isUpstreamUnusualActivityBody([]byte(errText))
}

// effectiveChat413Budget 根据模型上下文窗口缩放压缩预算，保证重试内容真正低于上游上限。
// 例：gpt-6 的 context=34834 tokens，总预算最高约 29600 tokens；不再使用 60000/40000（必然再次 413）。
const compactionContextPercent = 78

func effectiveChat413Budget(chatReq *chat.Request, budget chat413Budget) (maxMessage, total int) {
	limit := modelContextWindowTokens(chatReq.Model)
	if limit <= 0 {
		limit = 32000
	}
	maxTotal := limit * compactionContextPercent / 100
	if maxTotal < 2048 {
		maxTotal = limit * 3 / 4
	}
	if maxTotal < 1024 {
		maxTotal = 1024
	}
	// 按模型上限占比与原预算取较小值：level0 最大，逐级收紧；换新会话的级别给足空间（85%）。
	total = budget.totalTokens
	percent := budget.capPercent
	if percent <= 0 {
		percent = 100
	}
	scaled := maxTotal * percent / 100
	if scaled < total {
		total = scaled
	}
	if total > maxTotal {
		total = maxTotal
	}
	if total < 512 {
		total = 512
	}
	maxMessage = budget.maxMessageTokens
	upper := total * 3 / 4
	if upper < 256 {
		upper = 256
	}
	if maxMessage > upper {
		maxMessage = upper
	}
	if maxMessage <= 0 {
		maxMessage = 512
	}
	return maxMessage, total
}

// outboundMessagesTokens 估算 chatReq 出站消息总 token 数（O(n) 粗估）。
func outboundMessagesTokens(messages []chat.Message) int {
	total := 0
	for _, m := range messages {
		total += chatMessageTokenSize(m)
	}
	return total
}

// proactiveContextCompaction 发送前主动按模型上下文上限压缩过长上下文，避免等到上游 413/403。
// 返回是否发生了压缩。
func proactiveContextCompaction(chatReq *chat.Request) bool {
	if chatReq == nil || len(chatReq.Messages) == 0 {
		return false
	}
	limit := modelContextWindowTokens(chatReq.Model)
	if limit <= 0 {
		return false
	}
	maxTotal := limit * compactionContextPercent / 100
	if outboundMessagesTokens(chatReq.Messages) <= maxTotal {
		return false
	}
	maxMessage := maxTotal / 2
	compacted, changed := compactChatMessages(chatReq.Messages, maxMessage, maxTotal)
	if !changed {
		return false
	}
	chatReq.Messages = compacted
	return true
}

// shouldSwitchToFreshConversation 判断 413 是否由上游历史会话本身过长引起：
// 出站新增消息已经很小（不超过上下文上限四分之一），但上游仍报消息过长 → 继续向旧会话发
// 任何消息都会 413，应直接丢弃旧 conversation_id，用压缩后的完整历史重建新会话。
func shouldSwitchToFreshConversation(chatReq *chat.Request) bool {
	if chatReq == nil || strings.TrimSpace(chatReq.ConversationId) == "" {
		return false
	}
	limit := modelContextWindowTokens(chatReq.Model)
	if limit <= 0 {
		limit = 32000
	}
	total := outboundMessagesTokens(chatReq.Messages)
	// 出站消息本身已在我们计算的上下文预算（上下文 * 78%）之内，上游仍报过长，
	// 只能是旧上游会话自身累积的上下文超限。当前预算内继续压缩也没用，直接换新会话。
	budget := limit * compactionContextPercent / 100
	if budget < 1024 {
		budget = 1024
	}
	return total <= budget
}

// applyChat413Compaction 按 level 压缩 chatReq；返回 true 表示出站内容已发生变化（可以重试）。
func applyChat413Compaction(chatReq *chat.Request, level int) bool {
	if chatReq == nil {
		return false
	}
	if level < 0 {
		level = 0
	}
	budget := chat413Budgets[len(chat413Budgets)-1]
	if level < len(chat413Budgets) {
		budget = chat413Budgets[level]
	}
	source := chatReq.Messages
	usedFallback := false
	if budget.freshConv && budget.fallback && len(chatReq.FallbackMessages) > 0 {
		source = chatReq.FallbackMessages
		usedFallback = true
	}
	maxMessage, totalTokens := effectiveChat413Budget(chatReq, budget)
	compacted, messagesChanged := compactChatMessages(source, maxMessage, totalTokens)
	changed := messagesChanged || usedFallback
	if budget.freshConv {
		if strings.TrimSpace(chatReq.ConversationId) != "" {
			changed = true
		}
		chatReq.ConversationId = ""
		chatReq.ParentMessageId = "client-created-root"
	}
	if messagesChanged || usedFallback {
		chatReq.Messages = compacted
	}
	return changed
}

// compactChatMessages 按 token 预算压缩消息：
//  1. 单条超长文本截断（保留头尾，插入省略标记）；
//  2. 总量仍超预算时，保留 system 指令与最近若干轮对话，丢弃更早的消息并加省略提示；
//  3. 最后一条消息永远保留（必要时截断），避免丢失本轮问题/工具结果。
func compactChatMessages(messages []chat.Message, maxMessageTokens, totalTokens int) ([]chat.Message, bool) {
	if len(messages) == 0 {
		return messages, false
	}
	if maxMessageTokens <= 0 {
		maxMessageTokens = 4000
	}
	if totalTokens <= 0 {
		totalTokens = 12000
	}
	work := make([]chat.Message, len(messages))
	copy(work, messages)
	changed := false
	for i := range work {
		if !isCompressibleChatMessage(work[i]) {
			continue
		}
		text := chatMessageText(work[i])
		if fastTextTokens(text) > maxMessageTokens {
			work[i].Content = chat.Content{ContentType: "text", Parts: []interface{}{truncateChatTextByTokens(text, maxMessageTokens)}}
			changed = true
		}
	}

	total := 0
	for i := range work {
		total += chatMessageTokenSize(work[i])
	}
	if total <= totalTokens {
		return work, changed
	}

	// 分离 system 消息与对话消息（保持 system 在最前）。
	systemMsgs := make([]chat.Message, 0, 2)
	conv := make([]chat.Message, 0, len(work))
	for _, m := range work {
		if strings.EqualFold(strings.TrimSpace(m.Author.Role), "system") {
			systemMsgs = append(systemMsgs, m)
		} else {
			conv = append(conv, m)
		}
	}
	systemBudget := totalTokens / 3
	systemUsed := 0
	for i := range systemMsgs {
		tokens := chatMessageTokenSize(systemMsgs[i])
		remaining := systemBudget - systemUsed
		if remaining < 256 {
			// system 指令过多：后面的 system 消息并入忽略（保留最前面的主指令）。
			systemMsgs = systemMsgs[:i]
			changed = true
			break
		}
		if tokens > remaining && isCompressibleChatMessage(systemMsgs[i]) {
			text := chatMessageText(systemMsgs[i])
			systemMsgs[i].Content = chat.Content{ContentType: "text", Parts: []interface{}{truncateChatTextByTokens(text, remaining)}}
			tokens = chatMessageTokenSize(systemMsgs[i])
			changed = true
		}
		systemUsed += tokens
	}

	remainingBudget := totalTokens - systemUsed
	if remainingBudget < 512 {
		remainingBudget = 512
	}
	// 从最新消息往前保留，直到预算用尽。
	keepStart := len(conv)
	used := 0
	for i := len(conv) - 1; i >= 0; i-- {
		size := chatMessageTokenSize(conv[i])
		if keepStart < len(conv) && used+size > remainingBudget {
			break
		}
		if keepStart == len(conv) {
			// 最后一条消息必须保留；超预算时截断。
			if size > remainingBudget && isCompressibleChatMessage(conv[i]) {
				conv[i].Content = chat.Content{ContentType: "text", Parts: []interface{}{truncateChatTextByTokens(chatMessageText(conv[i]), remainingBudget)}}
				size = chatMessageTokenSize(conv[i])
				changed = true
			}
		}
		used += size
		keepStart = i
	}
	// 避免保留的对话片段以 assistant 开头（缺少对应提问），往后跳过。
	for keepStart < len(conv)-1 && !strings.EqualFold(strings.TrimSpace(conv[keepStart].Author.Role), "user") {
		keepStart++
	}
	kept := conv[keepStart:]
	omitted := keepStart
	if omitted > 0 || changed || len(kept) < len(conv) {
		note := chat.Message{
			Author:  chat.Author{Role: "system"},
			Content: chat.Content{ContentType: "text", Parts: []interface{}{fmt.Sprintf("[chat2api] 为适配上游长度限制，已自动压缩上下文：省略更早的 %d 条消息，并对超长内容做了截断保留。", omitted)}},
		}
		out := make([]chat.Message, 0, len(systemMsgs)+1+len(kept))
		out = append(out, systemMsgs...)
		out = append(out, note)
		out = append(out, kept...)
		return out, true
	}
	out := make([]chat.Message, 0, len(systemMsgs)+len(kept))
	out = append(out, systemMsgs...)
	out = append(out, kept...)
	return out, changed || len(kept) < len(conv)
}

// isCompressibleChatMessage 判断消息是否为纯文本（可安全截断）；多模态消息（含图片）不截断内容。
func isCompressibleChatMessage(m chat.Message) bool {
	ct := strings.ToLower(strings.TrimSpace(m.Content.ContentType))
	if ct != "" && ct != "text" && ct != "input_text" && ct != "output_text" {
		return false
	}
	for _, part := range m.Content.Parts {
		switch v := part.(type) {
		case string:
		case map[string]interface{}:
			if v["text"] == nil {
				if _, hasImage := v["image_url"]; hasImage {
					return false
				}
				if _, hasType := v["type"]; hasType {
					typ := strings.ToLower(fmt.Sprint(v["type"]))
					if strings.Contains(typ, "image") || strings.Contains(typ, "asset") {
						return false
					}
				}
			}
		default:
			return false
		}
	}
	return true
}

// chatMessageText 提取消息的纯文本内容。
func chatMessageText(m chat.Message) string {
	texts := make([]string, 0, len(m.Content.Parts))
	for _, part := range m.Content.Parts {
		switch v := part.(type) {
		case string:
			texts = append(texts, v)
		case map[string]interface{}:
			if text, ok := v["text"].(string); ok {
				texts = append(texts, text)
			}
		}
	}
	return strings.Join(texts, "")
}

// chatMessageTokenSize 估算一条消息的 token 开销（文本用 tiktoken，多模态按固定开销）。
func chatMessageTokenSize(m chat.Message) int {
	size := 4
	ct := strings.ToLower(strings.TrimSpace(m.Content.ContentType))
	if ct != "" && ct != "text" && ct != "input_text" && ct != "output_text" {
		// 多模态消息：文本外还有图片等 part，按固定开销估算，避免被误认为很小。
		size += 1024
	}
	if text := chatMessageText(m); text != "" {
		size += fastTextTokens(text)
	}
	for _, part := range m.Content.Parts {
		if _, ok := part.(map[string]interface{}); ok {
			size += 256
		}
	}
	return size
}

// fastTextQuad 用 O(n) 粗估 token 数（单位：1/4 token）：ASCII 约 4 字符/token，非 ASCII 按 1 字/token（偏保守）。
// 不能用 tiktoken 对大文本逐条估算：实测 36 万字符耗时约 40s，会拖垮 413 恢复路径。
func fastTextQuad(text string) int64 {
	var units int64
	for _, r := range text {
		if r < 0x80 {
			units++
		} else {
			units += 4
		}
	}
	return units
}

// fastTextTokens 返回粗估 token 数（向上取整）。
func fastTextTokens(text string) int {
	if text == "" {
		return 0
	}
	units := fastTextQuad(text)
	return int((units + 3) / 4)
}

// truncateChatTextByTokens 按 token 预算截断文本：保留开头 2/3、结尾 1/3，中间插入截断说明。
func truncateChatTextByTokens(text string, maxTokens int) string {
	if text == "" || maxTokens <= 0 {
		return text
	}
	total := fastTextTokens(text)
	if total <= maxTokens {
		return text
	}
	markerFmt := "\n\n[... chat2api: 内容过长已自动截断，省略约 %d tokens（保留开头与结尾）...]\n\n"
	markerTokens := fastTextTokens(fmt.Sprintf(markerFmt, total-maxTokens))
	keepTokens := maxTokens - markerTokens
	if keepTokens < 64 {
		keepTokens = maxTokens / 2
		if keepTokens < 16 {
			keepTokens = 16
		}
	}
	headQuad := int64(keepTokens*2/3) * 4
	tailQuad := int64(keepTokens-keepTokens*2/3) * 4

	runes := []rune(text)
	headIdx, acc := 0, int64(0)
	for headIdx < len(runes) && acc < headQuad {
		acc += fastRuneQuad(runes[headIdx])
		headIdx++
	}
	tailIdx, acc := len(runes), int64(0)
	for tailIdx > headIdx && acc < tailQuad {
		tailIdx--
		acc += fastRuneQuad(runes[tailIdx])
	}
	if headIdx >= tailIdx {
		keep := maxTokens * 4 / maxInt(1, total) * len(runes) / 4
		if keep < 64 {
			keep = 64
		}
		if keep > len(runes) {
			keep = len(runes)
		}
		return string(runes[:keep])
	}
	return string(runes[:headIdx]) + fmt.Sprintf(markerFmt, total-maxTokens) + string(runes[tailIdx:])
}

// fastRuneQuad 返回单个字符的粗估 token 单位（4 单位 = 1 token）。
func fastRuneQuad(r rune) int64 {
	if r < 0x80 {
		return 1
	}
	return 4
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
