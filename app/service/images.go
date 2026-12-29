package service

import (
	"bufio"
	"chat2api/app/chatgpt_backend"
	"chat2api/app/common"
	"chat2api/app/platform"
	"chat2api/app/store"
	"chat2api/app/token_pool"
	"chat2api/app/types/chat"
	"chat2api/app/types/completions"
	"chat2api/app/types/responses"
	"chat2api/pkg/logx"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aurorax-neo/tls_client_httpi"
	"github.com/google/uuid"

	"github.com/gin-gonic/gin"
)

type ImagesGenerationsRequest struct {
	Model          string `json:"model"`
	Prompt         string `json:"prompt"`
	N              int    `json:"n"`
	Size           string `json:"size"`
	Quality        string `json:"quality"`
	ResponseFormat string `json:"response_format"`
}

type ImagesEditsRequest struct {
	Model          string      `json:"model"`
	Prompt         string      `json:"prompt"`
	N              int         `json:"n"`
	Size           string      `json:"size"`
	Quality        string      `json:"quality"`
	ResponseFormat string      `json:"response_format"`
	Image          interface{} `json:"image"`
	Images         interface{} `json:"images"`
	ImageURL       interface{} `json:"image_url"`
}

type ImagesResponse struct {
	Created int64            `json:"created"`
	Data    []ImagesRespItem `json:"data"`
}

type ImagesRespItem struct {
	B64JSON       string `json:"b64_json,omitempty"`
	URL           string `json:"url,omitempty"`
	RevisedPrompt string `json:"revised_prompt,omitempty"`
}

func guardImageRequest(c *gin.Context, model, prompt string) (string, bool) {
	if !checkModelAllowed(c, model) {
		return prompt, false
	}
	if st := store.Get(); st != nil {
		dec := st.ModerateRequest(prompt)
		if dec.Blocked {
			common.ErrorResponse(c, http.StatusBadRequest, "content blocked by moderation policy: "+dec.Rule, nil)
			return prompt, false
		}
		if dec.Action == "mask" && dec.Text != prompt {
			prompt = dec.Text
		}
	}
	kind, _, ok := resolveActivePlatformAdapter(c)
	if !ok {
		return prompt, false
	}
	if kind != platform.ChatGPT {
		common.ErrorResponse(c, http.StatusNotImplemented, fmt.Sprintf("platform %q does not support /v1/images endpoints", kind), nil)
		return prompt, false
	}
	return prompt, true
}

func ImagesGenerations(c *gin.Context) {
	start := time.Now()
	req := &ImagesGenerationsRequest{}
	if err := c.BindJSON(req); err != nil {
		common.ErrorResponse(c, http.StatusBadRequest, "Invalid parameter", nil)
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		common.ErrorResponse(c, http.StatusBadRequest, "prompt is required", nil)
		return
	}
	moderatedPrompt, ok := guardImageRequest(c, req.Model, req.Prompt)
	if !ok {
		return
	}
	req.Prompt = moderatedPrompt
	result, err := runOpenAIImages(c, req.Prompt, nil, imageOptions{
		Model:          req.Model,
		N:              req.N,
		Size:           req.Size,
		Quality:        req.Quality,
		ResponseFormat: req.ResponseFormat,
	})
	if err != nil {
		logx.WithContext(c.Request.Context()).Warnf("image generation failed: %v", err)
		status := upstreamErrorStatus(err)
		recordGatewayUsage(c, req.Model, "/v1/images/generations", false, 0, 0, 0, 0, time.Since(start).Milliseconds(), status)
		common.ErrorResponse(c, status, "image generation failed", sanitizeClientUpstreamError(err))
		return
	}
	count := len(result.Data)
	if count <= 0 {
		count = 1
	}
	recordImageUsage(c, req.Model, count, "/v1/images/generations", time.Since(start).Milliseconds())
	c.JSON(http.StatusOK, result)
}

