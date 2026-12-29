package service

import (
	"chat2api/app/chatgpt_backend"
	"chat2api/app/common"
	"chat2api/app/conf"
	"chat2api/app/platform"
	"chat2api/app/store"
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type modelItem struct {
	ID              string   `json:"id"`
	Object          string   `json:"object"`
	Created         int64    `json:"created"`
	OwnedBy         string   `json:"owned_by"`
	DisplayName     string   `json:"display_name,omitempty"`
	Name            string   `json:"name,omitempty"`
	Description     string   `json:"description,omitempty"`
	ContextWindow   int      `json:"context_window,omitempty"`
	MaxOutputTokens int      `json:"max_output_tokens,omitempty"`
	Reasoning       *bool    `json:"reasoning,omitempty"`
	ReasoningLevels []string `json:"reasoning_levels,omitempty"`
}

type modelListResponse struct {
	Object string      `json:"object"`
	Data   []modelItem `json:"data"`
}

var fallbackModelSlugs = []string{
	"auto",
	"gpt-6",
	"gpt-6-t-mini",
	"gpt-6-mini",
	"gpt-6-t-mini-mini",
	"gpt-5-6-mini",
	"gpt-5-6-t-mini",
	"gpt-5-6-t-mini-mini",
}

type upstreamModelsCacheEntry struct {
	models    []chatgpt_backend.UpstreamModel
	fetchedAt time.Time
}

var (
	upstreamModelsMu    sync.Mutex
	upstreamModelsCache = make(map[int64]upstreamModelsCacheEntry)
)

// InvalidateUpstreamModelsCache 清空内置 ChatGPT 按分组隔离的上游模型列表缓存。
func InvalidateUpstreamModelsCache() {
	upstreamModelsMu.Lock()
	upstreamModelsCache = make(map[int64]upstreamModelsCacheEntry)
	upstreamModelsMu.Unlock()
}

const upstreamModelsCacheTTL = 5 * time.Minute
const pluginModelsCacheTTL = 2 * time.Minute

type pluginModelsCacheEntry struct {
	models    []platform.Model
	fetchedAt time.Time
}

var (
	pluginModelsMu    sync.Mutex
	pluginModelsCache = make(map[string]pluginModelsCacheEntry)
)

// InvalidatePluginModelsCache 清空指定外部平台（或全部，当 kind 为空时）的模型列表缓存。
func InvalidatePluginModelsCache(kind string) {
	k := strings.ToLower(strings.TrimSpace(kind))
	pluginModelsMu.Lock()
	defer pluginModelsMu.Unlock()
	if k == "" {
		pluginModelsCache = make(map[string]pluginModelsCacheEntry)
		return
	}
	prefix := k + "|"
	for key := range pluginModelsCache {
		if strings.HasPrefix(key, prefix) {
			delete(pluginModelsCache, key)
		}
	}
}

func loadPluginPlatformModels(ctx context.Context, kind platform.Kind, groupID int64, adapter platform.Adapter) ([]platform.Model, error) {
	cacheKey := string(kind) + "|" + strconv.FormatInt(groupID, 10)
	pluginModelsMu.Lock()
	if entry, ok := pluginModelsCache[cacheKey]; ok && len(entry.models) > 0 && time.Since(entry.fetchedAt) < pluginModelsCacheTTL {
		copied := append([]platform.Model(nil), entry.models...)
		pluginModelsMu.Unlock()
		return copied, nil
	}
	pluginModelsMu.Unlock()

	var creds *platform.Credentials
	if st := store.Get(); st != nil {
		cands := st.ListSchedulableAccountsByPlatform(string(kind), groupID)
		if len(cands) > 0 {
			creds = buildAccountCredentials(st, cands[0])
		}
	}
	models, err := adapter.Models(ctx, creds)
	if err != nil {
		return nil, err
	}
	if len(models) > 0 {
		pluginModelsMu.Lock()
		pluginModelsCache[cacheKey] = pluginModelsCacheEntry{
			models:    append([]platform.Model(nil), models...),
			fetchedAt: time.Now(),
		}
		pluginModelsMu.Unlock()
	}
	return models, nil
}

// loadUpstreamModels 拉取并缓存 chatgpt.com 网页模型列表；失败时回退静态列表。
func loadUpstreamModels() ([]chatgpt_backend.UpstreamModel, bool) {
	return loadUpstreamModelsForContext(context.Background(), 0)
}

func loadUpstreamModelsForContext(ctx context.Context, groupID int64) ([]chatgpt_backend.UpstreamModel, bool) {
	upstreamModelsMu.Lock()
	if entry, ok := upstreamModelsCache[groupID]; ok && len(entry.models) > 0 && time.Since(entry.fetchedAt) < upstreamModelsCacheTTL {
		copied := append([]chatgpt_backend.UpstreamModel(nil), entry.models...)
		upstreamModelsMu.Unlock()
		return copied, true
	}
	var stale []chatgpt_backend.UpstreamModel
	if entry, ok := upstreamModelsCache[groupID]; ok && len(entry.models) > 0 {
		stale = append([]chatgpt_backend.UpstreamModel(nil), entry.models...)
	}
	upstreamModelsMu.Unlock()

	models, err := chatgpt_backend.FetchUpstreamModelsWithContext(ctx)
	if err != nil || len(models) == 0 {
		if len(stale) > 0 {
			return stale, true
		}
		return nil, false
	}
	upstreamModelsMu.Lock()
	upstreamModelsCache[groupID] = upstreamModelsCacheEntry{
		models:    append([]chatgpt_backend.UpstreamModel(nil), models...),
		fetchedAt: time.Now(),
	}
	upstreamModelsMu.Unlock()
	return append([]chatgpt_backend.UpstreamModel(nil), models...), true
}

// filterVisibleUpstreamModels 过滤内部/保留模型，保留可正常对话的网页模型并确保 auto 在首位。
func filterVisibleUpstreamModels(models []chatgpt_backend.UpstreamModel) []chatgpt_backend.UpstreamModel {
	seen := make(map[string]bool)
	out := make([]chatgpt_backend.UpstreamModel, 0, len(models))
	for _, m := range models {
		slug := strings.TrimSpace(m.Slug)
		if slug == "" || seen[slug] {
			continue
		}
		lower := strings.ToLower(slug)
		if strings.Contains(lower, "alpha_model") || strings.Contains(lower, "reserved_gate") || lower == "research" {
			continue
		}
		// 工作模式模型（-wm / is_work_mode_model）对普通账号返回 403 work_subscription_required，不进入列表。
		if m.IsWorkModeModel || strings.HasSuffix(lower, "-wm") {
			continue
		}
		seen[slug] = true
		out = append(out, m)
	}
	// auto 放最前
	for i, m := range out {
		if m.Slug == "auto" && i > 0 {
			auto := out[i]
			out = append([]chatgpt_backend.UpstreamModel{auto}, append(out[:i], out[i+1:]...)...)
			break
		}
	}
	return out
}

func fallbackUpstreamModels() []chatgpt_backend.UpstreamModel {
	out := make([]chatgpt_backend.UpstreamModel, 0, len(fallbackModelSlugs))
	for _, slug := range fallbackModelSlugs {
		out = append(out, chatgpt_backend.UpstreamModel{Slug: slug, Title: slug})
	}
	return out
}

func directCallerBearerToken(c *gin.Context) (string, bool) {
	if c == nil || store.APIKeyFromContext(c.Request.Context()) != nil {
		return "", false
	}
	authHeader := strings.TrimSpace(c.Request.Header.Get("Authorization"))
	localToken := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	appConf := conf.GetApp()
	if direct, ok := appConf.DirectAccessToken(localToken); ok {
		return "Bearer " + direct, true
	}
	if appConf.EffectiveAllowDirectJWT() && strings.HasPrefix(authHeader, "Bearer eyJhbGciOiJSUzI1NiI") {
		return authHeader, true
	}
	return "", false
}

// visibleUpstreamModels 过滤内部/保留模型，保留可正常对话的网页模型并确保 auto 在首位。
func visibleUpstreamModels() []chatgpt_backend.UpstreamModel {
	models, ok := loadUpstreamModels()
	if !ok {
		return fallbackUpstreamModels()
	}
	return filterVisibleUpstreamModels(models)
}

func visibleUpstreamModelsForRequest(c *gin.Context) []chatgpt_backend.UpstreamModel {
	if directToken, ok := directCallerBearerToken(c); ok {
		models, err := chatgpt_backend.FetchUpstreamModelsWithToken(directToken)
		if err != nil || len(models) == 0 {
			return fallbackUpstreamModels()
		}
		return filterVisibleUpstreamModels(models)
	}
	ctx := context.Background()
	if c != nil && c.Request != nil {
		ctx = c.Request.Context()
	}
	models, ok := loadUpstreamModelsForContext(ctx, requestGroupID(c))
	if !ok {
		return fallbackUpstreamModels()
	}
	return filterVisibleUpstreamModels(models)
}

// Models 对齐 OpenAI /v1/models 列表接口，返回上游网页模型（带缓存）。
// 除标准 id 外，额外返回 display_name/name（模型全称，如 GPT-6 Thinking Mini）、description、
// context_window、reasoning、reasoning_levels 等字段，供客户端模型菜单展示完整名称与元数据。
func Models(c *gin.Context) {
	kind := requestPlatform(c)
	if kind != platform.ChatGPT {
		adapter := platform.GetAdapter(kind)
		if adapter == nil {
			common.ErrorResponse(c, http.StatusNotImplemented, fmt.Sprintf("platform %q is not enabled or plugin is not installed", kind), nil)
			return
		}
		pModels, err := loadPluginPlatformModels(c.Request.Context(), kind, requestGroupID(c), adapter)
		if err != nil {
			common.ErrorResponse(c, upstreamErrorStatus(err), "fetch plugin models failed", err.Error())
			return
		}
		allow := allowedModelsForRequest(c)
		data := make([]modelItem, 0, len(pModels))
		seen := make(map[string]bool, len(pModels))
		for _, m := range pModels {
			id := strings.TrimSpace(m.ID)
			if id == "" || seen[id] || !allow(id) {
				continue
			}
			seen[id] = true
			display := strings.TrimSpace(m.DisplayName)
			if display == "" {
				display = id
			}
			item := modelItem{
				ID:              id,
				Object:          "model",
				Created:         0,
				OwnedBy:         string(kind),
				DisplayName:     display,
				Name:            display,
				Description:     strings.TrimSpace(m.Description),
				ContextWindow:   m.ContextWindow,
				MaxOutputTokens: m.MaxOutputTokens,
			}
			if m.SupportsReasoning {
				reasoning := true
				item.Reasoning = &reasoning
				item.ReasoningLevels = defaultReasoningLevels()
			}
			data = append(data, item)
		}
		c.JSON(http.StatusOK, modelListResponse{Object: "list", Data: data})
		return
	}

	upstream := visibleUpstreamModelsForRequest(c)
	data := make([]modelItem, 0, len(upstream))
	seen := make(map[string]bool, len(upstream))
	allow := allowedModelsForRequest(c)
	for _, m := range upstream {
		slug := strings.TrimSpace(m.Slug)
		if slug == "" || seen[slug] {
			continue
		}
		if !allow(slug) {
			continue
		}
		seen[slug] = true
		data = append(data, modelItemFromUpstream(slug, m))
	}
	c.JSON(http.StatusOK, modelListResponse{Object: "list", Data: data})
}

// modelItemFromUpstream 把上游模型条目映射成 /v1/models 的 modelItem（含模型全称与能力元数据）。
func modelItemFromUpstream(slug string, m chatgpt_backend.UpstreamModel) modelItem {
	fullName := modelFullName(slug, m)
	item := modelItem{
		ID:          slug,
		Object:      "model",
		Created:     0,
		OwnedBy:     "openai",
		DisplayName: fullName,
		Name:        fullName,
		Description: strings.TrimSpace(m.Description),
	}
	if m.MaxTokens > 0 {
		item.ContextWindow = m.MaxTokens
	}
	if supportsModelReasoning(slug, m) {
		reasoning := true
		item.Reasoning = &reasoning
		item.ReasoningLevels = defaultReasoningLevels()
	}
	return item
}

// supportsModelReasoning 判断模型是否具备思考/推理能力。
func supportsModelReasoning(slug string, m chatgpt_backend.UpstreamModel) bool {
	switch strings.ToLower(strings.TrimSpace(m.ReasoningType)) {
	case "reasoning", "auto":
		return true
	case "none":
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(slug))
	return strings.Contains(lower, "-t-mini") || strings.Contains(lower, "thinking") || lower == "auto"
}

// defaultReasoningLevels 返回 Kettu/Codex 通用的推理强度档位（与 /v1/models/catalog 保持一致）。
func defaultReasoningLevels() []string {
	return []string{"low", "medium", "high", "xhigh", "max"}
}

// modelFullName 返回模型全称（展示名）。
// chatgpt.com /backend-api/models 的 title 只是系列简称：gpt-6 / gpt-6-mini / gpt-6-t-mini /
// gpt-6-t-mini-mini 的 title 全都是 "GPT-6"（gpt-5-6-* 全是 "GPT-5.6 Luna"），直接展示会分不清。
// 这里结合 slug 的变体后缀补全为可区分的全称：
//
//	gpt-6               -> GPT-6
//	gpt-6-mini          -> GPT-6 Mini
//	gpt-6-t-mini        -> GPT-6 Thinking Mini
//	gpt-6-t-mini-mini   -> GPT-6 Thinking Mini (Mini)
//	gpt-5-6-t-mini      -> GPT-5.6 Luna Thinking Mini
//	auto                -> Auto
func modelFullName(slug string, m chatgpt_backend.UpstreamModel) string {
	slug = strings.TrimSpace(slug)
	lower := strings.ToLower(slug)
	if lower == "auto" {
		return "Auto"
	}
	title := strings.TrimSpace(m.Title)
	if title == "" {
		title = slug
	}
	suffix := modelVariantSuffix(lower)
	if suffix == "" {
		return title
	}
	// 上游 title 已带变体描述时不重复追加。
	if strings.Contains(strings.ToLower(title), strings.ToLower(strings.TrimSpace(suffix))) {
		return title
	}
	return title + suffix
}

// modelVariantSuffix 从 slug 变体后缀推导全称后缀。
func modelVariantSuffix(lowerSlug string) string {
	switch {
	case strings.HasSuffix(lowerSlug, "-t-mini-mini"):
		return " Thinking Mini (Mini)"
	case strings.HasSuffix(lowerSlug, "-t-mini"):
		return " Thinking Mini"
	case strings.HasSuffix(lowerSlug, "-mini"):
		return " Mini"
	case strings.HasSuffix(lowerSlug, "-thinking"):
		return " Thinking"
	case strings.HasSuffix(lowerSlug, "-wm"):
		return " Work"
	default:
		return ""
	}
}

// ModelsCodexCatalog 返回 Codex CLI 的 model_catalog_url 所需模型目录（含上下文窗口、推理等级等元数据）。
func ModelsCodexCatalog(c *gin.Context) {
	kind := requestPlatform(c)
	if kind != platform.ChatGPT {
		adapter := platform.GetAdapter(kind)
		if adapter == nil {
			common.ErrorResponse(c, http.StatusNotImplemented, fmt.Sprintf("platform %q is not enabled or plugin is not installed", kind), nil)
			return
		}
		pModels, err := loadPluginPlatformModels(c.Request.Context(), kind, requestGroupID(c), adapter)
		if err != nil {
			common.ErrorResponse(c, upstreamErrorStatus(err), "fetch plugin models failed", err.Error())
			return
		}
		allow := allowedModelsForRequest(c)
		entries := make([]map[string]interface{}, 0, len(pModels))
		seen := make(map[string]bool, len(pModels))
		priority := 1000
		for _, m := range pModels {
			slug := strings.TrimSpace(m.ID)
			if slug == "" || seen[slug] || !allow(slug) {
				continue
			}
			seen[slug] = true
			title := strings.TrimSpace(m.DisplayName)
			if title == "" {
				title = slug
			}
			entries = append(entries, codexCatalogModel(slug, chatgpt_backend.UpstreamModel{
				Slug:        slug,
				Title:       title,
				Description: m.Description,
				MaxTokens:   m.ContextWindow,
			}, priority))
			priority++
		}
		c.JSON(http.StatusOK, gin.H{"models": entries})
		return
	}

	upstream := visibleUpstreamModelsForRequest(c)
	entries := make([]map[string]interface{}, 0, len(upstream))
	seen := make(map[string]bool, len(upstream))
	allow := allowedModelsForRequest(c)
	priority := 1000
	for _, m := range upstream {
		slug := strings.TrimSpace(m.Slug)
		if slug == "" || seen[slug] {
			continue
		}
		if !allow(slug) {
			continue
		}
		seen[slug] = true
		entries = append(entries, codexCatalogModel(slug, m, priority))
		priority++
	}
	if len(entries) == 0 {
		for _, slug := range fallbackModelSlugs {
			if !allow(slug) {
				continue
			}
			entries = append(entries, codexCatalogModel(slug, chatgpt_backend.UpstreamModel{Slug: slug, Title: slug}, priority))
			priority++
		}
	}
	c.JSON(http.StatusOK, gin.H{"models": entries})
}

// codexCatalogModel 按 Codex CLI ModelInfo 结构生成模型条目。
func codexCatalogModel(slug string, m chatgpt_backend.UpstreamModel, priority int) map[string]interface{} {
	display := modelFullName(slug, m)
	description := strings.TrimSpace(m.Description)
	if description == "" {
		description = "chat2api model " + slug
	}
	if slug == "auto" {
		// 2026-12-28 实测：免费账号思考消息额度用尽时上游会把 auto+reason 静默降级到
		// gpt-6-t-mini-mini(instant, auto:smaller_model:reached_message_cap)。
		// 在 Codex 模型目录里标注出来，引导用户选择稳定的思考模型。
		description += "（注意：思考额度用尽时上游可能把 auto 降级为 gpt-6-t-mini-mini；需要稳定思考请选择 gpt-6-t-mini）"
	}
	levels := []map[string]string{
		{"effort": "low", "description": "Fast responses with lighter reasoning"},
		{"effort": "medium", "description": "Balances speed and reasoning depth for everyday tasks"},
		{"effort": "high", "description": "Greater reasoning depth for complex problems"},
		{"effort": "xhigh", "description": "Extra high reasoning depth for complex problems"},
		{"effort": "max", "description": "Maximum reasoning depth for the hardest problems"},
	}
	return map[string]interface{}{
		"slug":                              slug,
		"display_name":                      display,
		"description":                       description,
		"default_reasoning_level":           "medium",
		"supported_reasoning_levels":        levels,
		"shell_type":                        "unified_exec",
		"visibility":                        "list",
		"supported_in_api":                  true,
		"priority":                          priority,
		"additional_speed_tiers":            []interface{}{},
		"service_tiers":                     []interface{}{},
		"availability_nux":                  nil,
		"upgrade":                           nil,
		"model_messages":                    map[string]interface{}{"instructions_template": codexCatalogInstructionsTemplate},
		"default_reasoning_summary":         "auto",
		"support_verbosity":                 true,
		"default_verbosity":                 "low",
		"apply_patch_tool_type":             nil,
		"web_search_tool_type":              "text_and_image",
		"truncation_policy":                 map[string]interface{}{"mode": "tokens", "limit": 10000},
		"supports_image_detail_original":    false,
		"context_window":                    catalogContextWindow(m),
		"max_context_window":                catalogContextWindow(m),
		"comp_hash":                         "2000",
		"effective_context_window_percent":  95,
		"experimental_supported_tools":      []interface{}{},
		"input_modalities":                  []string{"text", "image"},
		"supports_search_tool":              false,
		"supports_experimental_context":     false,
		"use_responses_lite":                false,
		"supports_reasoning_effort_updates": true,
		"node_repl_auto_review_required":    false,
		"node_repl_disabled":                true,
		"tool_mode":                         "default",
		"multi_agent_version":               "v1",
	}
}

const codexCatalogInstructionsTemplate = "You are Codex, a coding agent running in the user's terminal. Work with the user in their workspace, use the provided tools to inspect and change files and run commands, and keep answers concise and accurate."

// knownModelContextWindows 上游免费/常见模型上下文兜底值（tokens）。
// 用于 413 恢复和主动裁剪在模型目录缓存未命中时也有合理预算，避免超出上游 context 上限。
var knownModelContextWindows = map[string]int{
	"gpt-6":               34834,
	"gpt-6-mini":          34834,
	"gpt-5-6-mini":        34834,
	"gpt-6-t-mini":        262144,
	"gpt-6-t-mini-mini":   262144,
	"gpt-5-6-t-mini":      262144,
	"gpt-5-6-t-mini-mini": 262144,
	"auto":                34834,
}

// modelContextWindowTokens 返回模型上下文窗口（tokens）：优先使用已缓存的上游 /backend-api/models
// max_tokens；缓存未命中时用静态兜底；未知模型按保守值 32000。
func modelContextWindowTokens(model string) int {
	slug := strings.ToLower(strings.TrimSpace(model))
	if slug == "" {
		slug = "auto"
	}
	if limit := cachedUpstreamModelMaxTokens(slug); limit > 0 {
		return limit
	}
	if limit, ok := knownModelContextWindows[slug]; ok && limit > 0 {
		return limit
	}
	return 32000
}

// cachedUpstreamModelMaxTokens 只读已缓存的上游模型列表，不触发网络请求。
func cachedUpstreamModelMaxTokens(slug string) int {
	upstreamModelsMu.Lock()
	defer upstreamModelsMu.Unlock()
	for _, entry := range upstreamModelsCache {
		for _, m := range entry.models {
			if strings.EqualFold(strings.TrimSpace(m.Slug), slug) && m.MaxTokens > 0 {
				return m.MaxTokens
			}
		}
	}
	return 0
}

// allowedModelsForRequest 返回基于 API Key 分组模型白名单的过滤器（无 key/无白名单时全部允许）。
func allowedModelsForRequest(c *gin.Context) func(string) bool {
	key := store.APIKeyFromContext(c.Request.Context())
	if key == nil {
		return func(string) bool { return true }
	}
	st := store.Get()
	if st == nil {
		return func(string) bool { return true }
	}
	group := st.GetGroup(key.GroupID)
	if group == nil || len(group.ModelAllowlist) == 0 {
		return func(string) bool { return true }
	}
	return func(model string) bool { return group.AllowsModel(model) }
}

// catalogContextWindow 返回模型目录里的上下文档位（优先使用上游 max_tokens）。
func catalogContextWindow(m chatgpt_backend.UpstreamModel) int {
	if m.MaxTokens > 0 {
		return m.MaxTokens
	}
	return 200000
}
