package transport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// defaultDoHEndpoints are IP-literal DNS-over-HTTPS JSON endpoints. Using IP
// literals keeps DNS resolution independent from the system resolver, which
// may be poisoned or filtered by the ISP (for example api.themoviedb.org is
// frequently mapped to 127.0.0.1 on Russian networks).
var defaultDoHEndpoints = []string{
	"https://1.1.1.1/dns-query",
	"https://8.8.8.8/resolve",
}

type dohCacheEntry struct {
	ips     []netip.Addr
	expires time.Time
}

type dohResponse struct {
	Status int             `json:"Status"`
	Answer []dohAnswerItem `json:"Answer"`
}

type dohAnswerItem struct {
	Name string `json:"name"`
	Type int    `json:"type"`
	TTL  int    `json:"ttl"`
	Data string `json:"data"`
}

// dohResolver resolves public hostnames through DNS-over-HTTPS JSON APIs and
// caches the IPv4 answers for the returned TTL.
type dohResolver struct {
	endpoints []string
	client    *http.Client
	now       func() time.Time
	group     singleflight.Group

	mu    sync.Mutex
	cache map[string]dohCacheEntry
}

func newDoHResolver(endpoints []string, client *http.Client) *dohResolver {
	if len(endpoints) == 0 {
		endpoints = defaultDoHEndpoints
	}
	if client == nil {
		transport := &http.Transport{
			Proxy:                 nil,
			DialContext:           (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			ForceAttemptHTTP2:     true,
			TLSHandshakeTimeout:   2 * time.Second,
			ResponseHeaderTimeout: 2 * time.Second,
			MaxIdleConns:          4,
			IdleConnTimeout:       60 * time.Second,
		}
		client = &http.Client{Transport: transport, Timeout: 3 * time.Second}
	}
	return &dohResolver{
		endpoints: append([]string(nil), endpoints...),
		client:    client,
		now:       time.Now,
		cache:     make(map[string]dohCacheEntry),
	}
}

var (
	sharedDoHOnce     sync.Once
	sharedDoHResolver *dohResolver
)

func defaultDoHResolver() *dohResolver {
	sharedDoHOnce.Do(func() {
		sharedDoHResolver = newDoHResolver(nil, nil)
	})
	return sharedDoHResolver
}

// LookupIP resolves host via DoH. Non-public answers (loopback, private,
// link-local, multicast) are rejected so poisoned DNS data can never be
// returned as a valid upstream address.
func (r *dohResolver) LookupIP(ctx context.Context, host string) ([]netip.Addr, error) {
	host = normalizeLookupHost(host)
	if host == "" {
		return nil, errors.New("doh: пустой хост")
	}
	now := r.now()
	r.mu.Lock()
	if entry, ok := r.cache[host]; ok && now.Before(entry.expires) {
		ips := append([]netip.Addr(nil), entry.ips...)
		r.mu.Unlock()
		return ips, nil
	}
	r.mu.Unlock()

	// Detach the shared lookup from the first caller's context so its
	// cancellation/timeout cannot fail the lookup for other waiters.
	ch := r.group.DoChan(host, func() (any, error) {
		now := r.now()
		r.mu.Lock()
		if entry, ok := r.cache[host]; ok && now.Before(entry.expires) {
			ips := append([]netip.Addr(nil), entry.ips...)
			r.mu.Unlock()
			return ips, nil
		}
		r.mu.Unlock()

		queryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		ips, ttl, err := r.queryEndpoints(queryCtx, host)
		if err != nil {
			return nil, err
		}
		r.mu.Lock()
		r.storeCacheLocked(host, ips, ttl)
		r.mu.Unlock()
		return ips, nil
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		ips := res.Val.([]netip.Addr)
		return append([]netip.Addr(nil), ips...), nil
	}
}

const maxDoHCacheEntries = 128

func (r *dohResolver) storeCacheLocked(host string, ips []netip.Addr, ttl time.Duration) {
	if r.cache == nil {
		r.cache = make(map[string]dohCacheEntry)
	}
	now := r.now()
	if len(r.cache) >= maxDoHCacheEntries {
		for key, entry := range r.cache {
			if !now.Before(entry.expires) {
				delete(r.cache, key)
			}
		}
		for len(r.cache) >= maxDoHCacheEntries {
			for key := range r.cache {
				delete(r.cache, key)
				break
			}
		}
	}
	r.cache[host] = dohCacheEntry{ips: append([]netip.Addr(nil), ips...), expires: now.Add(ttl)}
}

func (r *dohResolver) queryEndpoints(ctx context.Context, host string) ([]netip.Addr, time.Duration, error) {
	type result struct {
		ips []netip.Addr
		ttl time.Duration
		err error
	}
	queryCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan result, len(r.endpoints))
	for _, endpoint := range r.endpoints {
		endpoint := endpoint
		go func() {
			ips, ttl, err := r.queryEndpoint(queryCtx, endpoint, host)
			results <- result{ips: ips, ttl: ttl, err: err}
		}()
	}
	var firstErr error
	for i := 0; i < len(r.endpoints); i++ {
		select {
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		case res := <-results:
			if res.err == nil && len(res.ips) > 0 {
				cancel()
				return res.ips, res.ttl, nil
			}
			if firstErr == nil {
				if res.err != nil {
					firstErr = res.err
				} else {
					firstErr = errors.New("doh: нет публичных A-записей")
				}
			}
			if i == len(r.endpoints)-1 && firstErr == nil {
				firstErr = errors.New("doh: пустой ответ")
			}
		}
	}
	if firstErr == nil {
		firstErr = errors.New("doh: нет доступных резолверов")
	}
	return nil, 0, firstErr
}

func (r *dohResolver) queryEndpoint(ctx context.Context, endpoint, host string) ([]netip.Addr, time.Duration, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, 0, fmt.Errorf("doh endpoint: %w", err)
	}
	query := parsed.Query()
	query.Set("name", host)
	query.Set("type", "A")
	parsed.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/dns-json")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("doh %s: HTTP %d", endpoint, resp.StatusCode)
	}
	ips, ttl, err := parseDoHJSON(body)
	if err != nil {
		return nil, 0, fmt.Errorf("doh %s: %w", endpoint, err)
	}
	return ips, ttl, nil
}