func ImagesEdits(c *gin.Context) {
	if strings.HasPrefix(strings.ToLower(c.ContentType()), "multipart/form-data") {
		handleMultipartImagesEdits(c)
		return
	}
	start := time.Now()
	req := &ImagesEditsRequest{}
	if err := c.BindJSON(req); err != nil {
		common.ErrorResponse(c, http.StatusBadRequest, "Invalid parameter", nil)
		return
	}
	images := imageValuesFromJSON(req.Image, req.Images, req.ImageURL)
	if len(images) == 0 {
		common.ErrorResponse(c, http.StatusBadRequest, "image is required", nil)
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		common.ErrorResponse(c, http.StatusBadRequest, "prompt is required", nil)
		return
	}
	moderatedPrompt, ok := guardImageRequest(c, req.Model, req.Prompt)
	if !ok {
		return
	}
	req.Prompt = moderatedPrompt
	result, err := runOpenAIImages(c, req.Prompt, images, imageOptions{
		Model:          req.Model,
		N:              req.N,
		Size:           req.Size,
		Quality:        req.Quality,
		ResponseFormat: req.ResponseFormat,
	})
	if err != nil {
		logx.WithContext(c.Request.Context()).Warnf("image edit failed: %v", err)
		status := upstreamErrorStatus(err)
		recordGatewayUsage(c, req.Model, "/v1/images/edits", false, 0, 0, 0, 0, time.Since(start).Milliseconds(), status)
		common.ErrorResponse(c, status, "image edit failed", sanitizeClientUpstreamError(err))
		return
	}
	count := len(result.Data)
	if count <= 0 {
		count = 1
	}
	recordImageUsage(c, req.Model, count, "/v1/images/edits", time.Since(start).Milliseconds())
	c.JSON(http.StatusOK, result)
}

func handleMultipartImagesEdits(c *gin.Context) {
	start := time.Now()
	if err := c.Request.ParseMultipartForm(32 << 20); err != nil {
		common.ErrorResponse(c, http.StatusBadRequest, "Invalid multipart form", err.Error())
		return
	}
	prompt := strings.TrimSpace(c.PostForm("prompt"))
	if prompt == "" {
		common.ErrorResponse(c, http.StatusBadRequest, "prompt is required", nil)
		return
	}
	images, err := multipartImageValues(c)
	if err != nil {
		common.ErrorResponse(c, http.StatusBadRequest, "Invalid image", err.Error())
		return
	}
	if len(images) == 0 {
		common.ErrorResponse(c, http.StatusBadRequest, "image is required", nil)
		return
	}
	model := c.PostForm("model")
	moderatedPrompt, ok := guardImageRequest(c, model, prompt)
	if !ok {
		return
	}
	prompt = moderatedPrompt
	result, err := runOpenAIImages(c, prompt, images, imageOptions{
		Model:          model,
		N:              intFromString(c.PostForm("n")),
		Size:           c.PostForm("size"),
		Quality:        c.PostForm("quality"),
		ResponseFormat: c.PostForm("response_format"),
	})
	if err != nil {
		logx.WithContext(c.Request.Context()).Warnf("multipart image edit failed: %v", err)
		status := upstreamErrorStatus(err)
		recordGatewayUsage(c, model, "/v1/images/edits", false, 0, 0, 0, 0, time.Since(start).Milliseconds(), status)
		common.ErrorResponse(c, status, "image edit failed", sanitizeClientUpstreamError(err))
		return
	}
	count := len(result.Data)
	if count <= 0 {
		count = 1
	}
	recordImageUsage(c, model, count, "/v1/images/edits", time.Since(start).Milliseconds())
	c.JSON(http.StatusOK, result)
}

type imageOptions struct {
	Model          string
	N              int
	Size           string
	Quality        string
	ResponseFormat string
}

