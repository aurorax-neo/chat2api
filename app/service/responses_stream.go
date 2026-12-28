package service

import (
	"chat2api/app/types/completions"
	"chat2api/app/types/responses"
	"chat2api/pkg/logx"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func streamResponsesTextEvents(c *gin.Context, apiReq *completions.ApiReq, resp *http.Response) (*chatResult, error) {
	model := apiReq.Model
	inputTokens := completions.CountMessagesTokens(apiReq.Messages)
	c.Header("Content-Type", "text/event-stream")
	responseID := responses.ResponseID()
	messageItemID := responses.MessageID()
	reasoningItemID := "rs_" + responseID[len("resp_"):]
	created := time.Now().Unix()
	if _, err := c.Writer.WriteString(responses.SSE(responses.CreatedEvent(responseID, model, created))); err != nil {
		return nil, err
	}
	if _, err := c.Writer.WriteString(responses.SSE(responses.InProgressEvent(responseID, model, created))); err != nil {
		return nil, err
	}
	c.Writer.Flush()

	messageIndex := 0
	reasoningStarted := false
	messageStarted := false
	var reasoningBuf strings.Builder

	flushReasoningItem := func(reasoning string, inProgress bool) error {
		if !reasoningStarted {
			reasoningStarted = true
			item := responses.ReasoningOutputItem(reasoningItemID, "", "in_progress")
			if _, err := c.Writer.WriteString(responses.SSE(responses.OutputItemAddedEvent(responseID, 0, &item))); err != nil {
				return err
			}
			part := responses.ContentPart{Type: "summary_text", Text: "", Annotations: []interface{}{}}
			if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_part.added", ResponseID: responseID, ItemID: reasoningItemID, OutputIndex: 0, SummaryIndex: responses.IntPtr(0), Part: &part})); err != nil {
				return err
			}
		}
		if inProgress {
			return nil
		}
		if reasoning != "" {
			if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_text.delta", ResponseID: responseID, ItemID: reasoningItemID, OutputIndex: 0, SummaryIndex: responses.IntPtr(0), Delta: reasoning})); err != nil {
				return err
			}
		}
		if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_text.done", ResponseID: responseID, ItemID: reasoningItemID, OutputIndex: 0, SummaryIndex: responses.IntPtr(0), Text: reasoning})); err != nil {
			return err
		}
		part := responses.ContentPart{Type: "summary_text", Text: reasoning, Annotations: []interface{}{}}
		if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_part.done", ResponseID: responseID, ItemID: reasoningItemID, OutputIndex: 0, SummaryIndex: responses.IntPtr(0), Part: &part})); err != nil {
			return err
		}
		item := responses.ReasoningOutputItem(reasoningItemID, reasoning, "completed")
		if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: responseID, ItemID: reasoningItemID, OutputIndex: 0, Item: &item})); err != nil {
			return err
		}
		return nil
	}

	startMessageIfNeeded := func() error {
		if messageStarted {
			return nil
		}
		messageStarted = true
		if reasoningStarted {
			messageIndex = 1
		}
		item := responses.TextOutputItemStarted(messageItemID)
		if _, err := c.Writer.WriteString(responses.SSE(responses.OutputItemAddedEvent(responseID, messageIndex, &item))); err != nil {
			return err
		}
		part := responses.ContentPart{Type: "output_text", Text: "", Annotations: []interface{}{}}
		if _, err := c.Writer.WriteString(responses.SSE(responses.ContentPartAddedEvent(responseID, messageItemID, messageIndex, 0, part))); err != nil {
			return err
		}
		c.Writer.Flush()
		return nil
	}

	result, err := handleChatStream(resp, func(event chatStreamEvent) error {
		if event.IsReasoning {
			if event.ReasoningDelta == "" {
				return nil
			}
			if !reasoningStarted {
				if err := flushReasoningItem("", true); err != nil {
					return err
				}
				reasoningBuf.Reset()
			}
			reasoningBuf.WriteString(event.ReasoningDelta)
			if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_text.delta", ResponseID: responseID, ItemID: reasoningItemID, OutputIndex: 0, SummaryIndex: responses.IntPtr(0), Delta: event.ReasoningDelta})); err != nil {
				return err
			}
			c.Writer.Flush()
			return nil
		}
		if event.Delta == "" {
			return nil
		}
		if err := startMessageIfNeeded(); err != nil {
			return err
		}
		if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.output_text.delta", ResponseID: responseID, ItemID: messageItemID, OutputIndex: messageIndex, ContentIndex: 0, Delta: event.Delta})); err != nil {
			return err
		}
		c.Writer.Flush()
		return nil
	})
	if err != nil {
		return nil, err
	}
	reasoningText := reasoningBuf.String()
	if reasoningStarted || reasoningText != "" {
		if !reasoningStarted {
			if err := flushReasoningItem("", true); err != nil {
				return nil, err
			}
		}
		if err := flushReasoningItem(reasoningText, false); err != nil {
			return nil, err
		}
	}
	if !messageStarted {
		if err := startMessageIfNeeded(); err != nil {
			return nil, err
		}
	}
	if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.output_text.done", ResponseID: responseID, ItemID: messageItemID, OutputIndex: messageIndex, ContentIndex: 0, Text: result.Content})); err != nil {
		return nil, err
	}
	donePart := responses.ContentPart{Type: "output_text", Text: result.Content, Annotations: []interface{}{}}
	if _, err := c.Writer.WriteString(responses.SSE(responses.ContentPartDoneEvent(responseID, messageItemID, messageIndex, 0, donePart))); err != nil {
		return nil, err
	}
	completedItem := responses.TextOutputItem(messageItemID, result.Content, "completed")
	if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: responseID, ItemID: messageItemID, OutputIndex: messageIndex, Item: &completedItem})); err != nil {
		return nil, err
	}
	output := make([]responses.OutputItem, 0, 2)
	if reasoningStarted {
		output = append(output, responses.ReasoningOutputItem(reasoningItemID, reasoningText, "completed"))
	}
	output = append(output, completedItem)
	if err := writeResponsesCompletedEvent(c, responseID, model, created, output, result, inputTokens); err != nil {
		return nil, err
	}
	_, _ = c.Writer.WriteString("data: [DONE]\n\n")
	c.Writer.Flush()
	return result, nil
}