func parseDoHJSON(body []byte) ([]netip.Addr, time.Duration, error) {
	var payload dohResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, 0, err
	}
	if payload.Status != 0 {
		return nil, 0, fmt.Errorf("DNS Status=%d", payload.Status)
	}
	seen := make(map[netip.Addr]bool)
	var ips []netip.Addr
	minTTL := 0
	for _, answer := range payload.Answer {
		if answer.Type != 1 {
			continue
		}
		addr, err := netip.ParseAddr(strings.TrimSpace(answer.Data))
		if err != nil {
			continue
		}
		addr = addr.Unmap()
		if !addr.Is4() || !isPublicAddr(addr) || seen[addr] {
			continue
		}
		seen[addr] = true
		ips = append(ips, addr)
		if answer.TTL > 0 && (minTTL == 0 || answer.TTL < minTTL) {
			minTTL = answer.TTL
		}
	}
	if len(ips) == 0 {
		return nil, 0, errors.New("нет публичных A-записей")
	}
	if minTTL <= 0 {
		minTTL = 60
	}
	if minTTL < 30 {
		minTTL = 30
	}
	if minTTL > 600 {
		minTTL = 600
	}
	return ips, time.Duration(minTTL) * time.Second, nil
}

func normalizeLookupHost(host string) string {
	host = strings.TrimSpace(strings.ToLower(host))
	host = strings.Trim(host, "[]")
	host = strings.TrimSuffix(host, ".")
	return host
}

func isPublicAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsUnspecified() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() {
		return false
	}
	if addr.Is4() {
		octets := addr.As4()
		a, b := octets[0], octets[1]
		switch {
		case a == 0, a == 127, a >= 224:
			return false
		case a == 100 && b >= 64 && b <= 127: // CGNAT 100.64.0.0/10
			return false
		case a == 169 && b == 254:
			return false
		case a == 172 && b >= 16 && b <= 31:
			return false
		case a == 192 && b == 0: // 192.0.0.0/24, 192.0.2.0/24
			return false
		case a == 192 && b == 168:
			return false
		case a == 198 && (b == 18 || b == 19): // benchmarking 198.18.0.0/15
			return false
		case a == 198 && b == 51: // TEST-NET-2
			return false
		case a == 203 && b == 0: // TEST-NET-3
			return false
		}
		return true
	}
	if addr.Is6() {
		b := addr.As16()
		// Documentation prefix 2001:db8::/32.
		if b[0] == 0x20 && b[1] == 0x01 && b[2] == 0x0d && b[3] == 0xb8 {
			return false
		}
		// Discard-only prefix 100::/64.
		if b[0] == 0x01 && b[1] == 0x00 && b[2] == 0 && b[3] == 0 &&
			b[4] == 0 && b[5] == 0 && b[6] == 0 && b[7] == 0 {
			return false
		}
	}
	return true
}

