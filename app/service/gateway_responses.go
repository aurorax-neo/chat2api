package service

import (
	"chat2api/app/chatgpt_backend"
	"chat2api/app/common"
	"chat2api/app/platform"
	"chat2api/app/platform/chatgpt"
	"chat2api/app/store"
	"chat2api/app/types/chat"
	"chat2api/app/types/completions"
	"chat2api/app/types/responses"
	"chat2api/pkg/logx"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func init() {
	chatgpt.SetExecutor(executeChatGPTResponses, listChatGPTPlatformModels)
}

func listChatGPTPlatformModels(_ context.Context, _ *platform.Credentials) ([]platform.Model, error) {
	upstream := visibleUpstreamModels()
	out := make([]platform.Model, 0, len(upstream))
	for _, m := range upstream {
		out = append(out, platform.Model{
			ID:                m.Slug,
			DisplayName:       modelFullName(m.Slug, m),
			SupportsReasoning: true,
		})
	}
	return out, nil
}

// executeChatGPTResponses 将标准 Responses API 原始请求交由现有 ChatGPT Web 管线执行，
// 统一通过 emit 回调产出标准 Responses 事件（含 reasoning、text、function_call、usage），并返回最终 Response。
func executeChatGPTResponses(ctx context.Context, rawResponsesReq []byte, opts platform.ExecutionOptions, emit func(responses.Event) error) (*responses.Response, error) {
	c := opts.GinContext
	if c == nil {
		return nil, fmt.Errorf("gin context is required for chatgpt execution")
	}
	apiReq := &responses.ApiReq{}
	if err := json.Unmarshal(rawResponsesReq, apiReq); err != nil {
		return nil, fmt.Errorf("invalid responses request: %w", err)
	}
	compReq := &completions.ApiReq{
		Model:               responses.NormalizeModel(apiReq.Model),
		Stream:              apiReq.Stream,
		Messages:            completionMessagesFromResponse(apiReq),
		Tools:               completionToolsFromResponses(apiReq.Tools),
		ToolChoice:          completionToolChoiceFromResponses(apiReq.ToolChoice),
		Temperature:         apiReq.Temperature,
		TopP:                apiReq.TopP,
		Stop:                stopParamFromAny(apiReq.Stop),
		MaxTokens:           apiReq.MaxOutputTokens,
		MaxCompletionTokens: apiReq.MaxOutputTokens,
		User:                apiReq.User,
		Metadata:            apiReq.Metadata,
		Store:               apiReq.Store,
		ConversationId:      strings.TrimSpace(apiReq.ConversationID),
		ParentMessageId:     strings.TrimSpace(apiReq.ParentMessageID),
	}
	convScope := tenantAffinityScope(c, "convstate")
	if strings.TrimSpace(apiReq.PreviousResponseID) != "" {
		if convID, lastMsgID := convStates.LookupResponseScoped(convScope, apiReq.PreviousResponseID); convID != "" && compReq.ConversationId == "" {
			compReq.ConversationId = convID
			if compReq.ParentMessageId == "" {
				compReq.ParentMessageId = lastMsgID
			}
		}
		applyResponseCallNames(compReq.Messages, convStates.LookupCallNamesScoped(convScope, apiReq.PreviousResponseID))
	}
	if compReq.ConversationId != "" && convStates.IsOwnedByOtherTenant(convScope, compReq.ConversationId) {
		compReq.ConversationId = ""
		compReq.ParentMessageId = ""
	}
	if compReq.ConversationId != "" && compReq.ParentMessageId == "" {
		compReq.ParentMessageId = convStates.LastMessageIDScoped(convScope, compReq.ConversationId)
	}
	hydrateToolNamesFromMessages(compReq.Messages)
	originalMessages := append([]completions.ApiMessage(nil), compReq.Messages...)
	autoAffinity := strings.TrimSpace(compReq.ConversationId) == ""
	affinityScope := "responses"
	if opts.ToolStreamMode == platform.ToolStreamIncremental {
		affinityScope = "chat"
	}
	if cacheKey := strings.TrimSpace(apiReq.PromptCacheKey); cacheKey != "" {
		affinityScope = "responses:pc:" + cacheKey
	}
	affinityScope = tenantAffinityScope(c, affinityScope)
	var pinnedAccountID int64
	if autoAffinity {
		if rec, tail, ok := convAffinity.Lookup(affinityScope, originalMessages); ok {
			compReq.ConversationId = rec.conversationID
			compReq.ParentMessageId = rec.lastMessageID
			pinnedAccountID = rec.accountID
			compReq.Messages = append([]completions.ApiMessage(nil), originalMessages[tail:]...)
		}
	}
	if pinnedAccountID <= 0 && compReq.ConversationId != "" {
		pinnedAccountID = convStates.ConversationAccountIDScoped(convScope, compReq.ConversationId)
	}
	if pinnedAccountID > 0 && c != nil && c.Request != nil {
		c.Request = c.Request.WithContext(store.WithPreferredAccountID(c.Request.Context(), pinnedAccountID))
	}
	if apiReq.Text != nil && apiReq.Text.Format != nil {
		compReq.ResponseFormat = &completions.ResponseFormat{
			Type:       apiReq.Text.Format.Type,
			JSONSchema: apiReq.Text.Format.JSONSchema,
		}
	}
	if apiReq.Reasoning != nil {
		compReq.ReasoningEffort = apiReq.Reasoning.Effort
	}
	if len(compReq.Messages) == 0 {
		return nil, fmt.Errorf("input text is required")
	}
	if err := prepareFunctionCallingRequest(compReq); err != nil {
		return nil, err
	}
	if strings.TrimSpace(compReq.ConversationId) != "" {
		firstNonAssistant := 0
		for firstNonAssistant < len(compReq.Messages) && strings.TrimSpace(compReq.Messages[firstNonAssistant].Role) == "assistant" {
			firstNonAssistant++
		}
		if firstNonAssistant > 0 && firstNonAssistant < len(compReq.Messages) {
			compReq.Messages = compReq.Messages[firstNonAssistant:]
		}
	}
	chatReq := completions.BuildChatRequest(compReq)
	if chatReq.Model == "" {
		return nil, fmt.Errorf("model is unsupported")
	}
	// 亲和命中时 compReq.Messages 只剩本轮 tail；上游若返回 413 消息过长，需要用完整历史
	// 重建新会话并压缩。这里预先构造对应完整历史的 chat.Message 列表作为回退素材。
	if autoAffinity && len(compReq.Messages) < len(originalMessages) {
		fallbackReq := *compReq
		fallbackReq.ConversationId = ""
		fallbackReq.ParentMessageId = "client-created-root"
		fallbackReq.Messages = append([]completions.ApiMessage(nil), originalMessages...)
		if fbErr := prepareFunctionCallingRequest(&fallbackReq); fbErr == nil {
			chatReq.FallbackMessages = completions.BuildChatRequest(&fallbackReq).Messages
		}
	}
	inputTokens := completions.CountMessagesTokens(originalMessages)

	// 流式模式
	if apiReq.Stream && emit != nil {
		return executeChatGPTResponsesStream(c, compReq, chatReq, originalMessages, autoAffinity, affinityScope, inputTokens, opts.ToolStreamMode, emit)
	}

	// 非流式模式：复用完整对话循环（含自动 continue 与工具解析）
	compReq.Stream = false
	result, err := runChatCompletionConversation(c, compReq, chatReq)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, nil
	}
	accID := gatewayAccountID(c)
	if autoAffinity {
		convAffinity.SaveWithAccount(affinityScope, originalMessages, result.ConversationId, result.MessageId, accID)
	}
	convStates.NoteWithAccountScoped(convScope, result.ConversationId, result.MessageId, accID)
	return buildResponsesFromChatResult(convScope, compReq.Model, result, inputTokens), nil
}

