package service

import (
	"bytes"
	"chat2api/app/browserfp"
	"chat2api/app/chatgpt_backend"
	"chat2api/app/common"
	"chat2api/app/types/chat"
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

func sendChatRequest(c *gin.Context, chatReq *chat.Request) (*http.Response, *chatgpt_backend.Client, error) {
	backend, err := chatgpt_backend.NewWithContext(c.Request.Context(), c.Request.Header.Get("Authorization"), chatgpt_backend.Retry())
	if err != nil {
		return nil, nil, err
	}
	if err := prepareChatVisionInputs(backend, chatReq); err != nil {
		return nil, backend, err
	}
	applyChatTargetDefaults(backend, chatReq)
	response, err := sendChatRequestWithBackend(backend, chatReq)
	if err != nil {
		return nil, backend, err
	}
	return response, backend, nil
}

func sendChatRequestWithBackend(backend *chatgpt_backend.Client, chatReq *chat.Request) (*http.Response, error) {
	if backend == nil {
		return nil, fmt.Errorf("backend client is nil")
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
		// 2026-12 抓包: oai-echo-logs 为空串；不再发送 oai-telemetry。
		headers.Set("oai-echo-logs", "")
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
	return response, nil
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
		info.PageHeight = fp.ScreenHeight - 66
		if info.PageHeight < 600 {
			info.PageHeight = 600
		}
		info.PageWidth = fp.ScreenWidth - 196
		if info.PageWidth < 800 {
			info.PageWidth = 800
		}
	}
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
		"client_contextual_info":      chatReq.ClientContextualInfo,
		"browser_context":             map[string]string{"instance_id": browserfp.BrowserInstanceID()},
		"supported_encodings":         []string{"v1"},
		"client_prepare_state":        string(prepareState),
		"client_prepare_dispatch":     "debounced",
		"client_prepare_source":       "composer_editor_state",
		"local_function_names":        []string{"local.continue_in_work"},
		"client_prepare_draft_length": len([]rune(partialText)),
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
	message := latestUserMessage(chatReq.Messages)
	return map[string]interface{}{
		"id":      uuid.New().String(),
		"author":  map[string]interface{}{"role": "user"},
		"content": message.Content,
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
	resp, err := backend.HTTP.Request(tls_client_httpi.POST, url, headers, cookies, bytes.NewReader(body))
	if err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	_ = resp.Body.Close()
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
