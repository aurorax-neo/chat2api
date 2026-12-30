package service

import (
	"bufio"
	"bytes"
	"chat2api/app/browserfp"
	"chat2api/app/chatgpt_backend"
	"chat2api/app/common"
	"chat2api/app/store"
	"chat2api/app/types/chat"
	"chat2api/pkg/logx"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/aurorax-neo/tls_client_httpi"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type gzipBodyCloser struct {
	zr  *gzip.Reader
	raw io.Closer
}

func (g *gzipBodyCloser) Read(p []byte) (int, error) { return g.zr.Read(p) }

func (g *gzipBodyCloser) Close() error {
	err1 := g.zr.Close()
	err2 := g.raw.Close()
	if err1 != nil {
		return err1
	}
	return err2
}

type bufferedReadCloser struct {
	r   io.Reader
	raw io.Closer
}

func (b *bufferedReadCloser) Read(p []byte) (int, error) {
	return b.r.Read(p)
}

func (b *bufferedReadCloser) Close() error {
	return b.raw.Close()
}

// maybeDecompressGzipResponse 在收到上游 Content-Encoding: gzip 响应时先窥探 GZIP 魔数 (0x1f 0x8b)，
// 确认确实为合法 GZIP 流后再包装透明解压；若上游虽带 gzip 头但返回了明文/JSON 错误体，则无损保留全部前导字节。
func maybeDecompressGzipResponse(resp *http.Response) *http.Response {
	if resp == nil || resp.Body == nil || resp.Header == nil {
		return resp
	}
	if !strings.Contains(strings.ToLower(resp.Header.Get("Content-Encoding")), "gzip") {
		return resp
	}
	br := bufio.NewReader(resp.Body)
	magic, peekErr := br.Peek(2)
	out := *resp
	out.Header = resp.Header.Clone()
	if peekErr != nil || len(magic) < 2 || magic[0] != 0x1f || magic[1] != 0x8b {
		out.Header.Del("Content-Encoding")
		out.Body = &bufferedReadCloser{r: br, raw: resp.Body}
		return &out
	}
	zr, err := gzip.NewReader(br)
	if err != nil {
		out.Body = &bufferedReadCloser{r: br, raw: resp.Body}
		return &out
	}
	out.Header.Del("Content-Encoding")
	out.ContentLength = -1
	out.Body = &gzipBodyCloser{zr: zr, raw: resp.Body}
	return &out
}

func sendChatRequest(c *gin.Context, chatReq *chat.Request) (*http.Response, *chatgpt_backend.Client, error) {
	backend, err := chatgpt_backend.NewWithContext(c.Request.Context(), c.Request.Header.Get("Authorization"), chatgpt_backend.Retry())
	if err != nil {
		return nil, nil, err
	}
	if pinned := store.PreferredAccountIDFromContext(c.Request.Context()); pinned > 0 &&
		backend != nil && backend.StoreAccountID > 0 && backend.StoreAccountID != pinned &&
		chatReq != nil && strings.TrimSpace(chatReq.ConversationId) != "" {
		// 原归属账号当前不可用/并发已满，被调度到其它账号：重置 conversation_id 并回退完整历史，避免 404 conversation_not_found。
		logx.WithContext(c.Request.Context()).Warnf("pinned conversation account %d unavailable, falling back to fresh conversation on account %d", pinned, backend.StoreAccountID)
		chatReq.ConversationId = ""
		chatReq.ParentMessageId = "client-created-root"
		if len(chatReq.FallbackMessages) > 0 {
			chatReq.Messages = append([]chat.Message(nil), chatReq.FallbackMessages...)
		}
	}
	if err := prepareChatVisionInputs(backend, chatReq); err != nil {
		return nil, backend, err
	}
	applyChatTargetDefaults(backend, chatReq)
	response, err := sendChatRequestRecoveringTooLarge(c, backend, chatReq)
	if err != nil {
		return nil, backend, err
	}
	return response, backend, nil
}

