package service

import (
	"chat2api/app/chatgpt_backend"
	"chat2api/app/store"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type modelItem struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

type modelListResponse struct {
	Object string      `json:"object"`
	Data   []modelItem `json:"data"`
}

var fallbackModelSlugs = []string{
	"auto",
	"gpt-6",
	"gpt-6-t-mini",
	"gpt-5-6-t-mini",
	"gpt-5-6-mini",
	"gpt-5-6-mini",
}

var (
	upstreamModelsMu      sync.Mutex
	upstreamModelsCache   []chatgpt_backend.UpstreamModel
	upstreamModelsFetched time.Time
)

const upstreamModelsCacheTTL = 5 * time.Minute

// loadUpstreamModels 拉取并缓存 chatgpt.com 网页模型列表；失败时回退静态列表。
func loadUpstreamModels() ([]chatgpt_backend.UpstreamModel, bool) {
	upstreamModelsMu.Lock()
	defer upstreamModelsMu.Unlock()
	if len(upstreamModelsCache) > 0 && time.Since(upstreamModelsFetched) < upstreamModelsCacheTTL {
		return append([]chatgpt_backend.UpstreamModel(nil), upstreamModelsCache...), true
	}
	models, err := chatgpt_backend.FetchUpstreamModels()
	if err != nil || len(models) == 0 {
		if len(upstreamModelsCache) > 0 {
			return append([]chatgpt_backend.UpstreamModel(nil), upstreamModelsCache...), true
		}
		return nil, false
	}
	upstreamModelsCache = append([]chatgpt_backend.UpstreamModel(nil), models...)
	upstreamModelsFetched = time.Now()
	return append([]chatgpt_backend.UpstreamModel(nil), models...), true
}

// visibleUpstreamModels 过滤内部/保留模型，保留可正常对话的网页模型并确保 auto 在首位。
func visibleUpstreamModels() []chatgpt_backend.UpstreamModel {
	models, ok := loadUpstreamModels()
	if !ok {
		out := make([]chatgpt_backend.UpstreamModel, 0, len(fallbackModelSlugs))
		for _, slug := range fallbackModelSlugs {
			out = append(out, chatgpt_backend.UpstreamModel{Slug: slug, Title: slug})
		}
		return out
	}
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

// Models 对齐 OpenAI /v1/models 列表接口，返回上游网页模型 slug（带缓存）。
func Models(c *gin.Context) {
	upstream := visibleUpstreamModels()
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
		data = append(data, modelItem{ID: slug, Object: "model", Created: 0, OwnedBy: "openai"})
	}
	c.JSON(http.StatusOK, modelListResponse{Object: "list", Data: data})
}

// ModelsCodexCatalog 返回 Codex CLI 的 model_catalog_url 所需模型目录（含上下文窗口、推理等级等元数据）。
func ModelsCodexCatalog(c *gin.Context) {
	upstream := visibleUpstreamModels()
	entries := make([]map[string]interface{}, 0, len(upstream))
	seen := make(map[string]bool, len(upstream))
	priority := 1000
	for _, m := range upstream {
		slug := strings.TrimSpace(m.Slug)
		if slug == "" || seen[slug] {
			continue
		}
		seen[slug] = true
		entries = append(entries, codexCatalogModel(slug, m, priority))
		priority++
	}
	if len(entries) == 0 {
		for _, slug := range fallbackModelSlugs {
			entries = append(entries, codexCatalogModel(slug, chatgpt_backend.UpstreamModel{Slug: slug, Title: slug}, priority))
			priority++
		}
	}
	c.JSON(http.StatusOK, gin.H{"models": entries})
}

// codexCatalogModel 按 Codex CLI ModelInfo 结构生成模型条目。
func codexCatalogModel(slug string, m chatgpt_backend.UpstreamModel, priority int) map[string]interface{} {
	display := strings.TrimSpace(m.Title)
	if display == "" {
		display = slug
	}
	description := strings.TrimSpace(m.Description)
	if description == "" {
		description = "chat2api model " + slug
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
		"display_name":                      display + " (" + slug + ")",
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
		"context_window":                    200000,
		"max_context_window":                400000,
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