func buildResponsesFromChatResult(convScope, model string, result *chatResult, inputTokens int) *responses.Response {
	responseID := responses.ResponseID()
	created := time.Now().Unix()
	output := make([]responses.OutputItem, 0, 3)
	if result.Reasoning != "" {
		output = append(output, responses.ReasoningOutputItem("rs_"+responseID[len("resp_"):], result.Reasoning, "completed"))
	}
	if len(result.ToolCalls) > 0 {
		if result.ToolContent != "" {
			output = append(output, responses.TextOutputItem(responses.MessageID(), result.ToolContent, "completed"))
		}
		for _, tc := range result.ToolCalls {
			output = append(output, responses.FunctionCallOutputItem(responses.MessageID(), tc.ID, tc.Function.Name, tc.Function.Arguments, "completed"))
		}
	} else {
		output = append(output, responses.TextOutputItem(responses.MessageID(), result.Content, "completed"))
	}
	var resp *responses.Response
	if result.FinishReason == "length" && len(result.ToolCalls) == 0 {
		resp = responses.IncompleteEvent(responseID, model, created, "max_output_tokens", output).Response
	} else {
		resp = responses.CompletedEvent(responseID, model, created, output).Response
	}
	attachResponseConversation(convScope, resp, result, inputTokens)
	return resp
}

