package service

import (
	"bufio"
	"chat2api/app/chatgpt_backend"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestBuildChatWebsocketDialerUsesBackendProxyAndFailsClosed(t *testing.T) {
	// 1. Start a mock HTTP proxy listener to confirm dialer sends CONNECT via proxy instead of direct dial
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()

	var sawConnect atomic.Bool
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		br := bufio.NewReader(conn)
		line, _ := br.ReadString('\n')
		if strings.HasPrefix(line, "CONNECT ") {
			sawConnect.Store(true)
		}
		_, _ = conn.Write([]byte("HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n"))
	}()

	backend := &chatgpt_backend.Client{
		BaseURL:   "https://chatgpt.com",
		UserAgent: "test-agent",
		ProxyURL:  "http://" + ln.Addr().String(),
	}
	dialer, err := buildChatWebsocketDialer(backend.ProxyURL)
	if err != nil {
		t.Fatalf("buildChatWebsocketDialer valid proxy: %v", err)
	}
	_, _, dialErr := dialer.Dial("wss://ws.chatgpt.invalid/ws", http.Header{})
	if dialErr == nil {
		t.Fatalf("expected dial error from mock 502 proxy")
	}
	if !sawConnect.Load() {
		t.Fatalf("websocket dialer did NOT route through backend.ProxyURL (mock proxy never received CONNECT)!")
	}

	// 2. Malformed proxy URL must fail closed with an error rather than falling back to direct connection
	if _, err := buildChatWebsocketDialer("://bad-proxy-url"); err == nil {
		t.Fatalf("expected buildChatWebsocketDialer to fail closed on invalid proxy URL")
	}
}
