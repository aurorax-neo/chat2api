package service

import (
	"bytes"
	"chat2api/app/common"
	"chat2api/app/middleware"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestBodyLimitMiddlewareRejectsOversizedPayloadWith413(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.MaxBodyBytes(1024))
	r.POST("/test", func(c *gin.Context) {
		var body map[string]any
		if err := c.ShouldBindJSON(&body); err != nil {
			RespError(c, http.StatusBadRequest, err.Error())
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	big := `{"data":"` + strings.Repeat("a", 2048) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(big))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 Request Entity Too Large for oversized payload, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestDecodeInputImageSupportsHTTPSAndEnforcesSSRFGuard(t *testing.T) {
	pngBytes, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	// 1. Default SSRF policy must block loopback image URL
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "")
	if _, _, _, err := decodeInputImage(srv.URL+"/pic.png", "fallback.png"); err == nil || !strings.Contains(strings.ToLower(err.Error()), "blocked") {
		t.Fatalf("expected SSRF block on loopback image URL, got %v", err)
	}

	// 2. With private URLs allowed, HTTP image URL downloads cleanly and validates image MIME
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	data, mimeType, _, err := decodeInputImage(srv.URL+"/pic.png", "fallback.png")
	if err != nil {
		t.Fatalf("expected HTTP image download to succeed when private URLs allowed, got %v", err)
	}
	if !bytes.Equal(data, pngBytes) || mimeType != "image/png" {
		t.Fatalf("unexpected downloaded image: len=%d mime=%q", len(data), mimeType)
	}
}

func TestChunkedOversizedRequestReturns413AndLocalProxyAllowsPublicFetch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.MaxBodyBytes(1024))
	r.POST("/chunked", func(c *gin.Context) {
		var body map[string]any
		if err := c.ShouldBindJSON(&body); err != nil {
			RespError(c, http.StatusBadRequest, "invalid request body")
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	big := `{"data":"` + strings.Repeat("x", 2048) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/chunked", nil)
	req.Body = http.NoBody
	// Simulate chunked request with unknown ContentLength (-1)
	req.Body = io.NopCloser(strings.NewReader(big))
	req.ContentLength = -1
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 Request Entity Too Large on chunked oversized body, got %d body=%s", w.Code, w.Body.String())
	}

	// Local configured HTTP proxy (127.0.0.1:<port>) must NOT be blocked by SafeDialContext when fetching a public IP URL,
	// while SSRF target 169.254.169.254 MUST still be blocked before reaching the proxy!
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 1024)
		_, _ = conn.Read(buf)
		_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok"))
	}()

	cli, err := common.NewSafeHTTPClient(5*time.Second, "http://"+ln.Addr().String())
	if err != nil {
		t.Fatalf("NewSafeHTTPClient with local proxy: %v", err)
	}
	if _, err := cli.Get("http://169.254.169.254/latest/meta-data/"); err == nil || !strings.Contains(strings.ToLower(err.Error()), "blocked") {
		t.Fatalf("expected metadata IP blocked even with local proxy configured, got %v", err)
	}
	resp, err := cli.Get("http://93.184.216.34/hello")
	if err != nil {
		t.Fatalf("expected public IP request via local 127.0.0.1 proxy to succeed, got %v", err)
	}
	_ = resp.Body.Close()
}
