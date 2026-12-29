package service

import (
	"bufio"
	"bytes"
	"chat2api/app/chatgpt_backend"
	"chat2api/app/common"
	"chat2api/app/platform"
	"chat2api/app/sseparser"
	"chat2api/app/translator"
	"chat2api/app/types/chat"
	"chat2api/app/types/completions"
	"chat2api/app/types/responses"
	"chat2api/pkg/logx"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

var errToolCallsStreamFinished = errors.New("tool calls stream finished")

func Completions(c *gin.Context) {
	start := time.Now()
	apiReq := &completions.ApiReq{}
	if err := c.BindJSON(apiReq); err != nil {
		common.ErrorResponse(c, http.StatusBadRequest, "Invalid parameter", nil)
		return
	}
	if !checkModelAllowed(c, apiReq.Model) {
		return
	}
	if moderated, okMod := applyRequestModeration(c, apiReq.Messages); !okMod {
		return
	} else {
		apiReq.Messages = moderated
	}
	kind, adapter, ok := resolveActivePlatformAdapter(c)
	if !ok {
		return
	}

	origReqJSON, err := json.Marshal(apiReq)
	if err != nil {
		common.ErrorResponse(c, http.StatusBadRequest, "Invalid parameter", nil)
		return
	}
	translatedReq, err := translator.TranslateRequest(translator.FormatOpenAIChat, translator.FormatOpenAIResponse, apiReq.Model, origReqJSON, apiReq.Stream)
	if err != nil {
		common.ErrorResponse(c, http.StatusBadRequest, err.Error(), nil)
		return
	}

	var transState any
	var emit func(responses.Event) error
	wroteStream := false
	if apiReq.Stream {
		emit = func(ev responses.Event) error {
			rawEv, merr := json.Marshal(ev)
			if merr != nil {
				return merr
			}
			chunks := translator.TranslateStream(c.Request.Context(), translator.FormatOpenAIResponse, translator.FormatOpenAIChat, apiReq.Model, origReqJSON, translatedReq, rawEv, &transState)
			for _, chunk := range chunks {
				if !wroteStream {
					c.Header("Content-Type", "text/event-stream")
					c.Header("Cache-Control", "no-cache")
					c.Header("Connection", "keep-alive")
					c.Header("X-Accel-Buffering", "no")
					wroteStream = true
				}
				if _, werr := c.Writer.Write(chunk); werr != nil {
					return werr
				}
			}
			if len(chunks) > 0 {
				c.Writer.Flush()
			}
			return nil
		}
	}

	resp, err := executePlatformResponses(c.Request.Context(), c, kind, adapter, translatedReq, platform.ExecutionOptions{
		ToolStreamMode: platform.ToolStreamIncremental,
		GinContext:     c,
	}, emit)
	if err != nil {
		logx.WithContext(c.Request.Context()).Error(err.Error())
		status := upstreamErrorStatus(err)
		if resp != nil && resp.Usage != nil && resp.Usage.OutputTokens > 0 {
			settleGatewayResponseUsage(c, apiReq.Model, "/v1/chat/completions", apiReq.Stream, resp, start, status)
		} else {
			recordGatewayUsage(c, apiReq.Model, "/v1/chat/completions", apiReq.Stream, 0, 0, 0, 0, time.Since(start).Milliseconds(), status)
		}
		if apiReq.Stream && wroteStream {
			_, _ = c.Writer.WriteString("data: [DONE]\n\n")
			c.Writer.Flush()
			return
		}
		common.ErrorResponse(c, status, "upstream request failed", err.Error())
		return
	}
	if resp == nil || c.IsAborted() {
		return
	}
	if resp.Status == "failed" {
		errMsg := "upstream model returned failed status"
		if m, ok := resp.Error.(map[string]any); ok {
			if msg, _ := m["message"].(string); strings.TrimSpace(msg) != "" {
				errMsg = strings.TrimSpace(msg)
			}
		}
		recordGatewayUsage(c, apiReq.Model, "/v1/chat/completions", apiReq.Stream, 0, 0, 0, 0, time.Since(start).Milliseconds(), http.StatusBadGateway)
		common.ErrorResponse(c, http.StatusBadGateway, "upstream request failed", errMsg)
		return
	}
	settleGatewayResponseUsage(c, apiReq.Model, "/v1/chat/completions", apiReq.Stream, resp, start, http.StatusOK)
	if apiReq.Stream {
		return
	}
	rawResp, _ := json.Marshal(resp)
	chatJSON := translator.TranslateNonStream(c.Request.Context(), translator.FormatOpenAIResponse, translator.FormatOpenAIChat, apiReq.Model, origReqJSON, translatedReq, rawResp, &transState)
	c.Data(http.StatusOK, "application/json; charset=utf-8", chatJSON)
}

func runChatCompletionConversation(c *gin.Context, apiReq *completions.ApiReq, chatReq *chat.Request) (*chatResult, error) {
	response, backend, err := sendChatRequest(c, chatReq)
	if backend != nil {
		setGatewayAccountID(c, backend.StoreAccountID)
		defer backend.Release()
	}
	if err != nil {
		return nil, err
	}
	defer func() {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
	}()
	if backend == nil {
		return nil, fmt.Errorf("backend client is nil")
	}
	if handleResponseErrorWithAccount(c, response, backend.AccAuth, backend.StoreAccountID, apiReq.Model, apiReq.Stream) {
		return nil, nil
	}

	var aggregated *chatResult
	remaining := maxContinueCount()
	if remaining <= 0 {
		remaining = 1
	}
	streamID := completions.GenerateCompletionID(29)
	for i := 0; i < remaining; i++ {
		streamPart := apiReq.Stream
		// continue 过程中 stream 需要持续写出 delta，但 stop/[DONE] 只在最后一轮写。
		writeTerminal := i == remaining-1
		part, err := handlerResponseWithOptions(c, apiReq, response, backend, streamPart, writeTerminal || !apiReq.Stream, streamID)
		if err != nil {
			return nil, err
		}
		if part == nil {
			return aggregated, nil
		}
		if aggregated == nil {
			aggregated = part
		} else {
			aggregated.Content += part.Content
			if part.Reasoning != "" {
				if aggregated.Reasoning != "" {
					aggregated.Reasoning += part.Reasoning
				} else {
					aggregated.Reasoning = part.Reasoning
				}
			}
			if part.ConversationId != "" {
				aggregated.ConversationId = part.ConversationId
			}
			if part.MessageId != "" {
				aggregated.MessageId = part.MessageId
			}
			if part.FinishReason != "" {
				aggregated.FinishReason = part.FinishReason
			}
			if len(part.ToolCalls) > 0 {
				aggregated.ToolCalls = part.ToolCalls
				aggregated.ToolContent = part.ToolContent
			}
		}
		// 工具调用或非 max_tokens 场景不自动 continue
		if len(aggregated.ToolCalls) > 0 || aggregated.FinishReason != "length" {
			if apiReq.Stream && !writeTerminal {
				// 提前结束时补写 stop/[DONE]
				_ = writeStreamTerminal(c, apiReq, streamID, aggregated)
			}
			break
		}
		if aggregated.ConversationId == "" || aggregated.MessageId == "" {
			break
		}
		if i == remaining-1 {
			break
		}
		applyContinueRequest(chatReq, aggregated.ConversationId, aggregated.MessageId)
		nextResp, err := sendChatRequestWithBackend(backend, chatReq)
		if err != nil {
			return aggregated, err
		}
		_ = response.Body.Close()
		response = nextResp
		if handleResponseErrorWithAccount(c, response, backend.AccAuth, backend.StoreAccountID, apiReq.Model, apiReq.Stream) {
			return nil, nil
		}
		// 自动 continue 后把 finish_reason 重置，等待新一轮结果
		aggregated.FinishReason = ""
	}
	if aggregated != nil && backend != nil {
		backend.NoteConversation(aggregated.ConversationId)
		convStates.NoteWithAccountScoped(tenantAffinityScope(c, "convstate"), aggregated.ConversationId, aggregated.MessageId, backend.StoreAccountID)
		backend.AsyncSentinelPing(aggregated.ConversationId, aggregated.MessageId)
	}
	return aggregated, nil
}

func prepareFunctionCallingRequest(apiReq *completions.ApiReq) error {
	completions.NormalizeLegacyFunctions(apiReq)
	hasTools := completions.HasTools(apiReq)
	apiReq.HasToolResults = completions.MessagesContainToolResults(apiReq.Messages)
	if completions.MessagesNeedPreprocess(apiReq.Messages) {
		processed, err := completions.PreprocessMessages(apiReq.Messages)
		if err != nil {
			return err
		}
		apiReq.Messages = processed
	}
	if !hasTools {
		return nil
	}
	// 续轮（已绑定上游会话）只发精简协议提醒；首轮/新会话必须注入完整工具模板。
	// 同时把提示/催促合并进最后一条 user 消息而不是追加新消息，控制上游消息数增长。
	// 注意：只有 ConversationId 非空才说明上游会话里已有完整模板；仅凭 HasToolResults 判断会漏模板。
	continuing := strings.TrimSpace(apiReq.ConversationId) != ""
	if continuing {
		if prompt := completions.BuildFunctionPromptContinuation(apiReq.Tools); prompt != "" {
			apiReq.Messages = completions.AppendInstructionToLastUserMessage(apiReq.Messages, prompt)
		}
	} else {
		prompt, err := completions.BuildFunctionPrompt(apiReq.Tools, apiReq.ToolChoice)
		if err != nil {
			return err
		}
		apiReq.Messages = completions.MergeSystemPrompt(apiReq.Messages, prompt)
	}
	if len(apiReq.Messages) > 0 {
		if nudge := completions.BuildToolCallNudge(apiReq.ToolChoice, apiReq.Tools, apiReq.Messages[len(apiReq.Messages)-1]); nudge != "" {
			apiReq.Messages = completions.AppendInstructionToLastUserMessage(apiReq.Messages, nudge)
		}
	}
	return nil
}

func handleResponseError(c *gin.Context, response *http.Response, accessToken string) bool {
	return handleResponseErrorWithAccount(c, response, accessToken, 0, "", false)
}

func handleResponseErrorWithAccount(c *gin.Context, response *http.Response, accessToken string, storeAccountID int64, model string, stream bool) bool {
	if response.StatusCode == http.StatusOK {
		return false
	}
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64*1024))
	if response.StatusCode == http.StatusTooManyRequests {
		canUseAt := rateLimitCanUseAt(response, body)
		cooldownBackendAccount(accessToken, storeAccountID, canUseAt)
		logx.WithContext(c.Request.Context()).Warnf("upstream rate limited, account=%d cooldown until %s, body=%s", storeAccountID, time.Unix(canUseAt, 0).Format("2006-01-02 15:04:05"), truncateLogBody(body))
	}
	if c != nil && c.Request != nil {
		recordGatewayUsage(c, model, c.Request.URL.Path, stream, 0, 0, 0, 0, 0, response.StatusCode)
	}
	var errorResponse map[string]interface{}
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&errorResponse); err != nil {
		common.ErrorResponse(c, response.StatusCode, "Unknown error", nil)
		return true
	}
	common.ErrorResponse(c, response.StatusCode, errorResponse["detail"], nil)
	return true
}

