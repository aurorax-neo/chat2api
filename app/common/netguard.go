package common

import (
	"chat2api/pkg/netguard"
	"context"
	"net"
	"net/http"
	"net/url"
	"time"
)

func AllowPrivateURLs() bool {
	return netguard.AllowPrivateURLs()
}

func IsAlwaysBlockedIP(ip net.IP) bool {
	return netguard.IsAlwaysBlockedIP(ip)
}

func IsBlockedIP(ip net.IP, allowPrivate bool) bool {
	return netguard.IsBlockedIP(ip, allowPrivate)
}

func ValidateOutboundHost(ctx context.Context, host string) (string, error) {
	return netguard.ValidateOutboundHost(ctx, host)
}

func ValidateProxyURL(ctx context.Context, rawProxy string) (*url.URL, error) {
	return netguard.ValidateProxyURL(ctx, rawProxy)
}

func ValidateURLForSSRF(ctx context.Context, rawURL string) (*url.URL, error) {
	return netguard.ValidateURLForSSRF(ctx, rawURL)
}

func SafeDialContext(base *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return netguard.SafeDialContext(base)
}

func ConfigureTransportProxy(tr *http.Transport, rawProxy string) error {
	return netguard.ConfigureTransportProxy(tr, rawProxy)
}

func NewSafeHTTPClient(timeout time.Duration, proxyURL string) (*http.Client, error) {
	return netguard.NewSafeHTTPClient(timeout, proxyURL)
}

func RedactURLForLog(rawURL string) string {
	return netguard.RedactURLForLog(rawURL)
}
