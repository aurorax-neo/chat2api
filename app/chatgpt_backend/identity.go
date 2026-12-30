package chatgpt_backend

import (
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	maxIdentityCacheEntries = 2048
	identityCacheTTL        = 24 * time.Hour
)

type sessionIdentity struct {
	DeviceID  string
	SessionID string
	updatedAt time.Time
}

var (
	identityMu    sync.Mutex
	identityByKey = map[string]sessionIdentity{}
)

func resolveIdentity(authToken string) (deviceID, sessionID string) {
	key := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(authToken), "Bearer "))
	if key == "" {
		// noauth：device 即身份，session 独立生成。
		return uuid.NewString(), uuid.NewString()
	}
	now := time.Now()
	identityMu.Lock()
	defer identityMu.Unlock()
	if cached, ok := identityByKey[key]; ok && now.Sub(cached.updatedAt) <= identityCacheTTL {
		cached.updatedAt = now
		identityByKey[key] = cached
		return cached.DeviceID, cached.SessionID
	}
	if len(identityByKey) >= maxIdentityCacheEntries {
		for k, v := range identityByKey {
			if now.Sub(v.updatedAt) > identityCacheTTL {
				delete(identityByKey, k)
			}
		}
		if len(identityByKey) >= maxIdentityCacheEntries {
			var oldestKey string
			var oldestTime time.Time
			for k, v := range identityByKey {
				if oldestKey == "" || v.updatedAt.Before(oldestTime) {
					oldestKey = k
					oldestTime = v.updatedAt
				}
			}
			if oldestKey != "" {
				delete(identityByKey, oldestKey)
			}
		}
	}
	cached := sessionIdentity{
		DeviceID:  uuid.NewString(),
		SessionID: uuid.NewString(),
		updatedAt: now,
	}
	identityByKey[key] = cached
	return cached.DeviceID, cached.SessionID
}

// RotateNoAuthIdentity 在 force-login/unauthorized 时轮换 noauth device。
func RotateNoAuthIdentity(c *Client) {
	if c == nil || c.AccAuth != "" {
		return
	}
	c.DeviceID = uuid.NewString()
	c.SessionID = uuid.NewString()
}