func runOpenAIImages(c *gin.Context, prompt string, images []string, opts imageOptions) (*ImagesResponse, error) {
	n := opts.N
	if n <= 0 {
		n = 1
	}
	if n > 4 {
		return nil, fmt.Errorf("n must be less than or equal to 4")
	}
	tool := normalizeCodexImageTool(responses.Tool{
		Type:         "image_generation",
		Model:        opts.Model,
		Size:         opts.Size,
		Quality:      opts.Quality,
		OutputFormat: outputFormatFromResponseFormat(opts.ResponseFormat),
	}, len(images) > 0)
	items := make([]ImagesRespItem, 0, n)
	for i := 0; i < n; i++ {
		completed, err := collectOpenAIImageResponse(c, prompt, images, tool)
		if err != nil {
			return nil, err
		}
		b64, revised := imageResultFromCompleted(completed)
		if b64 == "" {
			return nil, fmt.Errorf("upstream completed without generating images")
		}
		items = append(items, openAIImageItem(b64, revised, opts.ResponseFormat))
	}
	return &ImagesResponse{Created: time.Now().Unix(), Data: items}, nil
}

func collectOpenAIImageResponse(c *gin.Context, prompt string, images []string, tool responses.Tool) (map[string]interface{}, error) {
	return collectConversationImageResponse(c, prompt, images, tool)
}

func collectConversationImageResponse(c *gin.Context, prompt string, images []string, tool responses.Tool) (map[string]interface{}, error) {
	if len(images) == 0 {
		return collectAuroraConversationImageResponse(c, prompt, tool)
	}
	chatReq := imageConversationRequest(prompt, images, tool)
	resp, backend, err := sendChatRequest(c, chatReq)
	if backend != nil {
		setGatewayAccountID(c, backend.StoreAccountID)
		defer backend.Release()
	}
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, handleImageUpstreamHTTPError(c, resp, backend)
	}
	return collectConversationImageFromSSE(c.Request.Context(), resp.Body, backend)
}

func collectAuroraConversationImageResponse(c *gin.Context, prompt string, tool responses.Tool) (map[string]interface{}, error) {
	// 与普通对话共用 2026-12 线上协议（conversation/init + prepare + 新 WireBody + 新请求头）。
	chatReq := imageConversationRequest(prompt, nil, tool)
	resp, backend, err := sendChatRequest(c, chatReq)
	if backend != nil {
		setGatewayAccountID(c, backend.StoreAccountID)
		defer backend.Release()
	}
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, handleImageUpstreamHTTPError(c, resp, backend)
	}
	return collectConversationImageFromSSE(c.Request.Context(), resp.Body, backend)
}

func handleImageUpstreamHTTPError(c *gin.Context, resp *http.Response, backend *chatgpt_backend.Client) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	var accID int64
	var accAuth string
	if backend != nil {
		accID = backend.StoreAccountID
		accAuth = backend.AccAuth
	}
	logx.WithContext(c.Request.Context()).Warnf(
		"image upstream returned status %d (account_id=%d token=%s): %s",
		resp.StatusCode, accID, maskUpstreamToken(accAuth), truncateLogBody(body),
	)
	if resp.StatusCode == http.StatusTooManyRequests {
		canUseAt := rateLimitCanUseAt(resp, body)
		cooldownBackendAccount(accAuth, accID, canUseAt)
		return &upstreamStatusError{
			status:    http.StatusTooManyRequests,
			clientMsg: "upstream rate limit exceeded",
		}
	}
	return &upstreamStatusError{
		status:    resp.StatusCode,
		clientMsg: fmt.Sprintf("upstream returned status %d", resp.StatusCode),
	}
}

func cooldownBackendAccount(accessToken string, storeAccountID int64, canUseAt int64) {
	pool := token_pool.GetAccessTokenPool()
	if storeAccountID > 0 {
		pool.SetCanUseAtByStoreAccountID(storeAccountID, accessToken, canUseAt)
		if st := store.Get(); st != nil {
			st.SetAccountRateLimit(storeAccountID, canUseAt)
		}
		return
	}
	pool.SetCanUseAt(accessToken, canUseAt)
	if meta := pool.FindByToken(accessToken); meta != nil && meta.StoreAccountID > 0 {
		if st := store.Get(); st != nil {
			st.SetAccountRateLimit(meta.StoreAccountID, canUseAt)
		}
	}
}

