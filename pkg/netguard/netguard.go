package netguard

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/net/proxy"
)

var alwaysBlockedCIDRs []*net.IPNet

func init() {
	for _, raw := range []string{
		"0.0.0.0/8",
		"169.254.0.0/16",
		"240.0.0.0/4",
		"fe80::/10",
		"64:ff9b::/96",
		"64:ff9b:1::/48",
		"2002::/16",
		"2001::/32",
	} {
		if _, n, err := net.ParseCIDR(raw); err == nil && n != nil {
			alwaysBlockedCIDRs = append(alwaysBlockedCIDRs, n)
		}
	}
}

// AllowPrivateURLs 返回是否显式允许访问私网/回环地址（如本地开发、Docker 内网远程插件或局域网 SMTP）。
// 云厂商元数据地址、NAT64/6to4/Teredo 过渡段、链路本地与保留段在任何模式下均无条件拒绝。
func AllowPrivateURLs() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CHAT2API_ALLOW_PRIVATE_URLS"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func isAlwaysBlockedHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	return h == "metadata.google.internal" ||
		h == "metadata.goog" ||
		strings.HasSuffix(h, ".metadata.google.internal")
}

func isLoopbackHostName(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	return h == "localhost" || strings.HasSuffix(h, ".localhost")
}

// IsAlwaysBlockedIP 判断任何模式下都严禁连接的元数据/链路本地/未指定/多播/过渡段 IP。
func IsAlwaysBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	for _, n := range alwaysBlockedCIDRs {
		if n.Contains(ip) {
			return true
		}
	}
	if !ip.IsGlobalUnicast() && !ip.IsLoopback() && !ip.IsPrivate() {
		return true
	}
	return false
}

// IsBlockedIP 判断目标 IP 是否违反 SSRF 策略。
func IsBlockedIP(ip net.IP, allowPrivate bool) bool {
	if IsAlwaysBlockedIP(ip) {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if allowPrivate {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() {
		return true
	}
	// CGNAT 100.64.0.0/10
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
		return true
	}
	return false
}

// ValidateOutboundHost 校验目标主机名与所有解析出的 IP，返回首个已通过校验的 IP 字符串。
func ValidateOutboundHost(ctx context.Context, host string) (string, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return "", fmt.Errorf("target host is empty and blocked by SSRF policy")
	}
	if isAlwaysBlockedHost(host) {
		return "", fmt.Errorf("target host %q is blocked by SSRF policy", host)
	}
	allowPrivate := AllowPrivateURLs()
	if !allowPrivate && isLoopbackHostName(host) {
		return "", fmt.Errorf("target host %q is blocked by SSRF policy", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if IsBlockedIP(ip, allowPrivate) {
			return "", fmt.Errorf("target IP %s is blocked by SSRF policy", ip.String())
		}
		return ip.String(), nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return "", fmt.Errorf("resolve host %q failed: %w", host, err)
	}
	if len(addrs) == 0 {
		return "", fmt.Errorf("host %q resolved to no addresses", host)
	}
	for _, a := range addrs {
		if IsBlockedIP(a.IP, allowPrivate) {
			return "", fmt.Errorf("target host %q resolved to %s which is blocked by SSRF policy", host, a.IP.String())
		}
	}
	return addrs[0].IP.String(), nil
}

// ValidateProxyEndpointHost 校验显式配置的代理服务器地址：允许本机/容器内网代理守护进程（如 127.0.0.1:7890 / 172.17.0.1:7890），
// 但无条件阻断云元数据、链路本地、未指定及 NAT64/6to4/Teredo 过渡地址。
func ValidateProxyEndpointHost(ctx context.Context, host string) (string, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return "", fmt.Errorf("proxy host is empty")
	}
	if isAlwaysBlockedHost(host) {
		return "", fmt.Errorf("proxy host %q is blocked by SSRF policy", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if IsAlwaysBlockedIP(ip) {
			return "", fmt.Errorf("proxy IP %s is blocked by SSRF policy", ip.String())
		}
		return ip.String(), nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return "", fmt.Errorf("resolve proxy host %q failed: %w", host, err)
	}
	if len(addrs) == 0 {
		return "", fmt.Errorf("proxy host %q resolved to no addresses", host)
	}
	for _, a := range addrs {
		if IsAlwaysBlockedIP(a.IP) {
			return "", fmt.Errorf("proxy host %q resolved to %s which is blocked by SSRF policy", host, a.IP.String())
		}
	}
	return addrs[0].IP.String(), nil
}

// ValidateProxyURL 校验代理 URL 协议、主机与非元数据 IP。
func ValidateProxyURL(ctx context.Context, rawProxy string) (*url.URL, error) {
	rawProxy = strings.TrimSpace(rawProxy)
	if rawProxy == "" {
		return nil, nil
	}
	pu, err := url.Parse(rawProxy)
	if err != nil || pu.Host == "" || pu.Hostname() == "" {
		return nil, fmt.Errorf("invalid proxy URL")
	}
	switch strings.ToLower(pu.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q", pu.Scheme)
	}
	if _, err := ValidateProxyEndpointHost(ctx, pu.Hostname()); err != nil {
		return nil, err
	}
	return pu, nil
}

// ValidateURLForSSRF 校验 URL scheme 与目标主机/IP，防止 SSRF 与重定向绕过。
func ValidateURLForSSRF(ctx context.Context, rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, fmt.Errorf("valid http/https URL is required")
	}
	if _, err := ValidateOutboundHost(ctx, u.Hostname()); err != nil {
		return nil, err
	}
	return u, nil
}

