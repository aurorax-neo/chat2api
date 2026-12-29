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
	inFlight     map[int64]int
}

type AccessToken struct {
	Token          string  `yaml:"token,omitempty"`
	ExpiresAt      int64   `yaml:"expires_at,omitempty"`
	RefreshToken   string  `yaml:"refresh_token,omitempty"`
	SessionToken   string  `yaml:"session_token,omitempty"`
	DeviceID       string  `yaml:"device_id,omitempty"`
	Locale         string  `yaml:"locale,omitempty"`
	AccountIndex   int     `yaml:"-"`
	StoreAccountID int64   `yaml:"-"`
	GroupID        int64   `yaml:"-"`
	GroupIDs       []int64 `yaml:"-"`
	Priority       int     `yaml:"-"`
	Concurrency    int     `yaml:"-"`
	Proxy          string  `yaml:"proxy,omitempty"`
	PUID           string  `yaml:"puid,omitempty"`
	TeamUserID     string  `yaml:"team_user_id,omitempty"` // Chatgpt-Account-Id
	CanUseAt       int64   `yaml:"-"`
}

func (t *AccessToken) belongsToGroup(groupID int64) bool {
	if groupID <= 0 {
		return true
	}
	if t == nil {
		return false
	}
	if len(t.GroupIDs) > 0 {
		for _, gid := range t.GroupIDs {
			if gid == groupID {
				return true
			}
		}
		return false
	}
	return t.GroupID == groupID
}

func (t *AccessToken) accountKey() int64 {
	if t.StoreAccountID > 0 {
		return t.StoreAccountID
	}
	return int64(t.AccountIndex) + 1
}

func newAccessTokenPool() *AccessTokenPool {
	return &AccessTokenPool{
		AccessTokens: make([]*AccessToken, 0),
		index:        -1,
		inFlight:     make(map[int64]int),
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
	a.ReplaceAll(nil)
}

// ReplaceAll 在单次加锁内原子替换全部可用账号，消除 Reset + AddAccessToken 之间的空池窗口与并发重复追加。
func (a *AccessTokenPool) ReplaceAll(accessTokens []*AccessToken) {
	a.mu.Lock()
	defer a.mu.Unlock()
	next := make([]*AccessToken, 0, len(accessTokens))
	for _, t := range accessTokens {
		if t != nil {
			next = append(next, t)
		}
	}
	a.AccessTokens = next
	if len(next) == 0 || a.index >= len(next) {
		a.index = -1
	}
	if a.inFlight == nil {
		a.inFlight = make(map[int64]int)
	}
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
		if v != nil && v.CanUseAt <= now && v.ExpiresAt > now {
			count++
		}
	}
	return count
}

func (a *AccessTokenPool) InFlightCount(accountID int64) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.inFlight[accountID]
}

func (a *AccessTokenPool) TotalInFlight() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	total := 0
	for _, v := range a.inFlight {
		total += v
	}
	return total
}

func (a *AccessTokenPool) GetToken() string {
	accessToken := a.GetAccessToken()
	if accessToken == nil {
		return ""
	}
	return accessToken.Token
}

func (a *AccessTokenPool) GetAccessToken() *AccessToken {
	tok, rel := a.AcquireForGroup(0)
	if tok != nil && rel != nil {
		rel()
	}
	return tok
}

// GetAccessTokenForGroup 按分组选择可用账号（不占位，保留向后兼容）。
func (a *AccessTokenPool) GetAccessTokenForGroup(groupID int64) *AccessToken {
	tok, rel := a.AcquireForGroup(groupID)
	if tok != nil && rel != nil {
		rel()
	}
	return tok
}

func (a *AccessTokenPool) acquireSlotLocked(chosen *AccessToken) (*AccessToken, func()) {
	if a.inFlight == nil {
		a.inFlight = make(map[int64]int)
	}
	key := chosen.accountKey()
	a.inFlight[key]++
	cp := *chosen
	if len(chosen.GroupIDs) > 0 {
		cp.GroupIDs = append([]int64(nil), chosen.GroupIDs...)
	}
	var onceRel sync.Once
	release := func() {
		onceRel.Do(func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.inFlight[key] > 0 {
				a.inFlight[key]--
				if a.inFlight[key] == 0 {
					delete(a.inFlight, key)
				}
			}
		})
	}
	return &cp, release
}

// AcquirePreferredForGroup 优先尝试占用指定 StoreAccountID（用于多轮续聊钉死会话归属账号），
// 若该账号不存在、不可用或并发槽已满，则自动回退常规分组调度并返回 matchedPreferred=false。
func (a *AccessTokenPool) AcquirePreferredForGroup(groupID int64, preferredAccountID int64) (*AccessToken, bool, func()) {
	if preferredAccountID <= 0 {
		tok, rel := a.AcquireForGroup(groupID)
		return tok, false, rel
	}
	a.mu.Lock()
	if len(a.AccessTokens) == 0 {
		a.mu.Unlock()
		return nil, false, func() {}
	}
	if a.inFlight == nil {
		a.inFlight = make(map[int64]int)
	}
	now := common.GetTimestampSecond(0)
	for _, tok := range a.AccessTokens {
		if tok == nil || tok.StoreAccountID != preferredAccountID || !tok.belongsToGroup(groupID) {
			continue
		}
		if tok.CanUseAt > now || tok.ExpiresAt <= now {
			break
		}
		key := tok.accountKey()
		if tok.Concurrency > 0 && a.inFlight[key] >= tok.Concurrency {
			break
		}
		cp, rel := a.acquireSlotLocked(tok)
		a.mu.Unlock()
		return cp, true, rel
	}
	a.mu.Unlock()
	tok, rel := a.AcquireForGroup(groupID)
	return tok, false, rel
}