// sendChatRequestRecoveringTooLarge 发送上游请求；遇到 413 消息过长（message_length_exceeds_limit）时
// 自动压缩出站上下文并重试（必要时放弃旧上游会话、用完整历史重建新会话），保证客户端会话继续而不是中断。
func sendChatRequestRecoveringTooLarge(c *gin.Context, backend *chatgpt_backend.Client, chatReq *chat.Request) (*http.Response, error) {
	return sendChatRequestRecoveringTooLargeWith(c, chatReq, func(req *chat.Request) (*http.Response, error) {
		return sendChatRequestWithBackend(backend, req)
	})
}

// sendChatRequestRecoveringTooLargeWith 与 sendChatRequestRecoveringTooLarge 相同，但把实际发送抽成参数便于单测。
func sendChatRequestRecoveringTooLargeWith(c *gin.Context, chatReq *chat.Request, send func(*chat.Request) (*http.Response, error)) (*http.Response, error) {
	log := logx.WithContext(c.Request.Context())
	if chatReq != nil && strings.TrimSpace(chatReq.Action) == "continue" {
		// continue 请求没有消息体可压缩（Messages=nil），按原样返回，由上层处理。
		return send(chatReq)
	}
	// 发送前按模型上下文上限主动压缩过长上下文，避免触发上游 413 / 403（"Unusual activity"）。
	if proactiveContextCompaction(chatReq) {
		log.Warnf("proactively compacted oversized outbound context: model=%s tokens=%d context_limit=%d", chatReq.Model, outboundMessagesTokens(chatReq.Messages), modelContextWindowTokens(chatReq.Model))
	}
	level := 0
	for attempt := 0; attempt < chat413MaxAttempts; attempt++ {
		response, err := send(chatReq)
		if err != nil {
			if attempt < chat413MaxAttempts-1 {
				if isUpstreamPayloadTooLargeText(err.Error()) {
					if applied := advanceChat413Compaction(chatReq, &level); applied {
						log.Warnf("upstream rejected request as too large (status=413), compacted context and retrying attempt=%d level=%d", attempt+1, level)
						continue
					}
				}
				if isUpstreamUnusualActivityText(err.Error()) {
					if applied := advanceChat413CompactionFresh(chatReq, &level); applied {
						log.Warnf("upstream risk-control 403 unusual activity, switching to fresh compacted conversation and retrying attempt=%d level=%d", attempt+1, level)
						continue
					}
				}
			}
			return nil, err
		}
		if response != nil && (response.StatusCode == http.StatusRequestEntityTooLarge || response.StatusCode == http.StatusBadRequest || response.StatusCode == http.StatusForbidden) && attempt < chat413MaxAttempts-1 {
			body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
			_ = response.Body.Close()
			if response.StatusCode == http.StatusForbidden && isUpstreamUnusualActivityBody(body) {
				if applied := advanceChat413CompactionFresh(chatReq, &level); applied {
					log.Warnf("upstream 403 unusual activity, switching to fresh compacted conversation and retrying attempt=%d level=%d", attempt+1, level)
					continue
				}
			}
			if (response.StatusCode == http.StatusRequestEntityTooLarge || response.StatusCode == http.StatusBadRequest) && isUpstreamPayloadTooLargeBody(body) {
				if applied := advanceChat413Compaction(chatReq, &level); applied {
					log.Warnf("upstream 413 message_length_exceeds_limit, compacted context and retrying attempt=%d level=%d conv=%s", attempt+1, level, chatReq.ConversationId)
					continue
				}
			}
			// 不可恢复：把已读取的 body 还回去，交给上层按原错误返回。
			response.Body = io.NopCloser(bytes.NewReader(body))
			response.ContentLength = int64(len(body))
		}
		if response != nil && response.StatusCode == http.StatusOK {
			// 上游有时返回 HTTP 200，但在 SSE 流内下发 "error":"你提交的消息过长，请编辑后重新发送。"
			// 用流式恢复包装器透明处理：一旦在正文前发现该错误，自动压缩上下文/换新会话并拼接新流，
			// 不增加正常请求的首字延迟。
			response = wrapStreamTooLongRecovery(c.Request.Context(), chatReq, response, send, &level)
		}
		return response, nil
	}
	return nil, fmt.Errorf("upstream rejected request as too large after %d attempts", chat413MaxAttempts)
}

