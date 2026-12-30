package store

import (
	"chat2api/app/conf"
	"chat2api/app/token_pool"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

var poolSyncMu sync.Mutex

// EffectiveDeviceID 返回账号稳定的设备指纹（优先使用导入会话自带的 extra.device_id，
// 否则按 AccountID / Email / AccessToken 派生确定性 UUID），确保对话、测活、巡检与续期全程一致。
func (a *Account) EffectiveDeviceID() string {
	if a == nil {
		return ""
	}
	if dev := strings.TrimSpace(a.Extra["device_id"]); dev != "" {
		return dev
	}
	seed := strings.TrimSpace(a.AccountID)
	if seed == "" {
		seed = strings.TrimSpace(a.Email)
	}
	if seed == "" {
		seed = strings.TrimSpace(a.AccessToken)
	}
	if seed == "" {
		return ""
	}
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("chat2api-device:"+seed)).String()
}

// SyncPool 把管理存储中启用且可调度的 ChatGPT 账号原子同步到全局 token_pool。
func (s *Store) SyncPool() {
	if s == nil {
		return
	}
	poolSyncMu.Lock()
	defer poolSyncMu.Unlock()

	pool := token_pool.GetAccessTokenPool()
	accounts := s.ListActiveChatGPTAccounts()
	if len(accounts) == 0 {
		pool.ReplaceAll(nil)
		return
	}
	now := time.Now().Unix()
	next := make([]*token_pool.AccessToken, 0, len(accounts))
	for _, a := range accounts {
		if a == nil || strings.TrimSpace(a.AccessToken) == "" {
			continue
		}
		if a.ProxyID > 0 && strings.TrimSpace(a.ProxyURL) == "" {
			// Fail-Closed：显式绑定了代理但代理已停用/缺失的账号暂停进入调度池，绝不退回源站 IP 直连
			continue
		}
		expiresAt := a.ExpiresAt
		if expiresAt <= 0 {
			expiresAt = jwtExpiry(a.AccessToken)
		}
		if expiresAt <= 0 {
			expiresAt = now + 24*3600
		}
		groupID := a.GroupID
		if groupID == 0 && len(a.GroupIDs) > 0 {
			groupID = a.GroupIDs[0]
		}
		next = append(next, &token_pool.AccessToken{
			Token:          "Bearer " + a.AccessToken,
			ExpiresAt:      expiresAt,
			RefreshToken:   a.RefreshToken,
			SessionToken:   a.SessionToken,
			DeviceID:       a.EffectiveDeviceID(),
			Locale:         strings.TrimSpace(a.Extra["locale"]),
			AccountIndex:   int(a.ID),
			StoreAccountID: a.ID,
			GroupID:        groupID,
			GroupIDs:       append([]int64(nil), a.GroupIDs...),
			Priority:       a.Priority,
			Concurrency:    a.Concurrency,
			Proxy:          a.ProxyURL,
			PUID:           a.PUID,
			TeamUserID:     resolveTeam(*a),
			CanUseAt:       a.RateLimitedUntil,
		})
	}
	pool.ReplaceAll(next)
}

func resolveTeam(a Account) string {
	if v := strings.TrimSpace(a.TeamUserID); v != "" {
		return v
	}
	if strings.EqualFold(strings.TrimSpace(a.Extra["structure"]), "personal") {
		return ""
	}
	return strings.TrimSpace(a.AccountID)
}

// SyncFromLegacyIfEmpty 首次启动时把旧版 conf YAML 里的本地密钥与 chatgpts 账号导入 SQLite 并同步池。
func (s *Store) SyncFromLegacyIfEmpty() {
	if s == nil {
		return
	}
	groups := s.ListAllGroups()
	if len(groups) == 0 {
		return
	}
	groupID := groups[0].ID
	cfg := conf.GetApp()

	// 1) 导入旧版 auth.access_tokens 作为管理员名下 API Key
	if len(s.ListAPIKeys()) == 0 {
		var adminID int64
		for _, u := range s.ListUsers() {
			if u.Role == RoleAdmin {
				adminID = u.ID
				break
			}
		}
		if adminID > 0 {
			for i, token := range cfg.Auth.AccessTokens {
				token = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(token), "Bearer "))
				if token == "" {
					continue
				}
				// 直接写入保留原 key 值（即使不是 sk- 前缀也保持向后兼容）
				now := time.Now().Unix()
				_, _ = s.db.Exec(
					`INSERT OR IGNORE INTO api_keys(user_id, group_id, name, key, status, ip_whitelist, ip_blacklist, quota, quota_used, quota_tokens, used_tokens, rate_limit_5h, rate_limit_1d, rate_limit_7d, expires_at, last_used_at, created_at, updated_at)
					 VALUES(?, ?, ?, ?, ?, '[]', '[]', 0, 0, 0, 0, 0, 0, 0, 0, 0, ?, ?)`,
					adminID, groupID, "legacy-config-"+string(rune('a'+(i%26))), token, StatusActive, now, now,
				)
			}
		}
	}

	// 2) 导入旧版 YAML chatgpts 账号（仅当尚无账号时）
	if len(s.ListAccounts()) == 0 {
		for i, acc := range cfg.ChatGPTs {
			access := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(acc.AccessToken), "Bearer "))
			if access == "" {
				continue
			}
			var proxyID int64
			if proxyURL := strings.TrimSpace(acc.Proxy); proxyURL != "" {
				for _, p := range s.ListAllProxies() {
					if p.BuildURL() == proxyURL || p.URL == proxyURL {
						proxyID = p.ID
						break
					}
				}
				if proxyID == 0 {
					if parsed, err := ParseProxyURL(proxyURL); err == nil {
						parsed.Name = "yaml-import"
						if created, err := s.CreateProxy(parsed); err == nil && created != nil {
							proxyID = created.ID
						}
					}
				}
			}
			name := strings.TrimSpace(acc.Email)
			if name == "" {
				name = "chatgpt-" + string(rune('a'+(i%26)))
			}
			_, _ = s.CreateAccount(AccountInput{
				Name:         name,
				Platform:     PlatformChatGPT,
				Type:         strings.TrimSpace(acc.Type),
				GroupIDs:     []int64{groupID},
				AccessToken:  access,
				RefreshToken: strings.TrimSpace(acc.RefreshToken),
				IDToken:      strings.TrimSpace(acc.IdToken),
				AccountID:    strings.TrimSpace(acc.AccountId),
				TeamUserID:   strings.TrimSpace(acc.TeamUserID),
				PUID:         strings.TrimSpace(acc.PUID),
				Email:        strings.TrimSpace(acc.Email),
				ProxyID:      proxyID,
				Status:       StatusActive,
			})
		}
	}
	s.SyncPool()
}
