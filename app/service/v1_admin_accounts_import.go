package service

import (
	"chat2api/app/common"
	"chat2api/app/conf"
	"chat2api/app/store"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aurorax-neo/tls_client_httpi"
	"github.com/aurorax-neo/tls_client_httpi/tls_client"
	"github.com/gin-gonic/gin"
)

type chatgptSessionPayload struct {
	AccessToken  string `json:"accessToken"`
	AccessToken2 string `json:"access_token"`
	RefreshToken string `json:"refreshToken"`
	RefreshTok2  string `json:"refresh_token"`
	IDToken      string `json:"idToken"`
	IDToken2     string `json:"id_token"`
	SessionToken string `json:"sessionToken"`
	SessionTok2  string `json:"session_token"`
	AccountID2   string `json:"account_id"`
	Email2       string `json:"email"`
	AuthProvider string `json:"authProvider"`
	Expires      string `json:"expires"`
	Account      *struct {
		ID        string `json:"id"`
		PlanType  string `json:"planType"`
		Structure string `json:"structure"`
	} `json:"account"`
	User *struct {
		ID    string `json:"id"`
		Email string `json:"email"`
		Name  string `json:"name"`
	} `json:"user"`
	// 兼容 Codex CLI auth.json 嵌套结构
	Tokens *struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		IDToken      string `json:"id_token"`
		AccountID    string `json:"account_id"`
	} `json:"tokens"`
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

type jwtSessionMeta struct {
	Email     string
	Name      string
	AccountID string
	UserID    string
	PlanType  string
	Exp       int64
}

func parseJWTMetadata(rawToken string) jwtSessionMeta {
	var out jwtSessionMeta
	tok := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rawToken), "Bearer "))
	parts := strings.Split(tok, ".")
	if len(parts) < 2 {
		return out
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return out
	}
	var claims map[string]any
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return out
	}
	if exp, ok := claims["exp"].(float64); ok && exp > 0 {
		out.Exp = int64(exp)
	}
	if authClaim, ok := claims["https://api.openai.com/auth"].(map[string]any); ok {
		if v, ok := authClaim["chatgpt_account_id"].(string); ok {
			out.AccountID = strings.TrimSpace(v)
		}
		if v, ok := authClaim["chatgpt_user_id"].(string); ok {
			out.UserID = strings.TrimSpace(v)
		} else if v, ok := authClaim["user_id"].(string); ok {
			out.UserID = strings.TrimSpace(v)
		}
		if v, ok := authClaim["chatgpt_plan_type"].(string); ok {
			out.PlanType = strings.TrimSpace(v)
		}
	}
	if profClaim, ok := claims["https://api.openai.com/profile"].(map[string]any); ok {
		if v, ok := profClaim["email"].(string); ok {
			out.Email = strings.TrimSpace(v)
		}
		if v, ok := profClaim["name"].(string); ok {
			out.Name = strings.TrimSpace(v)
		}
	}
	return out
}

func convertSessionPayloadToAccountInput(p chatgptSessionPayload) (store.AccountInput, error) {
	var tokAccess, tokRefresh, tokID, tokAccountID string
	if p.Tokens != nil {
		tokAccess = p.Tokens.AccessToken
		tokRefresh = p.Tokens.RefreshToken
		tokID = p.Tokens.IDToken
		tokAccountID = p.Tokens.AccountID
	}
	access := strings.TrimSpace(strings.TrimPrefix(firstNonEmpty(p.AccessToken, p.AccessToken2, tokAccess), "Bearer "))
	if access == "" {
		return store.AccountInput{}, fmt.Errorf("missing accessToken / access_token in session JSON")
	}
	refresh := firstNonEmpty(p.RefreshToken, p.RefreshTok2, tokRefresh)
	idToken := firstNonEmpty(p.IDToken, p.IDToken2, tokID)
	sessionToken := firstNonEmpty(p.SessionToken, p.SessionTok2)

	jwtMeta := parseJWTMetadata(access)

	var accID, planType, structure string
	if p.Account != nil {
		accID = strings.TrimSpace(p.Account.ID)
		planType = strings.ToLower(strings.TrimSpace(p.Account.PlanType))
		structure = strings.ToLower(strings.TrimSpace(p.Account.Structure))
	}
	accID = firstNonEmpty(accID, p.AccountID2, tokAccountID, jwtMeta.AccountID)
	if planType == "" {
		planType = strings.ToLower(jwtMeta.PlanType)
	}

	var userEmail, userName, userID string
	if p.User != nil {
		userEmail = strings.TrimSpace(p.User.Email)
		userName = strings.TrimSpace(p.User.Name)
		userID = strings.TrimSpace(p.User.ID)
	}
	email := firstNonEmpty(userEmail, p.Email2, jwtMeta.Email)
	userID = firstNonEmpty(userID, jwtMeta.UserID)
	displayName := firstNonEmpty(email, userName, jwtMeta.Name)

	teamUserID := ""
	if accID != "" && (structure == "workspace" || planType == "team" || planType == "enterprise" || planType == "business") {
		teamUserID = accID
	}

	expiresAt := jwtMeta.Exp
	if expiresAt <= 0 && strings.TrimSpace(p.Expires) != "" {
		if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(p.Expires)); err == nil {
			expiresAt = t.Unix()
		}
	}

	accType := "oauth"
	if refresh == "" && sessionToken != "" {
		accType = "session"
	}

	extra := map[string]string{}
	if planType != "" {
		extra["plan_type"] = planType
	}
	if structure != "" {
		extra["structure"] = structure
	}
	if userID != "" {
		extra["user_id"] = userID
	}
	if v := strings.TrimSpace(p.AuthProvider); v != "" {
		extra["auth_provider"] = v
	}
	if v := strings.TrimSpace(p.Expires); v != "" {
		extra["session_expires"] = v
	}

	notes := ""
	if planType != "" && structure != "" {
		notes = fmt.Sprintf("%s · %s", planType, structure)
	} else if planType != "" {
		notes = planType
	}

	return store.AccountInput{
		Name:         displayName,
		Notes:        notes,
		Platform:     store.PlatformChatGPT,
		Type:         accType,
		AccessToken:  access,
		RefreshToken: refresh,
		IDToken:      idToken,
		SessionToken: sessionToken,
		AccountID:    accID,
		TeamUserID:   teamUserID,
		Email:        email,
		Extra:        extra,
		ExpiresAt:    expiresAt,
		Status:       store.StatusActive,
	}, nil
}

