package auth

import (
	"bufio"
	"chat2api/app/conf"
	"chat2api/app/store"
	"context"
	"net"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSMTPBlocksMetadataAndLoopbackByDefault(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "")

	errMeta := SendSMTPMail(store.SystemSettings{
		SMTPHost:      "169.254.169.254",
		SMTPPort:      25,
		SMTPFromEmail: "noreply@example.com",
	}, "user@example.com", "Test", "Hello")
	if errMeta == nil || !strings.Contains(strings.ToLower(errMeta.Error()), "blocked") {
		t.Fatalf("expected SSRF block for SMTP metadata IP, got %v", errMeta)
	}

	errLoop := SendSMTPMail(store.SystemSettings{
		SMTPHost:      "127.0.0.1",
		SMTPPort:      2525,
		SMTPFromEmail: "noreply@example.com",
	}, "user@example.com", "Test", "Hello")
	if errLoop == nil || !strings.Contains(strings.ToLower(errLoop.Error()), "blocked") {
		t.Fatalf("expected SSRF block for SMTP loopback IP by default, got %v", errLoop)
	}
}

func TestVerifyTurnstileRespectsAppProxy(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()

	var sawProxyReq atomic.Bool
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		br := bufio.NewReader(conn)
		line, _ := br.ReadString('\n')
		if strings.HasPrefix(line, "POST http://") || strings.HasPrefix(line, "CONNECT ") {
			sawProxyReq.Store(true)
		}
		resp := "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 16\r\nConnection: close\r\n\r\n{\"success\":true}"
		_, _ = conn.Write([]byte(resp))
	}()

	origURL := turnstileVerifyURL
	turnstileVerifyURL = "http://turnstile.invalid/siteverify"
	defer func() { turnstileVerifyURL = origURL }()

	t.Setenv("PROXY", "http://"+ln.Addr().String())
	_ = conf.InitServerless(context.Background())
	t.Cleanup(func() {
		t.Setenv("PROXY", "")
		_ = conf.InitServerless(context.Background())
	})

	if err := VerifyTurnstile(context.Background(), "secret", "tok", "1.2.3.4"); err != nil {
		t.Fatalf("VerifyTurnstile via app proxy failed: %v", err)
	}
	if !sawProxyReq.Load() {
		t.Fatalf("VerifyTurnstile did not route through conf.GetApp().Proxy!")
	}
}

func TestVerifyCodeAtomicCooldownBlocksConcurrentMailBurst(t *testing.T) {
	st, err := store.InitAt(t.TempDir() + "/vc_race.db")
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	origSend := sendMailFunc
	var mailSent atomic.Int32
	sendMailFunc = func(cfg store.SystemSettings, to, subject, body string) error {
		mailSent.Add(1)
		// Simulate 80ms SMTP latency
		conn, c2 := net.Pipe()
		_ = conn.Close()
		_ = c2.Close()
		return nil
	}
	defer func() { sendMailFunc = origSend }()

	start := make(chan struct{})
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func() {
			<-start
			_, err := GenerateAndSendVerifyCode(st, "race@example.com", "register")
			errs <- err
		}()
	}
	close(start)
	okCnt := 0
	for i := 0; i < 4; i++ {
		if <-errs == nil {
			okCnt++
		}
	}
	if okCnt != 1 || mailSent.Load() != 1 {
		t.Fatalf("expected atomic cooldown to allow exactly 1 concurrent verification email, got okCnt=%d mailSent=%d", okCnt, mailSent.Load())
	}
}