// executeChatGPTResponsesStream 统一在 ChatGPT Web 上游上执行流式请求并发射标准 Responses 事件。
func executeChatGPTResponsesStream(
	c *gin.Context,
	apiReq *completions.ApiReq,
	chatReq *chat.Request,
	originalMessages []completions.ApiMessage,
	autoAffinity bool,
	affinityScope string,
	inputTokens int,
	toolMode platform.ToolStreamMode,
	emit func(responses.Event) error,
) (*responses.Response, error) {
	resp, backend, err := sendChatRequest(c, chatReq)
	if backend != nil {
		setGatewayAccountID(c, backend.StoreAccountID)
		defer backend.Release()
	}
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if handleResponseErrorWithAccount(c, resp, backend.AccAuth, backend.StoreAccountID, apiReq.Model, true) {
		return nil, nil
	}

	responseID := responses.ResponseID()
	created := time.Now().Unix()
	model := apiReq.Model
	buildPartialResp := func(res *chatResult, contentFallback, reasoningFallback string) *responses.Response {
		snap := &chatResult{}
		if res != nil {
			*snap = *res
		}
		if snap.Content == "" && contentFallback != "" {
			snap.Content = contentFallback
		}
		if snap.Reasoning == "" && reasoningFallback != "" {
			snap.Reasoning = reasoningFallback
		}
		partial := responses.IncompleteEvent(responseID, model, created, "stream_interrupted", nil).Response
		partial.ConversationID = snap.ConversationId
		partial.MessageID = snap.MessageId
		partial.Usage = buildResponseUsage(inputTokens, snap)
		return partial
	}
	if err := emit(responses.CreatedEvent(responseID, model, created)); err != nil {
		return buildPartialResp(nil, "", ""), err
	}
	if err := emit(responses.InProgressEvent(responseID, model, created)); err != nil {
		return buildPartialResp(nil, "", ""), err
	}

	// 策略 1：/v1/responses + tools -> 保留 Codex 拒答重试缓冲模式（ToolStreamBufferAndRetry）
	if toolMode == platform.ToolStreamBufferAndRetry && completions.HasTools(apiReq) {
		res, completed, err := streamChatGPTToolsBufferAndRetry(c, apiReq, backend, resp, responseID, model, created, inputTokens, emit)
		if err != nil {
			if completed == nil {
				completed = buildPartialResp(res, "", "")
			}
			return completed, err
		}
		if res != nil {
			if autoAffinity {
				convAffinity.SaveWithAccount(affinityScope, originalMessages, res.ConversationId, res.MessageId, backend.StoreAccountID)
			}
			backend.NoteConversation(res.ConversationId)
			convStates.NoteWithAccountScoped(tenantAffinityScope(c, "convstate"), res.ConversationId, res.MessageId, backend.StoreAccountID)
			backend.AsyncSentinelPing(res.ConversationId, res.MessageId)
		}
		return completed, nil
	}

	// 策略 2：增量流式模式（无 tools 的 /v1/responses 以及全部 /v1/chat/completions，保留 MAX_CONTINUE_COUNT 自动续写）
	messageItemID := responses.MessageID()
	reasoningItemID := "rs_" + responseID[len("resp_"):]
	reasoningStarted := false
	reasoningClosed := false
	messageStarted := false
	messageIndex := 0
	var reasoningBuf strings.Builder
	var textBuf strings.Builder
	var aggregated *chatResult

	closeReasoningIfNeeded := func() error {
		if !reasoningStarted || reasoningClosed {
			return nil
		}
		reasoningClosed = true
		rText := reasoningBuf.String()
		if err := emit(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_text.done", ResponseID: responseID, ItemID: reasoningItemID, OutputIndex: 0, SummaryIndex: responses.IntPtr(0), Text: rText}); err != nil {
			return err
		}
		part := responses.ContentPart{Type: "summary_text", Text: rText, Annotations: []interface{}{}}
		if err := emit(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_part.done", ResponseID: responseID, ItemID: reasoningItemID, OutputIndex: 0, SummaryIndex: responses.IntPtr(0), Part: &part}); err != nil {
			return err
		}
		item := responses.ReasoningOutputItem(reasoningItemID, rText, "completed")
		return emit(responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: responseID, ItemID: reasoningItemID, OutputIndex: 0, Item: &item})
	}

	startMessageIfNeeded := func() error {
		if messageStarted {
			return nil
		}
		if err := closeReasoningIfNeeded(); err != nil {
			return err
		}
		messageStarted = true
		if reasoningStarted {
			messageIndex = 1
		}
		item := responses.TextOutputItemStarted(messageItemID)
		if err := emit(responses.OutputItemAddedEvent(responseID, messageIndex, &item)); err != nil {
			return err
		}
		part := responses.ContentPart{Type: "output_text", Text: "", Annotations: []interface{}{}}
		return emit(responses.ContentPartAddedEvent(responseID, messageItemID, messageIndex, 0, part))
	}

	remaining := 1
	if toolMode == platform.ToolStreamIncremental {
		remaining = maxContinueCount()
		if remaining <= 0 {
			remaining = 1
		}
	}
	hasTools := completions.HasTools(apiReq)
	currentResp := resp
	defer func() {
		if currentResp != nil && currentResp != resp && currentResp.Body != nil {
			_ = currentResp.Body.Close()
		}
	}()
	for round := 0; round < remaining; round++ {
		var detector *completions.StreamToolDetector
		if hasTools {
			detector = completions.NewStreamToolDetector(completions.ToolifyTriggerSignal)
		}
		partRes, streamErr := handleChatStreamWithBackend(currentResp, backend, func(event chatStreamEvent) error {
			if event.IsReasoning {
				if event.ReasoningDelta == "" {
					return nil
				}
				if !reasoningStarted {
					reasoningStarted = true
					item := responses.ReasoningOutputItem(reasoningItemID, "", "in_progress")
					if err := emit(responses.OutputItemAddedEvent(responseID, 0, &item)); err != nil {
						return err
					}
					part := responses.ContentPart{Type: "summary_text", Text: "", Annotations: []interface{}{}}
					if err := emit(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_part.added", ResponseID: responseID, ItemID: reasoningItemID, OutputIndex: 0, SummaryIndex: responses.IntPtr(0), Part: &part}); err != nil {
						return err
					}
				}
				reasoningBuf.WriteString(event.ReasoningDelta)
				return emit(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_text.delta", ResponseID: responseID, ItemID: reasoningItemID, OutputIndex: 0, SummaryIndex: responses.IntPtr(0), Delta: event.ReasoningDelta})
			}
			delta := event.Delta
			if delta == "" {
				return nil
			}
			if detector != nil {
				if detector.State() == "tool_parsing" {
					detector.AppendParsing(delta)
					if detector.HasCompleteToolBlock() {
						calls := detector.Finalize()
						if len(calls) > 0 && completions.ValidateParsedToolCalls(calls, apiReq.Tools) == nil {
							event.Result.ToolCalls = completions.ToolCallsFromParsed(calls, false)
							event.Result.ToolContent = completions.ToolCallPrefixText(textBuf.String())
							event.Result.FinishReason = "tool_calls"
						}
						return errToolCallsStreamFinished
					}
					return nil
				}
				detected, safeContent := detector.ProcessChunk(delta)
				delta = safeContent
				if detected && delta == "" {
					return nil
				}
			}
			if delta == "" {
				return nil
			}
			if err := startMessageIfNeeded(); err != nil {
				return err
			}
			textBuf.WriteString(delta)
			return emit(responses.Event{EventID: responses.EventID(), Type: "response.output_text.delta", ResponseID: responseID, ItemID: messageItemID, OutputIndex: messageIndex, ContentIndex: 0, Delta: delta})
		})
		if streamErr != nil && streamErr != errToolCallsStreamFinished {
			return buildPartialResp(partRes, textBuf.String(), reasoningBuf.String()), streamErr
		}
		if partRes == nil {
			partRes = &chatResult{}
		}
		if detector != nil && detector.State() == "tool_parsing" && len(partRes.ToolCalls) == 0 {
			if !detector.HasCompleteToolBlock() {
				detector.AppendParsing("</function_call>\n</function_calls>")
			}
			if calls := detector.Finalize(); len(calls) > 0 && completions.ValidateParsedToolCalls(calls, apiReq.Tools) == nil {
				partRes.ToolCalls = completions.ToolCallsFromParsed(calls, false)
				partRes.ToolContent = completions.ToolCallPrefixText(textBuf.String())
				partRes.FinishReason = "tool_calls"
			}
		}
		if aggregated == nil {
			aggregated = partRes
		} else {
			aggregated.Content += partRes.Content
			if partRes.Reasoning != "" {
				aggregated.Reasoning += partRes.Reasoning
			}
			if partRes.ConversationId != "" {
				aggregated.ConversationId = partRes.ConversationId
			}
			if partRes.MessageId != "" {
				aggregated.MessageId = partRes.MessageId
			}
			if partRes.FinishReason != "" {
				aggregated.FinishReason = partRes.FinishReason
			}
			if len(partRes.ToolCalls) > 0 {
				aggregated.ToolCalls = partRes.ToolCalls
				aggregated.ToolContent = partRes.ToolContent
			}
		}
		if len(aggregated.ToolCalls) > 0 || aggregated.FinishReason != "length" || round == remaining-1 || aggregated.ConversationId == "" || aggregated.MessageId == "" {
			break
		}
		applyContinueRequest(chatReq, aggregated.ConversationId, aggregated.MessageId)
		nextResp, nextErr := sendChatRequestWithBackend(backend, chatReq)
		if nextErr != nil || nextResp == nil || nextResp.StatusCode != http.StatusOK {
			if nextResp != nil && nextResp.Body != nil {
				_ = nextResp.Body.Close()
			}
			break
		}
		if currentResp != resp && currentResp.Body != nil {
			_ = currentResp.Body.Close()
		}
		currentResp = nextResp
		aggregated.FinishReason = ""
	}

	if aggregated == nil {
		aggregated = &chatResult{}
	}
	aggregated.Content = textBuf.String()
	aggregated.Reasoning = reasoningBuf.String()

	if err := closeReasoningIfNeeded(); err != nil {
		return buildPartialResp(aggregated, aggregated.Content, aggregated.Reasoning), err
	}
	output := make([]responses.OutputItem, 0, 4)
	if reasoningStarted {
		output = append(output, responses.ReasoningOutputItem(reasoningItemID, aggregated.Reasoning, "completed"))
	}
	nextOutIdx := len(output)
	if messageStarted || len(aggregated.ToolCalls) == 0 {
		if !messageStarted {
			if err := startMessageIfNeeded(); err != nil {
				return buildPartialResp(aggregated, aggregated.Content, aggregated.Reasoning), err
			}
		}
		if err := emit(responses.Event{EventID: responses.EventID(), Type: "response.output_text.done", ResponseID: responseID, ItemID: messageItemID, OutputIndex: messageIndex, ContentIndex: 0, Text: aggregated.Content}); err != nil {
			return buildPartialResp(aggregated, aggregated.Content, aggregated.Reasoning), err
		}
		donePart := responses.ContentPart{Type: "output_text", Text: aggregated.Content, Annotations: []interface{}{}}
		if err := emit(responses.ContentPartDoneEvent(responseID, messageItemID, messageIndex, 0, donePart)); err != nil {
			return buildPartialResp(aggregated, aggregated.Content, aggregated.Reasoning), err
		}
		msgItem := responses.TextOutputItem(messageItemID, aggregated.Content, "completed")
		if err := emit(responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: responseID, ItemID: messageItemID, OutputIndex: messageIndex, Item: &msgItem}); err != nil {
			return buildPartialResp(aggregated, aggregated.Content, aggregated.Reasoning), err
		}
		output = append(output, msgItem)
		nextOutIdx = messageIndex + 1
	}
	for i, tc := range aggregated.ToolCalls {
		outIdx := nextOutIdx + i
		fcID := responses.MessageID()
		inProg := responses.FunctionCallOutputItem(fcID, tc.ID, tc.Function.Name, "", "in_progress")
		if err := emit(responses.OutputItemAddedEvent(responseID, outIdx, &inProg)); err != nil {
			return buildPartialResp(aggregated, aggregated.Content, aggregated.Reasoning), err
		}
		if err := emit(responses.Event{EventID: responses.EventID(), Type: "response.function_call_arguments.delta", ResponseID: responseID, ItemID: fcID, OutputIndex: outIdx, Delta: tc.Function.Arguments}); err != nil {
			return buildPartialResp(aggregated, aggregated.Content, aggregated.Reasoning), err
		}
		if err := emit(responses.Event{EventID: responses.EventID(), Type: "response.function_call_arguments.done", ResponseID: responseID, ItemID: fcID, OutputIndex: outIdx, Arguments: tc.Function.Arguments}); err != nil {
			return buildPartialResp(aggregated, aggregated.Content, aggregated.Reasoning), err
		}
		doneItem := responses.FunctionCallOutputItem(fcID, tc.ID, tc.Function.Name, tc.Function.Arguments, "completed")
		if err := emit(responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: responseID, ItemID: fcID, OutputIndex: outIdx, Item: &doneItem}); err != nil {
			return buildPartialResp(aggregated, aggregated.Content, aggregated.Reasoning), err
		}
		output = append(output, doneItem)
	}

	var terminalEvent responses.Event
	if aggregated.FinishReason == "length" && len(aggregated.ToolCalls) == 0 {
		terminalEvent = responses.IncompleteEvent(responseID, model, created, "max_output_tokens", output)
	} else {
		terminalEvent = responses.CompletedEvent(responseID, model, created, output)
	}
	convScope := tenantAffinityScope(c, "convstate")
	attachResponseConversation(convScope, terminalEvent.Response, aggregated, inputTokens)
	if err := emit(terminalEvent); err != nil {
		return terminalEvent.Response, err
	}
	if autoAffinity {
		convAffinity.SaveWithAccount(affinityScope, originalMessages, aggregated.ConversationId, aggregated.MessageId, backend.StoreAccountID)
	}
	backend.NoteConversation(aggregated.ConversationId)
	convStates.NoteWithAccountScoped(convScope, aggregated.ConversationId, aggregated.MessageId, backend.StoreAccountID)
	backend.AsyncSentinelPing(aggregated.ConversationId, aggregated.MessageId)
	return terminalEvent.Response, nil
}

