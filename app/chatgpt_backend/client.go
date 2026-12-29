package chatgpt_backend

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"chat2api/app/browserfp"
	"chat2api/app/common"
	"chat2api/app/conf"
	"chat2api/app/constant"
	"chat2api/app/so"
	"chat2api/app/store"
	"chat2api/app/token_pool"
	"chat2api/app/turnstile"

	"github.com/aurorax-neo/tls_client_httpi"
	"github.com/aurorax-neo/tls_client_httpi/tls_client"
)

type Client struct {
	HTTP           tls_client_httpi.TCHI
	Auth           *chatRequirements
	AccAuth        string
	BaseURL        string
	ChatURL        string
	ProxyURL       string
	UserAgent      string
	SessionID      string
	DeviceID       string
	ConversationID string
	TeamUserID     string
	PUID           string
	SessionToken   string
	Locale         string
	Cookies        tls_client_httpi.Cookies
	Pow            Resources
	StartTime      time.Time
	StoreAccountID int64

	releaseOnce sync.Once
	releaseFn   func()

	// SO (session observer) state, aligned with aurora TurnStile.
	soSession    *so.Session
	soSnapshotDX string
	soChatToken  string
	soFlow       string
	soOnce       sync.Once
	soResult     string
	soErr        error
	SOToken      string
}

type chatRequirements struct {
	Persona          string    `json:"persona,omitempty"`
	Token            string    `json:"token"`
	PrepareToken     string    `json:"prepare_token,omitempty"`
	Arkose           challenge `json:"arkose"`
	Turnstile        challenge `json:"turnstile"`
	TurnstileToken   string    `json:"-"`
	ProofWork        ProofWork `json:"proofofwork"`
	So               soSegment `json:"so"`
	ForceLogin       bool      `json:"force_login"`
	SentinelReqToken string    `json:"-"`
	SentinelReqFlow  string    `json:"-"`
}

type challenge struct {
	Required bool   `json:"required"`
	Dx       string `json:"dx"`
}

// soSegment 对齐 aurora sentinel so 段。
type soSegment struct {
	Required    bool   `json:"required"`
	CollectorDX string `json:"collector_dx,omitempty"`
	SnapshotDX  string `json:"snapshot_dx,omitempty"`
}

func New(token string, retry int) (*Client, error) {
	return NewWithContext(context.Background(), token, retry)
}

// NewWithContext 与 New 相同，但会从 ctx 读取管理存储的 API Key（账号分组选择）。
func NewWithContext(ctx context.Context, token string, retry int) (*Client, error) {
	token = strings.TrimSpace(token)
	localToken := strings.TrimSpace(strings.TrimPrefix(token, "Bearer "))
	appConf := conf.GetApp()
	if accessToken, ok := appConf.DirectAccessToken(localToken); ok {
		return newClient("Bearer "+accessToken, "")
	}
	if appConf.EffectiveAllowDirectJWT() && strings.HasPrefix(token, "Bearer eyJhbGciOiJSUzI1NiI") {
		return newClient(token, "")
	}
	if !token_pool.GetAccessTokenPool().IsEmpty() {
		accessToken, release, err := resolvePoolTokenWithSlot(ctx)
		if err != nil {
			return nil, err
		}
		handedOff := false
		defer func() {
			if !handedOff && release != nil {
				release()
			}
		}()
		client, err := newClientWithMeta(accessToken.Token, accessToken.Proxy, accessToken)
		markedAccountError := false
		if err != nil && isTokenAuthError(err) {
			// access_token 可能被上游提前失效：强制用 refresh_token/session_token 续期后重试一次。
			if refreshed, refreshErr := refreshPoolToken(accessToken); refreshErr == nil && refreshed != nil && refreshed.Token != accessToken.Token {
				accessToken = refreshed
				client, err = newClientWithMeta(refreshed.Token, refreshed.Proxy, refreshed)
			} else if refreshErr != nil && accessToken.StoreAccountID > 0 && IsTerminalRefreshError(refreshErr) {
				if st := store.Get(); st != nil {
					st.SetAccountError(accessToken.StoreAccountID, refreshErr.Error())
				}
				markedAccountError = true
			}
		}
		if client == nil {
			// 账号已被标记失效时不再递归重试：否则下一次会因账号池为空返回
			// "access token pool is empty"，掩盖真实的 401 token_revoked 错误。
			if retry > 0 && !markedAccountError {
				if release != nil {
					release()
					handedOff = true
				}
				return NewWithContext(ctx, token, retry-1)
			}
			return nil, err
		}
		client.releaseFn = release
		handedOff = true
		client.StoreAccountID = accessToken.StoreAccountID
		applyAccountMeta(client, accessToken)
		return client, err
	}
	if strings.HasPrefix(localToken, "sk-") {
		return nil, fmt.Errorf("access token pool is empty")
	}
	client, err := newClient(token, "")
	if client == nil && retry > 0 {
		return New(token, retry-1)
	}
	return client, err
}

