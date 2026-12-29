package auth

import (
	"bufio"
	"chat2api/app/store"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSendSMTPMailRejectsHeaderInjection(t *testing.T) {
	cfg := store.SystemSettings{
		SMTPHost:      "127.0.0.1",
		SMTPPort:      1,
		SMTPFromEmail: "noreply@example.com",
		SMTPFromName:  "Chat2API",
	}
	err := SendSMTPMail(cfg, "victim@example.com\r\nBcc: evil@example.com", "Hello", "Body")
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "invalid") {
		t.Fatalf("expected invalid email/header rejection for CRLF injection, got %v", err)
	}
	err2 := SendSMTPMail(cfg, "user@example.com", "Line1\r\nBcc: evil@example.com", "Body")
	if err2 == nil || !strings.Contains(strings.ToLower(err2.Error()), "invalid") {
		t.Fatalf("expected invalid subject rejection for CRLF injection, got %v", err2)
	}
}

func TestSMTPStartTLSFailsClosedWhenUnavailable(t *testing.T) {
	t.Setenv("CHAT2API_ALLOW_PRIVATE_URLS", "true")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()

	var sawMailOrAuth atomic.Bool
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("220 mock.local ESMTP\r\n"))
		sc := bufio.NewScanner(conn)
		for sc.Scan() {
			line := strings.ToUpper(strings.TrimSpace(sc.Text()))
			switch {
			case strings.HasPrefix(line, "EHLO"), strings.HasPrefix(line, "HELO"):
				// Deliberately omit 250-STARTTLS (simulating strip/misconfig)
				_, _ = conn.Write([]byte("250-mock.local\r\n250 PIPELINING\r\n"))
			case strings.HasPrefix(line, "AUTH"), strings.HasPrefix(line, "MAIL"):
				sawMailOrAuth.Store(true)
				_, _ = conn.Write([]byte("250 OK\r\n"))
			case strings.HasPrefix(line, "RCPT"):
				_, _ = conn.Write([]byte("250 OK\r\n"))
			case strings.HasPrefix(line, "DATA"):
				_, _ = conn.Write([]byte("354 End data\r\n"))
			case line == ".":
				_, _ = conn.Write([]byte("250 Queued\r\n"))
			case strings.HasPrefix(line, "QUIT"):
				_, _ = conn.Write([]byte("221 Bye\r\n"))
				return
			default:
				_, _ = conn.Write([]byte("250 OK\r\n"))
			}
		}
	}()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	cfg := store.SystemSettings{
		SMTPHost:      "127.0.0.1",
		SMTPPort:      port,
		SMTPUseTLS:    true,
		SMTPFromEmail: "noreply@example.com",
		SMTPFromName:  "Chat2API",
	}
	sendErr := SendSMTPMail(cfg, "user@example.com", "Verify", "Code 123456")
	if sendErr == nil || !strings.Contains(strings.ToUpper(sendErr.Error()), "STARTTLS") {
		t.Fatalf("expected STARTTLS unavailable error when SMTPUseTLS=true, got %v", sendErr)
	}
	if sawMailOrAuth.Load() {
		t.Fatalf("SMTP client downgraded to cleartext and sent AUTH/MAIL without STARTTLS!")
	}
}