func streamResponsesFunctionCallingEvents(c *gin.Context, apiReq *completions.ApiReq, resp *http.Response) (*chatResult, error) {
	inputTokens := completions.CountMessagesTokens(apiReq.Messages)
	c.Header("Content-Type", "text/event-stream")
	responseID := responses.ResponseID()
	itemID := responses.MessageID()
	created := time.Now().Unix()
	if _, err := c.Writer.WriteString(responses.SSE(responses.CreatedEvent(responseID, apiReq.Model, created))); err != nil {
		return nil, err
	}
	if _, err := c.Writer.WriteString(responses.SSE(responses.InProgressEvent(responseID, apiReq.Model, created))); err != nil {
		return nil, err
	}
	c.Writer.Flush()

	currentResp := resp
	var result *chatResult
	const maxToolAttempts = 3
	for attempt := 0; attempt < maxToolAttempts; attempt++ {
		detector := completions.NewStreamToolDetector(completions.ToolifyTriggerSignal)
		var textBuf strings.Builder
		var reasoningBuf strings.Builder
		var streamErr error
		result, streamErr = handleChatStream(currentResp, func(event chatStreamEvent) error {
			if event.IsReasoning {
				if event.ReasoningDelta != "" {
					reasoningBuf.WriteString(event.ReasoningDelta)
				}
				return nil
			}
			if detector.State() == "tool_parsing" {
				detector.AppendParsing(event.Delta)
				if !detector.HasCompleteToolBlock() {
					return nil
				}
				calls := detector.Finalize()
				if len(calls) > 0 && completions.ValidateParsedToolCalls(calls, apiReq.Tools) == nil {
					event.Result.ToolCalls = completions.ToolCallsFromParsed(calls, false)
					event.Result.ToolContent = completions.ToolCallPrefixText(textBuf.String())
					event.Result.FinishReason = "tool_calls"
				}
				return errToolCallsStreamFinished
			}
			detected, content := detector.ProcessChunk(event.Delta)
			if content != "" {
				textBuf.WriteString(content)
			}
			if detected {
				return nil
			}
			return nil
		})
		if streamErr != nil && streamErr != errToolCallsStreamFinished {
			return nil, streamErr
		}
		if result == nil {
			result = &chatResult{}
		}
		if reasoning := reasoningBuf.String(); reasoning != "" {
			result.Reasoning = reasoning
		}
		// 流结束时如果刚检测到完整工具块还没在回调里 finalize，这里补齐。
		if detector.State() == "tool_parsing" && len(result.ToolCalls) == 0 {
			if !detector.HasCompleteToolBlock() {
				detector.AppendParsing("</function_call>\n</function_calls>")
			}
			if calls := detector.Finalize(); len(calls) > 0 && completions.ValidateParsedToolCalls(calls, apiReq.Tools) == nil {
				result.ToolCalls = completions.ToolCallsFromParsed(calls, false)
				result.ToolContent = completions.ToolCallPrefixText(textBuf.String())
				result.FinishReason = "tool_calls"
			}
		}
		if len(result.ToolCalls) > 0 {
			break
		}
		result.Content = textBuf.String()
		// 模型没有按 XML 协议发起工具调用而是“拒绝/声称无法调用工具”时，在同一会话里追加修正指令重试。
		if attempt < maxToolAttempts-1 && looksLikeToolRefusal(result.Content) {
			retryReq := buildToolRetryChatRequest(apiReq, result)
			nextResp, _, err := sendChatRequest(c, completions.BuildChatRequest(retryReq))
			if err != nil || nextResp == nil {
				break
			}
			if nextResp.StatusCode != http.StatusOK {
				// 重试轮上游报错：流式响应头已发出，不能再写 JSON 错误，直接把上一轮文本作为回答收尾。
				body, _ := io.ReadAll(io.LimitReader(nextResp.Body, 4096))
				_ = nextResp.Body.Close()
				logx.WithContext(c.Request.Context()).Warnf("tool retry upstream status=%d body=%s", nextResp.StatusCode, string(body))
				break
			}
			if currentResp != nil && currentResp.Body != nil {
				_ = currentResp.Body.Close()
			}
			currentResp = nextResp
			continue
		}
		break
	}
	if currentResp != nil && currentResp.Body != nil {
		currentResp.Body.Close()
	}
	if result == nil {
		result = &chatResult{}
	}

	prefixItems := make([]responses.OutputItem, 0, 2)
	startIndex := 0
	if result.Reasoning != "" {
		reasoningItemID := "rs_" + responseID[len("resp_"):]
		item, err := emitReasoningSummaryEvents(c, responseID, reasoningItemID, 0, result.Reasoning)
		if err != nil {
			return nil, err
		}
		prefixItems = append(prefixItems, item)
		startIndex = 1
	}
	if len(result.ToolCalls) > 0 {
		if strings.TrimSpace(result.ToolContent) != "" {
			// 工具调用前的说明文字作为 message item 输出。
			started := responses.TextOutputItemStarted(itemID)
			if _, err := c.Writer.WriteString(responses.SSE(responses.OutputItemAddedEvent(responseID, startIndex, &started))); err != nil {
				return nil, err
			}
			item, err := finishResponsesTextItem(c, responseID, itemID, startIndex, result.ToolContent)
			if err != nil {
				return nil, err
			}
			prefixItems = append(prefixItems, item)
			startIndex++
		}
		if err := writeResponsesToolCallEvents(c, responseID, apiReq.Model, created, result.ToolCalls, prefixItems, startIndex, result, inputTokens); err != nil {
			return nil, err
		}
		_, _ = c.Writer.WriteString("data: [DONE]\n\n")
		c.Writer.Flush()
		return result, nil
	}

	if result.Content != "" {
		started := responses.TextOutputItemStarted(itemID)
		if _, err := c.Writer.WriteString(responses.SSE(responses.OutputItemAddedEvent(responseID, startIndex, &started))); err != nil {
			return nil, err
		}
		if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.output_text.delta", ResponseID: responseID, ItemID: itemID, OutputIndex: startIndex, ContentIndex: 0, Delta: result.Content})); err != nil {
			return nil, err
		}
		completedItem, err := finishResponsesTextItem(c, responseID, itemID, startIndex, result.Content)
		if err != nil {
			return nil, err
		}
		prefixItems = append(prefixItems, completedItem)
		if err := writeResponsesCompletedEvent(c, responseID, apiReq.Model, created, prefixItems, result, inputTokens); err != nil {
			return nil, err
		}
	} else {
		if err := writeResponsesCompletedEvent(c, responseID, apiReq.Model, created, prefixItems, result, inputTokens); err != nil {
			return nil, err
		}
	}
	_, _ = c.Writer.WriteString("data: [DONE]\n\n")
	c.Writer.Flush()
	return result, nil
}