func newClient(token string, accountProxy string) (*Client, error) {
	return newClientWithMeta(token, accountProxy, nil)
}

func newClientWithMeta(token string, accountProxy string, explicitMeta *token_pool.AccessToken) (*Client, error) {
	// 保证 browserfp 全局 profile 已初始化，后续 proof/SO/header 共用。
	_ = browserfp.Get()

	appConf := conf.GetApp()
	baseURL := strings.TrimRight(appConf.ChatGPTBaseUrl, "/")
	if baseURL == "" {
		baseURL = "https://chatgpt.com"
	}

	authHeader := ""
	if strings.HasPrefix(token, "Bearer ") {
		authHeader = token
	} else if strings.HasPrefix(token, "eyJ") {
		authHeader = "Bearer " + token
	}
	deviceID, sessionID := resolveIdentity(authHeader)

	c := &Client{
		HTTP:      tls_client.NewClient(tls_client.NewClientOptions(300, common.GetClientProfile())),
		Auth:      &chatRequirements{},
		BaseURL:   baseURL,
		ChatURL:   baseURL + "/backend-anon/conversation",
		UserAgent: common.GetUa(),
		SessionID: sessionID,
		DeviceID:  deviceID,
		StartTime: time.Now(),
	}
	if c.HTTP == nil {
		return nil, fmt.Errorf("http client is nil")
	}
	if authHeader != "" {
		c.AccAuth = authHeader
		c.ChatURL = baseURL + "/backend-api/conversation"
	}
	proxy := strings.TrimSpace(accountProxy)
	if proxy == "" {
		proxy = strings.TrimSpace(appConf.Proxy)
	}
	if proxy != "" {
		if err := c.HTTP.SetProxy(proxy); err != nil {
			return nil, err
		}
		c.ProxyURL = proxy
	}
	// 优先应用当前调度选中的精确账号元数据（避免同一 OAuth Token 下 Personal 与 Team 工作区在 FindByToken 中碰撞）。
	if explicitMeta != nil {
		applyAccountMeta(c, explicitMeta)
	} else if meta := token_pool.GetAccessTokenPool().FindByToken(c.AccAuth); meta != nil {
		applyAccountMeta(c, meta)
	}
	// 同一账号+设备+代理在同源域名内跨请求共享上游 Set-Cookie（阻止向第三方 Blob 跨域外发 Cookie 或跨代理重放 __cf_bm）。
	c.HTTP = trackHTTPClientForOrigin(c.HTTP, cookieBucketKey(c.StoreAccountID, c.DeviceID, c.ProxyURL), c.BaseURL)
	c.loadPowResources()
	if err := c.loadRequirements(); err != nil {
		return nil, err
	}
	return c, nil
}