// advanceChat413Compaction 逐级尝试压缩级别，直到出站内容确实发生变化（避免原样重试）。
// 如果出站 tail 很小但上游仍报过长，说明旧上游会话本身已满，直接跳到换新会话的级别（level>=2）。
func advanceChat413Compaction(chatReq *chat.Request, level *int) bool {
	for *level < len(chat413Budgets) {
		lv := *level
		if shouldSwitchToFreshConversation(chatReq) && lv < 2 {
			lv = 2
		}
		*level = lv + 1
		if applyChat413Compaction(chatReq, lv) {
			return true
		}
	}
	return false
}

// advanceChat413CompactionFresh 强制从"换新会话 + 压缩完整历史"级别开始压缩重试。
func advanceChat413CompactionFresh(chatReq *chat.Request, level *int) bool {
	if *level < 2 {
		*level = 2
	}
	return advanceChat413Compaction(chatReq, level)
}

func sendChatRequestWithBackend(backend *chatgpt_backend.Client, chatReq *chat.Request) (*http.Response, error) {
	if backend == nil {
		return nil, fmt.Errorf("backend client is nil")
	}
	if chatReq != nil {
		// 同步当前请求的 conversation_id（当 413/403 压缩切至新会话时清空旧 Referer /c/<old-id>）。
		backend.ConversationID = strings.TrimSpace(chatReq.ConversationId)
	}
	upstreamURL := backend.ChatURL
	conduitToken := ""
	turnTraceID := uuid.New().String()
	if shouldUseFConversation(backend) {
		upstreamURL = backend.BaseURL + "/backend-api/f/conversation"
		applyFConversationPayloadDefaults(backend, chatReq)
		conversationInit(backend)
		var prepareErr error
		conduitToken, prepareErr = prepareFConversation(backend, chatReq, turnTraceID)
		if prepareErr != nil {
			return nil, prepareErr
		}
	}
	body, err := common.Struct2BytesBuffer(chatReq)
	if err != nil {
		return nil, err
	}
	headers, cookies := backend.Headers(upstreamURL)
	headers.Set("accept", "text/event-stream")
	headers.Set("content-type", "application/json")
	if shouldUseFConversation(backend) {
		// 2026-12 抓包: oai-echo-logs 为空串；不再发送 oai-telemetry；
		// /f/conversation 与 prepare 同属 composer 链路，带 composer 标记；
		// 声明可接受 gzip 压缩的 SSE 帧。
		headers.Set("oai-echo-logs", "")
		headers.Set("x-openai-rate-limit-join-workspace-composer", "1")
		headers.Set("x-openai-web-sse-compression", "gzip")
		headers.Set("x-openai-image-gen-result", "1")
		applyConversationTurnHeaders(headers)
		applyConversationSentinelHeaders(headers, backend, turnTraceID)
	} else {
		applySentinelHeaders(headers, backend, turnTraceID)
	}
	if conduitToken != "" {
		headers.Set("x-conduit-token", conduitToken)
	}
	response, err := backend.HTTP.Request(tls_client_httpi.POST, upstreamURL, headers, cookies, body)
	if err != nil {
		return nil, fmt.Errorf("upstream request failed: %w", err)
	}
	return maybeDecompressGzipResponse(response), nil
}

func maxContinueCount() int {
	v := strings.TrimSpace(os.Getenv("MAX_CONTINUE_COUNT"))
	if v == "" {
		return 3
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 3
	}
	return n
}

func applyContinueRequest(chatReq *chat.Request, conversationID, parentMessageID string) {
	if chatReq == nil {
		return
	}
	chatReq.Action = "continue"
	chatReq.Messages = nil
	chatReq.ConversationId = conversationID
	chatReq.ParentMessageId = parentMessageID
}

