package auth

import (
	"chat2api/app/store"
	"strings"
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
