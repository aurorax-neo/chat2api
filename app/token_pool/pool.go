package token_pool

import (
	"chat2api/app/common"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	instance *AccessTokenPool
	once     sync.Once
)

// CooldownError 在账号池内所有可用账号仍在限流冷却期时返回。
type CooldownError struct {
	Until int64
}

func (e *CooldownError) Error() string {
	return fmt.Sprintf("all accounts are rate limited until %s", time.Unix(e.Until, 0).Format("2006-01-02 15:04:05"))
}

type AccessTokenPool struct {
	mu           sync.Mutex
	AccessTokens []*AccessToken
	index        int
}

type AccessToken struct {
	Token          string `yaml:"token,omitempty"`
	ExpiresAt      int64  `yaml:"expires_at,omitempty"`
	RefreshToken   string `yaml:"refresh_token,omitempty"`
	AccountIndex   int    `yaml:"-"`
	StoreAccountID int64  `yaml:"-"`
	GroupID        int64  `yaml:"-"`
	Proxy          string `yaml:"proxy,omitempty"`
	PUID           string `yaml:"puid,omitempty"`
	TeamUserID     string `yaml:"team_user_id,omitempty"` // Chatgpt-Account-Id
	CanUseAt       int64  `yaml:"-"`
}

func newAccessTokenPool() *AccessTokenPool {
	return &AccessTokenPool{
		AccessTokens: make([]*AccessToken, 0),
		index:        -1,
	}
}

func GetAccessTokenPool() *AccessTokenPool {
	once.Do(func() {
		instance = newAccessTokenPool()
	})
	return instance
}

func (a *AccessTokenPool) AddAccessToken(accessToken *AccessToken) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.AccessTokens = append(a.AccessTokens, accessToken)
}

func (a *AccessTokenPool) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.AccessTokens = make([]*AccessToken, 0)
	a.index = -1
}

func (a *AccessTokenPool) AppendAccessTokens(accessTokens []*AccessToken) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.AccessTokens = append(a.AccessTokens, accessTokens...)
}

func (a *AccessTokenPool) Size() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.AccessTokens)
}

func (a *AccessTokenPool) IsEmpty() bool {
	return a.Size() == 0
}

func (a *AccessTokenPool) CanUseSize() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := common.GetTimestampSecond(0)
	count := 0
	for _, v := range a.AccessTokens {
		if v.CanUseAt <= now && v.ExpiresAt > now {
			count++
		}
	}
	return count
}

func (a *AccessTokenPool) GetToken() string {
	accessToken := a.GetAccessToken()
	if accessToken == nil {
		return ""
	}
	return accessToken.Token
}

func (a *AccessTokenPool) GetAccessToken() *AccessToken {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(a.AccessTokens) == 0 {
		return nil
	}

	now := common.GetTimestampSecond(0)
	total := len(a.AccessTokens)

	for i := 0; i < total; i++ {
		a.index = (a.index + 1) % total
		token := a.AccessTokens[a.index]
		if token.CanUseAt <= now && token.ExpiresAt > now {
			return token
		}
	}

	return nil
}

// GetAccessTokenForGroup 按分组选择可用账号；groupID<=0 时等价于全池轮询。
func (a *AccessTokenPool) GetAccessTokenForGroup(groupID int64) *AccessToken {
	if groupID <= 0 {
		return a.GetAccessToken()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.AccessTokens) == 0 {
		return nil
	}
	now := common.GetTimestampSecond(0)
	total := len(a.AccessTokens)
	for i := 0; i < total; i++ {
		a.index = (a.index + 1) % total
		token := a.AccessTokens[a.index]
		if token == nil || token.GroupID != groupID {
			continue
		}
		if token.CanUseAt <= now && token.ExpiresAt > now {
			return token
		}
	}
	return nil
}