func truncateLogBody(body []byte) string {
	const maxLen = 1024
	text := strings.TrimSpace(string(body))
	if len(text) > maxLen {
		return text[:maxLen] + "..."
	}
	return text
}

// defaultRateLimitCooldown 上游 429 无 Retry-After/重置时间时的默认冷却时长。
// 实测上游页面提示「请稍后再试 10 分钟」，因此用 10 分钟而不是 1 小时。
const defaultRateLimitCooldown = 10 * time.Minute

func rateLimitCanUseAt(response *http.Response, body []byte) int64 {
	now := time.Now()
	if value := parseRetryAfter(response.Header.Get("Retry-After"), now); value > 0 {
		return value
	}
	if value := parseRateLimitBody(body, now); value > 0 {
		return value
	}
	return now.Add(defaultRateLimitCooldown).Unix()
}

func parseRetryAfter(value string, now time.Time) int64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		if seconds < 0 {
			seconds = 0
		}
		return now.Add(time.Duration(seconds) * time.Second).Unix()
	}
	if t, err := http.ParseTime(value); err == nil {
		return t.Unix()
	}
	return 0
}

func parseRateLimitBody(body []byte, now time.Time) int64 {
	if len(body) == 0 {
		return 0
	}
	var payload interface{}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&payload); err != nil {
		return 0
	}
	return findRateLimitTime(payload, now)
}

func findRateLimitTime(value interface{}, now time.Time) int64 {
	switch v := value.(type) {
	case map[string]interface{}:
		for _, key := range []string{"retry_after", "reset_after", "resets_after", "restore_at", "reset_at"} {
			if candidate, ok := v[key]; ok {
				if parsed := parseRateLimitValue(candidate, now); parsed > 0 {
					return parsed
				}
			}
		}
		for _, child := range v {
			if parsed := findRateLimitTime(child, now); parsed > 0 {
				return parsed
			}
		}
	case []interface{}:
		for _, child := range v {
			if parsed := findRateLimitTime(child, now); parsed > 0 {
				return parsed
			}
		}
	}
	return 0
}

func parseRateLimitValue(value interface{}, now time.Time) int64 {
	switch v := value.(type) {
	case json.Number:
		if seconds, err := v.Int64(); err == nil {
			return normalizeRateLimitUnix(seconds, now)
		}
		if f, err := v.Float64(); err == nil {
			return normalizeRateLimitUnix(int64(f), now)
		}
	case float64:
		return normalizeRateLimitUnix(int64(v), now)
	case string:
		return parseRateLimitString(v, now)
	}
	return 0
}

func normalizeRateLimitUnix(value int64, now time.Time) int64 {
	if value <= 0 {
		return 0
	}
	if value < 30*24*3600 {
		return now.Add(time.Duration(value) * time.Second).Unix()
	}
	return value
}

func parseRateLimitString(value string, now time.Time) int64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		return normalizeRateLimitUnix(seconds, now)
	}
	if duration, err := time.ParseDuration(value); err == nil {
		return now.Add(duration).Unix()
	}
	for _, layout := range []string{time.RFC3339, time.RFC3339Nano, time.DateTime, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.Unix()
		}
	}
	if t, err := http.ParseTime(value); err == nil {
		return t.Unix()
	}
	return 0
}

type chatResult struct {
	Content        string
	Reasoning      string
	ConversationId string
	MessageId      string
	FinishReason   string
	ToolCalls      []completions.ToolCall
	ToolContent    string
	// UpstreamModel / ModelAdjustments 记录上游实际选用的模型与降级调整（如 auto:smaller_model:reached_message_cap）。
	UpstreamModel    string
	ModelAdjustments []string
	// UsedInternalTool 表示本轮回复里模型尝试了 ChatGPT 内置工具（container.exec/python 等），
	// 而不是约定的 XML 工具协议；工具循环据此触发协议纠正重试。
	UsedInternalTool bool
}

