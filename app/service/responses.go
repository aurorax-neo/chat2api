package service

import (
	"chat2api/app/common"
	"chat2api/app/platform"
	"chat2api/app/types/completions"
	"chat2api/app/types/responses"
	"chat2api/pkg/logx"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func Responses(c *gin.Context) {
	start := time.Now()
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
	kind, adapter, ok := resolveActivePlatformAdapter(c)
	if !ok {
		return
	}
	if kind == platform.ChatGPT && hasResponsesImageGenerationTool(apiReq) {
		if err := runCodexImageResponses(c, apiReq); err != nil {
			logx.WithContext(c.Request.Context()).Error(err.Error())
			common.ErrorResponse(c, upstreamErrorStatus(err), "codex responses request failed", err.Error())
			return
		}
		recordImageUsage(c, apiReq.Model, 1, "/v1/responses", time.Since(start).Milliseconds())
		return
	}

	rawReq, err := json.Marshal(apiReq)
	if err != nil {
		common.ErrorResponse(c, http.StatusBadRequest, "Invalid parameter", nil)
		return
	}

	seq := 0
	var emit func(responses.Event) error
	if apiReq.Stream {
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		c.Header("Connection", "keep-alive")
		c.Header("X-Accel-Buffering", "no")
		emit = func(ev responses.Event) error {
			ev.SequenceNumber = seq
			seq++
			_, werr := c.Writer.WriteString(responses.SSE(ev))
			if werr == nil {
				c.Writer.Flush()
			}
			return werr
		}
	}

	resp, err := adapter.ExecuteResponses(c.Request.Context(), rawReq, platform.ExecutionOptions{
		ToolStreamMode: platform.ToolStreamBufferAndRetry,
		GinContext:     c,
	}, emit)
	if err != nil {
		logx.WithContext(c.Request.Context()).Error(err.Error())
		if apiReq.Stream && seq > 0 {
			failed := responses.FailedEvent(responses.ResponseID(), apiReq.Model, time.Now().Unix(), "server_error", err.Error())
			failed.SequenceNumber = seq
			_, _ = c.Writer.WriteString(responses.SSE(failed))
			_, _ = c.Writer.WriteString("data: [DONE]\n\n")
			c.Writer.Flush()
			return
		}
		common.ErrorResponse(c, upstreamErrorStatus(err), "", err.Error())
		return
	}
	if resp == nil {
		return
	}
	settleGatewayResponseUsage(c, responses.NormalizeModel(apiReq.Model), "/v1/responses", apiReq.Stream, resp, start, http.StatusOK)
	if apiReq.Stream {
		_, _ = c.Writer.WriteString("data: [DONE]\n\n")
		c.Writer.Flush()
		return
	}
	c.JSON(http.StatusOK, resp)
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

var _ = strings.TrimSpace
