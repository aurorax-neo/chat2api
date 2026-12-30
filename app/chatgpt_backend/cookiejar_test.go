package chatgpt_backend

import (
	"chat2api/app/so"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	tls_client_httpi "github.com/aurorax-neo/tls_client_httpi"
)

type stubTCHI struct {
	lastCookies tls_client_httpi.Cookies
	respCookies []*http.Cookie
	status      int
}

func (s *stubTCHI) Request(method tls_client_httpi.Method, rawURL string, headers tls_client_httpi.Headers, cookies tls_client_httpi.Cookies, body io.Reader) (*http.Response, error) {
	s.lastCookies = cookies
	h := http.Header{}
	if len(s.respCookies) > 0 {
		for _, c := range s.respCookies {
			h.Add("Set-Cookie", c.String())
		}
	}
	return &http.Response{StatusCode: s.status, Header: h, Body: io.NopCloser(strings.NewReader("ok"))}, nil
}
func (s *stubTCHI) SetProxy(string) error                       { return nil }
func (s *stubTCHI) SetCookies(string, tls_client_httpi.Cookies) {}
func (s *stubTCHI) GetCookies(string) tls_client_httpi.Cookies  { return nil }

func TestSharedCookieJarMergesSetCookie(t *testing.T) {
	base := &stubTCHI{status: 200, respCookies: []*http.Cookie{{Name: "__cf_bm", Value: "v1", Path: "/"}}}
	client := trackHTTPClient(base, "device-unit-test")
	resp, err := client.Request(tls_client_httpi.GET, "https://chatgpt.com/", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || base.lastCookies != nil {
		t.Fatalf("first request: status=%d cookies=%v", resp.StatusCode, base.lastCookies)
	}
	// 第二次请求应带上第一次响应 Set-Cookie 的 __cf_bm
	_, _ = client.Request(tls_client_httpi.GET, "https://chatgpt.com/", nil, nil, nil)
	if c := base.lastCookies.Get("__cf_bm"); c == nil || c.Value != "v1" {
		t.Fatalf("expected shared cookie, got %v", base.lastCookies)
	}
	// 显式 cookie 优先于共享 cookie
	_, _ = client.Request(tls_client_httpi.GET, "https://chatgpt.com/", nil, tls_client_httpi.Cookies{{Name: "__cf_bm", Value: "override"}}, nil)
	if c := base.lastCookies.Get("__cf_bm"); c == nil || c.Value != "override" {
		t.Fatalf("explicit cookie should win, got %v", base.lastCookies)
	}
}

func TestSessionCookiesChunking(t *testing.T) {
	short := sessionCookies("abc")
	if len(short) != 1 || short[0].Name != sessionCookieName || short[0].Value != "abc" {
		t.Fatalf("short session cookies = %#v", short)
	}
	long := strings.Repeat("x", 9001)
	chunks := sessionCookies(long)
	if len(chunks) != 3 || chunks[0].Name != sessionCookieName+".0" || chunks[1].Name != sessionCookieName+".1" || chunks[2].Name != sessionCookieName+".2" {
		t.Fatalf("chunk names = %#v", chunks)
	}
	joined := chunks[0].Value + chunks[1].Value + chunks[2].Value
	if joined != long {
		t.Fatalf("chunks do not rejoin to original")
	}
	if len(sessionCookies("")) != 0 {
		t.Fatal("empty session should produce no cookies")
	}
}

func TestSharedCookieJarExpiresPastCookiesAndCapsEntries(t *testing.T) {
	jar := newSharedCookieJar()
	past := time.Now().Add(-10 * time.Minute)
	future := time.Now().Add(10 * time.Minute)

	jar.merge("dev-exp", []*http.Cookie{{Name: "__cf_bm", Value: "live", Expires: future}})
	if got := jar.get("dev-exp"); len(got) != 1 || got[0].Value != "live" {
		t.Fatalf("expected live cookie, got %+v", got)
	}
	// Server clears cookie via past Expires (MaxAge=0)
	jar.merge("dev-exp", []*http.Cookie{{Name: "__cf_bm", Value: "", Expires: past}})
	if got := jar.get("dev-exp"); len(got) != 0 {
		t.Fatalf("expected past-Expires cookie deleted, got %+v", got)
	}

	// Capacity cap check
	for i := 0; i < maxCookieJarDevices+50; i++ {
		jar.merge(fmt.Sprintf("dev-cap-%d", i), []*http.Cookie{{Name: "k", Value: "v"}})
	}
	if n := jar.deviceCount(); n > maxCookieJarDevices {
		t.Fatalf("expected jar capped at %d devices, got %d", maxCookieJarDevices, n)
	}
}

func TestConcurrentEnsureSOTokenNoRace(t *testing.T) {
	sess := so.NewSession("key123", "W10=")
	sess.Start()
	c := &Client{
		DeviceID:     "dev-so-race",
		soSession:    sess,
		soSnapshotDX: "W10=",
		soChatToken:  "chat-tok",
		soFlow:       "chatgpt",
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = c.EnsureSOToken()
		}()
	}
	wg.Wait()
}

func TestTrackedHTTPClientDoesNotLeakCookiesToThirdPartyBlobHost(t *testing.T) {
	base := &stubTCHI{
		status: 200,
		respCookies: []*http.Cookie{
			{Name: "__cf_bm", Value: "cf_secret_1"},
			{Name: "__Secure-next-auth.session-token", Value: "sess_secret_1"},
		},
	}
	client := trackHTTPClientForOrigin(base, "acct-1|dev-1|proxy-a", "https://chatgpt.com")
	// 1. First request to chatgpt.com stores Set-Cookie
	_, err := client.Request(tls_client_httpi.GET, "https://chatgpt.com/backend-api/models", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	base.respCookies = nil

	// 2. Subsequent PUT to third-party Azure Blob host MUST NOT receive chatgpt.com cookies!
	_, _ = client.Request(tls_client_httpi.PUT, "https://oaiimages.blob.core.windows.net/files/upload-123", nil, nil, nil)
	if len(base.lastCookies) > 0 {
		t.Fatalf("trackedHTTPClient leaked origin cookies to third-party blob host: %+v", base.lastCookies)
	}

	// 3. Subsequent request back to chatgpt.com DOES receive stored cookies
	_, _ = client.Request(tls_client_httpi.POST, "https://chatgpt.com/backend-api/f/conversation", nil, nil, nil)
	if base.lastCookies.Get("__cf_bm") == nil {
		t.Fatalf("expected chatgpt.com origin request to carry stored __cf_bm cookie, got %+v", base.lastCookies)
	}
}