type chatStreamEvent struct {
	Response       chat.Response
	Delta          string
	Text           string
	ReasoningDelta string
	IsFirstChunk   bool
	IsReasoning    bool
	Result         *chatResult
}

func handleChatStream(resp *http.Response, onEvent func(chatStreamEvent) error) (*chatResult, error) {
	return handleChatStreamWithBackend(resp, nil, onEvent)
}

func handleChatStreamWithBackend(resp *http.Response, backend *chatgpt_backend.Client, onEvent func(chatStreamEvent) error) (*chatResult, error) {
	rawReader := bufio.NewReader(resp.Body)
	body := io.Reader(rawReader)
	if resp != nil && resp.Header != nil && strings.Contains(strings.ToLower(resp.Header.Get("Content-Encoding")), "gzip") {
		if magic, peekErr := rawReader.Peek(2); peekErr == nil && len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
			if zr, gzErr := gzip.NewReader(rawReader); gzErr == nil {
				defer zr.Close()
				body = zr
			}
		}
	}
	reader := bufio.NewReader(body)
	channels := make(map[int]*streamTextChannel)
	idToChannel := make(map[string]int)
	defaultC := 0
	canonicalC := -1
	canonicalID := ""
	markerSeen := false
	lastUpdatedC := -1
	handoffTopicID := ""
	readingWebsocket := false
	isFirstChunk := true
	previousText := ""
	previousReasoning := ""
	lastAssistantID := ""
	summaryReasoning := ""
	emittedThoughts := make(map[string]bool)
	result := &chatResult{}
	var wsCloser io.ReadCloser
	defer func() {
		if wsCloser != nil {
			_ = wsCloser.Close()
		}
	}()

	citeStates := make(map[int]*sseparser.CiteState)
	getCiteState := func(c int) *sseparser.CiteState {
		st, ok := citeStates[c]
		if !ok {
			st = sseparser.NewCiteState()
			citeStates[c] = st
		}
		return st
	}
	var citePipeline sseparser.CiteStreamPipeline
	lastCiteChannel := -1
	emittedText := ""
	var lastChatResp chat.Response

	getChannel := func(c int) *streamTextChannel {
		ch, ok := channels[c]
		if !ok {
			ch = &streamTextChannel{index: c}
			channels[c] = ch
		}
		return ch
	}

	tryWebsocketHandoff := func() bool {
		// 对齐 GPT2api: 上游思考（extended/max）可能在流结束（[DONE]）或 EOF 时把后续内容
		// 通过 WebSocket 交付（server_ste_metadata.turn_exchange_id / stream_handoff）。
		// 当前还没有任何可见正文时切到 WebSocket 订阅 topic 继续读取，否则会丢掉整段思维链/正文。
		if readingWebsocket || handoffTopicID == "" || previousText != "" || backend == nil {
			return false
		}
		wsReader, wsErr := openChatWebsocketHandoff(backend, handoffTopicID)
		if wsErr != nil || wsReader == nil {
			return false
		}
		wsCloser = wsReader
		reader = bufio.NewReader(wsReader)
		readingWebsocket = true
		return true
	}
	for {
		line, err := readBoundedSSELine(reader, maxGatewaySSELineBytes)
		if err != nil {
			if err == io.EOF && len(line) == 0 {
				if tryWebsocketHandoff() {
					continue
				}
				break
			}
			if err != io.EOF {
				return nil, err
			}
		}
		trimmedLine := strings.TrimSpace(line)
		if debugSSEEnabled() {
			debugAppendSSELine(line)
		}
		if !strings.HasPrefix(trimmedLine, "data:") {
			continue
		}
		// 一行里可能拼了多个 data 载荷（上游偶发无换行拼接），按 JSON 边界拆开逐个处理。
		outerDone := false
		for _, payload := range splitSSEDataPayloads(strings.TrimPrefix(trimmedLine, "data:")) {
			payload = strings.TrimSpace(payload)
			if payload == "" {
				continue
			}
			if strings.HasPrefix(payload, "[DONE]") {
				outerDone = true
				break
			}
			if topicID, skip := handoffTopicFromPayload(payload); skip {
				if topicID != "" {
					handoffTopicID = topicID
				}
				continue
			}
			if shouldSkipInternalToolOutput(payload) {
				continue
			}
			var rawEvent map[string]interface{}
			_ = json.Unmarshal([]byte(payload), &rawEvent)
			var chatResp chat.Response
			if err := json.Unmarshal([]byte(payload), &chatResp); err != nil {
				continue
			}
			if len(rawEvent) > 0 {
				evChannel := defaultC
				if value, ok := rawEvent["c"]; ok {
					switch n := value.(type) {
					case float64:
						evChannel = int(n)
					case json.Number:
						if parsed, perr := n.Int64(); perr == nil {
							evChannel = int(parsed)
						}
					}
				}
				getCiteState(evChannel).ApplyEvent(rawEvent)
			}
			if chatResp.Error != nil {
				return nil, fmt.Errorf("chatgpt error: %v", chatResp.Error)
			}
			if chatResp.ConversationId != "" {
				result.ConversationId = chatResp.ConversationId
			}
			eventType := strings.TrimSpace(responseStringValue(rawEvent["type"], ""))
			if eventType == "server_ste_metadata" {
				if md := responseMapValue(rawEvent["metadata"]); len(md) > 0 {
					if slug := strings.TrimSpace(responseStringValue(md["model_slug"], "")); slug != "" {
						result.UpstreamModel = slug
					}
				}
			}
			if eventType == "message_marker" {
				// 上游用 message_marker 标记最终展示消息（user_visible_token / final_channel_token / last_token）。
				// 该消息 id 对应 merged 消息 channel，作为最终回答的 message id 与 parent_message_id。
				marker := strings.TrimSpace(responseStringValue(rawEvent["marker"], ""))
				markerMessageID := strings.TrimSpace(responseStringValue(rawEvent["message_id"], ""))
				if markerMessageID != "" && (marker == "user_visible_token" || marker == "final_channel_token" || marker == "last_token") {
					canonicalID = markerMessageID
					markerSeen = true
					result.MessageId = markerMessageID
					if c, ok := idToChannel[markerMessageID]; ok {
						canonicalC = c
					}
				}
				continue
			}

			c := defaultC
			if value, ok := rawEvent["c"]; ok {
				switch n := value.(type) {
				case float64:
					c = int(n)
					defaultC = c
				case json.Number:
					if parsed, perr := n.Int64(); perr == nil {
						c = int(parsed)
						defaultC = c
					}
				}
			}

			if reason := extractPatchFinishReason(rawEvent); reason != "" {
				result.FinishReason = normalizeFinishReason(reason)
			}
			if chatResp.Message.Metadata.FinishDetails != nil {
				result.FinishReason = normalizeFinishReason(chatResp.Message.Metadata.FinishDetails.Type)
			}

			eventUpdatedText := false
			thoughtEvent := false
			if message := snapshotMessageFromEvent(rawEvent); len(message) > 0 {
				role := strings.TrimSpace(responseStringValue(responseMapValue(message["author"])["role"], ""))
				msgID := strings.TrimSpace(responseStringValue(message["id"], ""))
				msgChannel := strings.TrimSpace(responseStringValue(message["channel"], ""))
				ch := getChannel(c)
				ch.channel = msgChannel
				captureUpstreamModelMeta(result, message)
				if isInternalToolMessage(role, message) {
					result.UsedInternalTool = true
				}
				if role == "assistant" && msgID != "" {
					lastAssistantID = msgID
					idToChannel[msgID] = c
					if markerSeen && msgID == canonicalID {
						canonicalC = c
					}
				}
				if role == "assistant" && !isThinkingPreambleMessage(message) {
					if text, ok := streamTextFromAssistantMessage(message); ok {
						ch.messageID = msgID
						ch.role = role
						ch.text = text
						if msgChannel != "commentary" && msgChannel != "analysis" {
							lastUpdatedC = c
						}
						eventUpdatedText = true
					} else if summary, ok := reasoningSummaryFromAssistantMessage(message); ok && summary != "" {
						// 上游 free 账号的思维链正文会被隐藏（reasoning_recap_type=hide_all / analysis 消息缺失），
						// 但仍会下发 thoughts 摘要（如“检查并改进现有网页文件”）。把这些摘要作为 reasoning 输出。
						key := msgID + "|" + summary
						if !emittedThoughts[key] {
							emittedThoughts[key] = true
							if summaryReasoning != "" {
								summaryReasoning += "\n"
							}
							summaryReasoning += summary
							result.Reasoning = combineReasoning(previousReasoning, summaryReasoning)
							if onEvent != nil {
								event := chatStreamEvent{
									Response:       chatResp,
									ReasoningDelta: summary,
									Text:           previousText,
									IsFirstChunk:   isFirstChunk,
									IsReasoning:    true,
									Result:         result,
								}
								fillChatResponseMeta(&event.Response, result)
								if err := onEvent(event); err != nil {
									result.Content = previousText
									result.Reasoning = combineReasoning(previousReasoning, summaryReasoning)
									return result, err
								}
							}
							isFirstChunk = false
							thoughtEvent = true
						}
					}
				}
			} else {
				ch := getChannel(c)
				if patchChannel := extractStreamChannel(rawEvent); patchChannel != "" {
					ch.channel = patchChannel
				}
				if next, ok := applyAssistantTextPatch(rawEvent, ch.text); ok && next != ch.text {
					ch.text = next
					if ch.channel != "commentary" && ch.channel != "analysis" {
						lastUpdatedC = c
					}
					eventUpdatedText = true
				}
				if thoughtSummary := extractThoughtsPatchText(rawEvent); thoughtSummary != "" {
					key := fmt.Sprintf("patch-thought|%d|%s", c, thoughtSummary)
					if !emittedThoughts[key] {
						emittedThoughts[key] = true
						if summaryReasoning != "" {
							summaryReasoning += "\n"
						}
						summaryReasoning += thoughtSummary
						result.Reasoning = combineReasoning(previousReasoning, summaryReasoning)
						if onEvent != nil {
							event := chatStreamEvent{
								Response:       chatResp,
								ReasoningDelta: thoughtSummary,
								Text:           previousText,
								IsFirstChunk:   isFirstChunk,
								IsReasoning:    true,
								Result:         result,
							}
							fillChatResponseMeta(&event.Response, result)
							if err := onEvent(event); err != nil {
								result.Content = previousText
								result.Reasoning = combineReasoning(previousReasoning, summaryReasoning)
								return result, err
							}
						}
						isFirstChunk = false
						thoughtEvent = true
					}
				}
			}
			if thoughtEvent {
				continue
			}
			curCh := getChannel(c)
			if curCh.channel == "commentary" {
				// 思考前导/过程说明（commentary channel）不进入用户可见正文（对齐 GPT2api）。
				continue
			}
			if curCh.channel == "analysis" {
				// 思维链 channel：独立累积该消息槽 c 自身的 reasoning，不混入正文且不粘滞污染后续正式回复槽。
				reasonText := sanitizeInternalMarkup(normalizeEscapedContent(curCh.text))
				delta := completions.DeltaText(reasonText, previousReasoning)
				if strings.HasPrefix(previousReasoning, reasonText) && reasonText != previousReasoning {
					delta = ""
				}
				if !eventUpdatedText && !isFirstChunk {
					continue
				}
				if !isFirstChunk && delta == "" {
					continue
				}
				previousReasoning = reasonText
				result.Reasoning = combineReasoning(previousReasoning, summaryReasoning)
				if onEvent != nil {
					event := chatStreamEvent{
						Response:       chatResp,
						ReasoningDelta: delta,
						Text:           previousText,
						IsFirstChunk:   isFirstChunk,
						IsReasoning:    true,
						Result:         result,
					}
					fillChatResponseMeta(&event.Response, result)
					if err := onEvent(event); err != nil {
						result.Content = previousText
						result.Reasoning = combineReasoning(previousReasoning, summaryReasoning)
						return result, err
					}
				}
				isFirstChunk = false
				continue
			}

			// 决定当前用于展示的 channel：优先 marker 指向的规范消息；尚未确定时使用最近更新的文本 channel。
			displayC := -1
			if canonicalC >= 0 {
				displayC = canonicalC
			} else if !markerSeen && lastUpdatedC >= 0 {
				displayC = lastUpdatedC
			}
			if displayC < 0 {
				continue
			}
			displayCh, ok := channels[displayC]
			if !ok || displayCh.channel == "commentary" || displayCh.channel == "analysis" {
				continue
			}

			text := sanitizeInternalMarkup(normalizeEscapedContent(displayCh.text))
			if text == previousText {
				continue
			}
			if strings.HasPrefix(previousText, text) {
				// channel 切换/回退导致展示文本暂时变短：不重发，避免重复内容。
				continue
			}
			rawDelta := completions.DeltaText(text, previousText)
			if !isFirstChunk && rawDelta == "" {
				continue
			}
			if lastCiteChannel != displayC {
				// 展示 channel 切换时重置引用 hold-back 缓冲，避免把上一条消息的残留输出到新消息。
				citePipeline = sseparser.CiteStreamPipeline{}
				lastCiteChannel = displayC
			}
			citeState := getCiteState(displayC)
			delta := citePipeline.Feed(citeState.Alts, rawDelta)
			previousText = text
			if delta == "" {
				// 标记未闭合 / alt 未到：hold-back 暂存，不发空 chunk（保留 isFirstChunk 以便 role 随首个可见 delta 发出）。
				continue
			}
			lastChatResp = chatResp
			emittedText += delta
			result.Content = emittedText
			if onEvent != nil {
				event := chatStreamEvent{
					Response:     chatResp,
					Delta:        delta,
					Text:         emittedText,
					IsFirstChunk: isFirstChunk,
					Result:       result,
				}
				fillChatResponseMeta(&event.Response, result)
				if err := onEvent(event); err != nil {
					result.Content = emittedText
					result.Reasoning = combineReasoning(previousReasoning, summaryReasoning)
					return result, err
				}
			}
			isFirstChunk = false
		}
		if outerDone {
			if tryWebsocketHandoff() {
				continue
			}
			break
		}
	}

	// 冲刷引用 hold-back 缓冲：无 alt 的残留标记删除，有 alt 的替换为链接。
	if lastCiteChannel >= 0 {
		if tail := citePipeline.Flush(getCiteState(lastCiteChannel).Alts); tail != "" {
			emittedText += tail
			if onEvent != nil {
				event := chatStreamEvent{
					Response:     lastChatResp,
					Delta:        tail,
					Text:         emittedText,
					IsFirstChunk: false,
					Result:       result,
				}
				fillChatResponseMeta(&event.Response, result)
				if err := onEvent(event); err != nil {
					result.Content = emittedText
					result.Reasoning = combineReasoning(previousReasoning, summaryReasoning)
					return result, err
				}
			}
		}
	}
	result.Content = emittedText
	if result.Content == "" && previousText != "" {
		result.Content = sanitizeInternalMarkup(sseparser.ReplaceCiteMarkers(previousText, getCiteState(lastCiteChannel).Alts))
	}
	result.Reasoning = combineReasoning(previousReasoning, summaryReasoning)
	if len(result.ModelAdjustments) > 0 {
		logx.WithContext(context.Background()).Warnf("upstream model adjusted: upstream=%s adjustments=%v", result.UpstreamModel, result.ModelAdjustments)
	}
	if result.MessageId == "" {
		if canonicalID != "" {
			result.MessageId = canonicalID
		} else {
			result.MessageId = lastAssistantID
		}
	}
	return result, nil
}