// ParseChatGPTSessionJSON 解析单个或多个 https://chatgpt.com/api/auth/session（或 Codex auth.json）JSON。
// 支持：单个 JSON 对象、JSON 数组 [...]、以及每行一个 JSON 对象的 NDJSON。
func ParseChatGPTSessionJSON(raw string) ([]store.AccountInput, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("session JSON is empty")
	}

	var payloads []chatgptSessionPayload
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &payloads); err != nil {
			return nil, fmt.Errorf("invalid session JSON array: %w", err)
		}
	} else {
		var single chatgptSessionPayload
		if err := json.Unmarshal([]byte(trimmed), &single); err == nil {
			payloads = []chatgptSessionPayload{single}
		} else {
			// 尝试按行解析 NDJSON（每行一个 /api/auth/session 响应）
			for i, line := range strings.Split(trimmed, "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				var item chatgptSessionPayload
				if lerr := json.Unmarshal([]byte(line), &item); lerr != nil {
					return nil, fmt.Errorf("invalid JSON on line %d: %w", i+1, lerr)
				}
				payloads = append(payloads, item)
			}
		}
	}

	if len(payloads) == 0 {
		return nil, fmt.Errorf("no valid session objects found")
	}
	out := make([]store.AccountInput, 0, len(payloads))
	for i, p := range payloads {
		in, err := convertSessionPayloadToAccountInput(p)
		if err != nil {
			return nil, fmt.Errorf("item %d: %w", i+1, err)
		}
		out = append(out, in)
	}
	return out, nil
}