// emitReasoningSummaryEvents 写出 reasoning item 及其 summary_text 事件（Codex 展示思考摘要用）。
func emitReasoningSummaryEvents(c *gin.Context, responseID, itemID string, outputIndex int, text string) (responses.OutputItem, error) {
	started := responses.ReasoningOutputItem(itemID, "", "in_progress")
	if _, err := c.Writer.WriteString(responses.SSE(responses.OutputItemAddedEvent(responseID, outputIndex, &started))); err != nil {
		return responses.OutputItem{}, err
	}
	part := responses.ContentPart{Type: "summary_text", Text: "", Annotations: []interface{}{}}
	if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_part.added", ResponseID: responseID, ItemID: itemID, OutputIndex: outputIndex, SummaryIndex: responses.IntPtr(0), Part: &part})); err != nil {
		return responses.OutputItem{}, err
	}
	if text != "" {
		if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_text.delta", ResponseID: responseID, ItemID: itemID, OutputIndex: outputIndex, SummaryIndex: responses.IntPtr(0), Delta: text})); err != nil {
			return responses.OutputItem{}, err
		}
	}
	if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_text.done", ResponseID: responseID, ItemID: itemID, OutputIndex: outputIndex, SummaryIndex: responses.IntPtr(0), Text: text})); err != nil {
		return responses.OutputItem{}, err
	}
	donePart := responses.ContentPart{Type: "summary_text", Text: text, Annotations: []interface{}{}}
	if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_part.done", ResponseID: responseID, ItemID: itemID, OutputIndex: outputIndex, SummaryIndex: responses.IntPtr(0), Part: &donePart})); err != nil {
		return responses.OutputItem{}, err
	}
	completed := responses.ReasoningOutputItem(itemID, text, "completed")
	if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: responseID, ItemID: itemID, OutputIndex: outputIndex, Item: &completed})); err != nil {
		return responses.OutputItem{}, err
	}
	return completed, nil
}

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