// streamTextChannel 表示上游 SSE 中按 "c" 区分的一条消息流（merged 消息与各 fragment 消息各有 channel）。
type streamTextChannel struct {
	index     int
	messageID string
	role      string
	channel   string
	text      string
}

const maxGatewaySSELineBytes = 8 << 20

func readBoundedSSELine(br *bufio.Reader, maxBytes int) (string, error) {
	var buf bytes.Buffer
	for {
		frag, err := br.ReadSlice('\n')
		if buf.Len()+len(frag) > maxBytes {
			return "", fmt.Errorf("upstream SSE line exceeds %d MiB limit", maxBytes>>20)
		}
		buf.Write(frag)
		if err != bufio.ErrBufferFull {
			return buf.String(), err
		}
	}
}

// snapshotMessageFromEvent 提取快照事件中的 message 对象（兼容顶层 message 与 v.message 新格式）。
func snapshotMessageFromEvent(rawEvent map[string]interface{}) map[string]interface{} {
	if msg := responseMapValue(rawEvent["message"]); len(msg) > 0 {
		return msg
	}
	if vMap := responseMapValue(rawEvent["v"]); len(vMap) > 0 {
		if msg := responseMapValue(vMap["message"]); len(msg) > 0 {
			return msg
		}
	}
	return nil
}