func applyChatTargetDefaults(backend *chatgpt_backend.Client, chatReq *chat.Request) {
	timezone, offset := backend.ChatTimezone()
	chatReq.Timezone = timezone
	chatReq.TimeZoneOffsetMin = offset
	if chatReq != nil && chatReq.ConversationId != "" {
		backend.NoteConversation(chatReq.ConversationId)
	}
	applyClientContextualInfo(backend, chatReq)
}

func applyClientContextualInfo(backend *chatgpt_backend.Client, chatReq *chat.Request) {
	if chatReq == nil {
		return
	}
	info := chat.ClientContextualInfo{
		IsDarkMode:                      false,
		TimeSinceLoaded:                 10,
		PageHeight:                      1014,
		PageWidth:                       1055,
		PixelRatio:                      1,
		ScreenHeight:                    1080,
		ScreenWidth:                     1920,
		AppName:                         "chatgpt.com",
		AppSurface:                      "codex_browser",
		SupportsPreciseLocationDeferral: true,
		HasWebPushCapabilities:          true,
		SupportedBeaconActions:          []string{"open_plan_pricing", "open_dot_with_draft"},
		WebPushNotificationPermission:   "default",
	}
	if backend != nil {
		if sec := backend.TimeSinceLoadedSeconds(); sec > 0 {
			info.TimeSinceLoaded = sec
		}
	}
	if fp := browserfp.Get(); fp != nil {
		if fp.ScreenHeight > 0 {
			info.ScreenHeight = fp.ScreenHeight
		}
		if fp.ScreenWidth > 0 {
			info.ScreenWidth = fp.ScreenWidth
		}
		if fp.DevicePixelRatio > 0 {
			info.PixelRatio = fp.DevicePixelRatio
		}
	}
	// 对齐 2026-12-18 抓包：浏览器窗口 viewport 固定为 1055x1014（与 screen 1920x1080 独立）。
	info.PageHeight = 1014
	info.PageWidth = 1055
	chatReq.ClientContextualInfo = info
}

func shouldUseFConversation(backend *chatgpt_backend.Client) bool {
	return backend.AccAuth != ""
}

func messageHasAssetPointer(message chat.Message) bool {
	if message.Content.ContentType != "multimodal_text" {
		return false
	}
	for _, part := range message.Content.Parts {
		item, ok := part.(map[string]interface{})
		if !ok {
			continue
		}
		if strings.TrimSpace(responseStringValue(item["content_type"], "")) == "image_asset_pointer" {
			return true
		}
		if pointer := strings.TrimSpace(responseStringValue(item["asset_pointer"], "")); strings.HasPrefix(pointer, "file-service://") || strings.HasPrefix(pointer, "sediment://") {
			return true
		}
	}
	return false
}

func applyFConversationPayloadDefaults(backend *chatgpt_backend.Client, chatReq *chat.Request) {
	// 2026-12 /f/conversation 线上字段: 旧版 conversation_mode / enable_message_followups /
	// supports_buffering / thinking_effort / paragen_cot_summary_display_override / force_parallel_switch
	// 已被服务端移除，这些字段不进入线路请求体（见 chat.Request 的 json:"-"）。
	chatReq.ClientPrepareState = string(fConversationPrepareStateSuccess)
	chatReq.IsDoNotRemember = false
	chatReq.SupportedEncodings = []string{"v1"}
	if chatReq.TurnAttribution == nil {
		chatReq.TurnAttribution = map[string]string{"turn_trigger": "composer"}
	}
	if chatReq.BrowserContext == nil {
		chatReq.BrowserContext = map[string]string{"instance_id": browserfp.BrowserInstanceID()}
	}
	if chatReq.GenuiStateSnapshots == nil {
		chatReq.GenuiStateSnapshots = []interface{}{}
	}
	chatReq.SupportsBazaarBottom = true
	chatReq.SupportsBazaarAdFollows = true
	// 对齐 GPT2api v2.8.0 的线上请求体：声明客户端支持的 followup 能力和系统提示（含 reason）。
	chatReq.LocalFunctionNames = []string{"local.continue_in_work"}
	chatReq.FollowupCapabilities = map[string]interface{}{
		"action_client":          "merge_web_link_v4",
		"supported_system_hints": []string{"picture_v2", "search", "reason", "tatertot"},
	}
	applyClientContextualInfo(backend, chatReq)
}