// SafeDialContext 包装 net.Dialer，解析并校验全部目标 IP 后直接拨号已校验 IP（防止 DNS Rebinding）。
func SafeDialContext(base *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if base == nil {
		base = &net.Dialer{Timeout: 10 * time.Second}
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("invalid target address %q: %w", addr, err)
		}
		verifiedIP, err := ValidateOutboundHost(ctx, host)
		if err != nil {
			return nil, err
		}
		return base.DialContext(ctx, network, net.JoinHostPort(verifiedIP, port))
	}
}

type proxyEndpointDialer struct {
	base *net.Dialer
}

func (p *proxyEndpointDialer) Dial(network, addr string) (net.Conn, error) {
	return p.DialContext(context.Background(), network, addr)
}

func (p *proxyEndpointDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("invalid proxy address %q: %w", addr, err)
	}
	verifiedIP, err := ValidateProxyEndpointHost(ctx, host)
	if err != nil {
		return nil, err
	}
	return p.base.DialContext(ctx, network, net.JoinHostPort(verifiedIP, port))
}

type safeRoundTripper struct {
	base http.RoundTripper
}

func WrapRoundTripper(base http.RoundTripper) http.RoundTripper {
	return &safeRoundTripper{base: base}
}

func (s *safeRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return nil, fmt.Errorf("invalid outbound request")
	}
	if _, err := ValidateURLForSSRF(req.Context(), req.URL.String()); err != nil {
		return nil, err
	}
	return s.base.RoundTrip(req)
}

// SafeCheckRedirect 逐跳校验重定向目标，最多允许 5 次跳转。
func SafeCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return fmt.Errorf("stopped after 5 redirects")
	}
	if _, err := ValidateURLForSSRF(req.Context(), req.URL.String()); err != nil {
		return fmt.Errorf("redirect target %w", err)
	}
	return nil
}

// ConfigureTransportProxy 将 HTTP/HTTPS/SOCKS5 代理配置应用到 http.Transport（配置错误时 Fail-Closed）。
func ConfigureTransportProxy(tr *http.Transport, rawProxy string) error {
	rawProxy = strings.TrimSpace(rawProxy)
	if rawProxy == "" {
		return nil
	}
	pu, err := ValidateProxyURL(context.Background(), rawProxy)
	if err != nil {
		return err
	}
	baseDialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	pDialer := &proxyEndpointDialer{base: baseDialer}

	switch strings.ToLower(pu.Scheme) {
	case "http", "https":
		tr.Proxy = http.ProxyURL(pu)
		// HTTP 代理模式下 Transport.DialContext 连接的是已配置的代理端点，目标 URL 由 safeRoundTripper + SafeCheckRedirect 严格校验
		tr.DialContext = pDialer.DialContext
		return nil
	case "socks5", "socks5h":
		d, err := proxy.FromURL(pu, pDialer)
		if err != nil {
			return fmt.Errorf("invalid socks5 proxy: %w", err)
		}
		tr.Proxy = nil
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, _, serr := net.SplitHostPort(addr)
			if serr != nil {
				return nil, fmt.Errorf("invalid target address %q: %w", addr, serr)
			}
			if _, verr := ValidateOutboundHost(ctx, host); verr != nil {
				return nil, verr
			}
			if cd, ok := d.(proxy.ContextDialer); ok {
				return cd.DialContext(ctx, network, addr)
			}
			return d.Dial(network, addr)
		}
		return nil
	default:
		return fmt.Errorf("unsupported proxy scheme %q", pu.Scheme)
	}
}

// NewSafeHTTPClient 创建带 SSRF 校验（直连 + 代理前目标校验 + 重定向逐跳校验）的安全 HTTP 客户端。
func NewSafeHTTPClient(timeout time.Duration, proxyURL string) (*http.Client, error) {
	baseDialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           SafeDialContext(baseDialer),
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
	}
	if strings.TrimSpace(proxyURL) != "" {
		if err := ConfigureTransportProxy(tr, proxyURL); err != nil {
			return nil, err
		}
	}
	return &http.Client{
		Timeout:       timeout,
		Transport:     WrapRoundTripper(tr),
		CheckRedirect: SafeCheckRedirect,
	}, nil
}

// RedactURLForLog 去除 URL 中的凭证（userinfo）、查询串与片段，避免将签名/Token 写入审计日志。
func RedactURLForLog(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "<invalid-url>"
	}
	hasQuery := u.RawQuery != ""
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	out := u.String()
	if hasQuery {
		out += "?<redacted>"
	}
	return out
}
