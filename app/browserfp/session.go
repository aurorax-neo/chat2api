package browserfp

import (
	crand "crypto/rand"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// ClientSessionHeaderValue 返回 oai-client-session 头所需 JSON（进程级稳定）。
// 形如 {"client_session_id":"<uuid>","client_session_start_ts":<ms>}。
func ClientSessionHeaderValue() string {
	clientSessionOnce.Do(func() {
		clientSessionID = randomUUID()
		clientSessionTS = time.Now().UnixMilli()
	})
	return `{"client_session_id":"` + clientSessionID + `","client_session_start_ts":` + strconv.FormatInt(clientSessionTS, 10) + `}`
}

// BrowserInstanceID 返回 browser_context.instance_id（进程级稳定）。
func BrowserInstanceID() string {
	browserInstanceOnce.Do(func() {
		browserInstanceID = randomUUID()
	})
	return browserInstanceID
}

var (
	clientSessionOnce sync.Once
	clientSessionID   string
	clientSessionTS   int64

	browserInstanceOnce sync.Once
	browserInstanceID   string
)

func randomUUID() string {
	var b [16]byte
	_, _ = crand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