// buildToolRetryChatRequest 在上一轮同一会话内追加一条强修正 user 消息，要求模型立刻按 XML 协议发起工具调用。
func buildToolRetryChatRequest(apiReq *completions.ApiReq, prev *chatResult) *completions.ApiReq {
	retry := *apiReq
	retry.Messages = nil
	prompt, _ := completions.BuildFunctionPrompt(apiReq.Tools, apiReq.ToolChoice)
	nudge := completions.BuildToolCallRetryNudge(apiReq.Tools)
	base := make([]completions.ApiMessage, 0, 2)
	if strings.TrimSpace(prompt) != "" {
		base = append(base, completions.ApiMessage{Role: "system", Content: prompt})
	}
	base = append(base, completions.ApiMessage{Role: "user", Content: nudge})
	if prev != nil && strings.TrimSpace(prev.ConversationId) != "" {
		retry.ConversationId = prev.ConversationId
		retry.ParentMessageId = strings.TrimSpace(prev.MessageId)
		retry.Messages = base
		return &retry
	}
	retry.Messages = append(append([]completions.ApiMessage(nil), apiReq.Messages...), base...)
	return &retry
}

func finishResponsesTextItem(c *gin.Context, responseID string, itemID string, outputIndex int, text string) (responses.OutputItem, error) {
	donePart := responses.ContentPart{Type: "output_text", Text: text, Annotations: []interface{}{}}
	if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.output_text.done", ResponseID: responseID, ItemID: itemID, OutputIndex: outputIndex, ContentIndex: 0, Text: text})); err != nil {
		return responses.OutputItem{}, err
	}
	if _, err := c.Writer.WriteString(responses.SSE(responses.ContentPartDoneEvent(responseID, itemID, outputIndex, 0, donePart))); err != nil {
		return responses.OutputItem{}, err
	}
	completedItem := responses.TextOutputItem(itemID, text, "completed")
	if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: responseID, OutputIndex: outputIndex, Item: &completedItem})); err != nil {
		return responses.OutputItem{}, err
	}
	return completedItem, nil
}