func applyAccountMeta(c *Client, meta *token_pool.AccessToken) {
	if c == nil || meta == nil {
		return
	}
	if meta.StoreAccountID > 0 && c.StoreAccountID == 0 {
		c.StoreAccountID = meta.StoreAccountID
	}
	if dev := strings.TrimSpace(meta.DeviceID); dev != "" {
		c.DeviceID = dev
	}
	if puid := strings.TrimSpace(meta.PUID); puid != "" {
		c.PUID = puid
	}
	if team := strings.TrimSpace(meta.TeamUserID); team != "" {
		c.TeamUserID = team
	}
	if sess := strings.TrimSpace(meta.SessionToken); sess != "" {
		c.SessionToken = sess
	}
	if loc := strings.TrimSpace(meta.Locale); loc != "" {
		c.Locale = loc
	}
	if proxy := strings.TrimSpace(meta.Proxy); proxy != "" && c.ProxyURL == "" && c.HTTP != nil {
		if err := c.HTTP.SetProxy(proxy); err == nil {
			c.ProxyURL = proxy
		}
	}
}

// Headers 对齐 aurora headerbuilder 基础浏览器头 + 鉴权/cookie。
func (c *Client) Headers(url string) (tls_client_httpi.Headers, tls_client_httpi.Cookies) {
	locale := strings.TrimSpace(c.Locale)
	if locale == "" {
		locale = "zh-CN"
	}
	headers := tls_client_httpi.Headers{}
	headers.Set("accept", "*/*")
	headers.Set("accept-language", acceptLanguageForLocale(locale))
	headers.Set("oai-language", locale)
	headers.Set("origin", c.BaseURL)
	if c.ConversationID != "" {
		headers.Set("referer", c.BaseURL+"/c/"+c.ConversationID)
	} else {
		headers.Set("referer", c.BaseURL+"/")
	}
	headers.Set("priority", "u=1, i")
	headers.Set("sec-ch-ua", `"Chromium";v="158", "Not.A/Brand";v="24", "Google Chrome";v="158"`)
	headers.Set("sec-ch-ua-mobile", "?0")
	headers.Set("sec-ch-ua-platform", `"Windows"`)
	headers.Set("sec-fetch-dest", "empty")
	headers.Set("sec-fetch-mode", "cors")
	headers.Set("sec-fetch-site", "same-origin")
	headers.Set("user-agent", c.UserAgent)
	headers.Set("oai-device-id", c.DeviceID)
	headers.Set("oai-did", c.DeviceID)
	// 对齐 2026-12 chatgpt.com 线上前端（WIRE-2026-12 + bundle X3q9）：
	// 不再发送 oai-client-build-number / oai-client-version / oai-session-id。
	headers.Set("originator", "Codex Browser")
	headers.Set("x-openai-web-frontend", "codex_webview")
	headers.Set("x-openai-codex-window-type", "browser")
	headers.Set("x-openai-rate-limit-join-workspace", "1")
	headers.Set("x-openai-rejoin-pro-cta", "1")
	headers.Set("oai-client-session", browserfp.ClientSessionHeaderValue())

	if c.AccAuth != "" {
		headers.Set("authorization", c.AccAuth)
	}
	if strings.TrimSpace(c.TeamUserID) != "" {
		headers.Set("chatgpt-account-id", strings.TrimSpace(c.TeamUserID))
	}

	cookies := append(tls_client_httpi.Cookies{}, c.Cookies...)
	if c.DeviceID != "" {
		cookies = cookies.Append(&http.Cookie{Name: "oai-did", Value: c.DeviceID})
	}
	if strings.TrimSpace(c.PUID) != "" {
		cookies = cookies.Append(&http.Cookie{Name: "_puid", Value: strings.TrimSpace(c.PUID)})
	}
	// 浏览器同源请求始终携带 NextAuth 会话 cookie；session 导入的账号补上，
	// 使 Bearer access_token 与浏览器会话 cookie 同时出现，避免被识别为盗用 token。
	if strings.TrimSpace(c.SessionToken) != "" {
		cookies = append(cookies, sessionCookies(c.SessionToken)...)
	}
	return headers, cookies
}

const sessionCookieName = "__Secure-next-auth.session-token"