// streamTextFromAssistantMessage 提取 assistant 消息正文（仅 content_type 为 text 或空时返回 ok=true）。
func streamTextFromAssistantMessage(message map[string]interface{}) (string, bool) {
	content := responseMapValue(message["content"])
	if len(content) == 0 {
		return "", false
	}
	contentType := strings.TrimSpace(responseStringValue(content["content_type"], ""))
	if contentType != "" && !strings.Contains(contentType, "text") {
		return "", false
	}
	if text, ok := content["text"].(string); ok && strings.TrimSpace(text) != "" {
		return text, true
	}
	parts, ok := content["parts"].([]interface{})
	if !ok {
		return "", false
	}
	texts := make([]string, 0, len(parts))
	for _, part := range parts {
		switch v := part.(type) {
		case string:
			texts = append(texts, v)
		case map[string]interface{}:
			if text := responseStringValue(v["text"], ""); text != "" {
				texts = append(texts, text)
			}
		}
	}
	return strings.Join(texts, ""), true
}

func fillChatResponseMeta(resp *chat.Response, result *chatResult) {
	if resp == nil || result == nil {
		return
	}
	if resp.ConversationId == "" {
		resp.ConversationId = result.ConversationId
	}
	if resp.Message.Id == "" {
		resp.Message.Id = result.MessageId
	}
	if resp.Message.Author.Role == "" {
		resp.Message.Author.Role = "assistant"
	}
}

// normalizeEscapedContent 去掉上游包裹的 <escape>...</escape> 标签。
// 流式场景下开/闭标签可能被拆到多个 chunk：
//   - 仅当整段文本以 <escape> 开头时才剥离（避免误伤 <Function_chat2api_Start/> 等工具触发标记）
//   - 闭合标签不完整时暂不输出该后缀，后续 chunk 补齐后再由累积文本 + 前缀增量恢复
func normalizeEscapedContent(text string) string {
	const openTag = "<escape>"
	const closeTag = "</escape>"
	if text == "" {
		return ""
	}
	if len(text) < len(openTag) && strings.HasPrefix(openTag, text) {
		// 可能是 <escape> 的前缀，先不输出，等下一 chunk 确定
		return ""
	}
	if !strings.HasPrefix(text, openTag) {
		return text
	}
	body := strings.TrimPrefix(text, openTag)
	if strings.HasSuffix(body, closeTag) {
		return strings.TrimSuffix(body, closeTag)
	}
	if partial := partialTagSuffixLen(body, closeTag); partial > 0 {
		return body[:len(body)-partial]
	}
	return body
}

// partialTagSuffixLen 返回 body 末尾与 tag 前缀匹配的长度（用于处理被拆到两个 chunk 的闭合标签）。
func partialTagSuffixLen(body string, tag string) int {
	max := len(tag) - 1
	if len(body) < max {
		max = len(body)
	}
	for n := max; n > 0; n-- {
		if strings.HasPrefix(tag, body[len(body)-n:]) {
			return n
		}
	}
	return 0
}

// extractStreamMessageID 提取当前 assistant 消息的 message id。
// 上游 SSE 新格式把消息包在 {"v":{"message":{"id":"..."}}} 里（chat.Response 只能解析顶层 message），
// 另外 message_marker 事件带顶层 message_id（对应 assistant 消息）。
func extractStreamMessageID(rawEvent map[string]interface{}, chatResp chat.Response) string {
	if id := strings.TrimSpace(chatResp.MessageId); id != "" {
		return id
	}
	if id := strings.TrimSpace(chatResp.Message.Id); id != "" && (chatResp.Message.Author.Role == "" || chatResp.Message.Author.Role == "assistant") {
		return id
	}
	vMap := responseMapValue(rawEvent["v"])
	if len(vMap) > 0 {
		message := responseMapValue(vMap["message"])
		if len(message) > 0 {
			author := responseMapValue(message["author"])
			role := strings.TrimSpace(responseStringValue(author["role"], ""))
			if role == "" || role == "assistant" {
				if id := strings.TrimSpace(responseStringValue(message["id"], "")); id != "" {
					return id
				}
			}
		}
	}
	return ""
}