func writeResponsesToolCallEvents(c *gin.Context, responseID string, model string, created int64, toolCalls []completions.ToolCall, prefixItems []responses.OutputItem, startIndex int, result *chatResult, inputTokens int) error {
	output := make([]responses.OutputItem, 0, len(prefixItems)+len(toolCalls))
	output = append(output, prefixItems...)
	for i, toolCall := range toolCalls {
		outputIndex := startIndex + i
		itemID := responses.MessageID()
		item := responses.FunctionCallOutputItem(itemID, toolCall.ID, toolCall.Function.Name, "", "in_progress")
		if _, err := c.Writer.WriteString(responses.SSE(responses.OutputItemAddedEvent(responseID, outputIndex, &item))); err != nil {
			return err
		}
		if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.function_call_arguments.delta", ResponseID: responseID, ItemID: itemID, OutputIndex: outputIndex, Delta: toolCall.Function.Arguments})); err != nil {
			return err
		}
		if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.function_call_arguments.done", ResponseID: responseID, ItemID: itemID, OutputIndex: outputIndex, Arguments: toolCall.Function.Arguments})); err != nil {
			return err
		}
		completed := responses.FunctionCallOutputItem(itemID, toolCall.ID, toolCall.Function.Name, toolCall.Function.Arguments, "completed")
		if _, err := c.Writer.WriteString(responses.SSE(responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: responseID, OutputIndex: outputIndex, Item: &completed})); err != nil {
			return err
		}
		output = append(output, completed)
	}
	if err := writeResponsesCompletedEvent(c, responseID, model, created, output, result, inputTokens); err != nil {
		return err
	}
	c.Writer.Flush()
	return nil
}

// writeResponsesCompletedEvent 写出 response.completed 事件，并附带/缓存 conversation_id、message_id。
func writeResponsesCompletedEvent(c *gin.Context, responseID string, model string, created int64, output []responses.OutputItem, result *chatResult, inputTokens int) error {
	completed := responses.CompletedEvent(responseID, model, created, output).Response
	if result != nil {
		completed.ConversationID = result.ConversationId
		completed.MessageID = result.MessageId
		completed.Usage = buildResponseUsage(inputTokens, result)
		convStates.Note(result.ConversationId, result.MessageId)
		convStates.NoteResponse(responseID, result.ConversationId, result.MessageId)
		if names := toolCallNames(result.ToolCalls); len(names) > 0 {
			convStates.NoteResponseCallNames(responseID, names)
		}
	}
	_, err := c.Writer.WriteString(responses.SSE(responses.Event{Type: "response.completed", Response: completed}))
	return err
}