// sessionCookies 把 session token 转成浏览器形态的 cookie。
// 浏览器对超过 ~4KB 的 cookie 会拆成 .0/.1 分片；这里同样按 4000 字节分片，
// 与线上导出的分片 Set-Cookie 保持一致。
func sessionCookies(sessionToken string) tls_client_httpi.Cookies {
	sess := strings.TrimSpace(sessionToken)
	if sess == "" {
		return nil
	}
	const chunkSize = 4000
	if len(sess) <= chunkSize {
		return tls_client_httpi.Cookies{{Name: sessionCookieName, Value: sess}}
	}
	out := make(tls_client_httpi.Cookies, 0, (len(sess)+chunkSize-1)/chunkSize)
	for i, off := 0, 0; off < len(sess); i, off = i+1, off+chunkSize {
		end := off + chunkSize
		if end > len(sess) {
			end = len(sess)
		}
		out = append(out, &http.Cookie{Name: fmt.Sprintf("%s.%d", sessionCookieName, i), Value: sess[off:end]})
	}
	return out
}

// acceptLanguageForLocale 生成与浏览器设置一致 Accept-Language 头。
func acceptLanguageForLocale(locale string) string {
	switch strings.ToLower(strings.TrimSpace(locale)) {
	case "", "zh-cn", "zh":
		return "zh-CN,zh;q=0.9,en-US;q=0.8,en;q=0.7"
	case "en-us", "en":
		return "en-US,en;q=0.9"
	default:
		return locale + ",en;q=0.9"
	}
}

func (c *Client) IsAuthenticated() bool {
	return c.AccAuth != ""
}

// ChatTimezone 与浏览器指纹时区保持一致（2026-12 抓包: Asia/Shanghai / -480）。
func (c *Client) ChatTimezone() (string, int) {
	if fp := browserfp.Get(); fp != nil && fp.Timezone != "" {
		offset := fp.TimezoneOffset
		if offset == 0 {
			offset = -480
		}
		return fp.Timezone, offset
	}
	return "Asia/Shanghai", -480
}

func (c *Client) TimeSinceLoadedSeconds() int {
	if c == nil || c.StartTime.IsZero() {
		return 0
	}
	sec := int(time.Since(c.StartTime).Seconds())
	if sec < 0 {
		return 0
	}
	return sec
}

func (c *Client) NoteConversation(conversationID string) {
	if c == nil {
		return
	}
	if strings.TrimSpace(conversationID) != "" {
		c.ConversationID = strings.TrimSpace(conversationID)
	}
}

// resolveScriptSource 把首页 HTML 里的相对 script src 解析为绝对 URL（对齐浏览器 .src 属性语义）。
func resolveScriptSource(baseURL, src string) string {
	src = strings.TrimSpace(src)
	if src == "" || strings.HasPrefix(src, "data:") || strings.HasPrefix(src, "javascript:") {
		return ""
	}
	if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
		return src
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasPrefix(src, "//") {
		return "https:" + src
	}
	if strings.HasPrefix(src, "/") {
		return base + src
	}
	return base + "/" + src
}

var (
	powResourcesMu      sync.Mutex
	powResourcesCache   Resources
	powResourcesFetched time.Time
)

const powResourcesCacheTTL = 10 * time.Minute