// GetRefreshableAccessTokenForGroup 返回指定分组中第一个带 refresh_token 且未在冷却中的账号副本。
func (a *AccessTokenPool) GetRefreshableAccessTokenForGroup(groupID int64) *AccessToken {
	if groupID <= 0 {
		return a.GetRefreshableAccessToken()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := common.GetTimestampSecond(0)
	for _, v := range a.AccessTokens {
		if v == nil || v.GroupID != groupID || strings.TrimSpace(v.RefreshToken) == "" {
			continue
		}
		if v.CanUseAt > now {
			continue
		}
		cp := *v
		return &cp
	}
	return nil
}

// NextAvailableAtForGroup 返回指定分组最早冷却解除时间。
func (a *AccessTokenPool) NextAvailableAtForGroup(groupID int64) int64 {
	if groupID <= 0 {
		return a.NextAvailableAt()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := common.GetTimestampSecond(0)
	var earliest int64
	for _, v := range a.AccessTokens {
		if v == nil || v.GroupID != groupID || v.CanUseAt <= now {
			continue
		}
		if earliest == 0 || v.CanUseAt < earliest {
			earliest = v.CanUseAt
		}
	}
	return earliest
}

// GetRefreshableAccessToken 返回池中第一个带 refresh_token 且未在冷却中的账号副本。
// 用于 access_token 已过期时通过 refresh_token 续期，而不是直接报池空。
func (a *AccessTokenPool) GetRefreshableAccessToken() *AccessToken {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := common.GetTimestampSecond(0)
	for _, v := range a.AccessTokens {
		if v == nil || strings.TrimSpace(v.RefreshToken) == "" {
			continue
		}
		if v.CanUseAt > now {
			continue
		}
		cp := *v
		return &cp
	}
	return nil
}

// FindByAccountIndex 按配置中的账号下标查找账号副本。
func (a *AccessTokenPool) FindByAccountIndex(index int) *AccessToken {
	if index < 0 {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, v := range a.AccessTokens {
		if v != nil && v.AccountIndex == index {
			cp := *v
			return &cp
		}
	}
	return nil
}

// UpdateAccountToken 用刷新后的 token 替换池中账号条目（替换整个对象，避免并发读写竞态）。
func (a *AccessTokenPool) UpdateAccountToken(accountIndex int, oldToken string, newToken string, expiresAt int64, refreshToken string) *AccessToken {
	a.mu.Lock()
	defer a.mu.Unlock()
	newToken = "Bearer " + strings.TrimPrefix(strings.TrimSpace(newToken), "Bearer ")
	for i, v := range a.AccessTokens {
		if v == nil {
			continue
		}
		matched := oldToken != "" && v.Token == oldToken
		if !matched && accountIndex >= 0 && v.AccountIndex == accountIndex {
			matched = true
		}
		if !matched {
			continue
		}
		next := *v
		next.Token = newToken
		next.ExpiresAt = expiresAt
		if strings.TrimSpace(refreshToken) != "" {
			next.RefreshToken = strings.TrimSpace(refreshToken)
		}
		next.CanUseAt = 0
		a.AccessTokens[i] = &next
		cp := next
		return &cp
	}
	return nil
}

func (a *AccessTokenPool) SetCanUseAt(token string, canUseAt int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, v := range a.AccessTokens {
		if v.Token == token {
			v.CanUseAt = canUseAt
			break
		}
	}
}

// NextAvailableAt 返回池中最早的冷却解除时间（秒级时间戳）。
// 所有账号都未处于冷却时返回 0。
func (a *AccessTokenPool) NextAvailableAt() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := common.GetTimestampSecond(0)
	var earliest int64
	for _, v := range a.AccessTokens {
		if v == nil || v.CanUseAt <= now {
			continue
		}
		if earliest == 0 || v.CanUseAt < earliest {
			earliest = v.CanUseAt
		}
	}
	return earliest
}

// FindByToken 按 Authorization/Bearer token 查找池中账号元数据。
func (a *AccessTokenPool) FindByToken(token string) *AccessToken {
	a.mu.Lock()
	defer a.mu.Unlock()
	want := strings.TrimSpace(token)
	if want == "" {
		return nil
	}
	if !strings.HasPrefix(want, "Bearer ") && strings.HasPrefix(want, "eyJ") {
		want = "Bearer " + want
	}
	for _, item := range a.AccessTokens {
		if item == nil {
			continue
		}
		got := strings.TrimSpace(item.Token)
		if got == want || strings.TrimPrefix(got, "Bearer ") == strings.TrimPrefix(want, "Bearer ") {
			cp := *item
			return &cp
		}
	}
	return nil
}
