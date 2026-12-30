// Package transport implements the split-tunnel HTTP transport: parser and
// metadata requests go through PARSER_PROXY_URL (SOCKS5 or HTTP proxy), while
// local services (TorrServer, Prowlarr, JacRed, PocketBase) and direct streams
// always bypass the proxy.
package transport

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/proxy"
)

// LocalHosts are service names and loopback addresses that must never be sent
// through the parser proxy.
var LocalHosts = map[string]bool{
	"localhost":            true,
	"127.0.0.1":            true,
	"::1":                  true,
	"torrserver":           true,
	"prowlarr":             true,
	"jacred":               true,
	"pocketbase":           true,
	"flaresolverr":         true,
	"omnicinema-hub":       true,
	"host.docker.internal": true,
}

// SplitTunnel owns two HTTP clients: direct and proxied.
type SplitTunnel struct {
	direct   *http.Client
	proxied  *http.Client
	hasProxy bool
}

// New builds a split-tunnel transport. proxyURL may be empty (no proxy),
// socks5://[user:pass@]host:port, socks5h://..., or http(s)://....
func New(proxyURL string, timeout time.Duration) (*SplitTunnel, error) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	directTransport := http.DefaultTransport.(*http.Transport).Clone()
	directTransport.Proxy = nil
	// Direct metadata requests resolve public hostnames through DoH so
	// poisoned/blocked system DNS (e.g. api.themoviedb.org -> 127.0.0.1)
	// cannot empty the catalog. Local services still use the system resolver.
	directTransport.DialContext = NewDoHDialer(15 * time.Second).DialContext
	direct := &http.Client{Transport: directTransport, Timeout: timeout}

	proxyURL = strings.TrimSpace(proxyURL)
	if proxyURL == "" {
		return &SplitTunnel{direct: direct, proxied: direct, hasProxy: false}, nil
	}
	parsed, err := url.Parse(proxyURL)
	if err != nil {
		return nil, fmt.Errorf("PARSER_PROXY_URL: %w", err)
	}
	proxiedTransport := http.DefaultTransport.(*http.Transport).Clone()
	proxiedTransport.Proxy = nil

	switch strings.ToLower(parsed.Scheme) {
	case "socks5", "socks5h":
		var auth *proxy.Auth
		if parsed.User != nil {
			password, _ := parsed.User.Password()
			auth = &proxy.Auth{User: parsed.User.Username(), Password: password}
		}
		dialer, err := proxy.SOCKS5("tcp", parsed.Host, auth, &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second})
		if err != nil {
			return nil, fmt.Errorf("PARSER_PROXY_URL (socks5): %w", err)
		}
		contextDialer, ok := dialer.(proxy.ContextDialer)
		if !ok {
			return nil, fmt.Errorf("PARSER_PROXY_URL (socks5): dialer не поддерживает контекст")
		}
		proxiedTransport.DialContext = contextDialer.DialContext
	case "http", "https":
		proxiedTransport.Proxy = http.ProxyURL(parsed)
	default:
		return nil, fmt.Errorf("PARSER_PROXY_URL: неподдерживаемая схема %q (ожидается socks5, socks5h, http или https)", parsed.Scheme)
	}
	proxied := &http.Client{Transport: proxiedTransport, Timeout: timeout}
	return &SplitTunnel{direct: direct, proxied: proxied, hasProxy: true}, nil
}

// HasProxy reports whether a parser proxy is configured.
func (s *SplitTunnel) HasProxy() bool { return s.hasProxy }

// Direct returns the client that never uses the proxy.
func (s *SplitTunnel) Direct() *http.Client { return s.direct }

// Proxied returns the parser client. Without a configured proxy it falls back
// to the direct client.
func (s *SplitTunnel) Proxied() *http.Client { return s.proxied }

// ShouldProxy reports whether requests to host must go through the parser
// proxy. Local service names and loopback addresses are always direct.
func (s *SplitTunnel) ShouldProxy(host string) bool {
	if !s.hasProxy {
		return false
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = strings.Trim(h, "[]")
	}
	if LocalHosts[host] {
		return false
	}
	if ip := net.ParseIP(host); ip != nil &&
		(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()) {
		return false
	}
	return true
}

// ClientForHost returns the proxied client for remote hosts and the direct
// client for local services when a proxy is configured.
func (s *SplitTunnel) ClientForHost(host string) *http.Client {
	if s.ShouldProxy(host) {
		return s.proxied
	}
	return s.direct
}

// ClientForURL parses rawURL and picks the client by host.
func (s *SplitTunnel) ClientForURL(rawURL string) (*http.Client, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	return s.ClientForHost(parsed.Hostname()), nil
}

// ProxyHost returns host:port of the configured proxy or an empty string.
func (s *SplitTunnel) ProxyHost() string {
	if !s.hasProxy {
		return ""
	}
	tr, ok := s.proxied.Transport.(*http.Transport)
	if !ok {
		return ""
	}
	if tr.Proxy == nil {
		return "socks5"
	}
	return "http"
}

// CloseIdleConnections releases idle connections of both transports.
func (s *SplitTunnel) CloseIdleConnections() {
	s.direct.CloseIdleConnections()
	if s.proxied != s.direct {
		s.proxied.CloseIdleConnections()
	}
}

// Get issues a GET request with the client appropriate for the URL host.
func (s *SplitTunnel) Get(ctx context.Context, rawURL string, headers map[string]string) (*http.Response, error) {
	client, err := s.ClientForURL(rawURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	for key, value := range headers {
		if value != "" {
			req.Header.Set(key, value)
		}
	}
	return client.Do(req)
}