func auroraImageMessages(prompt string) []map[string]interface{} {
	return []map[string]interface{}{{
		"id":          uuid.New().String(),
		"author":      map[string]string{"role": "user"},
		"create_time": time.Now().Unix(),
		"content":     map[string]interface{}{"content_type": "text", "parts": []string{prompt}},
		"metadata": map[string]interface{}{
			"developer_mode_connector_ids": []interface{}{},
			"selected_github_repos":        []interface{}{},
			"selected_all_github_repos":    false,
			"system_hints":                 []string{"picture_v2"},
			"serialization_metadata":       map[string]interface{}{"custom_symbol_offsets": []interface{}{}},
		},
	}}
}

func imageConversationRequest(prompt string, images []string, tool responses.Tool) *chat.Request {
	content := interface{}(prompt)
	if len(images) > 0 {
		parts := make([]interface{}, 0, len(images)+1)
		for _, image := range images {
			parts = append(parts, map[string]interface{}{"type": "input_image", "image_url": normalizeImageDataURL(image)})
		}
		parts = append(parts, prompt)
		content = parts
	}
	req := completions.BuildChatRequest(&completions.ApiReq{
		Model: imageChatModel(tool.Model),
		Messages: []completions.ApiMessage{{
			Role:    "user",
			Content: content,
		}},
		ParentMessageId: uuid.New().String(),
	})
	req.SystemHints = []string{"picture_v2"}
	if len(req.Messages) > 0 {
		req.Messages[0].Metadata = map[string]interface{}{
			"developer_mode_connector_ids": []interface{}{},
			"selected_github_repos":        []interface{}{},
			"selected_all_github_repos":    false,
			"system_hints":                 []string{"picture_v2"},
			"serialization_metadata":       map[string]interface{}{"custom_symbol_offsets": []interface{}{}},
		}
	}
	return req
}

func imageChatModel(model string) string {
	model = strings.TrimSpace(model)
	if model == "" || strings.HasPrefix(model, "dall-e") {
		model = "gpt-image-2"
	}
	if model == "gpt-image-2" || strings.HasPrefix(model, "gpt-image") {
		return "auto"
	}
	return model
}

