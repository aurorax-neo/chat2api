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
		creds, credErr := monitorCredentials(st, m, string(kind))
		if credErr != nil {
			errMsg = credErr.Error()
		} else if creds == nil {
			errMsg = "no active account available for monitor"
		} else if tester, hasTester := adapter.(platform.AccountTester); hasTester {
			res, err := tester.TestAccount(ctx, creds)
			if err != nil {
				errMsg = err.Error()
			} else if !res.OK {
				errMsg = strings.TrimSpace(res.Error)
				if errMsg == "" {
					errMsg = "account test returned unhealthy"
				}
			} else {
				ok = true
			}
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
		creds, credErr := monitorCredentials(st, m, string(kind))
		if credErr != nil {
			errMsg = credErr.Error()
		} else if creds == nil {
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

// monitorCredentials 选择一个用于探测的账号凭证（Fail-Closed：跳过或拒绝绑定代理已停用的账号）。
func monitorCredentials(st *store.Store, m *store.Monitor, kind string) (*platform.Credentials, error) {
	if st == nil {
		return nil, nil
	}
	fallbackProxy := strings.TrimSpace(conf.GetApp().Proxy)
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
		proxyURL, proxyErr := st.ResolveAccountProxyURL(a, fallbackProxy)
		if proxyErr != nil {
			if m.AccountID != 0 {
				return nil, proxyErr
			}
			continue
		}
		extra := make(map[string]string, len(a.Extra)+1)
		for k, v := range a.Extra {
			extra[k] = v
		}
		if strings.TrimSpace(extra["device_id"]) == "" {
			extra["device_id"] = a.EffectiveDeviceID()
		}
		return &platform.Credentials{
			AccountID: a.ID, Name: a.Name, Platform: a.Platform,
			AccessToken: a.AccessToken, RefreshToken: a.RefreshToken, SessionToken: a.SessionToken, IDToken: a.IDToken,
			UpstreamAccountID: a.AccountID, TeamUserID: a.TeamUserID, PUID: a.PUID,
			ProxyURL: proxyURL, BaseURL: a.BaseURL, Extra: extra,
		}, nil
	}
	return nil, nil
}

// checkChatGPTMonitor 通过浏览器一致请求头检查 ChatGPT 账号 token 是否有效。
func checkChatGPTMonitor(st *store.Store, m *store.Monitor) (bool, string) {
	creds, credErr := monitorCredentials(st, m, string(platform.ChatGPT))
	if credErr != nil {
		return false, credErr.Error()
	}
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
		BaseURL:      baseURL,
		Proxy:        proxy,
		DeviceID:     strings.TrimSpace(creds.Extra["device_id"]),
		TeamUserID:   strings.TrimSpace(creds.TeamUserID),
		PUID:         strings.TrimSpace(creds.PUID),
		Locale:       strings.TrimSpace(creds.Extra["locale"]),
		SessionToken: strings.TrimSpace(creds.SessionToken),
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

// applyRequestModeration 对请求中全部非 assistant 消息（system/developer/user/tool）做审核：block 拒绝、mask 改写。
// 返回 false 表示已写出拒绝响应，调用方应直接 return。
func applyRequestModeration(c *gin.Context, messages []completions.ApiMessage) ([]completions.ApiMessage, bool) {
	st := store.Get()
	if st == nil || len(messages) == 0 {
		return messages, true
	}
	var out []completions.ApiMessage
	for i := range messages {
		role := strings.ToLower(strings.TrimSpace(messages[i].Role))
		if role == "assistant" {
			continue
		}
		text := apiMessageContentText(messages[i].Content)
		if strings.TrimSpace(text) == "" {
			continue
		}
		decision := st.ModerateRequest(text)
		if decision.Blocked {
			common.ErrorResponse(c, 400, "content blocked by moderation policy: "+decision.Rule, nil)
			return messages, false
		}
		if decision.Action == "mask" && decision.Text != text {
			if out == nil {
				out = make([]completions.ApiMessage, len(messages))
				copy(out, messages)
			}
			out[i].Content = maskMessageContentInPlace(st, out[i].Content, decision.Text)
		}
	}
	if out != nil {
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

// applyResponsesRequestModeration 对 Responses API 请求的 instructions 与全部非 assistant 输入项做审核。
func applyResponsesRequestModeration(c *gin.Context, apiReq *responses.ApiReq) bool {
	st := store.Get()
	if st == nil || apiReq == nil {
		return true
	}
	if strings.TrimSpace(apiReq.Instructions) != "" {
		dec := st.ModerateRequest(apiReq.Instructions)
		if dec.Blocked {
			common.ErrorResponse(c, 400, "content blocked by moderation policy: "+dec.Rule, nil)
			return false
		}
		if dec.Action == "mask" && dec.Text != apiReq.Instructions {
			apiReq.Instructions = dec.Text
		}
	}
	switch v := apiReq.Input.(type) {
	case string:
		if strings.TrimSpace(v) == "" {
			return true
		}
		dec := st.ModerateRequest(v)
		if dec.Blocked {
			common.ErrorResponse(c, 400, "content blocked by moderation policy: "+dec.Rule, nil)
			return false
		}
		if dec.Action == "mask" && dec.Text != v {
			apiReq.Input = dec.Text
		}
		return true
	case map[string]interface{}:
		moderated, ok := moderateResponsesInputMap(c, st, v)
		if !ok {
			return false
		}
		if moderated != nil {
			apiReq.Input = moderated
		}
		return true
	case []interface{}:
		var out []interface{}
		for i, rawItem := range v {
			if s, ok := rawItem.(string); ok {
				if strings.TrimSpace(s) == "" {
					continue
				}
				dec := st.ModerateRequest(s)
				if dec.Blocked {
					common.ErrorResponse(c, 400, "content blocked by moderation policy: "+dec.Rule, nil)
					return false
				}
				if dec.Action == "mask" && dec.Text != s {
					if out == nil {
						out = make([]interface{}, len(v))
						copy(out, v)
					}
					out[i] = dec.Text
				}
				continue
			}
			item, ok := rawItem.(map[string]interface{})
			if !ok {
				continue
			}
			moderated, allowed := moderateResponsesInputMap(c, st, item)
			if !allowed {
				return false
			}
			if moderated != nil {
				if out == nil {
					out = make([]interface{}, len(v))
					copy(out, v)
				}
				out[i] = moderated
			}
		}
		if out != nil {
			apiReq.Input = out
		}
		return true
	default:
		text := apiMessageContentText(apiReq.Input)
		if strings.TrimSpace(text) != "" {
			if dec := st.ModerateRequest(text); dec.Blocked {
				common.ErrorResponse(c, 400, "content blocked by moderation policy: "+dec.Rule, nil)
				return false
			}
		}
		return true
	}
}

func moderateResponsesInputMap(c *gin.Context, st *store.Store, item map[string]interface{}) (map[string]interface{}, bool) {
	role, _ := item["role"].(string)
	if strings.EqualFold(strings.TrimSpace(role), "assistant") {
		return nil, true
	}
	var cp map[string]interface{}
	ensureCopy := func() map[string]interface{} {
		if cp == nil {
			cp = make(map[string]interface{}, len(item))
			for k, val := range item {
				cp[k] = val
			}
		}
		return cp
	}
	if content, hasContent := item["content"]; hasContent {
		text := apiMessageContentText(content)
		if strings.TrimSpace(text) != "" {
			dec := st.ModerateRequest(text)
			if dec.Blocked {
				common.ErrorResponse(c, 400, "content blocked by moderation policy: "+dec.Rule, nil)
				return nil, false
			}
			if dec.Action == "mask" && dec.Text != text {
				ensureCopy()["content"] = maskMessageContentInPlace(st, content, dec.Text)
			}
		}
	}
	for _, field := range []string{"output", "text"} {
		if strVal, ok := item[field].(string); ok && strings.TrimSpace(strVal) != "" {
			dec := st.ModerateRequest(strVal)
			if dec.Blocked {
				common.ErrorResponse(c, 400, "content blocked by moderation policy: "+dec.Rule, nil)
				return nil, false
			}
			if dec.Action == "mask" && dec.Text != strVal {
				ensureCopy()[field] = dec.Text
			}
		}
	}
	return cp, true
}

var _ = fmt.Sprintf
var _ = time.Now