// AcquireForGroup 按分组选择可用账号并占用并发槽：
// 按 Priority 升序分桶，同优先级内按最少活跃并发 + 轮询选择，返回账号副本和幂等释放函数。
func (a *AccessTokenPool) AcquireForGroup(groupID int64) (*AccessToken, func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.AccessTokens) == 0 {
		return nil, func() {}
	}
	if a.inFlight == nil {
		a.inFlight = make(map[int64]int)
	}
	now := common.GetTimestampSecond(0)
	total := len(a.AccessTokens)

	bestIdx := -1
	bestPrio := 0
	bestLoad := 0
	for i := 0; i < total; i++ {
		idx := (a.index + 1 + i) % total
		tok := a.AccessTokens[idx]
		if tok == nil || !tok.belongsToGroup(groupID) {
			continue
		}
		if tok.CanUseAt > now || tok.ExpiresAt <= now {
			continue
		}
		key := tok.accountKey()
		load := a.inFlight[key]
		if tok.Concurrency > 0 && load >= tok.Concurrency {
			continue
		}
		prio := tok.Priority
		if bestIdx < 0 || prio < bestPrio || (prio == bestPrio && load < bestLoad) {
			bestIdx = idx
			bestPrio = prio
			bestLoad = load
		}
	}
	if bestIdx < 0 {
		return nil, func() {}
	}
	a.index = bestIdx
	return a.acquireSlotLocked(a.AccessTokens[bestIdx])
}

// AcquireRefreshableForGroup 返回指定分组中带 refresh_token 或 session_token、未在冷却且有空闲并发槽的账号副本及释放函数。
func (a *AccessTokenPool) AcquireRefreshableForGroup(groupID int64) (*AccessToken, func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.inFlight == nil {
		a.inFlight = make(map[int64]int)
	}
	now := common.GetTimestampSecond(0)
	for _, v := range a.AccessTokens {
		if v == nil || !v.belongsToGroup(groupID) || (strings.TrimSpace(v.RefreshToken) == "" && strings.TrimSpace(v.SessionToken) == "") {
			continue
		}
		if v.CanUseAt > now {
			continue
		}
		key := v.accountKey()
		if v.Concurrency > 0 && a.inFlight[key] >= v.Concurrency {
			continue
		}
		return a.acquireSlotLocked(v)
	}
	return nil, func() {}
}

// GetRefreshableAccessTokenForGroup 返回指定分组中带 refresh_token 或 session_token 且未在冷却中的账号副本。
func (a *AccessTokenPool) GetRefreshableAccessTokenForGroup(groupID int64) *AccessToken {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := common.GetTimestampSecond(0)
	for _, v := range a.AccessTokens {
		if v == nil || !v.belongsToGroup(groupID) || (strings.TrimSpace(v.RefreshToken) == "" && strings.TrimSpace(v.SessionToken) == "") {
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
	a.mu.Lock()
	defer a.mu.Unlock()
	now := common.GetTimestampSecond(0)
	var earliest int64
	for _, v := range a.AccessTokens {
		if v == nil || !v.belongsToGroup(groupID) || v.CanUseAt <= now {
			continue
		}
		if earliest == 0 || v.CanUseAt < earliest {
			earliest = v.CanUseAt
		}
	}
	return earliest
}

func (a *AccessTokenPool) GetRefreshableAccessToken() *AccessToken {
	return a.GetRefreshableAccessTokenForGroup(0)
}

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

func (a *AccessTokenPool) UpdateAccountToken(accountIndex int, oldToken string, newToken string, expiresAt int64, refreshToken string) *AccessToken {
	a.mu.Lock()
	defer a.mu.Unlock()
	newToken = "Bearer " + strings.TrimPrefix(strings.TrimSpace(newToken), "Bearer ")
	for i, v := range a.AccessTokens {
		if v == nil {
			continue
		}
		matched := false
		if accountIndex >= 0 {
			matched = v.AccountIndex == accountIndex
		} else {
			matched = oldToken != "" && v.Token == oldToken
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

func (a *AccessTokenPool) UpdateAccountSessionToken(accountIndex int, oldToken string, newToken string, expiresAt int64, sessionToken string) *AccessToken {
	a.mu.Lock()
	defer a.mu.Unlock()
	newToken = "Bearer " + strings.TrimPrefix(strings.TrimSpace(newToken), "Bearer ")
	for i, v := range a.AccessTokens {
		if v == nil {
			continue
		}
		matched := false
		if accountIndex >= 0 {
			matched = v.AccountIndex == accountIndex
		} else {
			matched = oldToken != "" && v.Token == oldToken
		}
		if !matched {
			continue
		}
		next := *v
		next.Token = newToken
		next.ExpiresAt = expiresAt
		if strings.TrimSpace(sessionToken) != "" {
			next.SessionToken = strings.TrimSpace(sessionToken)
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
		if v != nil && v.Token == token {
			v.CanUseAt = canUseAt
			break
		}
	}
}

func (a *AccessTokenPool) SetCanUseAtByStoreAccountID(storeAccountID int64, fallbackToken string, canUseAt int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if storeAccountID > 0 {
		matched := false
		for _, v := range a.AccessTokens {
			if v != nil && v.StoreAccountID == storeAccountID {
				v.CanUseAt = canUseAt
				matched = true
			}
		}
		if matched {
			return
		}
	}
	if fallbackToken != "" {
		for _, v := range a.AccessTokens {
			if v != nil && v.Token == fallbackToken {
				v.CanUseAt = canUseAt
				break
			}
		}
	}
}

func (a *AccessTokenPool) NextAvailableAt() int64 {
	return a.NextAvailableAtForGroup(0)
}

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