// loadPowResources 获取 data-build / script 资源。
// 优先使用内存缓存（10 分钟），缓存失效时以真实浏览器导航请求（无 Origin / Authorization，
// 只有 cookie 和导航 sec-fetch-* 头）GET 首页解析，避免裸 GET 触发会话风控。
func (c *Client) loadPowResources() {
	powResourcesMu.Lock()
	if strings.TrimSpace(powResourcesCache.DataBuild) != "" && time.Since(powResourcesFetched) < powResourcesCacheTTL {
		cached := powResourcesCache
		powResourcesMu.Unlock()
		c.Pow = cached
		return
	}
	powResourcesMu.Unlock()

	// 浏览器地址栏导航：不带 Origin / Authorization / API 专用标记头。
	headers := tls_client_httpi.Headers{}
	headers.Set("accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8")
	headers.Set("accept-language", "zh-CN,zh;q=0.9,en-US;q=0.8,en;q=0.7")
	headers.Set("sec-ch-ua", `"Chromium";v="158", "Not.A/Brand";v="24", "Google Chrome";v="158"`)
	headers.Set("sec-ch-ua-mobile", "?0")
	headers.Set("sec-ch-ua-platform", `"Windows"`)
	headers.Set("sec-fetch-dest", "document")
	headers.Set("sec-fetch-mode", "navigate")
	headers.Set("sec-fetch-site", "none")
	headers.Set("sec-fetch-user", "?1")
	headers.Set("upgrade-insecure-requests", "1")
	headers.Set("user-agent", c.UserAgent)

	var cookies tls_client_httpi.Cookies
	if c.DeviceID != "" {
		cookies = cookies.Append(&http.Cookie{Name: "oai-did", Value: c.DeviceID})
	}
	if strings.TrimSpace(c.PUID) != "" {
		cookies = cookies.Append(&http.Cookie{Name: "_puid", Value: strings.TrimSpace(c.PUID)})
	}
	if strings.TrimSpace(c.SessionToken) != "" {
		cookies = append(cookies, sessionCookies(c.SessionToken)...)
	}

	response, err := c.HTTP.Request(tls_client_httpi.GET, c.BaseURL+"/", headers, cookies, nil)
	if err != nil || response == nil {
		c.Pow = Resources{DataBuild: browserfp.DefaultBuildID}
		return
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 2*1024*1024))
	parsed := ParseResources(string(body))
	// 浏览器 document.scripts[].src 是解析后的绝对 URL；把首页相对路径补齐成绝对地址。
	resolved := make([]string, 0, len(parsed.ScriptSources))
	for _, src := range parsed.ScriptSources {
		src = resolveScriptSource(c.BaseURL, src)
		if src != "" {
			resolved = append(resolved, src)
		}
	}
	next := Resources{
		ScriptSources: absoluteScriptSources(resolved),
		DataBuild:     parsed.DataBuild,
	}
	if next.DataBuild == "" {
		next.DataBuild = browserfp.DefaultBuildID
	}
	c.Pow = next
	if parsed.DataBuild != "" {
		powResourcesMu.Lock()
		powResourcesCache = next
		powResourcesFetched = time.Now()
		powResourcesMu.Unlock()
	}
}