// ipResolver is the minimal resolver contract of the DoH dialer (injectable in tests).
type ipResolver interface {
	LookupIP(ctx context.Context, host string) ([]netip.Addr, error)
}

// DoHDialer dials public hostnames through DNS-over-HTTPS, falling back to
// explicitly public addresses from the system resolver when DoH is
// unavailable. It never dials the raw hostname through the system resolver
// for public names: a poisoned/rebinding answer must not open a connection to
// loopback/private addresses. Local service names and IP literals always
// bypass DoH.
type DoHDialer struct {
	resolver     ipResolver
	dialer       *net.Dialer
	lookup       time.Duration
	systemLookup func(ctx context.Context, host string) []netip.Addr
}

// NewDoHDialer builds a dialer with the shared DoH resolver cache.
func NewDoHDialer(timeout time.Duration) *DoHDialer {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &DoHDialer{
		resolver: defaultDoHResolver(),
		dialer:   &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second},
		lookup:   3 * time.Second,
	}
}

// DialContext implements the net.Dialer signature for http.Transport.
func (d *DoHDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return d.dialer.DialContext(ctx, network, addr)
	}
	if d.resolver == nil || isLocalHost(host) {
		return d.dialer.DialContext(ctx, network, addr)
	}
	// Fast path: healthy system DNS gives a public address for most sources
	// (Alloha, Kodik, ...), so do not pay a DoH round-trip for every host.
	// Poisoned answers (loopback/private for public names) are ignored here
	// and resolved through DoH below.
	if systemIPs := d.systemPublicIPs(ctx, host); len(systemIPs) > 0 {
		if conn, dialErr := d.dialIPs(ctx, network, port, systemIPs); dialErr == nil {
			return conn, nil
		}
	}
	lookupCtx, cancel := context.WithTimeout(ctx, d.lookup)
	addrs, lookupErr := d.resolver.LookupIP(lookupCtx, host)
	cancel()
	if lookupErr != nil || len(addrs) == 0 {
		// DoH unavailable: only fall back to explicitly public addresses from
		// the system resolver. Never hand the raw hostname back to dialer: a
		// DNS-rebinding/poisoned answer could point at loopback or a private
		// network (SSRF).
		fallback := d.systemPublicIPs(ctx, host)
		if len(fallback) == 0 {
			return nil, fmt.Errorf("doh: не удалось получить публичный адрес %s", host)
		}
		if conn, dialErr := d.dialIPs(ctx, network, port, fallback); dialErr == nil {
			return conn, nil
		} else if ctx.Err() != nil {
			return nil, ctx.Err()
		} else {
			return nil, dialErr
		}
	}
	if conn, dialErr := d.dialIPs(ctx, network, port, addrs); dialErr == nil {
		return conn, nil
	} else if ctx.Err() != nil {
		return nil, ctx.Err()
	} else {
		return nil, dialErr
	}
}

func (d *DoHDialer) systemPublicIPs(ctx context.Context, host string) []netip.Addr {
	lookup := d.systemLookup
	if lookup == nil {
		lookup = lookupSystemPublicIPs
	}
	return filterPublicAddrs(lookup(ctx, host))
}

func filterPublicAddrs(ips []netip.Addr) []netip.Addr {
	out := make([]netip.Addr, 0, len(ips))
	seen := make(map[netip.Addr]bool, len(ips))
	for _, ip := range ips {
		ip = ip.Unmap()
		if !isPublicAddr(ip) || seen[ip] {
			continue
		}
		seen[ip] = true
		out = append(out, ip)
	}
	return out
}

func (d *DoHDialer) dialIPs(ctx context.Context, network, port string, addrs []netip.Addr) (net.Conn, error) {
	var lastErr error
	for _, ip := range addrs {
		attemptCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		conn, err := d.dialer.DialContext(attemptCtx, network, net.JoinHostPort(ip.String(), port))
		cancel()
		if err == nil {
			return conn, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if lastErr == nil {
		lastErr = errors.New("doh: нет адресов для подключения")
	}
	return nil, lastErr
}

func lookupSystemPublicIPs(ctx context.Context, host string) []netip.Addr {
	lookupCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(lookupCtx, "ip", host)
	if err != nil {
		return nil
	}
	return filterPublicAddrs(ips)
}

func isLocalHost(host string) bool {
	host = normalizeLookupHost(host)
	if host == "" {
		return true
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	if LocalHosts[host] {
		return true
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".lan") ||
		strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".home.arpa") {
		return true
	}
	// Docker/Kubernetes service names without a dot are local by convention.
	return !strings.Contains(host, ".")
}
