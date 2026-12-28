package store

import (
	"chat2api/app/conf"
	"chat2api/app/token_pool"
	"strings"
	"time"
)

// SyncPool 把管理存储中的账号同步到全局 token_pool（覆盖 YAML 账号池）。
// 存储中没有任何账号时回退到 YAML 配置账号池。
func (s *Store) SyncPool() {
	if s == nil {
		return
	}
	pool := token_pool.GetAccessTokenPool()
	s.mu.Lock()
	accounts := make([]Account, 0, len(s.data.Accounts))
	for _, a := range s.data.Accounts {
		if a != nil && a.Platform == PlatformChatGPT && a.Status == StatusActive && strings.TrimSpace(a.AccessToken) != "" {
			accounts = append(accounts, *a)
		}
	}
	proxies := make(map[int64]string, len(s.data.Proxies))
	for _, p := range s.data.Proxies {
		if p != nil {
			proxies[p.ID] = p.URL
		}
	}
	s.mu.Unlock()

	if len(accounts) == 0 {
		// 新架构以管理存储为唯一账号来源（旧 YAML 账号已在首次启动导入）。
		pool.Reset()
		return
	}
	now := time.Now().Unix()
	sortAccountsByPriority(accounts)
	pool.Reset()
	for _, a := range accounts {
		expiresAt := a.ExpiresAt
		if expiresAt <= 0 {
			expiresAt = jwtExpiry(a.AccessToken)
		}
		if expiresAt <= 0 {
			expiresAt = now + 24*3600
		}
		proxyURL := ""
		if a.ProxyID != 0 {
			proxyURL = proxies[a.ProxyID]
		}
		pool.AddAccessToken(&token_pool.AccessToken{
			Token:          "Bearer " + a.AccessToken,
			ExpiresAt:      expiresAt,
			RefreshToken:   a.RefreshToken,
			AccountIndex:   int(a.ID),
			StoreAccountID: a.ID,
			GroupID:        a.GroupID,
			Proxy:          proxyURL,
			PUID:           a.PUID,
			TeamUserID:     resolveTeam(a),
			CanUseAt:       a.RateLimitedUntil,
		})
	}
}

func resolveTeam(a Account) string {
	if v := strings.TrimSpace(a.TeamUserID); v != "" {
		return v
	}
	return strings.TrimSpace(a.AccountID)
}

func sortAccountsByPriority(accounts []Account) {
	for i := 1; i < len(accounts); i++ {
		for j := i; j > 0 && accounts[j].Priority < accounts[j-1].Priority; j-- {
			accounts[j], accounts[j-1] = accounts[j-1], accounts[j]
		}
	}
}

// importLegacyConfigLocked 首次启动时把 conf 里的 chatgpts 账号导入管理存储（并建立代理绑定）。
func (s *Store) importLegacyConfigLocked() error {
	if len(s.data.Groups) == 0 {
		return nil
	}
	cfg := conf.GetApp()
	groupID := s.data.Groups[0].ID
	now := time.Now()
	// 旧版 YAML auth.access_tokens 导入为 admin 名下 API Key（旧架构移除后仍可用原 key）。
	if len(s.data.APIKeys) == 0 {
		var adminID int64
		for _, u := range s.data.Users {
			if u.Role == RoleAdmin {
				adminID = u.ID
				break
			}
		}
		for _, token := range cfg.Auth.AccessTokens {
			token = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(token), "Bearer "))
			if token == "" {
				continue
			}
			s.data.APIKeys = append(s.data.APIKeys, &APIKey{
				ID: s.nextIDLocked(), Name: "legacy-config", Key: token, UserID: adminID, GroupID: groupID,
				Status: StatusActive, CreatedAt: now, UpdatedAt: now,
			})
		}
	}
	if len(s.data.Accounts) > 0 {
		return nil
	}
	for i, acc := range cfg.ChatGPTs {
		access := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(acc.AccessToken), "Bearer "))
		if access == "" {
			continue
		}
		var proxyID int64
		if proxyURL := strings.TrimSpace(acc.Proxy); proxyURL != "" {
			for _, p := range s.data.Proxies {
				if p.URL == proxyURL {
					proxyID = p.ID
					break
				}
			}
			if proxyID == 0 {
				proxyID = s.nextIDLocked()
				s.data.Proxies = append(s.data.Proxies, &Proxy{ID: proxyID, Name: "yaml-import", URL: proxyURL, Status: StatusActive, CreatedAt: now, UpdatedAt: now})
			}
		}
		expiresAt := jwtExpiry(access)
		if expiresAt <= 0 {
			expiresAt = now.Add(24 * time.Hour).Unix()
		}
		name := strings.TrimSpace(acc.Email)
		if name == "" {
			name = "chatgpt-" + string(rune('a'+i))
		}
		s.data.Accounts = append(s.data.Accounts, &Account{
			ID:           s.nextIDLocked(),
			Name:         name,
			Platform:     PlatformChatGPT,
			GroupID:      groupID,
			AccessToken:  access,
			RefreshToken: strings.TrimSpace(acc.RefreshToken),
			IDToken:      strings.TrimSpace(acc.IdToken),
			AccountID:    strings.TrimSpace(acc.AccountId),
			TeamUserID:   strings.TrimSpace(acc.TeamUserID),
			PUID:         strings.TrimSpace(acc.PUID),
			Email:        strings.TrimSpace(acc.Email),
			Type:         strings.TrimSpace(acc.Type),
			ProxyID:      proxyID,
			Status:       StatusActive,
			ExpiresAt:    expiresAt,
			CreatedAt:    now,
			UpdatedAt:    now,
		})
	}
	return nil
}

// SyncFromLegacyIfEmpty 在启动时尝试导入 YAML 账号并同步池。
func (s *Store) SyncFromLegacyIfEmpty() {
	s.mu.Lock()
	err := s.importLegacyConfigLocked()
	if err == nil {
		_ = s.saveLocked()
	}
	s.mu.Unlock()
	s.SyncPool()
}
