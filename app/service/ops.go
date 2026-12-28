package service

import (
	"chat2api/app/chatgpt_backend"
	"chat2api/app/common"
	"chat2api/app/conf"
	"chat2api/app/platform"
	"chat2api/app/store"
	"chat2api/app/types/completions"
	"chat2api/app/types/responses"
	"chat2api/pkg/logx"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// runMonitorCheck 执行一次渠道监控检查：优先使用指定账号或分组首个账号探测平台可用性。
func runMonitorCheck(ctx context.Context, st *store.Store, m *store.Monitor) *store.Monitor {
	start := time.Now()
	var ok bool
	var errMsg string
	kind := platform.NormalizeKind(m.Platform)
	if kind == platform.ChatGPT {
		ok, errMsg = checkChatGPTMonitor(st, m)
	} else if adapter := platform.GetAdapter(kind); adapter != nil {
		creds := monitorCredentials(st, m, string(kind))
		if creds == nil {
			errMsg = "no active account available for monitor"
		} else {
			models, err := adapter.Models(ctx, creds)
			if err != nil {
				errMsg = err.Error()
			} else if len(models) == 0 {
				errMsg = "platform returned empty model list"
			} else {
				ok = true
			}
		}
	} else if m.GroupID > 0 {
		// 未注册 adapter 的预留平台只检查分组下是否存在可用账号
		creds := monitorCredentials(st, m, string(kind))
		if creds == nil {
			errMsg = "no active account in group"
		} else {
			ok = true
		}
	} else {
		errMsg = "platform adapter is not enabled: " + string(kind)
	}
	latency := time.Since(start).Milliseconds()
	if errMsg != "" {
		logx.WithContext(ctx).Warnf("monitor %d (%s) check failed: %s", m.ID, m.Name, errMsg)
	}
	return st.RecordMonitorResult(m.ID, ok, latency, errMsg)
}

// monitorCredentials 选择一个用于探测的账号凭证。
func monitorCredentials(st *store.Store, m *store.Monitor, kind string) *platform.Credentials {
	if st == nil {
		return nil
	}
	for _, a := range st.ListAccounts() {
		if a.Status != store.StatusActive || a.Platform != kind {
			continue
		}
		if m.AccountID != 0 && a.ID != m.AccountID {
			continue
		}
		if m.GroupID != 0 {
			matched := a.GroupID == m.GroupID
			for _, gid := range a.GroupIDs {
				if gid == m.GroupID {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		return &platform.Credentials{
			AccountID: a.ID, Name: a.Name, Platform: a.Platform,
			AccessToken: a.AccessToken, RefreshToken: a.RefreshToken, IDToken: a.IDToken,
			UpstreamAccountID: a.AccountID, TeamUserID: a.TeamUserID, PUID: a.PUID,
			ProxyURL: st.ProxyURL(a.ProxyID), BaseURL: a.BaseURL, Extra: a.Extra,
		}
	}
	return nil
}

// checkChatGPTMonitor 通过浏览器一致请求头检查 ChatGPT 账号 token 是否有效。
func checkChatGPTMonitor(st *store.Store, m *store.Monitor) (bool, string) {
	creds := monitorCredentials(st, m, string(platform.ChatGPT))
	if creds == nil {
		return false, "no active chatgpt account available for monitor"
	}
	// 构造轻量 client（不跑 sentinel）
	appConf := conf.GetApp()
	baseURL := strings.TrimRight(strings.TrimSpace(creds.BaseURL), "/")
	if baseURL == "" {
		baseURL = strings.TrimRight(strings.TrimSpace(appConf.ChatGPTBaseUrl), "/")
	}
	if baseURL == "" {
		baseURL = "https://chatgpt.com"
	}
	proxy := creds.ProxyURL
	if proxy == "" {
		proxy = strings.TrimSpace(appConf.Proxy)
	}
	ok, err := chatgpt_backend.ProbeAccountWithOptions(creds.AccessToken, chatgpt_backend.ProbeOptions{
		BaseURL:    baseURL,
		Proxy:      proxy,
		DeviceID:   strings.TrimSpace(creds.Extra["device_id"]),
		TeamUserID: strings.TrimSpace(creds.TeamUserID),
		PUID:       strings.TrimSpace(creds.PUID),
		Locale:     strings.TrimSpace(creds.Extra["locale"]),
	})
	if err != nil {
		return false, err.Error()
	}
	return ok, ""
}

// StartMonitorLoop 启动后台监控循环（每 30 秒扫描到期监控项）。
func StartMonitorLoop(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		checkDueMonitors(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				checkDueMonitors(ctx)
			}
		}
	}()
}

var monitorRunMu sync.Mutex
var monitorRunning = map[int64]bool{}

func checkDueMonitors(ctx context.Context) {
	st := store.Get()
	if st == nil {
		return
	}
	now := time.Now().Unix()
	for _, m := range st.ListMonitors() {
		if m.Status != store.StatusActive {
			continue
		}
		interval := int64(m.IntervalSec)
		if interval <= 0 {
			interval = 300
		}
		if m.LastCheckedAt > 0 && now-m.LastCheckedAt < interval {
			continue
		}
		monitorRunMu.Lock()
		if monitorRunning[m.ID] {
			monitorRunMu.Unlock()
			continue
		}
		monitorRunning[m.ID] = true
		monitorRunMu.Unlock()
		go func(m *store.Monitor) {
			defer func() {
				monitorRunMu.Lock()
				delete(monitorRunning, m.ID)
				monitorRunMu.Unlock()
			}()
			runMonitorCheck(ctx, st, m)
		}(m)
	}
}

// ─── 内容审核（请求侧） ─────────────────────────────────────────────────────

// applyRequestModeration 对请求中最后一条 user 消息做审核：block 拒绝、mask 改写。
// 返回 false 表示已写出拒绝响应，调用方应直接 return。
func applyRequestModeration(c *gin.Context, messages []completions.ApiMessage) ([]completions.ApiMessage, bool) {
	st := store.Get()
	if st == nil || len(messages) == 0 {
		return messages, true
	}
	// 收集可审核文本（最后一条 user 消息）
	idx := -1
	for i := len(messages) - 1; i >= 0; i-- {
		if strings.TrimSpace(messages[i].Role) == "user" {
			idx = i
			break
		}
	}
	if idx < 0 {
		return messages, true
	}
	text := apiMessageContentText(messages[idx].Content)
	if strings.TrimSpace(text) == "" {
		return messages, true
	}
	decision := st.ModerateRequest(text)
	if decision.Blocked {
		common.ErrorResponse(c, 400, "content blocked by moderation policy: "+decision.Rule, nil)
		return messages, false
	}
	if decision.Action == "mask" && decision.Text != text {
		out := make([]completions.ApiMessage, len(messages))
		copy(out, messages)
		out[idx].Content = maskMessageContentInPlace(st, out[idx].Content, decision.Text)
		return out, true
	}
	return messages, true
}

// maskMessageContentInPlace 在多模态内容数组中仅脱敏文本部分，完整保留 image_url/input_image 附件。
func maskMessageContentInPlace(st *store.Store, content interface{}, fallback string) interface{} {
	switch v := content.(type) {
	case string:
		return fallback
	case []interface{}:
		out := make([]interface{}, len(v))
		for i, item := range v {
			switch part := item.(type) {
			case string:
				out[i] = st.ModerateRequest(part).Text
			case map[string]interface{}:
				cp := make(map[string]interface{}, len(part))
				for k, val := range part {
					cp[k] = val
				}
				if text, ok := part["text"].(string); ok {
					cp["text"] = st.ModerateRequest(text).Text
				}
				out[i] = cp
			default:
				out[i] = item
			}
		}
		return out
	default:
		return fallback
	}
}

func apiMessageContentText(content interface{}) string {
	switch v := content.(type) {
	case nil:
		return ""
	case string:
		return v
	case []interface{}:
		var b strings.Builder
		for _, item := range v {
			if m, ok := item.(map[string]interface{}); ok {
				if text, ok := m["text"].(string); ok {
					b.WriteString(text)
				}
			} else if s, ok := item.(string); ok {
				b.WriteString(s)
			}
		}
		return b.String()
	default:
		data, _ := json.Marshal(v)
		return string(data)
	}
}

// applyResponsesRequestModeration 对 Responses API 请求的 input 做审核。
func applyResponsesRequestModeration(c *gin.Context, apiReq *responses.ApiReq) bool {
	st := store.Get()
	if st == nil || apiReq == nil {
		return true
	}
	text := responsesInputLastUserText(apiReq.Input)
	if strings.TrimSpace(text) == "" {
		// instructions 也可能包含恶意内容，但按最后用户输入策略只审 input 字符串
		if s, ok := apiReq.Input.(string); ok {
			text = s
		}
	}
	if strings.TrimSpace(text) == "" {
		return true
	}
	decision := st.ModerateRequest(text)
	if decision.Blocked {
		common.ErrorResponse(c, 400, "content blocked by moderation policy: "+decision.Rule, nil)
		return false
	}
	if decision.Action == "mask" && decision.Text != text {
		if _, ok := apiReq.Input.(string); ok {
			apiReq.Input = decision.Text
		} else {
			apiReq.Input = replaceResponsesLastUserText(st, apiReq.Input, decision.Text)
		}
	}
	return true
}

func responsesInputLastUserText(input interface{}) string {
	messages := completionMessagesFromResponseInput(input)
	for i := len(messages) - 1; i >= 0; i-- {
		if strings.TrimSpace(messages[i].Role) == "user" {
			return apiMessageContentText(messages[i].Content)
		}
	}
	return ""
}

func replaceResponsesLastUserText(st *store.Store, input interface{}, newText string) interface{} {
	items, ok := input.([]interface{})
	if !ok {
		return newText
	}
	out := make([]interface{}, len(items))
	copy(out, items)
	for i := len(out) - 1; i >= 0; i-- {
		item, ok := out[i].(map[string]interface{})
		if !ok {
			continue
		}
		role, _ := item["role"].(string)
		if role != "" && role != "user" {
			continue
		}
		cp := make(map[string]interface{}, len(item))
		for k, v := range item {
			cp[k] = v
		}
		cp["content"] = maskMessageContentInPlace(st, item["content"], newText)
		out[i] = cp
		return out
	}
	return out
}

var _ = fmt.Sprintf
var _ = time.Now