type fConversationPrepareState string

const (
	fConversationPrepareStateNone    fConversationPrepareState = "none"
	fConversationPrepareStateSent    fConversationPrepareState = "sent"
	fConversationPrepareStateSuccess fConversationPrepareState = "success"
)

func prepareFConversation(backend *chatgpt_backend.Client, chatReq *chat.Request, turnTraceID string) (string, error) {
	if backend.AccAuth == "" {
		return "", nil
	}
	conduitToken := ""
	for _, state := range []fConversationPrepareState{
		fConversationPrepareStateNone,
		fConversationPrepareStateSent,
		fConversationPrepareStateSuccess,
	} {
		nextToken, err := prepareFConversationState(backend, chatReq, turnTraceID, state, conduitToken)
		if err != nil {
			return "", err
		}
		conduitToken = nextToken
	}
	return conduitToken, nil
}

func prepareFConversationState(backend *chatgpt_backend.Client, chatReq *chat.Request, turnTraceID string, prepareState fConversationPrepareState, previousConduitToken string) (string, error) {
	path := "/backend-api/f/conversation/prepare"
	parentMessageID := chatReq.ParentMessageId
	if parentMessageID == "" {
		parentMessageID = "client-created-root"
	}
	partialText := partialQueryText(chatReq)
	payload := map[string]interface{}{
		"action":                      "next",
		"model":                       conversationPrepareModel(chatReq.Model),
		"parent_message_id":           parentMessageID,
		"timezone":                    chatReq.Timezone,
		"timezone_offset_min":         chatReq.TimeZoneOffsetMin,
		"is_do_not_remember":          chatReq.IsDoNotRemember,
		"client_contextual_info":      prepareContextualInfo(chatReq.ClientContextualInfo),
		"browser_context":             map[string]string{"instance_id": browserfp.BrowserInstanceID()},
		"supported_encodings":         []string{"v1"},
		"client_prepare_state":        string(prepareState),
		"client_prepare_dispatch":     "debounced",
		"client_prepare_source":       "composer_editor_state",
		"local_function_names":        []string{"local.continue_in_work"},
		"client_prepare_draft_length": jsStringLength(partialText),
	}
	if prepareState == fConversationPrepareStateSent || prepareState == fConversationPrepareStateSuccess {
		payload["partial_query"] = partialQueryFromChatRequest(chatReq)
		payload["client_prepare_dispatch"] = "immediate"
		payload["client_prepare_source"] = "context_change"
	}
	if chatReq.ConversationId != "" {
		payload["conversation_id"] = chatReq.ConversationId
	}
	if len(chatReq.SystemHints) > 0 {
		payload["system_hints"] = append([]string(nil), chatReq.SystemHints...)
	}
	if mimeTypes := attachmentMimeTypes(chatReq); len(mimeTypes) > 0 {
		payload["attachment_mime_types"] = mimeTypes
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	headers, cookies := backend.Headers(backend.BaseURL + path)
	headers.Set("accept", "*/*")
	headers.Set("content-type", "application/json")
	headers.Set("x-openai-target-path", path)
	headers.Set("x-openai-target-route", path)
	headers.Set("x-openai-rate-limit-join-workspace-composer", "1")
	headers.Set("x-openai-image-gen-result", "1")
	applyConversationTurnHeaders(headers)
	applyConversationSentinelHeaders(headers, backend, turnTraceID)
	if previousConduitToken != "" {
		headers.Set("x-conduit-token", previousConduitToken)
	}
	resp, err := backend.HTTP.Request(tls_client_httpi.POST, backend.BaseURL+path, headers, cookies, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("prepare conversation(%s) failed: %w", prepareState, err)
	}
	defer resp.Body.Close()
	if !isHTTPSuccess(resp.StatusCode) {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("prepare conversation(%s) failed: status=%d body=%s", prepareState, resp.StatusCode, string(body))
	}
	var result struct {
		ConduitToken string `json:"conduit_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", err
	}
	return strings.TrimSpace(result.ConduitToken), nil
}

func conversationPrepareModel(model string) string {
	if model == "" {
		return "auto"
	}
	return model
}

func applySentinelHeaders(headers tls_client_httpi.Headers, backend *chatgpt_backend.Client, turnTraceID string) {
	headers.Set("openai-sentinel-chat-requirements-token", backend.Auth.Token)
	if backend.Auth.PrepareToken != "" {
		headers.Set("openai-sentinel-chat-requirements-prepare-token", backend.Auth.PrepareToken)
	}
	if backend.Auth.ProofWork.Ospt != "" {
		headers.Set("openai-sentinel-proof-token", backend.Auth.ProofWork.Ospt)
	}
	if backend.Auth.TurnstileToken != "" {
		headers.Set("openai-sentinel-turnstile-token", backend.Auth.TurnstileToken)
	}
	if soToken := backend.EnsureSOToken(); soToken != "" {
		headers.Set("openai-sentinel-so-token", soToken)
	}
	if turnTraceID != "" {
		headers.Set("x-oai-turn-trace-id", turnTraceID)
	}
}

func partialQueryFromChatRequest(chatReq *chat.Request) map[string]interface{} {
	// 浏览器 prepare 的 partial_query 始终是纯文本 draft（不含图片/附件 part）。
	return map[string]interface{}{
		"id":      uuid.New().String(),
		"author":  map[string]interface{}{"role": "user"},
		"content": map[string]interface{}{"content_type": "text", "parts": []string{partialQueryText(chatReq)}},
	}
}

// prepareContextualInfo 对齐 2026-12 抓包：/f/conversation/prepare 的 client_contextual_info
// 只包含位置授权/前端标记/推送能力，不含 is_dark_mode / 页面尺寸等发送态字段；
// supported_beacon_actions 此时只有 open_plan_pricing。
func prepareContextualInfo(info chat.ClientContextualInfo) map[string]interface{} {
	// 发送态（/f/conversation）才带 open_dot_with_draft；prepare 阶段只有 open_plan_pricing。
	actions := []string{"open_plan_pricing"}
	return map[string]interface{}{
		"supports_precise_location_deferral": info.SupportsPreciseLocationDeferral,
		"app_name":                           "chatgpt.com",
		"app_surface":                        "codex_browser",
		"supported_beacon_actions":           actions,
		"has_web_push_capabilities":          info.HasWebPushCapabilities,
		"web_push_notification_permission":   info.WebPushNotificationPermission,
	}
}

func latestUserMessage(messages []chat.Message) chat.Message {
	for i := len(messages) - 1; i >= 0; i-- {
		if strings.TrimSpace(messages[i].Author.Role) == "user" {
			return messages[i]
		}
	}
	if len(messages) > 0 {
		return messages[len(messages)-1]
	}
	return chat.Message{Content: chat.Content{ContentType: "text", Parts: []interface{}{""}}}
}

func attachmentMimeTypes(chatReq *chat.Request) []string {
	seen := make(map[string]bool)
	result := make([]string, 0)
	for _, message := range chatReq.Messages {
		attachments, ok := message.Metadata["attachments"].([]chat.Attachment)
		if !ok {
			continue
		}
		for _, item := range attachments {
			mimeType := strings.TrimSpace(item.MimeType)
			if mimeType != "" && !seen[mimeType] {
				seen[mimeType] = true
				result = append(result, mimeType)
			}
		}
	}
	return result
}

const conversationTurnActionsHeader = "open_entity_detail,run_plugin_tool,run_action_plugin,launch_ecosystem_widget,open_chatgpt_plan_review,open_chatgpt_plan_review_direct,open_chatgpt_plan_review_preferred_pro_tier,use_music_player"

// applyConversationTurnHeaders 设置 2026-12 抓包中 /f/conversation(-prepare) 的 composer/UI 能力头。
func applyConversationTurnHeaders(headers tls_client_httpi.Headers) {
	headers.Set("oai-genui-client-actions", conversationTurnActionsHeader)
	headers.Set("x-oai-mcp-form-version", "2")
	headers.Set("x-openai-beacon-dot-drafts", "1")
	headers.Set("x-openai-beacon-dot-handoff", "2")
	headers.Set("x-openai-beacon-google-auth", "1")
	headers.Set("x-openai-beacon-workspace-discovery-plugin-usage", "1")
}

// applyConversationSentinelHeaders 对齐 2026-12 抓包：/f/conversation 只带 prepare-token / proof / turnstile / so，
// 不再发送 finalize 返回的 chat-requirements-token（该 token 留给 sentinel ping 使用）。
func applyConversationSentinelHeaders(headers tls_client_httpi.Headers, backend *chatgpt_backend.Client, turnTraceID string) {
	if backend == nil || backend.Auth == nil {
		return
	}
	if backend.Auth.PrepareToken != "" {
		headers.Set("openai-sentinel-chat-requirements-prepare-token", backend.Auth.PrepareToken)
	}
	if backend.Auth.ProofWork.Ospt != "" {
		headers.Set("openai-sentinel-proof-token", backend.Auth.ProofWork.Ospt)
	}
	if backend.Auth.TurnstileToken != "" {
		headers.Set("openai-sentinel-turnstile-token", backend.Auth.TurnstileToken)
	}
	if soToken := backend.EnsureSOToken(); soToken != "" {
		headers.Set("openai-sentinel-so-token", soToken)
	}
	if turnTraceID != "" {
		headers.Set("x-oai-turn-trace-id", turnTraceID)
	}
}

// conversationInit 调用 /backend-api/conversation/init 建立会话上下文（对齐浏览器每轮都会调用）。
// 失败不阻断主链路（与原版 aurora 行为一致）。
func conversationInit(backend *chatgpt_backend.Client) {
	if backend == nil {
		return
	}
	path := "/backend-api/conversation/init"
	url := backend.BaseURL + path
	timezone, offset := backend.ChatTimezone()
	payload := map[string]interface{}{
		"conversation_id":         nil,
		"conversation_origin":     nil,
		"gizmo_id":                nil,
		"requested_default_model": nil,
		"system_hints":            nil,
		"timezone":                timezone,
		"timezone_offset_min":     offset,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	headers, cookies := backend.Headers(url)
	headers.Set("accept", "*/*")
	headers.Set("content-type", "application/json")
	headers.Set("x-openai-target-path", path)
	headers.Set("x-openai-target-route", path)
	headers.Set("x-openai-rate-limit-join-workspace-composer", "1")
	headers.Set("x-openai-image-gen-result", "1")
	resp, err := backend.HTTP.Request(tls_client_httpi.POST, url, headers, cookies, bytes.NewReader(body))
	if err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	_ = resp.Body.Close()
}

// jsStringLength 返回 JS 语义的字符串长度（UTF-16 code units），对齐浏览器 draft.length。
func jsStringLength(text string) int {
	n := 0
	for _, r := range text {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// partialQueryText 返回最后一条 user 消息文本（用于 prepare 的 draft_length）。
func partialQueryText(chatReq *chat.Request) string {
	message := latestUserMessage(chatReq.Messages)
	texts := make([]string, 0, len(message.Content.Parts))
	for _, part := range message.Content.Parts {
		if text, ok := part.(string); ok {
			texts = append(texts, text)
		}
	}
	return strings.Join(texts, "")
}