func (c *Client) loadRequirements() error {
	requirementsToken := LegacyRequirementsToken(c.UserAgent, c.DeviceID, c.Pow)
	prepare, err := c.sentinelPrepare(requirementsToken)
	if err != nil {
		return err
	}
	if prepare.ForceLogin {
		common.SubUpdateThreshold()
		if c.AccAuth == "" {
			RotateNoAuthIdentity(c)
		}
		return fmt.Errorf("force login required")
	}
	if prepare.Arkose.Required {
		return fmt.Errorf("arkose token is required")
	}
	var proofToken string
	if prepare.ProofWork.Required {
		proofToken = CalcProofToken(prepare.ProofWork.Seed, prepare.ProofWork.Difficulty, c.UserAgent, c.DeviceID, c.Pow)
		if proofToken == "" {
			return fmt.Errorf("proof token calculation failed")
		}
	}
	var turnstileToken string
	if prepare.Turnstile.Required && prepare.Turnstile.Dx != "" {
		// 新版 turnstile 挑战是 35-opcode VM 字节码（浮点寄存器 ID），
		// 求解必须携带与 prepare 相同的 requirementsToken 作为 XOR key 和 profile 来源。
		turnstileToken, _ = turnstile.SolveDX(requirementsToken, prepare.Turnstile.Dx)
		if turnstileToken == "" {
			turnstileToken, _ = turnstile.SolveDX(requirementsToken, prepare.Turnstile.Dx)
		}
	}

	// so 段：prepare 后异步跑 collector，业务发请求前 Snapshot + BuildToken。
	// 账号登录态的 prepare 响应 token 为空（只有 prepare_token），此时须用
	// prepare_token 作为 so token 的 c 字段，否则 so token 会缺失被风控识别为自动化。
	soChatToken := strings.TrimSpace(prepare.Token)
	if soChatToken == "" {
		soChatToken = strings.TrimSpace(prepare.PrepareToken)
	}
	if prepare.So.Required && prepare.So.CollectorDX != "" && prepare.So.SnapshotDX != "" && soChatToken != "" {
		c.soSession = so.NewSession(requirementsToken, prepare.So.CollectorDX)
		c.soSnapshotDX = prepare.So.SnapshotDX
		c.soChatToken = soChatToken
		c.soFlow = c.resolveSOFlow()
		c.soSession.Start()
	}

	finalize, err := c.sentinelFinalize(prepare.PrepareToken, proofToken, turnstileToken)
	if err != nil {
		if c.soSession != nil {
			c.soSession.Cancel()
			c.soSession = nil
		}
		return err
	}
	if finalize.Token == "" {
		if c.soSession != nil {
			c.soSession.Cancel()
			c.soSession = nil
		}
		return fmt.Errorf("missing finalized sentinel token")
	}
	c.Auth.Token = finalize.Token
	c.Auth.PrepareToken = prepare.PrepareToken
	c.Auth.ProofWork.Ospt = proofToken
	c.Auth.TurnstileToken = turnstileToken
	c.Auth.So = prepare.So

	// 2026-12 浏览器前端不再调用 /sentinel/req（bundle 中不存在该路径，
	// WIRE-2026-12 也未记录），保留函数仅供历史兼容，不再在请求链路中调用。
	return nil
}

func (c *Client) resolveSOFlow() string {
	if c == nil {
		return "chatgpt"
	}
	if strings.TrimSpace(c.DeviceID) != "" {
		return c.DeviceID
	}
	if strings.TrimSpace(c.UserAgent) != "" {
		return "chatgpt-freeaccount"
	}
	return "chatgpt"
}

func (c *Client) soDeviceID() string {
	if c == nil {
		return ""
	}
	// 对齐 2026-12 浏览器：so token 的 id 字段是设备 ID（oai-did），
	// 不是 access_token；旧版传 token 会导致 so 校验失败。
	return strings.TrimSpace(c.DeviceID)
}

// EnsureSOToken 懒求值 openai-sentinel-so-token（全程在 sync.Once 内初始化，避免与后台 SentinelPing 竞态）。
func (c *Client) EnsureSOToken() string {
	if c == nil {
		return ""
	}
	if c.soSession == nil {
		return c.SOToken
	}
	c.soOnce.Do(func() {
		soResult, err := c.soSession.Snapshot(c.soSnapshotDX)
		if err != nil {
			c.soErr = err
			return
		}
		c.soResult = soResult
		tok, err := so.BuildToken(c.soResult, c.soChatToken, c.soDeviceID(), c.soFlow)
		if err != nil {
			c.soErr = err
			return
		}
		c.SOToken = tok
	})
	if c.soErr != nil {
		return ""
	}
	return c.SOToken
}

func (c *Client) backendPath(path string) (authURL, targetPath string) {
	if c.AccAuth != "" {
		return c.BaseURL + "/backend-api" + path, "/backend-api" + path
	}
	return c.BaseURL + "/backend-anon" + path, "/backend-anon" + path
}

func (c *Client) sentinelPrepare(requirementsToken string) (*chatRequirements, error) {
	path := "/sentinel/chat-requirements/prepare"
	authURL, targetPath := c.backendPath(path)
	bodyJSON, err := json.Marshal(map[string]string{"p": requirementsToken})
	if err != nil {
		return nil, err
	}
	headers, cookies := c.Headers(authURL)
	headers.Set("content-type", "application/json")
	headers.Set("x-openai-target-path", targetPath)
	headers.Set("x-openai-target-route", targetPath)
	response, err := c.HTTP.Request(tls_client_httpi.POST, authURL, headers, cookies, bytes.NewReader(bodyJSON))
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		detail, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return nil, fmt.Errorf("sentinel prepare failed: status=%d body=%s", response.StatusCode, string(detail))
	}
	var result chatRequirements
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return nil, err
	}
	return &result, nil
}

