package chatgpt_backend

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	tls_client_httpi "github.com/aurorax-neo/tls_client_httpi"
)

const (
	maxCookieJarDevices = 1024
	cookieJarDeviceTTL  = 24 * time.Hour
)

type storedCookie struct {
	cookie    http.Cookie
	expiresAt time.Time // zero means session-scoped (evicted by device bucket TTL)
}

type deviceCookieBucket struct {
	cookies   map[string]storedCookie
	updatedAt time.Time
}

// sharedCookieJar 让同一账号（以 device id 为键）跨请求复用上游 Set-Cookie，
// 自动过滤过期 Cookie 并限制设备桶容量，避免重放过期 __cf_bm 或无界内存增长。
type sharedCookieJar struct {
	mu    sync.Mutex
	items map[string]*deviceCookieBucket
}

func newSharedCookieJar() *sharedCookieJar {
	return &sharedCookieJar{items: make(map[string]*deviceCookieBucket)}
}

var globalCookieJar = newSharedCookieJar()

func (j *sharedCookieJar) deviceCount() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.items)
}

func (j *sharedCookieJar) get(key string) []*http.Cookie {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	now := time.Now()
	j.mu.Lock()
	defer j.mu.Unlock()
	bucket := j.items[key]
	if bucket == nil || len(bucket.cookies) == 0 {
		return nil
	}
	if now.Sub(bucket.updatedAt) > cookieJarDeviceTTL {
		delete(j.items, key)
		return nil
	}
	out := make([]*http.Cookie, 0, len(bucket.cookies))
	for name, sc := range bucket.cookies {
		if !sc.expiresAt.IsZero() && !sc.expiresAt.After(now) {
			delete(bucket.cookies, name)
			continue
		}
		cp := sc.cookie
		out = append(out, &cp)
	}
	if len(bucket.cookies) == 0 {
		delete(j.items, key)
		return nil
	}
	return out
}

func (j *sharedCookieJar) merge(key string, cookies []*http.Cookie) {
	key = strings.TrimSpace(key)
	if key == "" || len(cookies) == 0 {
		return
	}
	now := time.Now()
	j.mu.Lock()
	defer j.mu.Unlock()
	bucket := j.items[key]
	if bucket == nil {
		bucket = &deviceCookieBucket{cookies: make(map[string]storedCookie)}
		j.items[key] = bucket
	}
	bucket.updatedAt = now
	for _, c := range cookies {
		if c == nil || c.Name == "" {
			continue
		}
		if c.MaxAge < 0 || (!c.Expires.IsZero() && !c.Expires.After(now)) {
			delete(bucket.cookies, c.Name)
			continue
		}
		var exp time.Time
		if c.MaxAge > 0 {
			exp = now.Add(time.Duration(c.MaxAge) * time.Second)
		} else if !c.Expires.IsZero() {
			exp = c.Expires
		}
		bucket.cookies[c.Name] = storedCookie{cookie: *c, expiresAt: exp}
	}
	if len(bucket.cookies) == 0 {
		delete(j.items, key)
	}
	if len(j.items) > maxCookieJarDevices {
		j.evictLocked(now)
	}
}

func (j *sharedCookieJar) evictLocked(now time.Time) {
	for k, b := range j.items {
		if b == nil || len(b.cookies) == 0 || now.Sub(b.updatedAt) > cookieJarDeviceTTL {
			delete(j.items, k)
		}
	}
	for len(j.items) > maxCookieJarDevices {
		var oldestKey string
		var oldestTime time.Time
		for k, b := range j.items {
			if oldestKey == "" || b.updatedAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = b.updatedAt
			}
		}
		if oldestKey == "" {
			break
		}
		delete(j.items, oldestKey)
	}
}

// trackedHTTPClient 包装 tls_client_httpi.TCHI：仅对同源目标请求前补齐共享 cookie，响应后收集 Set-Cookie。
type trackedHTTPClient struct {
	base       tls_client_httpi.TCHI
	key        string
	originHost string
}

func cookieBucketKey(storeAccountID int64, deviceID, proxyURL string) string {
	dev := strings.TrimSpace(deviceID)
	pr := strings.TrimSpace(proxyURL)
	if storeAccountID <= 0 && pr == "" {
		return dev
	}
	return fmt.Sprintf("acct:%d|dev:%s|proxy:%s", storeAccountID, dev, pr)
}

func trackHTTPClient(base tls_client_httpi.TCHI, key string) tls_client_httpi.TCHI {
	return trackHTTPClientForOrigin(base, key, "")
}

func trackHTTPClientForOrigin(base tls_client_httpi.TCHI, key string, originBaseURL string) tls_client_httpi.TCHI {
	if base == nil {
		return nil
	}
	originHost := ""
	if trimmed := strings.TrimSpace(originBaseURL); trimmed != "" {
		if u, err := url.Parse(trimmed); err == nil {
			originHost = strings.ToLower(u.Hostname())
		}
	}
	return &trackedHTTPClient{
		base:       base,
		key:        strings.TrimSpace(key),
		originHost: originHost,
	}
}

func (t *trackedHTTPClient) matchesOrigin(rawURL string) bool {
	if t.originHost == "" {
		return true
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Hostname(), t.originHost)
}

func (t *trackedHTTPClient) Request(method tls_client_httpi.Method, rawURL string, headers tls_client_httpi.Headers, cookies tls_client_httpi.Cookies, body io.Reader) (*http.Response, error) {
	sameOrigin := t.matchesOrigin(rawURL)
	if sameOrigin {
		if len(cookies) > 0 {
			cookies = append(tls_client_httpi.Cookies{}, cookies...)
		}
		existing := make(map[string]bool, len(cookies))
		for _, c := range cookies {
			if c != nil {
				existing[c.Name] = true
			}
		}
		for _, c := range globalCookieJar.get(t.key) {
			if !existing[c.Name] {
				cookies = cookies.Append(c)
			}
		}
	}
	resp, err := t.base.Request(method, rawURL, headers, cookies, body)
	if sameOrigin && err == nil && resp != nil && len(resp.Cookies()) > 0 {
		globalCookieJar.merge(t.key, resp.Cookies())
	}
	return resp, err
}

func (t *trackedHTTPClient) SetProxy(rawURL string) error { return t.base.SetProxy(rawURL) }

func (t *trackedHTTPClient) SetCookies(rawURL string, cookies tls_client_httpi.Cookies) {
	t.base.SetCookies(rawURL, cookies)
}

func (t *trackedHTTPClient) GetCookies(rawURL string) tls_client_httpi.Cookies {
	return t.base.GetCookies(rawURL)
}
