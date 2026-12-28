package service

import (
	"chat2api/app/common"
	"chat2api/app/types/completions"
	"chat2api/app/types/responses"
	"chat2api/pkg/logx"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func Responses(c *gin.Context) {
	apiReq := &responses.ApiReq{}
	if err := c.BindJSON(apiReq); err != nil {
		common.ErrorResponse(c, http.StatusBadRequest, "Invalid parameter", nil)
		return
	}
	if !checkModelAllowed(c, apiReq.Model) {
		return
	}
	if !applyResponsesRequestModeration(c, apiReq) {
		return
	}
	// 非 chatgpt 平台（预留口子）：按 API Key 分组平台路由到对应适配器。
	if dispatchPlatformResponses(c, apiReq) {
		return
	}
	if hasResponsesImageGenerationTool(apiReq) {
		if err := runCodexImageResponses(c, apiReq); err != nil {
			logx.WithContext(c.Request.Context()).Error(err.Error())
			common.ErrorResponse(c, upstreamErrorStatus(err), "codex responses request failed", err.Error())
		}
		return
	}
	compReq := &completions.ApiReq{
		Model:               responses.NormalizeModel(apiReq.Model),
		Stream:              apiReq.Stream,
		Messages:            completionMessagesFromResponse(apiReq),
		Tools:               completionToolsFromResponses(apiReq.Tools),
		ToolChoice:          completionToolChoiceFromResponses(apiReq.ToolChoice),
		Temperature:         apiReq.Temperature,
		TopP:                apiReq.TopP,
		MaxTokens:           apiReq.MaxOutputTokens,
		MaxCompletionTokens: apiReq.MaxOutputTokens,
		User:                apiReq.User,
		Metadata:            apiReq.Metadata,
		Store:               apiReq.Store,
		ConversationId:      strings.TrimSpace(apiReq.ConversationID),
		ParentMessageId:     strings.TrimSpace(apiReq.ParentMessageID),
	}
	// previous_response_id / conversation_id 续聊：复用上游会话上下文。
	if strings.TrimSpace(apiReq.PreviousResponseID) != "" {
		if convID, lastMsgID := convStates.LookupResponse(apiReq.PreviousResponseID); convID != "" && compReq.ConversationId == "" {
			compReq.ConversationId = convID
			if compReq.ParentMessageId == "" {
				compReq.ParentMessageId = lastMsgID
			}
		}
		applyResponseCallNames(compReq.Messages, convStates.LookupCallNames(apiReq.PreviousResponseID))
	}
	if compReq.ConversationId != "" && compReq.ParentMessageId == "" {
		compReq.ParentMessageId = convStates.LastMessageID(compReq.ConversationId)
	}
	// 标准 Responses 客户端（只回传完整 input、不传 conversation_id / previous_response_id）：
	// 命中会话亲和缓存时复用上游会话，只发送新增消息。
	originalMessages := append([]completions.ApiMessage(nil), compReq.Messages...)
	autoAffinity := strings.TrimSpace(compReq.ConversationId) == ""
	affinityScope := "responses"
	if cacheKey := strings.TrimSpace(apiReq.PromptCacheKey); cacheKey != "" {
		affinityScope = "responses:pc:" + cacheKey
	}
	if autoAffinity {
		if rec, tail, ok := convAffinity.Lookup(affinityScope, originalMessages); ok {
			compReq.ConversationId = rec.conversationID
			compReq.ParentMessageId = rec.lastMessageID
			compReq.Messages = append([]completions.ApiMessage(nil), originalMessages[tail:]...)
		}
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
		common.ErrorResponse(c, http.StatusBadRequest, "input text is required", nil)
		return
	}
	if err := prepareFunctionCallingRequest(compReq); err != nil {
		common.ErrorResponse(c, http.StatusBadRequest, err.Error(), nil)
		return
	}
	result, err := runResponsesTextChat(c, compReq, apiReq.Stream)
	if err != nil {
		logx.WithContext(c.Request.Context()).Error(err.Error())
		common.ErrorResponse(c, upstreamErrorStatus(err), "", err.Error())
		return
	}
	if result == nil {
		return
	}
	if autoAffinity {
		convAffinity.Save(affinityScope, originalMessages, result.ConversationId, result.MessageId)
	}
	if usage := buildResponseUsage(completions.CountMessagesTokens(originalMessages), result); usage != nil {
		recordStoreAPIKeyUsage(c, usage.TotalTokens)
	}
	if apiReq.Stream {
		return
	}
	responseID := responses.ResponseID()
	reasoningItem := func() []responses.OutputItem {
		if result.Reasoning == "" {
			return nil
		}
		return []responses.OutputItem{responses.ReasoningOutputItem("rs_"+responseID[len("resp_"):], result.Reasoning, "completed")}
	}
	if len(result.ToolCalls) > 0 {
		items := reasoningItem()
		if result.ToolContent != "" {
			items = append(items, responses.TextOutputItem(responses.MessageID(), result.ToolContent, "completed"))
		}
		for _, toolCall := range result.ToolCalls {
			items = append(items, responses.FunctionCallOutputItem(
				responses.MessageID(),
				toolCall.ID,
				toolCall.Function.Name,
				toolCall.Function.Arguments,
				"completed",
			))
		}
		completed := responses.CompletedEvent(responseID, compReq.Model, time.Now().Unix(), items).Response
		attachResponseConversation(completed, result, completions.CountMessagesTokens(originalMessages))
		c.JSON(http.StatusOK, completed)
		return
	}
	output := reasoningItem()
	output = append(output, responses.TextOutputItem(responses.MessageID(), result.Content, "completed"))
	completed := responses.CompletedEvent(responseID, compReq.Model, time.Now().Unix(), output).Response
	attachResponseConversation(completed, result, completions.CountMessagesTokens(originalMessages))
	c.JSON(http.StatusOK, completed)
}

// attachResponseConversation 把上游 conversation_id / message_id / usage 写入响应，并缓存上下文映射。
func attachResponseConversation(resp *responses.Response, result *chatResult, inputTokens int) {
	if resp == nil || result == nil {
		return
	}
	resp.ConversationID = result.ConversationId
	resp.MessageID = result.MessageId
	resp.Usage = buildResponseUsage(inputTokens, result)
	convStates.Note(result.ConversationId, result.MessageId)
	convStates.NoteResponse(resp.ID, result.ConversationId, result.MessageId)
	if names := toolCallNames(result.ToolCalls); len(names) > 0 {
		convStates.NoteResponseCallNames(resp.ID, names)
	}
}

// buildResponseUsage 估算 Responses API usage（tiktoken 计数，供 Codex 等客户端展示上下文用量）。
func buildResponseUsage(inputTokens int, result *chatResult) *responses.ResponseUsage {
	if result == nil {
		return nil
	}
	if inputTokens < 0 {
		inputTokens = 0
	}
	outputText := result.Content + result.Reasoning + result.ToolContent
	for _, tc := range result.ToolCalls {
		outputText += tc.Function.Name + tc.Function.Arguments
	}
	outputTokens := completions.CountTokens(outputText)
	usage := &responses.ResponseUsage{
		InputTokens:  inputTokens,
		OutputTokens: outputTokens,
		TotalTokens:  inputTokens + outputTokens,
	}
	usage.OutputTokensDetails.ReasoningTokens = completions.CountTokens(result.Reasoning)
	return usage
}