type sentinelFinalizeResponse struct {
	Persona     string `json:"persona,omitempty"`
	Token       string `json:"token"`
	ExpireAfter int    `json:"expire_after,omitempty"`
}

func (c *Client) sentinelFinalize(prepareToken, proofToken, turnstileToken string) (*sentinelFinalizeResponse, error) {
	path := "/sentinel/chat-requirements/finalize"
	authURL, targetPath := c.backendPath(path)
	// 2026-12 抓包: finalize body 只有 prepare_token，proof / turnstile 走请求头。
	payload := map[string]string{"prepare_token": prepareToken}
	bodyJSON, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	headers, cookies := c.Headers(authURL)
	headers.Set("content-type", "application/json")
	headers.Set("x-openai-target-path", targetPath)
	headers.Set("x-openai-target-route", targetPath)
	if proofToken != "" {
		headers.Set("openai-sentinel-proof-token", proofToken)
	}
	if turnstileToken != "" {
		headers.Set("openai-sentinel-turnstile-token", turnstileToken)
	}
	response, err := c.HTTP.Request(tls_client_httpi.POST, authURL, headers, cookies, bytes.NewReader(bodyJSON))
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		detail, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return nil, fmt.Errorf("sentinel finalize failed: status=%d body=%s", response.StatusCode, string(detail))
	}
	var result sentinelFinalizeResponse
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return nil, err
	}
	return &result, nil
}

type sentinelReqResponse struct {
	Token     string `json:"token"`
	Flow      string `json:"flow"`
	ExpiresAt int64  `json:"expires_at,omitempty"`
	ChatReq   string `json:"chat_req,omitempty"`
	Persona   string `json:"persona,omitempty"`
}

func (c *Client) sentinelReq() (token string, flow string, err error) {
	path := "/sentinel/req"
	authURL, targetPath := c.backendPath(path)
	reqToken := RequirementsTokenNonce2(c.UserAgent, c.DeviceID, c.Pow)
	flow = "conversation"
	bodyJSON, err := json.Marshal(map[string]string{
		"p":    reqToken,
		"id":   c.DeviceID,
		"flow": flow,
	})
	if err != nil {
		return "", "", err
	}
	headers, cookies := c.Headers(authURL)
	headers.Set("accept", "*/*")
	headers.Set("content-type", "text/plain;charset=UTF-8")
	headers.Set("x-openai-target-path", targetPath)
	headers.Set("x-openai-target-route", targetPath)
	if c.ConversationID == "" {
		headers.Set("referer", c.BaseURL+"/backend-api/sentinel/frame.html?sv=20260423af3c")
	}
	response, err := c.HTTP.Request(tls_client_httpi.POST, authURL, headers, cookies, bytes.NewReader(bodyJSON))
	if err != nil {
		return "", "", err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		detail, _ := io.ReadAll(io.LimitReader(response.Body, 1024))
		return "", "", fmt.Errorf("sentinel req failed: status=%d body=%s", response.StatusCode, string(detail))
	}
	var result sentinelReqResponse
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return "", "", err
	}
	if result.Flow != "" {
		flow = result.Flow
	}
	return result.Token, flow, nil
}

type sentinelExtraData struct {
	Version        int                  `json:"v"`
	SequenceNumber int                  `json:"sequence_number"`
	Signals        sentinelExtraSignals `json:"signals"`
	ConversationID string               `json:"conversation_id,omitempty"`
	LastMessageID  string               `json:"last_message_id,omitempty"`
}