func chatResponseText(chatResp chat.Response) string {
	if chatResp.Message.Author.Role != "assistant" {
		return ""
	}
	if text := strings.TrimSpace(chatResp.Message.Content.Text); text != "" {
		return text
	}
	if chatResp.Message.Content.ContentType != "" && !strings.Contains(chatResp.Message.Content.ContentType, "text") {
		return ""
	}
	parts := make([]string, 0)
	for _, part := range chatResp.Message.Content.Parts {
		switch v := part.(type) {
		case string:
			parts = append(parts, v)
		case map[string]interface{}:
			if text := strings.TrimSpace(responseStringValue(v["text"], "")); text != "" {
				parts = append(parts, text)
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, ""))
}

func assistantRawText(event map[string]interface{}, currentText string) string {
	if len(event) == 0 {
		return ""
	}
	if text := assistantTextFromMessageMap(responseMapValue(event["message"])); text != "" {
		return text
	}
	vMap := responseMapValue(event["v"])
	if text := assistantTextFromMessageMap(responseMapValue(vMap["message"])); text != "" {
		return text
	}
	if text, ok := applyAssistantTextPatch(event, currentText); ok {
		return text
	}
	return ""
}

func assistantTextFromMessageMap(message map[string]interface{}) string {
	if len(message) == 0 {
		return ""
	}
	if author := responseMapValue(message["author"]); len(author) > 0 {
		if role := strings.TrimSpace(responseStringValue(author["role"], "")); role != "" && role != "assistant" {
			return ""
		}
	}
	content := responseMapValue(message["content"])
	if len(content) == 0 {
		return ""
	}
	// 先判断 content_type：code / thoughts / reasoning_recap / model_editable_context 等
	// 内部消息虽然带 text 字段（如内部工具调用参数），但不是给用户看的正文，不能当文本输出。
	contentType := strings.TrimSpace(responseStringValue(content["content_type"], ""))
	if contentType != "" && !strings.Contains(contentType, "text") {
		return ""
	}
	if text := strings.TrimSpace(responseStringValue(content["text"], "")); text != "" {
		return text
	}
	return strings.TrimSpace(textFromContentParts(content["parts"]))
}

func textFromContentParts(value interface{}) string {
	parts, ok := value.([]interface{})
	if !ok {
		return ""
	}
	texts := make([]string, 0, len(parts))
	for _, part := range parts {
		switch v := part.(type) {
		case string:
			texts = append(texts, v)
		case map[string]interface{}:
			if text := responseStringValue(v["text"], ""); text != "" {
				texts = append(texts, text)
			}
		}
	}
	return strings.Join(texts, "")
}

func applyAssistantTextPatch(event map[string]interface{}, currentText string) (string, bool) {
	path := responseStringValue(event["p"], responseStringValue(event["path"], ""))
	op := responseStringValue(event["o"], responseStringValue(event["op"], ""))
	// 上游 SSE 新格式：后续 delta 事件省略顶层 "o":"patch"，直接是 {"v":[{p,o,v},...]}。
	// 因此顶层 v 为数组且无具体 path 时，无论 o 是否缺失都按 patch 列表处理。
	if path == "" {
		if ops, ok := event["v"].([]interface{}); ok && (op == "" || op == "patch") {
			if text, applied := applyAssistantTextPatchOps(ops, currentText); applied {
				return text, true
			}
			if op == "patch" {
				return "", false
			}
		}
	}
	if path != "" && !isAssistantTextPath(path) && !strings.HasPrefix(path, "/message/content/parts/0/") {
		return "", false
	}
	if op == "patch" {
		return applyAssistantTextPatchOps(event["v"], currentText)
	}
	if op == "append" || op == "add" {
		return currentText + patchTextValue(event["v"]), true
	}
	if op == "replace" {
		return patchTextValue(event["v"]), true
	}
	if value, ok := event["v"].(string); ok && value != "" && isAssistantTextPath(path) {
		return currentText + value, true
	}
	return "", false
}

func applyAssistantTextPatchOps(value interface{}, currentText string) (string, bool) {
	ops, ok := value.([]interface{})
	if !ok {
		return "", false
	}
	text := currentText
	applied := false
	for _, item := range ops {
		opMap := responseMapValue(item)
		if len(opMap) == 0 {
			continue
		}
		path := responseStringValue(opMap["p"], responseStringValue(opMap["path"], ""))
		if path != "" && !isAssistantTextPath(path) && !strings.HasPrefix(path, "/message/content/parts/0/") {
			continue
		}
		op := responseStringValue(opMap["o"], responseStringValue(opMap["op"], ""))
		switch op {
		case "patch":
			next, ok := applyAssistantTextPatchOps(opMap["v"], text)
			if ok {
				text = next
				applied = true
			}
		case "append", "add":
			valueText := patchTextValue(opMap["v"])
			if valueText == "" {
				continue
			}
			text += valueText
			applied = true
		case "replace":
			text = patchTextValue(opMap["v"])
			applied = true
		}
	}
	return text, applied
}

func isAssistantTextPath(path string) bool {
	return path == "" || path == "/message/content/parts/0" || path == "/message/content/text"
}

func patchTextValue(value interface{}) string {
	switch v := value.(type) {
	case string:
		return v
	case map[string]interface{}:
		if text := responseStringValue(v["text"], ""); text != "" {
			return text
		}
		return textFromContentParts(v["parts"])
	case []interface{}:
		return textFromContentParts(v)
	default:
		return ""
	}
}

func extractStreamChannel(value interface{}) string {
	switch v := value.(type) {
	case map[string]interface{}:
		if channel := strings.TrimSpace(responseStringValue(v["channel"], "")); channel != "" {
			return channel
		}
		for _, key := range []string{"message", "v", "delta", "metadata"} {
			if nested := extractStreamChannel(v[key]); nested != "" {
				return nested
			}
		}
	case []interface{}:
		for _, item := range v {
			if nested := extractStreamChannel(item); nested != "" {
				return nested
			}
		}
	}
	return ""
}

// extractPatchFinishReason 从上游 SSE 的 patch 事件中提取 finish_details.type。
// 上游新格式把 finish_details 放在 {"v":[{"p":"/message/metadata","o":"append","v":{...}}]} 里。
func extractPatchFinishReason(event map[string]interface{}) string {
	pick := func(path string, value interface{}) string {
		if path != "/message/metadata" && path != "/message/metadata/finish_details" {
			return ""
		}
		valueMap := responseMapValue(value)
		if len(valueMap) == 0 {
			return ""
		}
		if details := responseMapValue(valueMap["finish_details"]); len(details) > 0 {
			if reason := strings.TrimSpace(responseStringValue(details["type"], "")); reason != "" {
				return reason
			}
		}
		if path == "/message/metadata/finish_details" {
			if reason := strings.TrimSpace(responseStringValue(valueMap["type"], "")); reason != "" {
				return reason
			}
		}
		return ""
	}
	if ops, ok := event["v"].([]interface{}); ok {
		for _, item := range ops {
			opMap := responseMapValue(item)
			if len(opMap) == 0 {
				continue
			}
			if reason := pick(responseStringValue(opMap["p"], ""), opMap["v"]); reason != "" {
				return reason
			}
		}
		return ""
	}
	return pick(responseStringValue(event["p"], ""), event["v"])
}

func normalizeFinishReason(reason string) string {
	switch strings.TrimSpace(reason) {
	case "", "stop":
		return "stop"
	case "max_tokens":
		return "length"
	default:
		return reason
	}
}

func responseMapValue(value interface{}) map[string]interface{} {
	if v, ok := value.(map[string]interface{}); ok {
		return v
	}
	return nil
}

func shouldSkipInternalToolOutput(payload string) bool {
	var raw map[string]interface{}
	if err := json.Unmarshal([]byte(payload), &raw); err != nil {
		return false
	}
	// patch / delta 事件是模型正文和工具调用 XML 的增量（例如 Codex 的 exec_command 工具名/参数就写在 XML 里），
	// 绝不能当成内部噪声丢弃。
	if raw["o"] != nil || raw["p"] != nil {
		return false
	}
	if _, ok := raw["v"].([]interface{}); ok {
		return false
	}
	msg := responseMapValue(raw["message"])
	if len(msg) == 0 {
		if vMap := responseMapValue(raw["v"]); len(vMap) > 0 {
			msg = responseMapValue(vMap["message"])
		}
	}
	if len(msg) == 0 {
		return false
	}
	// 只过滤内部 tool 噪声占位文本；assistant 的输出正文（含工具调用 XML）永不跳过。
	author := responseMapValue(msg["author"])
	if strings.TrimSpace(responseStringValue(author["role"], "")) != "tool" {
		return false
	}
	content := responseMapValue(msg["content"])
	text := strings.TrimSpace(responseStringValue(content["text"], ""))
	if text == "" {
		if parts, ok := content["parts"].([]interface{}); ok {
			for _, part := range parts {
				if str, ok := part.(string); ok {
					text += str
				}
			}
		}
	}
	return strings.Contains(text, `print("skip")`) || strings.Contains(text, "wrong tool usage attempt removed")
}

func handlerResponse(c *gin.Context, apiReq *completions.ApiReq, resp *http.Response) (*chatResult, error) {
	return handlerResponseWithOptions(c, apiReq, resp, nil, apiReq.Stream, true, completions.GenerateCompletionID(29))
}

func handlerResponseWithOptions(c *gin.Context, apiReq *completions.ApiReq, resp *http.Response, backend *chatgpt_backend.Client, stream bool, writeTerminal bool, id string) (*chatResult, error) {
	if stream {
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		c.Header("Connection", "keep-alive")
		c.Header("X-Accel-Buffering", "no")
	} else {
		c.Header("Content-Type", "application/json")
	}
	if id == "" {
		id = completions.GenerateCompletionID(29)
	}
	hasTools := completions.HasTools(apiReq)
	detector := completions.NewStreamToolDetector(completions.ToolifyTriggerSignal)
	result, err := handleChatStreamWithBackend(resp, backend, func(event chatStreamEvent) error {
		if !stream {
			return nil
		}
		if event.IsReasoning {
			if event.ReasoningDelta == "" {
				return nil
			}
			apiRespJson := completions.NewReasoningApiRespStream(id, apiReq.Model, event.ReasoningDelta)
			apiRespJson.ConversationId = event.Response.ConversationId
			apiRespJson.MessageId = event.Response.Message.Id
			if _, err := c.Writer.WriteString("data: " + apiRespJson.String() + "\n\n"); err != nil {
				return err
			}
			c.Writer.Flush()
			return nil
		}
		if hasTools {
			return streamFunctionCallingDelta(c, id, apiReq, detector, event)
		}
		apiRespJson := completions.NewApiRespStream(id, apiReq.Model, event.Delta)
		apiRespJson.ConversationId = event.Response.ConversationId
		apiRespJson.MessageId = event.Response.Message.Id
		if event.IsFirstChunk {
			apiRespJson.Choices[0].Delta.Role = event.Response.Message.Author.Role
		}
		if _, err := c.Writer.WriteString("data: " + apiRespJson.String() + "\n\n"); err != nil {
			return err
		}
		c.Writer.Flush()
		return nil
	})
	if err != nil && err != errToolCallsStreamFinished {
		return nil, err
	}
	if result == nil {
		result = &chatResult{}
	}
	if hasTools && len(result.ToolCalls) == 0 {
		if calls := completions.ParseFunctionCallsXML(result.Content, completions.ToolifyTriggerSignal); len(calls) > 0 {
			if err := completions.ValidateParsedToolCalls(calls, apiReq.Tools); err == nil {
				result.ToolCalls = completions.ToolCallsFromParsed(calls, false)
				result.ToolContent = completions.ToolCallPrefixText(result.Content)
				result.FinishReason = "tool_calls"
			}
		}
	}
	if !hasTools && apiReq.HasToolResults {
		result.Content = completions.StripFunctionCallXML(result.Content)
	}
	if stream && hasTools {
		if err == errToolCallsStreamFinished {
			return result, nil
		}
		if detector.State() == "tool_parsing" {
			if calls := detector.Finalize(); len(calls) > 0 {
				if err := completions.ValidateParsedToolCalls(calls, apiReq.Tools); err == nil {
					result.ToolCalls = completions.ToolCallsFromParsed(calls, true)
					result.ToolContent = completions.ToolCallPrefixText(result.Content)
					if writeErr := writeToolCallsStream(c, id, apiReq.Model, result.ToolCalls); writeErr != nil {
						return nil, writeErr
					}
					return result, nil
				}
			}
			if detector.Buffer() != "" {
				apiRespJson := completions.NewApiRespStream(id, apiReq.Model, detector.Buffer())
				if _, err := c.Writer.WriteString("data: " + apiRespJson.String() + "\n\n"); err != nil {
					return nil, err
				}
			}
		} else if text := detector.FlushText(); text != "" {
			apiRespJson := completions.NewApiRespStream(id, apiReq.Model, text)
			if _, err := c.Writer.WriteString("data: " + apiRespJson.String() + "\n\n"); err != nil {
				return nil, err
			}
		}
	}
	if stream && writeTerminal {
		if err := writeStreamTerminal(c, apiReq, id, result); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func writeStreamTerminal(c *gin.Context, apiReq *completions.ApiReq, id string, result *chatResult) error {
	if result == nil {
		result = &chatResult{}
	}
	finalLine := completions.StopChunk(id, apiReq.Model, result.FinishReason)
	finalLine.ConversationId = result.ConversationId
	finalLine.MessageId = result.MessageId
	if _, err := c.Writer.WriteString(fmt.Sprint("data: ", finalLine.String(), "\n\n")); err != nil {
		return err
	}
	if apiReq.StreamOptions != nil && apiReq.StreamOptions.IncludeUsage {
		promptTokens := completions.CountMessagesTokens(apiReq.Messages)
		completionTokens := completions.CountTokens(result.Content + result.Reasoning + result.ToolContent)
		usageLine := completions.UsageChunk(id, apiReq.Model, promptTokens, completionTokens)
		if _, err := c.Writer.WriteString(fmt.Sprint("data: ", usageLine.String(), "\n\n")); err != nil {
			return err
		}
	}
	if _, err := c.Writer.WriteString("data: [DONE]\n\n"); err != nil {
		return err
	}
	c.Writer.Flush()
	return nil
}

func streamFunctionCallingDelta(c *gin.Context, id string, apiReq *completions.ApiReq, detector *completions.StreamToolDetector, event chatStreamEvent) error {
	if detector.State() == "tool_parsing" {
		detector.AppendParsing(event.Delta)
		if !detector.HasCompleteToolBlock() {
			return nil
		}
		calls := detector.Finalize()
		if len(calls) == 0 || completions.ValidateParsedToolCalls(calls, apiReq.Tools) != nil {
			finalLine := completions.StopChunk(id, apiReq.Model, "stop")
			if _, err := c.Writer.WriteString(fmt.Sprint("data: ", finalLine.String(), "\n\n")); err != nil {
				return err
			}
			if _, err := c.Writer.WriteString("data: [DONE]\n\n"); err != nil {
				return err
			}
			c.Writer.Flush()
			return errToolCallsStreamFinished
		}
		event.Result.ToolCalls = completions.ToolCallsFromParsed(calls, true)
		event.Result.ToolContent = completions.ToolCallPrefixText(event.Text)
		event.Result.FinishReason = "tool_calls"
		if err := writeToolCallsStream(c, id, apiReq.Model, event.Result.ToolCalls); err != nil {
			return err
		}
		return errToolCallsStreamFinished
	}

	detected, content := detector.ProcessChunk(event.Delta)
	if content != "" {
		apiRespJson := completions.NewApiRespStream(id, apiReq.Model, content)
		apiRespJson.ConversationId = event.Response.ConversationId
		apiRespJson.MessageId = event.Response.Message.Id
		if event.IsFirstChunk {
			apiRespJson.Choices[0].Delta.Role = event.Response.Message.Author.Role
		}
		if _, err := c.Writer.WriteString("data: " + apiRespJson.String() + "\n\n"); err != nil {
			return err
		}
		c.Writer.Flush()
	}
	if detected {
		return nil
	}
	return nil
}

func writeToolCallsStream(c *gin.Context, id string, model string, toolCalls []completions.ToolCall) error {
	for _, toolChunk := range completions.NewToolCallsApiRespStreams(id, model, toolCalls) {
		if _, err := c.Writer.WriteString("data: " + toolChunk.String() + "\n\n"); err != nil {
			return err
		}
	}
	finalLine := completions.StopChunk(id, model, "tool_calls")
	if _, err := c.Writer.WriteString(fmt.Sprint("data: ", finalLine.String(), "\n\n")); err != nil {
		return err
	}
	if _, err := c.Writer.WriteString("data: [DONE]\n\n"); err != nil {
		return err
	}
	c.Writer.Flush()
	return nil
}

// splitSSEDataPayloads 把一条 SSE data 行拆成多个 JSON 载荷。
// 上游绝大多数情况一行一个 JSON 对象，偶发会把多个对象/`data:` 前缀拼在一行里；
// 这里按 JSON 解码器的边界切分，保证每个事件都能被消费。
func splitSSEDataPayloads(payload string) []string {
	var out []string
	for {
		payload = strings.TrimSpace(payload)
		if payload == "" {
			return out
		}
		if strings.HasPrefix(payload, "data:") {
			payload = strings.TrimSpace(strings.TrimPrefix(payload, "data:"))
			continue
		}
		if strings.HasPrefix(payload, "[DONE]") {
			out = append(out, "[DONE]")
			payload = payload[len("[DONE]"):]
			continue
		}
		dec := json.NewDecoder(strings.NewReader(payload))
		var raw json.RawMessage
		if err := dec.Decode(&raw); err == nil {
			out = append(out, string(raw))
			payload = payload[dec.InputOffset():]
			continue
		}
		return append(out, payload)
	}
}

// debugSSEEnabled 控制是否把上游原始 SSE 行落盘（CHAT2API_SSE_DEBUG=1），便于对齐抓包排查。
func debugSSEEnabled() bool {
	v := strings.TrimSpace(os.Getenv("CHAT2API_SSE_DEBUG"))
	return v == "1" || strings.EqualFold(v, "true")
}

func debugSSELogPath() string {
	if v := strings.TrimSpace(os.Getenv("CHAT2API_SSE_DEBUG_FILE")); v != "" {
		return v
	}
	return filepath.Join(os.TempDir(), "chat2api_sse_raw.log")
}

func debugAppendSSELine(line string) {
	f, err := os.OpenFile(debugSSELogPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line)
}

// combineReasoning 合并 analysis 通道正文（或隐藏时的空串）与 thoughts 摘要。
func combineReasoning(analysisText, summaryText string) string {
	analysisText = strings.TrimSpace(analysisText)
	summaryText = strings.TrimSpace(summaryText)
	switch {
	case analysisText == "":
		return summaryText
	case summaryText == "":
		return analysisText
	default:
		return analysisText + "\n" + summaryText
	}
}

// reasoningSummaryFromAssistantMessage 提取 content_type=thoughts 的摘要文本。
// 上游 free 账号会隐藏思维链正文（content 为空、reasoning_recap_type=hide_all），
// 仅保留 thoughts[].summary（例如“检查并改进现有网页文件”）。
func reasoningSummaryFromAssistantMessage(message map[string]interface{}) (string, bool) {
	content := responseMapValue(message["content"])
	if len(content) == 0 {
		return "", false
	}
	contentType := strings.TrimSpace(responseStringValue(content["content_type"], ""))
	if contentType != "thoughts" {
		return "", false
	}
	items, ok := content["thoughts"].([]interface{})
	if !ok {
		return "", false
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		itemMap := responseMapValue(item)
		if len(itemMap) == 0 {
			continue
		}
		if body := strings.TrimSpace(responseStringValue(itemMap["content"], "")); body != "" {
			parts = append(parts, body)
			continue
		}
		if summary := strings.TrimSpace(responseStringValue(itemMap["summary"], "")); summary != "" {
			parts = append(parts, summary)
		}
	}
	text := strings.TrimSpace(sanitizeInternalMarkup(strings.Join(parts, "\n")))
	if text == "" {
		return "", false
	}
	return text, true
}

// captureUpstreamModelMeta 记录上游消息里的 model_slug 与 model_adjustments（降级标记）。
func captureUpstreamModelMeta(result *chatResult, message map[string]interface{}) {
	if result == nil {
		return
	}
	md := responseMapValue(message["metadata"])
	if len(md) == 0 {
		return
	}
	if slug := strings.TrimSpace(responseStringValue(md["model_slug"], "")); slug != "" {
		result.UpstreamModel = slug
	}
	adjustments, ok := md["model_adjustments"].([]interface{})
	if !ok {
		return
	}
	for _, item := range adjustments {
		text := strings.TrimSpace(responseStringValue(item, ""))
		if text == "" {
			continue
		}
		seen := false
		for _, existing := range result.ModelAdjustments {
			if existing == text {
				seen = true
				break
			}
		}
		if !seen {
			result.ModelAdjustments = append(result.ModelAdjustments, text)
		}
	}
}

// isInternalToolMessage 判断消息是否是模型调用了 ChatGPT 内置工具（container/code interpreter 等）。
// 这类消息的 content_type 为 code / execution_output，或 author.role 为 tool。
// 在 XML 工具协议会话里出现它们说明模型走错了工具通道，需要重试纠正。
func isInternalToolMessage(role string, message map[string]interface{}) bool {
	content := responseMapValue(message["content"])
	contentType := strings.TrimSpace(responseStringValue(content["content_type"], ""))
	switch role {
	case "tool":
		return true
	case "assistant":
		switch contentType {
		case "code", "execution_output":
			return true
		}
		if recipient := strings.TrimSpace(responseStringValue(message["recipient"], "")); recipient != "" && recipient != "all" {
			return true
		}
	}
	return false
}

// isThinkingPreambleMessage 判断消息是否是"思考前导"（commentary / is_thinking_preamble_message），
// 按 GPT2api 的处理应从用户可见正文中过滤掉。
func isThinkingPreambleMessage(message map[string]interface{}) bool {
	if strings.EqualFold(strings.TrimSpace(responseStringValue(message["channel"], "")), "commentary") {
		return true
	}
	md := responseMapValue(message["metadata"])
	if len(md) == 0 {
		return false
	}
	if v, ok := md["is_thinking_preamble_message"].(bool); ok && v {
		return true
	}
	return false
}

// extractThoughtsPatchText 从 patch 事件里提取 thoughts 摘要文本（/message/content/thoughts 路径）。
// 部分上游版本以 patch 形式更新 thoughts（而非整条 message 快照）。
func extractThoughtsPatchText(event map[string]interface{}) string {
	texts := make([]string, 0)
	var visit func(path string, value interface{})
	visit = func(path string, value interface{}) {
		if strings.Contains(path, "/content/thoughts") {
			switch v := value.(type) {
			case string:
				if t := strings.TrimSpace(v); t != "" {
					texts = append(texts, t)
				}
			case map[string]interface{}:
				if t := strings.TrimSpace(responseStringValue(v["summary"], "")); t != "" {
					texts = append(texts, t)
				} else if t := strings.TrimSpace(responseStringValue(v["content"], "")); t != "" {
					texts = append(texts, t)
				}
			case []interface{}:
				for _, item := range v {
					visit(path, item)
				}
			}
			return
		}
		if strings.Contains(path, "/content/parts") || strings.Contains(path, "/content/text") {
			return
		}
	}
	ops, ok := event["v"].([]interface{})
	if ok {
		for _, item := range ops {
			opMap := responseMapValue(item)
			if len(opMap) == 0 {
				continue
			}
			visit(responseStringValue(opMap["p"], responseStringValue(opMap["path"], "")), opMap["v"])
		}
		return strings.TrimSpace(strings.Join(texts, "\n"))
	}
	if p := responseStringValue(event["p"], responseStringValue(event["path"], "")); p != "" {
		visit(p, event["v"])
	}
	return strings.TrimSpace(strings.Join(texts, "\n"))
}
