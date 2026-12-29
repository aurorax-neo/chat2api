package service

import (
	"bytes"
	"chat2api/app/store"
	"chat2api/app/types/chat"
	"chat2api/app/types/responses"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func TestHandleChatStreamResetsChannelAfterCommentaryAndAnalysisPreamble(t *testing.T) {
	// Case 1: c=3 has "channel":"commentary", followed by c=4 assistant message with "channel":null
	sseCommentaryThenFinal := strings.Join([]string{
		`data: {"v":{"message":{"id":"msg-comm-1","author":{"role":"assistant"},"channel":"commentary","content":{"content_type":"text","parts":["Let me check that..."]}},"conversation_id":"conv-1"},"c":3}`,
		`data: {"v":{"message":{"id":"msg-final-1","author":{"role":"assistant"},"channel":null,"content":{"content_type":"text","parts":["Hello "]}},"conversation_id":"conv-1"},"c":4}`,
		`data: {"p":"/message/content/parts/0","o":"append","v":"world!","c":4}`,
		`data: {"type":"message_marker","message_id":"msg-final-1","marker":"user_visible_token"}`,
		`data: [DONE]`,
		"",
	}, "\n")

	resp1 := &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(sseCommentaryThenFinal)),
	}
	res1, err := handleChatStream(resp1, nil)
	if err != nil {
		t.Fatalf("handleChatStream case 1: %v", err)
	}
	if res1 == nil || res1.Content != "Hello world!" {
		t.Fatalf("commentary preamble swallowed final assistant reply! got %+v", res1)
	}

	// Case 2: c=3 has "channel":"analysis", followed by c=4 assistant message with omitted "channel"
	sseAnalysisThenFinal := strings.Join([]string{
		`data: {"v":{"message":{"id":"msg-ana-1","author":{"role":"assistant"},"channel":"analysis","content":{"content_type":"text","parts":["Step 1 reasoning"]}},"conversation_id":"conv-2"},"c":3}`,
		`data: {"v":{"message":{"id":"msg-final-2","author":{"role":"assistant"},"content":{"content_type":"text","parts":["42 is the answer"]}},"conversation_id":"conv-2"},"c":4}`,
		`data: [DONE]`,
		"",
	}, "\n")

	resp2 := &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(sseAnalysisThenFinal)),
	}
	res2, err := handleChatStream(resp2, nil)
	if err != nil {
		t.Fatalf("handleChatStream case 2: %v", err)
	}
	if res2 == nil || res2.Content != "42 is the answer" || !strings.Contains(res2.Reasoning, "Step 1 reasoning") {
		t.Fatalf("analysis preamble corrupted final assistant reply! got content=%q reasoning=%q", res2.Content, res2.Reasoning)
	}
}

type blockingTrackedBody struct {
	closed chan struct{}
}

func (b *blockingTrackedBody) Read(_ []byte) (int, error) {
	<-b.closed
	return 0, io.EOF
}

func (b *blockingTrackedBody) Close() error {
	select {
	case <-b.closed:
	default:
		close(b.closed)
	}
	return nil
}

func TestWebSocketAndTooLongRecoveryReadersCloseUnderlyingTransport(t *testing.T) {
	// 1. chatWebsocketStreamReader Close() must close underlying *websocket.Conn
	serverConnClosed := make(chan struct{})
	upgrader := websocket.Upgrader{}
	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer close(serverConnClosed)
		defer conn.Close()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer wsSrv.Close()

	wsURL := "ws" + strings.TrimPrefix(wsSrv.URL, "http")
	cliConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("Dial ws: %v", err)
	}
	rc, err := chatWebsocketStreamReader(cliConn, "topic-leak-test")
	if err != nil {
		t.Fatalf("chatWebsocketStreamReader: %v", err)
	}
	_ = rc.Close()
	select {
	case <-serverConnClosed:
	case <-time.After(1 * time.Second):
		_ = cliConn.Close()
		t.Fatalf("chatWebsocketStreamReader.Close() leaked underlying websocket.Conn and goroutines!")
	}

	// 2. wrapStreamTooLongRecovery Body.Close() must close curResp.Body
	tracked := &blockingTrackedBody{closed: make(chan struct{})}
	origResp := &http.Response{
		StatusCode: http.StatusOK,
		Body:       tracked,
	}
	level := 0
	wrapped := wrapStreamTooLongRecovery(context.Background(), &chat.Request{}, origResp, func(*chat.Request) (*http.Response, error) {
		return nil, nil
	}, &level)
	_ = wrapped.Body.Close()
	select {
	case <-tracked.closed:
	case <-time.After(1 * time.Second):
		_ = tracked.Close()
		t.Fatalf("wrapStreamTooLongRecovery Body.Close() failed to close upstream curResp.Body!")
	}
}

func makeSyntheticVP8XWebP(width, height int) []byte {
	// RIFF <size:4> WEBP VP8X <chunkSize=10:4> <flags:4> <width-1:3 LE> <height-1:3 LE>
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(22))
	buf.WriteString("WEBP")
	buf.WriteString("VP8X")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(10))
	buf.Write([]byte{0, 0, 0, 0})
	wMinus := uint32(width - 1)
	hMinus := uint32(height - 1)
	buf.Write([]byte{byte(wMinus), byte(wMinus >> 8), byte(wMinus >> 16)})
	buf.Write([]byte{byte(hMinus), byte(hMinus >> 8), byte(hMinus >> 16)})
	return buf.Bytes()
}

func TestWebPImageSizeOpenAIImageURLAndSingleMapModeration(t *testing.T) {
	// 1. WebP dimensions
	webp := makeSyntheticVP8XWebP(640, 480)
	w, h, err := imageSize(webp)
	if err != nil || w != 640 || h != 480 {
		t.Fatalf("expected WebP imageSize=(640,480,nil), got (%d,%d,%v)", w, h, err)
	}

	// 2. openAIImageItem with https:// URL must NOT prepend data:image/png;base64,
	item := openAIImageItem("https://cdn.example.com/gen.png", "a cat", "url")
	if item.URL != "https://cdn.example.com/gen.png" {
		t.Fatalf("expected direct https URL, got %q", item.URL)
	}

	// 3. Responses single-object input moderation mask + "text" item moderation
	st, err := store.InitAt(filepath.Join(t.TempDir(), "mod.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, _ = st.CreateModerationRule(store.ModerationRuleInput{
		Name:    "mask-secret",
		Pattern: "TOPSECRET",
		Action:  "mask",
		Enabled: nil,
	})

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req1 := &responses.ApiReq{
		Model: "gpt-6",
		Input: map[string]interface{}{
			"role":    "user",
			"content": "my code is TOPSECRET now",
		},
	}
	if !applyResponsesRequestModeration(c, req1) {
		t.Fatalf("expected mask moderation to allow request")
	}
	m1 := req1.Input.(map[string]interface{})
	if strings.Contains(m1["content"].(string), "TOPSECRET") {
		t.Fatalf("single-object Responses input was NOT masked: %+v", m1)
	}

	req2 := &responses.ApiReq{
		Model: "gpt-6",
		Input: []interface{}{
			map[string]interface{}{"type": "input_text", "text": "hello TOPSECRET item"},
		},
	}
	if !applyResponsesRequestModeration(c, req2) {
		t.Fatalf("expected mask moderation on input_text item to allow request")
	}
	arr2 := req2.Input.([]interface{})
	if strings.Contains(arr2[0].(map[string]interface{})["text"].(string), "TOPSECRET") {
		t.Fatalf("input_text item 'text' field was NOT masked: %+v", arr2[0])
	}
}
