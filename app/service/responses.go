package service

import (
	"chat2api/app/common"
	"chat2api/app/platform"
	"chat2api/app/types/completions"
	"chat2api/app/types/responses"
	"chat2api/pkg/logx"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func Responses(c *gin.Context) {
	start := time.Now()
	bodyBytes, err := io.ReadAll(io.LimitReader(c.Request.Body, 32<<20))
	if err != nil || len(strings.TrimSpace(string(bodyBytes))) == 0 {
		common.ErrorResponse(c, http.StatusBadRequest, "Invalid parameter", nil)
		return
	}
	apiReq := &responses.ApiReq{}
	if err := json.Unmarshal(bodyBytes, apiReq); err != nil {
		common.ErrorResponse(c, http.StatusBadRequest, "Invalid parameter", nil)
		return
	}
	if !checkModelAllowed(c, apiReq.Model) {
		return
	}
	origInstructions := apiReq.Instructions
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
			status := upstreamErrorStatus(err)
			recordGatewayUsage(c, responses.NormalizeModel(apiReq.Model), "/v1/responses", apiReq.Stream, 0, 0, 0, 0, time.Since(start).Milliseconds(), status)
			common.ErrorResponse(c, status, "codex responses request failed", err.Error())
			return
		}
		if c.IsAborted() || c.Writer.Status() >= http.StatusBadRequest {
			return
		}
		recordImageUsage(c, apiReq.Model, 1, "/v1/responses", time.Since(start).Milliseconds())
		return
	}

	var rawReq []byte
	if kind != platform.ChatGPT {
		// 保留外部插件标准 OpenAI Responses 扩展字段（parallel_tool_calls / include / service_tier 等），且不注入 null tools/tool_choice
		var rawMap map[string]any
		if uerr := json.Unmarshal(bodyBytes, &rawMap); uerr == nil && rawMap != nil {
			if apiReq.Instructions != origInstructions {
				rawMap["instructions"] = apiReq.Instructions
			}
			rawMap["input"] = apiReq.Input
			rawReq, err = json.Marshal(rawMap)
		} else {
			rawReq, err = json.Marshal(apiReq)
		}
	} else {
		rawReq, err = json.Marshal(apiReq)
	}
	if err != nil {
		common.ErrorResponse(c, http.StatusBadRequest, "Invalid parameter", nil)
		return
	}

	seq := 0
	createdRespID := ""
	var emit func(responses.Event) error
	if apiReq.Stream {
		emit = func(ev responses.Event) error {
			if seq == 0 {
				c.Header("Content-Type", "text/event-stream")
				c.Header("Cache-Control", "no-cache")
				c.Header("Connection", "keep-alive")
				c.Header("X-Accel-Buffering", "no")
			}
			if createdRespID == "" {
				if ev.Response != nil && ev.Response.ID != "" {
					createdRespID = ev.Response.ID
				} else if ev.ResponseID != "" {
					createdRespID = ev.ResponseID
				}
			}
			ev.SequenceNumber = seq
			seq++
			_, werr := c.Writer.WriteString(responses.SSE(ev))
			if werr == nil {
				c.Writer.Flush()
			}
			return werr
		}
	}

	resp, err := executePlatformResponses(c.Request.Context(), c, kind, adapter, rawReq, platform.ExecutionOptions{
		ToolStreamMode: platform.ToolStreamBufferAndRetry,
		GinContext:     c,
	}, emit)
	if err != nil {
		logx.WithContext(c.Request.Context()).Error(err.Error())
		status := upstreamErrorStatus(err)
		if resp != nil && resp.Usage != nil && resp.Usage.OutputTokens > 0 {
			settleGatewayResponseUsage(c, responses.NormalizeModel(apiReq.Model), "/v1/responses", apiReq.Stream, resp, start, status)
		} else {
			recordGatewayUsage(c, responses.NormalizeModel(apiReq.Model), "/v1/responses", apiReq.Stream, 0, 0, 0, 0, time.Since(start).Milliseconds(), status)
		}
		if apiReq.Stream && seq > 0 {
			failID := createdRespID
			if failID == "" && resp != nil && resp.ID != "" {
				failID = resp.ID
			}
			if failID == "" {
				failID = responses.ResponseID()
			}
			failed := responses.FailedEvent(failID, apiReq.Model, time.Now().Unix(), "server_error", err.Error())
			failed.SequenceNumber = seq
			_, _ = c.Writer.WriteString(responses.SSE(failed))
			_, _ = c.Writer.WriteString("data: [DONE]\n\n")
			c.Writer.Flush()
			return
		}
		common.ErrorResponse(c, status, "", err.Error())
		return
	}
	if resp == nil || c.IsAborted() {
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

// attachResponseConversation 把上游 conversation_id / message_id / usage 写入响应，并按租户作用域缓存上下文映射。
func attachResponseConversation(tenantScope string, resp *responses.Response, result *chatResult, inputTokens int) {
	if resp == nil || result == nil {
		return
	}
	resp.ConversationID = result.ConversationId
	resp.MessageID = result.MessageId
	resp.Usage = buildResponseUsage(inputTokens, result)
	convStates.NoteScoped(tenantScope, result.ConversationId, result.MessageId)
	convStates.NoteResponseScoped(tenantScope, resp.ID, result.ConversationId, result.MessageId)
	if names := toolCallNames(result.ToolCalls); len(names) > 0 {
		convStates.NoteResponseCallNamesScoped(tenantScope, resp.ID, names)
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
	reasoningTokens := completions.CountTokens(result.Reasoning)
	outputTokens := reasoningTokens
	if len(result.ToolCalls) > 0 {
		outputTokens += completions.CountTokens(result.ToolContent)
		for _, tc := range result.ToolCalls {
			outputTokens += completions.CountTokens(tc.Function.Name) + completions.CountTokens(tc.Function.Arguments)
		}
	} else {
		outputTokens += completions.CountTokens(result.Content)
	}
	usage := &responses.ResponseUsage{
		InputTokens:  inputTokens,
		OutputTokens: outputTokens,
		TotalTokens:  inputTokens + outputTokens,
	}
	usage.OutputTokensDetails.ReasoningTokens = reasoningTokens
	return usage
}

var _ = strings.TrimSpace
