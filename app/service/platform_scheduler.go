package service

import (
	"chat2api/app/conf"
	"chat2api/app/platform"
	"chat2api/app/store"
	"chat2api/app/types/responses"
	"chat2api/pkg/pluginsdk"
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

var (
	pluginSlotMu       sync.Mutex
	pluginAcctInFlight = make(map[int64]int)
	pluginRRSeq        uint64
)

func requestGroupID(c *gin.Context) int64 {
	if c == nil || c.Request == nil {
		return 0
	}
	if key := store.APIKeyFromContext(c.Request.Context()); key != nil {
		return key.GroupID
	}
	return 0
}

func buildAccountCredentials(st *store.Store, acc *store.Account) *platform.Credentials {
	if acc == nil {
		return nil
	}
	extra := make(map[string]string, len(acc.Extra)+1)
	for k, v := range acc.Extra {
		extra[k] = v
	}
	if strings.TrimSpace(extra["device_id"]) == "" {
		extra["device_id"] = acc.EffectiveDeviceID()
	}
	proxyURL := strings.TrimSpace(conf.GetApp().Proxy)
	if st != nil && acc.ProxyID > 0 {
		resolved, err := st.ResolveAccountProxyURL(acc, proxyURL)
		if err != nil {
			return nil
		}
		proxyURL = resolved
	}
	return &platform.Credentials{
		AccountID:         acc.ID,
		Name:              acc.Name,
		Platform:          acc.Platform,
		AccessToken:       acc.AccessToken,
		RefreshToken:      acc.RefreshToken,
		SessionToken:      acc.SessionToken,
		IDToken:           acc.IDToken,
		UpstreamAccountID: acc.AccountID,
		TeamUserID:        acc.TeamUserID,
		PUID:              acc.PUID,
		ProxyURL:          proxyURL,
		BaseURL:           acc.BaseURL,
		Extra:             extra,
	}
}

func acquirePluginAccount(st *store.Store, kind platform.Kind, groupID int64, excluded map[int64]bool) (*store.Account, func(), error) {
	candidates := st.ListSchedulableAccountsByPlatform(string(kind), groupID)
	filtered := make([]*store.Account, 0, len(candidates))
	for _, a := range candidates {
		if a == nil || excluded[a.ID] {
			continue
		}
		filtered = append(filtered, a)
	}
	if len(filtered) == 0 {
		// 轻量查询是否存在处于冷却期的活跃账号，返回更准确的 429 vs 503，避免全表扫描
		if st.HasRateLimitedPlatformAccount(string(kind), groupID) {
			return nil, nil, &upstreamStatusError{
				status:    http.StatusTooManyRequests,
				clientMsg: fmt.Sprintf("all %s accounts in group are temporarily rate limited", kind),
			}
		}
		return nil, nil, &upstreamStatusError{
			status:    http.StatusServiceUnavailable,
			clientMsg: fmt.Sprintf("no active %s accounts available for scheduling", kind),
		}
	}

	// 按 priority 升序分档；同档内优先选择当前在途并发最少且未满槽位的账号，并用 RR 打散平局。
	sort.SliceStable(filtered, func(i, j int) bool {
		if filtered[i].Priority != filtered[j].Priority {
			return filtered[i].Priority < filtered[j].Priority
		}
		return filtered[i].ID < filtered[j].ID
	})

	rr := int(atomic.AddUint64(&pluginRRSeq, 1))
	pluginSlotMu.Lock()
	defer pluginSlotMu.Unlock()

	for i := 0; i < len(filtered); {
		prio := filtered[i].Priority
		j := i + 1
		for j < len(filtered) && filtered[j].Priority == prio {
			j++
		}
		tier := filtered[i:j]
		var chosen *store.Account
		bestInFlight := int(^uint(0) >> 1)
		n := len(tier)
		for k := 0; k < n; k++ {
			cand := tier[(k+rr)%n]
			maxConc := cand.Concurrency
			if maxConc <= 0 {
				maxConc = 3
			}
			cur := pluginAcctInFlight[cand.ID]
			if cur >= maxConc {
				continue
			}
			if chosen == nil || cur < bestInFlight {
				chosen = cand
				bestInFlight = cur
			}
		}
		if chosen != nil {
			chosenID := chosen.ID
			pluginAcctInFlight[chosenID]++
			var once sync.Once
			release := func() {
				once.Do(func() {
					pluginSlotMu.Lock()
					pluginAcctInFlight[chosenID]--
					if pluginAcctInFlight[chosenID] <= 0 {
						delete(pluginAcctInFlight, chosenID)
					}
					pluginSlotMu.Unlock()
				})
			}
			return chosen, release, nil
		}
		i = j
	}

	return nil, nil, &upstreamStatusError{
		status:    http.StatusTooManyRequests,
		clientMsg: fmt.Sprintf("all %s accounts reached maximum concurrency", kind),
	}
}

// executePlatformResponses 对内置 ChatGPT 保持原执行路径不变；对外部插件平台执行多账号优先级/并发槽位调度与未开流前 1 次故障切换。
func executePlatformResponses(
	ctx context.Context,
	c *gin.Context,
	kind platform.Kind,
	adapter platform.Adapter,
	rawReq []byte,
	opts platform.ExecutionOptions,
	emit func(responses.Event) error,
) (*responses.Response, error) {
	if kind == platform.ChatGPT || opts.Credentials != nil {
		return adapter.ExecuteResponses(ctx, rawReq, opts, emit)
	}
	st := store.Get()
	if st == nil {
		return adapter.ExecuteResponses(ctx, rawReq, opts, emit)
	}

	groupID := requestGroupID(c)
	excluded := make(map[int64]bool, 2)
	streamEmitted := false
	var wrappedEmit func(responses.Event) error
	if emit != nil {
		wrappedEmit = func(ev responses.Event) error {
			streamEmitted = true
			return emit(ev)
		}
	}

	var lastResp *responses.Response
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		acc, release, acqErr := acquirePluginAccount(st, kind, groupID, excluded)
		if acqErr != nil {
			if attempt > 0 && lastErr != nil {
				return lastResp, lastErr
			}
			return nil, acqErr
		}
		excluded[acc.ID] = true
		setGatewayAccountID(c, acc.ID)

		attemptOpts := opts
		attemptOpts.Credentials = buildAccountCredentials(st, acc)
		if attemptOpts.Credentials == nil {
			release()
			lastErr = &upstreamStatusError{
				status:    http.StatusServiceUnavailable,
				clientMsg: "bound proxy for scheduled account is disabled",
			}
			continue
		}
		resp, err := func() (*responses.Response, error) {
			defer release()
			return adapter.ExecuteResponses(ctx, rawReq, attemptOpts, wrappedEmit)
		}()
		if err == nil {
			return resp, nil
		}

		var upErr *pluginsdk.UpstreamError
		if errors.As(err, &upErr) {
			wrapped := wrapPluginUpstreamError(upErr)
			switch {
			case upErr.StatusCode == http.StatusTooManyRequests:
				retrySec := upErr.RetryAfterSec
				if retrySec <= 0 {
					retrySec = 60
				}
				st.SetAccountRateLimit(acc.ID, time.Now().Unix()+int64(retrySec))
				if !streamEmitted && attempt == 0 {
					lastResp, lastErr = resp, wrapped
					continue
				}
				return resp, wrapped

			case upErr.StatusCode == http.StatusUnauthorized || upErr.InvalidCredentials:
				st.SetAccountError(acc.ID, upErr.Error())
				if !streamEmitted && attempt == 0 {
					lastResp, lastErr = resp, wrapped
					continue
				}
				return resp, wrapped

			case upErr.StatusCode == http.StatusForbidden && !upErr.InvalidCredentials:
				// 403 且未标记凭据失效（单模型权限、WAF 或策略拦截）：不永久标错账号，直接透传 403
				return resp, wrapped

			case upErr.StatusCode == http.StatusBadGateway ||
				upErr.StatusCode == http.StatusServiceUnavailable ||
				upErr.StatusCode == http.StatusGatewayTimeout ||
				upErr.Retryable:
				if !streamEmitted && attempt == 0 {
					lastResp, lastErr = resp, wrapped
					continue
				}
				return resp, wrapped

			default:
				return resp, wrapped
			}
		}
		return resp, err
	}
	return lastResp, lastErr
}

func wrapPluginUpstreamError(upErr *pluginsdk.UpstreamError) error {
	if upErr == nil {
		return nil
	}
	status := upErr.StatusCode
	if status < 400 {
		status = http.StatusBadGateway
	}
	msg := strings.TrimSpace(upErr.Message)
	if msg == "" {
		msg = fmt.Sprintf("plugin upstream returned status %d", status)
	}
	return &upstreamStatusError{
		status:    status,
		clientMsg: msg,
	}
}