func collectConversationImageFromSSE(ctx context.Context, body io.Reader, backend *chatgpt_backend.Client) (map[string]interface{}, error) {
	reader := bufio.NewReader(body)
	var lastMessage string
	var conversationID string
	for {
		line, err := readBoundedSSELine(reader, maxGatewaySSELineBytes)
		if err != nil && (err != io.EOF || len(line) == 0) {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		trimmedLine := strings.TrimLeft(line, " \t")
		if !strings.HasPrefix(trimmedLine, "data:") {
			if err == io.EOF {
				break
			}
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(trimmedLine, "data:"))
		if payload == "" || payload == "[DONE]" {
			if err == io.EOF {
				break
			}
			continue
		}
		var event map[string]interface{}
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			continue
		}
		if id := strings.TrimSpace(responseStringValue(event["conversation_id"], "")); id != "" && conversationID == "" {
			conversationID = id
		}
		if upstreamErr := strings.TrimSpace(responseStringValue(event["error"], "")); upstreamErr != "" {
			return nil, fmt.Errorf("upstream image generation failed: %s", upstreamErr)
		}
		if message := responseMapValue(event["message"]); len(message) > 0 {
			if status := strings.TrimSpace(responseStringValue(message["status"], "")); status == "failed" {
				return nil, fmt.Errorf("upstream image generation failed")
			}
		}
		if b64, revised := imageResultFromCompleted(event); b64 != "" {
			return conversationImageCompleted(b64, revised), nil
		}
		if text := assistantRawText(event, lastMessage); text != "" {
			lastMessage = text
		}
	}
	if backend != nil && conversationID != "" {
		if completed, err := pollConversationImageResult(ctx, backend, conversationID); err == nil {
			return completed, nil
		} else if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if lastMessage != "" {
		return nil, fmt.Errorf("upstream completed without image: %s", lastMessage)
	}
	return nil, fmt.Errorf("upstream completed without generating images")
}

func pollConversationImageResult(ctx context.Context, backend *chatgpt_backend.Client, conversationID string) (map[string]interface{}, error) {
	var lastErr error
	for i := 0; i < 45; i++ {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if i > 0 {
			timer := time.NewTimer(2 * time.Second)
			if ctx != nil {
				select {
				case <-ctx.Done():
					timer.Stop()
					return nil, ctx.Err()
				case <-timer.C:
				}
			} else {
				<-timer.C
			}
		}
		conversation, err := fetchConversation(backend, conversationID)
		if err != nil {
			lastErr = err
			continue
		}
		if b64, revised := imageResultFromCompleted(conversation); b64 != "" {
			return conversationImageCompleted(b64, revised), nil
		}
		if message := findImageGenerationError(conversation); message != "" {
			return nil, fmt.Errorf("upstream image generation failed: %s", message)
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("upstream completed without generating images")
}

func fetchConversation(backend *chatgpt_backend.Client, conversationID string) (map[string]interface{}, error) {
	path := "/backend-api/conversation/" + conversationID
	url := backend.BaseURL + path
	headers, cookies := backend.Headers(url)
	delete(headers, "origin")
	headers.Set("accept", "application/json")
	headers.Set("content-type", "application/json")
	headers.Set("x-openai-image-gen-result", "1")
	resp, err := backend.HTTP.Request(tls_client_httpi.GET, url, headers, cookies, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get conversation failed: status=%d body=%s", resp.StatusCode, string(body))
	}
	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func findImageGenerationError(value interface{}) string {
	switch v := value.(type) {
	case map[string]interface{}:
		itemType := strings.TrimSpace(responseStringValue(v["type"], ""))
		if itemType == "content_policy_violation" || itemType == "content_policy_error" {
			if message := strings.TrimSpace(responseStringValue(v["message"], "")); message != "" {
				return message
			}
			return "Image generation was rejected by the upstream content policy."
		}
		if code := strings.ToLower(strings.TrimSpace(responseStringValue(v["code"], ""))); strings.Contains(code, "content_policy") {
			if message := strings.TrimSpace(responseStringValue(v["message"], "")); message != "" {
				return message
			}
			return "Image generation was rejected by the upstream content policy."
		}
		for _, child := range v {
			if message := findImageGenerationError(child); message != "" {
				return message
			}
		}
	case []interface{}:
		for _, child := range v {
			if message := findImageGenerationError(child); message != "" {
				return message
			}
		}
	}
	return ""
}

func conversationImageCompleted(b64 string, revised string) map[string]interface{} {
	item := map[string]interface{}{
		"type":           "image_generation_call",
		"status":         "completed",
		"result":         b64,
		"revised_prompt": revised,
	}
	return map[string]interface{}{
		"id":      "resp_" + uuid.New().String(),
		"object":  "response",
		"created": time.Now().Unix(),
		"status":  "completed",
		"output":  []interface{}{item},
	}
}

func maskUpstreamToken(token string) string {
	token = strings.TrimSpace(strings.TrimPrefix(token, "Bearer "))
	if len(token) <= 12 {
		return "***"
	}
	return token[:8] + "..." + token[len(token)-4:]
}

func openAIImageItem(b64 string, revisedPrompt string, responseFormat string) ImagesRespItem {
	val := strings.TrimSpace(b64)
	if strings.HasPrefix(val, "http://") || strings.HasPrefix(val, "https://") {
		return ImagesRespItem{URL: val, RevisedPrompt: revisedPrompt}
	}
	if strings.EqualFold(strings.TrimSpace(responseFormat), "url") {
		if strings.HasPrefix(val, "data:image/") {
			return ImagesRespItem{URL: val, RevisedPrompt: revisedPrompt}
		}
		return ImagesRespItem{URL: "data:image/png;base64," + val, RevisedPrompt: revisedPrompt}
	}
	return ImagesRespItem{B64JSON: val, RevisedPrompt: revisedPrompt}
}

func outputFormatFromResponseFormat(responseFormat string) string {
	responseFormat = strings.TrimSpace(strings.ToLower(responseFormat))
	if responseFormat == "" || responseFormat == "b64_json" || responseFormat == "url" {
		return "png"
	}
	return responseFormat
}

func imageResultFromCompleted(value interface{}) (string, string) {
	switch v := value.(type) {
	case map[string]interface{}:
		result := strings.TrimSpace(responseStringValue(v["result"], ""))
		if result != "" {
			return stripImageDataURL(result), responseStringValue(v["revised_prompt"], "")
		}
		for _, key := range []string{"b64_json", "image", "url"} {
			if text := strings.TrimSpace(responseStringValue(v[key], "")); text != "" {
				return stripImageDataURL(text), responseStringValue(v["revised_prompt"], "")
			}
		}
		for _, child := range v {
			if b64, revised := imageResultFromCompleted(child); b64 != "" {
				if revised == "" {
					revised = responseStringValue(v["revised_prompt"], "")
				}
				return b64, revised
			}
		}
	case []interface{}:
		for _, child := range v {
			if b64, revised := imageResultFromCompleted(child); b64 != "" {
				return b64, revised
			}
		}
	}
	return "", ""
}

func stripImageDataURL(value string) string {
	value = strings.TrimSpace(value)
	if comma := strings.Index(value, ","); strings.HasPrefix(value, "data:image/") && comma >= 0 {
		return strings.TrimSpace(value[comma+1:])
	}
	return value
}

func imageValuesFromJSON(values ...interface{}) []string {
	images := make([]string, 0)
	for _, value := range values {
		collectImageValues(value, &images)
	}
	return images
}

func collectImageValues(value interface{}, images *[]string) {
	switch v := value.(type) {
	case string:
		if strings.TrimSpace(v) != "" {
			*images = append(*images, strings.TrimSpace(v))
		}
	case []interface{}:
		for _, item := range v {
			collectImageValues(item, images)
		}
	case map[string]interface{}:
		for _, key := range []string{"image_url", "url", "base64", "b64_json"} {
			if text := responseStringValue(v[key], ""); strings.TrimSpace(text) != "" {
				*images = append(*images, strings.TrimSpace(text))
				return
			}
		}
		if source, ok := v["source"].(map[string]interface{}); ok {
			collectImageValues(source["data"], images)
		}
	}
}

const maxMultipartImageBytes = 20 << 20 // 20 MiB per image

func multipartImageValues(c *gin.Context) ([]string, error) {
	form := c.Request.MultipartForm
	if form == nil {
		return nil, nil
	}
	images := make([]string, 0)
	for _, key := range []string{"image", "image[]", "images", "images[]"} {
		for _, header := range form.File[key] {
			file, err := header.Open()
			if err != nil {
				return nil, err
			}
			data, err := io.ReadAll(io.LimitReader(file, maxMultipartImageBytes+1))
			_ = file.Close()
			if err != nil {
				return nil, err
			}
			if len(data) > maxMultipartImageBytes {
				return nil, fmt.Errorf("image exceeds maximum size of 20MB")
			}
			if len(data) > 0 {
				images = append(images, base64.StdEncoding.EncodeToString(data))
			}
		}
	}
	for _, key := range []string{"image_url", "image_url[]"} {
		for _, value := range form.Value[key] {
			if strings.TrimSpace(value) != "" {
				images = append(images, strings.TrimSpace(value))
			}
		}
	}
	return images, nil
}

func intFromString(value string) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	var n int
	_, _ = fmt.Sscanf(value, "%d", &n)
	return n
}