func streamChatGPTToolsBufferAndRetry(
	c *gin.Context,
	apiReq *completions.ApiReq,
	backend *chatgpt_backend.Client,
	resp *http.Response,
	responseID, model string,
	created int64,
	inputTokens int,
	emit func(responses.Event) error,
) (*chatResult, *responses.Response, error) {
	currentResp := resp
	currentBackend := backend
	defer func() {
		if currentResp != nil && currentResp != resp && currentResp.Body != nil {
			_ = currentResp.Body.Close()
		}
	}()
	var result *chatResult
	const maxToolAttempts = 3
	for attempt := 0; attempt < maxToolAttempts; attempt++ {
		detector := completions.NewStreamToolDetector(completions.ToolifyTriggerSignal)
		var textBuf, reasoningBuf strings.Builder
		var streamErr error
		result, streamErr = handleChatStreamWithBackend(currentResp, currentBackend, func(event chatStreamEvent) error {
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
			_, content := detector.ProcessChunk(event.Delta)
			if content != "" {
				textBuf.WriteString(content)
			}
			return nil
		})
		if streamErr != nil && streamErr != errToolCallsStreamFinished {
			if result == nil {
				result = &chatResult{}
			}
			if result.Content == "" {
				result.Content = textBuf.String()
			}
			if result.Reasoning == "" {
				result.Reasoning = reasoningBuf.String()
			}
			return result, nil, streamErr
		}
		if result == nil {
			result = &chatResult{}
		}
		if r := reasoningBuf.String(); r != "" {
			result.Reasoning = r
		}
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
		brokenToolAttempt := detector.State() == "tool_parsing" && len(result.ToolCalls) == 0
		placeholderReply := (attempt > 0 || apiReq.HasToolResults) && looksLikePlaceholderReply(result.Content)
		if attempt < maxToolAttempts-1 && (looksLikeToolRefusal(result.Content) || result.UsedInternalTool || brokenToolAttempt || placeholderReply) {
			if currentResp != nil && currentResp.Body != nil {
				_ = currentResp.Body.Close()
				currentResp = nil
			}
			// 复用同一 currentBackend 续聊重试，确保同一 conversation_id 不会在多账号池中漂移到其它账号导致 404。
			retryReq := buildToolRetryChatRequest(apiReq, result)
			retryChatReq := completions.BuildChatRequest(retryReq)
			applyChatTargetDefaults(currentBackend, retryChatReq)
			nextResp, err := sendChatRequestRecoveringTooLarge(c, currentBackend, retryChatReq)
			if err != nil || nextResp == nil {
				break
			}
			if nextResp.StatusCode != http.StatusOK {
				body, _ := io.ReadAll(io.LimitReader(nextResp.Body, 4096))
				_ = nextResp.Body.Close()
				logx.WithContext(c.Request.Context()).Warnf("tool retry upstream status=%d body=%s", nextResp.StatusCode, string(body))
				break
			}
			currentResp = nextResp
			continue
		}
		break
	}
	if result == nil {
		result = &chatResult{}
	}

	output := make([]responses.OutputItem, 0, 4)
	idx := 0
	if result.Reasoning != "" {
		rsID := "rs_" + responseID[len("resp_"):]
		started := responses.ReasoningOutputItem(rsID, "", "in_progress")
		if err := emit(responses.OutputItemAddedEvent(responseID, idx, &started)); err != nil {
			return result, nil, err
		}
		part := responses.ContentPart{Type: "summary_text", Text: "", Annotations: []interface{}{}}
		if err := emit(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_part.added", ResponseID: responseID, ItemID: rsID, OutputIndex: idx, SummaryIndex: responses.IntPtr(0), Part: &part}); err != nil {
			return result, nil, err
		}
		if err := emit(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_text.delta", ResponseID: responseID, ItemID: rsID, OutputIndex: idx, SummaryIndex: responses.IntPtr(0), Delta: result.Reasoning}); err != nil {
			return result, nil, err
		}
		if err := emit(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_text.done", ResponseID: responseID, ItemID: rsID, OutputIndex: idx, SummaryIndex: responses.IntPtr(0), Text: result.Reasoning}); err != nil {
			return result, nil, err
		}
		donePart := responses.ContentPart{Type: "summary_text", Text: result.Reasoning, Annotations: []interface{}{}}
		if err := emit(responses.Event{EventID: responses.EventID(), Type: "response.reasoning_summary_part.done", ResponseID: responseID, ItemID: rsID, OutputIndex: idx, SummaryIndex: responses.IntPtr(0), Part: &donePart}); err != nil {
			return result, nil, err
		}
		completedItem := responses.ReasoningOutputItem(rsID, result.Reasoning, "completed")
		if err := emit(responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: responseID, ItemID: rsID, OutputIndex: idx, Item: &completedItem}); err != nil {
			return result, nil, err
		}
		output = append(output, completedItem)
		idx++
	}
	if len(result.ToolCalls) > 0 {
		if strings.TrimSpace(result.ToolContent) != "" {
			msgID := responses.MessageID()
			started := responses.TextOutputItemStarted(msgID)
			_ = emit(responses.OutputItemAddedEvent(responseID, idx, &started))
			addedPart := responses.ContentPart{Type: "output_text", Text: "", Annotations: []interface{}{}}
			_ = emit(responses.ContentPartAddedEvent(responseID, msgID, idx, 0, addedPart))
			_ = emit(responses.Event{EventID: responses.EventID(), Type: "response.output_text.delta", ResponseID: responseID, ItemID: msgID, OutputIndex: idx, ContentIndex: 0, Delta: result.ToolContent})
			_ = emit(responses.Event{EventID: responses.EventID(), Type: "response.output_text.done", ResponseID: responseID, ItemID: msgID, OutputIndex: idx, ContentIndex: 0, Text: result.ToolContent})
			donePart := responses.ContentPart{Type: "output_text", Text: result.ToolContent, Annotations: []interface{}{}}
			_ = emit(responses.ContentPartDoneEvent(responseID, msgID, idx, 0, donePart))
			msgItem := responses.TextOutputItem(msgID, result.ToolContent, "completed")
			_ = emit(responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: responseID, ItemID: msgID, OutputIndex: idx, Item: &msgItem})
			output = append(output, msgItem)
			idx++
		}
		for _, tc := range result.ToolCalls {
			fcID := responses.MessageID()
			inProg := responses.FunctionCallOutputItem(fcID, tc.ID, tc.Function.Name, "", "in_progress")
			if err := emit(responses.OutputItemAddedEvent(responseID, idx, &inProg)); err != nil {
				return result, nil, err
			}
			_ = emit(responses.Event{EventID: responses.EventID(), Type: "response.function_call_arguments.delta", ResponseID: responseID, ItemID: fcID, OutputIndex: idx, Delta: tc.Function.Arguments})
			_ = emit(responses.Event{EventID: responses.EventID(), Type: "response.function_call_arguments.done", ResponseID: responseID, ItemID: fcID, OutputIndex: idx, Arguments: tc.Function.Arguments})
			done := responses.FunctionCallOutputItem(fcID, tc.ID, tc.Function.Name, tc.Function.Arguments, "completed")
			if err := emit(responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: responseID, ItemID: fcID, OutputIndex: idx, Item: &done}); err != nil {
				return result, nil, err
			}
			output = append(output, done)
			idx++
		}
	} else if result.Content != "" {
		msgID := responses.MessageID()
		started := responses.TextOutputItemStarted(msgID)
		_ = emit(responses.OutputItemAddedEvent(responseID, idx, &started))
		addedPart := responses.ContentPart{Type: "output_text", Text: "", Annotations: []interface{}{}}
		_ = emit(responses.ContentPartAddedEvent(responseID, msgID, idx, 0, addedPart))
		_ = emit(responses.Event{EventID: responses.EventID(), Type: "response.output_text.delta", ResponseID: responseID, ItemID: msgID, OutputIndex: idx, ContentIndex: 0, Delta: result.Content})
		_ = emit(responses.Event{EventID: responses.EventID(), Type: "response.output_text.done", ResponseID: responseID, ItemID: msgID, OutputIndex: idx, ContentIndex: 0, Text: result.Content})
		donePart := responses.ContentPart{Type: "output_text", Text: result.Content, Annotations: []interface{}{}}
		_ = emit(responses.ContentPartDoneEvent(responseID, msgID, idx, 0, donePart))
		msgItem := responses.TextOutputItem(msgID, result.Content, "completed")
		_ = emit(responses.Event{EventID: responses.EventID(), Type: "response.output_item.done", ResponseID: responseID, ItemID: msgID, OutputIndex: idx, Item: &msgItem})
		output = append(output, msgItem)
	}
	var compEv responses.Event
	if result.FinishReason == "length" && len(result.ToolCalls) == 0 {
		compEv = responses.IncompleteEvent(responseID, model, created, "max_output_tokens", output)
	} else {
		compEv = responses.CompletedEvent(responseID, model, created, output)
	}
	attachResponseConversation(tenantAffinityScope(c, "convstate"), compEv.Response, result, inputTokens)
	if err := emit(compEv); err != nil {
		return result, compEv.Response, err
	}
	return result, compEv.Response, nil
}