// V1AdminImportAccounts 支持粘贴 https://chatgpt.com/api/auth/session 返回 JSON（单个、数组或按行批量）导入或更新 ChatGPT 账号。
func V1AdminImportAccounts(c *gin.Context) {
	st := requireStore(c)
	if st == nil {
		return
	}
	bodyBytes, err := io.ReadAll(io.LimitReader(c.Request.Body, 8*1024*1024))
	if err != nil || len(bodyBytes) == 0 {
		RespError(c, http.StatusBadRequest, "invalid request body")
		return
	}

	var req struct {
		RawJSON        string  `json:"raw_json"`
		GroupIDs       []int64 `json:"group_ids"`
		ProxyID        int64   `json:"proxy_id"`
		Priority       int     `json:"priority"`
		Concurrency    int     `json:"concurrency"`
		Notes          string  `json:"notes"`
		UpdateExisting *bool   `json:"update_existing"`
	}
	rawJSON := ""
	if err := json.Unmarshal(bodyBytes, &req); err == nil && strings.TrimSpace(req.RawJSON) != "" {
		rawJSON = req.RawJSON
	} else {
		// 也支持直接把 /api/auth/session 原文作为 HTTP Body 提交
		rawJSON = string(bodyBytes)
	}

	inputs, err := ParseChatGPTSessionJSON(rawJSON)
	if err != nil {
		RespError(c, http.StatusBadRequest, err.Error())
		return
	}

	updateExisting := true
	if req.UpdateExisting != nil {
		updateExisting = *req.UpdateExisting
	}

	createdCnt := 0
	updatedCnt := 0
	results := make([]*adminAccountView, 0, len(inputs))
	errs := make([]string, 0)

	for _, in := range inputs {
		if len(req.GroupIDs) > 0 {
			in.GroupIDs = req.GroupIDs
		}
		if req.ProxyID > 0 {
			in.ProxyID = req.ProxyID
		}
		if req.Priority > 0 {
			in.Priority = req.Priority
		}
		if req.Concurrency > 0 {
			in.Concurrency = req.Concurrency
		}
		if strings.TrimSpace(req.Notes) != "" {
			in.Notes = strings.TrimSpace(req.Notes)
		}

		if updateExisting {
			if existing := st.FindChatGPTAccountByIdentity(in.AccountID, in.Email); existing != nil {
				statusActive := store.StatusActive
				upd := store.AccountUpdate{
					AccessToken:  &in.AccessToken,
					RefreshToken: &in.RefreshToken,
					IDToken:      &in.IDToken,
					SessionToken: &in.SessionToken,
					Status:       &statusActive,
					ExpiresAt:    &in.ExpiresAt,
				}
				if in.AccountID != "" {
					upd.AccountID = &in.AccountID
				}
				if in.TeamUserID != "" {
					upd.TeamUserID = &in.TeamUserID
				}
				if in.Email != "" {
					upd.Email = &in.Email
				}
				if len(in.Extra) > 0 {
					merged := map[string]string{}
					for k, v := range existing.Extra {
						merged[k] = v
					}
					for k, v := range in.Extra {
						merged[k] = v
					}
					upd.Extra = merged
				}
				if len(req.GroupIDs) > 0 {
					gids := append([]int64(nil), req.GroupIDs...)
					upd.GroupIDs = &gids
				}
				if req.ProxyID > 0 {
					pid := req.ProxyID
					upd.ProxyID = &pid
				}
				if req.Priority > 0 {
					pr := req.Priority
					upd.Priority = &pr
				}
				if req.Concurrency > 0 {
					cc := req.Concurrency
					upd.Concurrency = &cc
				}
				if strings.TrimSpace(req.Notes) != "" {
					n := strings.TrimSpace(req.Notes)
					upd.Notes = &n
				}
				updated, uerr := st.UpdateAccount(existing.ID, upd)
				if uerr != nil {
					errs = append(errs, fmt.Sprintf("%s: %v", in.Name, uerr))
					continue
				}
				updatedCnt++
				results = append(results, toAdminAccountView(updated))
				continue
			}
		}

		created, cerr := st.CreateAccount(in)
		if cerr != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", in.Name, cerr))
			continue
		}
		createdCnt++
		results = append(results, toAdminAccountView(created))
	}

	if createdCnt == 0 && updatedCnt == 0 && len(errs) > 0 {
		RespError(c, http.StatusBadRequest, strings.Join(errs, "; "))
		return
	}
	recordAdminAudit(c, "account.import_session", fmt.Sprintf("created=%d updated=%d", createdCnt, updatedCnt), fmt.Sprintf("errors=%d", len(errs)))
	RespSuccess(c, gin.H{
		"created":  createdCnt,
		"updated":  updatedCnt,
		"errors":   errs,
		"accounts": results,
	})
}

// refreshChatGPTAccountViaSession 使用保存的 __Secure-next-auth.session-token 请求 /api/auth/session 续期 accessToken。
func refreshChatGPTAccountViaSession(acc *store.Account, baseURL, proxyURL string) (string, string, int64, error) {
	if acc == nil || strings.TrimSpace(acc.SessionToken) == "" {
		return "", "", 0, fmt.Errorf("account has no session_token configured")
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = strings.TrimRight(strings.TrimSpace(conf.GetApp().ChatGPTBaseUrl), "/")
	}
	if baseURL == "" {
		baseURL = "https://chatgpt.com"
	}

	client := tls_client.NewClient(tls_client.NewClientOptions(20, common.GetClientProfile()))
	if client == nil {
		return "", "", 0, fmt.Errorf("http client init failed")
	}
	if strings.TrimSpace(proxyURL) != "" {
		if err := client.SetProxy(strings.TrimSpace(proxyURL)); err != nil {
			return "", "", 0, fmt.Errorf("invalid proxy: %w", err)
		}
	}
	headers := tls_client_httpi.Headers{}
	headers.Set("accept", "application/json")
	headers.Set("user-agent", common.GetUa())
	headers.Set("cookie", "__Secure-next-auth.session-token="+strings.TrimSpace(acc.SessionToken))

	resp, err := client.Request(tls_client_httpi.GET, baseURL+"/api/auth/session", headers, nil, nil)
	if err != nil {
		return "", "", 0, err
	}
	defer resp.Body.Close()
	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode != http.StatusOK {
		return "", "", 0, fmt.Errorf("session refresh returned HTTP %d", resp.StatusCode)
	}
	var parsed chatgptSessionPayload
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return "", "", 0, fmt.Errorf("invalid session refresh response: %w", err)
	}
	access := strings.TrimPrefix(strings.TrimSpace(firstNonEmpty(parsed.AccessToken, parsed.AccessToken2)), "Bearer ")
	if access == "" {
		return "", "", 0, fmt.Errorf("session expired or missing accessToken")
	}
	nextSession := firstNonEmpty(parsed.SessionToken, parsed.SessionTok2, acc.SessionToken)
	exp := conf.ParseJWTExpiry(access)
	if exp <= 0 {
		exp = time.Now().Add(24 * time.Hour).Unix()
	}
	return access, nextSession, exp, nil
}