type sentinelExtraSignals struct {
	PingSource                   string `json:"ping_source"`
	SOTokenPresent               string `json:"so_token_present"`
	TurnstileTokenPresent        string `json:"turnstile_token_present"`
	ProofTokenPresent            string `json:"proof_token_present"`
	PrepareTokenPresent          string `json:"prepare_token_present"`
	ChatRequirementsTokenPresent string `json:"chat_requirements_token_present"`
}

func boolToStr(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func (c *Client) buildSentinelExtraData(conversationID, lastMessageID, pingSource string, sequenceNumber int) string {
	if pingSource == "" {
		pingSource = "session_observer_background_submit"
	}
	soPresent := c.EnsureSOToken() != ""
	signals := sentinelExtraSignals{
		PingSource:                   pingSource,
		SOTokenPresent:               boolToStr(soPresent),
		TurnstileTokenPresent:        boolToStr(c.Auth != nil && c.Auth.TurnstileToken != ""),
		ProofTokenPresent:            boolToStr(c.Auth != nil && c.Auth.ProofWork.Ospt != ""),
		PrepareTokenPresent:          boolToStr(c.Auth != nil && c.Auth.PrepareToken != ""),
		ChatRequirementsTokenPresent: boolToStr(c.Auth != nil && c.Auth.Token != ""),
	}
	data := sentinelExtraData{
		Version:        1,
		SequenceNumber: sequenceNumber,
		Signals:        signals,
	}
	if conversationID != "" {
		data.ConversationID = "WEB:" + conversationID
	}
	if lastMessageID != "" {
		data.LastMessageID = lastMessageID
	}
	payload, _ := json.Marshal(data)
	return base64.StdEncoding.EncodeToString(payload)
}

// SentinelPing 对齐 aurora /sentinel/ping + Openai-Sentinel-Extra-Data。
func (c *Client) SentinelPing(conversationID, lastMessageID string) error {
	return c.SentinelPingWithSource(conversationID, lastMessageID, "session_observer_background_submit", 0)
}

func (c *Client) SentinelPingWithSource(conversationID, lastMessageID, pingSource string, sequenceNumber int) error {
	if c == nil || c.HTTP == nil {
		return fmt.Errorf("client is nil")
	}
	path := "/sentinel/ping"
	authURL, targetPath := c.backendPath(path)
	headers, cookies := c.Headers(authURL)
	headers.Set("x-openai-target-path", targetPath)
	headers.Set("x-openai-target-route", targetPath)
	if c.Auth != nil {
		if c.Auth.PrepareToken != "" {
			headers.Set("openai-sentinel-chat-requirements-prepare-token", c.Auth.PrepareToken)
		}
		if c.Auth.Token != "" {
			headers.Set("openai-sentinel-chat-requirements-token", c.Auth.Token)
		}
		if c.Auth.TurnstileToken != "" {
			headers.Set("openai-sentinel-turnstile-token", c.Auth.TurnstileToken)
		}
		if c.Auth.ProofWork.Ospt != "" {
			headers.Set("openai-sentinel-proof-token", c.Auth.ProofWork.Ospt)
		}
	}
	if soToken := c.EnsureSOToken(); soToken != "" {
		headers.Set("openai-sentinel-so-token", soToken)
	}
	headers.Set("openai-sentinel-extra-data", c.buildSentinelExtraData(conversationID, lastMessageID, pingSource, sequenceNumber))
	response, err := c.HTTP.Request(tls_client_httpi.POST, authURL, headers, cookies, nil)
	if err != nil {
		return fmt.Errorf("sentinel ping failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		detail, _ := io.ReadAll(io.LimitReader(response.Body, 512))
		return fmt.Errorf("sentinel ping failed: status=%d body=%s", response.StatusCode, string(detail))
	}
	return nil
}

// AsyncSentinelPing fire-and-forget ping，不阻塞主对话。
func (c *Client) AsyncSentinelPing(conversationID, lastMessageID string) {
	if c == nil {
		return
	}
	go func() {
		_ = c.SentinelPing(conversationID, lastMessageID)
	}()
}

func Retry() int {
	return constant.ReTry
}