// resolveActivePlatformAdapter 解析请求对应平台适配器（内置 chatgpt 或已启用外部插件；未安装/已停用平台返回 501）。
func resolveActivePlatformAdapter(c *gin.Context) (platform.Kind, platform.Adapter, bool) {
	kind := requestPlatform(c)
	adapter := platform.GetAdapter(kind)
	if adapter == nil {
		common.ErrorResponse(c, http.StatusNotImplemented, fmt.Sprintf("platform %q is not enabled or plugin is not installed", kind), nil)
		return kind, nil, false
	}
	return kind, adapter, true
}

func settleGatewayResponseUsage(c *gin.Context, model, path string, stream bool, resp *responses.Response, start time.Time, statusCode int) {
	if c == nil || resp == nil {
		return
	}
	inTok, outTok, reasonTok := 0, 0, 0
	if resp.Usage != nil {
		inTok = resp.Usage.InputTokens
		outTok = resp.Usage.OutputTokens
		reasonTok = resp.Usage.OutputTokensDetails.ReasoningTokens
	}
	recordGatewayUsage(c, model, path, stream, inTok, outTok, reasonTok, 0, time.Since(start).Milliseconds(), statusCode)
}

func stopParamFromAny(raw interface{}) *completions.StopParam {
	switch v := raw.(type) {
	case nil:
		return nil
	case string:
		if v == "" {
			return nil
		}
		return &completions.StopParam{Values: []string{v}}
	case []string:
		if len(v) == 0 {
			return nil
		}
		return &completions.StopParam{Values: append([]string(nil), v...)}
	case []interface{}:
		vals := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				vals = append(vals, s)
			}
		}
		if len(vals) == 0 {
			return nil
		}
		return &completions.StopParam{Values: vals}
	}
	return nil
}

func hydrateToolNamesFromMessages(messages []completions.ApiMessage) {
	if len(messages) == 0 {
		return
	}
	callNames := make(map[string]string)
	for _, msg := range messages {
		for _, tc := range msg.ToolCalls {
			if id := strings.TrimSpace(tc.ID); id != "" && strings.TrimSpace(tc.Function.Name) != "" {
				callNames[id] = strings.TrimSpace(tc.Function.Name)
			}
		}
	}
	if len(callNames) == 0 {
		return
	}
	for i := range messages {
		if strings.TrimSpace(messages[i].Role) == "tool" && strings.TrimSpace(messages[i].Name) == "" {
			if name := callNames[strings.TrimSpace(messages[i].ToolCallID)]; name != "" {
				messages[i].Name = name
			}
		}
	}
}

var _ = store.StatusActive
