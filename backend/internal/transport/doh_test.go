package transport

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDoHResolverQueriesCachesAndRejectsPoisonedAnswers(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Query().Get("type") != "A" {
			t.Errorf("type = %q, want A", r.URL.Query().Get("type"))
		}
		name := r.URL.Query().Get("name")
		w.Header().Set("Content-Type", "application/dns-json")
		switch name {
		case "api.themoviedb.org":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Status": 0,
				"Answer": []map[string]any{
					{"name": "api.themoviedb.org.", "type": 5, "ttl": 60, "data": "edge.example."},
					{"name": "edge.example.", "type": 1, "ttl": 120, "data": "93.184.216.10"},
					{"name": "edge.example.", "type": 1, "ttl": 120, "data": "93.184.216.11"},
				},
			})
		case "poisoned.example":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Status": 0,
				"Answer": []map[string]any{
					{"name": "poisoned.example.", "type": 1, "ttl": 120, "data": "127.0.0.1"},
					{"name": "poisoned.example.", "type": 1, "ttl": 120, "data": "10.0.0.5"},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"Status": 3})
		}
	}))
	defer server.Close()

	resolver := newDoHResolver([]string{server.URL}, server.Client())
	ips, err := resolver.LookupIP(context.Background(), "api.themoviedb.org")
	if err != nil {
		t.Fatalf("LookupIP: %v", err)
	}
	if len(ips) != 2 || ips[0].String() != "93.184.216.10" || ips[1].String() != "93.184.216.11" {
		t.Fatalf("ips = %v", ips)
	}
	// Second lookup must be served from the cache.
	if _, err := resolver.LookupIP(context.Background(), "API.THEMOVIEDB.ORG."); err != nil {
		t.Fatalf("cached LookupIP: %v", err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("DoH requests = %d, want 1 (cached)", got)
	}

	if _, err := resolver.LookupIP(context.Background(), "poisoned.example"); err == nil {
		t.Fatal("poisoned loopback/private answer must be rejected")
	}
}

func TestDoHResolverFallsBackToSecondEndpoint(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Status":0,"Answer":[{"name":"x.example.","type":1,"ttl":300,"data":"93.184.216.20"}]}`))
	}))
	defer good.Close()

	resolver := newDoHResolver([]string{bad.URL, good.URL}, good.Client())
	ips, err := resolver.LookupIP(context.Background(), "x.example")
	if err != nil {
		t.Fatalf("LookupIP: %v", err)
	}
	if len(ips) != 1 || ips[0] != netip.MustParseAddr("93.184.216.20") {
		t.Fatalf("ips = %v", ips)
	}
}

func TestDoHResolverSharedLookupSurvivesFirstCallerCancel(t *testing.T) {
	release := make(chan struct{})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		<-release
		_, _ = w.Write([]byte(`{"Status":0,"Answer":[{"name":"shared.example.","type":1,"ttl":60,"data":"93.184.216.40"}]}`))
	}))
	defer server.Close()
	resolver := newDoHResolver([]string{server.URL}, server.Client())

	ctx, cancel := context.WithCancel(context.Background())
	firstErr := make(chan error, 1)
	go func() {
		_, err := resolver.LookupIP(ctx, "shared.example")
		firstErr <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if calls.Load() == 0 {
		t.Fatal("DoH request never reached the test server")
	}
	second := make(chan []netip.Addr, 1)
	go func() {
		ips, _ := resolver.LookupIP(context.Background(), "shared.example")
		second <- ips
	}()
	cancel()
	select {
	case err := <-firstErr:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled caller must get context.Canceled, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled caller must return promptly")
	}
	close(release)
	select {
	case ips := <-second:
		if len(ips) != 1 || ips[0] != netip.MustParseAddr("93.184.216.40") {
			t.Fatalf("second caller ips = %v", ips)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second caller did not complete")
	}
	if calls.Load() != 1 {
		t.Fatalf("singleflight must issue one upstream query, calls = %d", calls.Load())
	}
}

func TestParseDoHJSONTTLAndError(t *testing.T) {
	ips, ttl, err := parseDoHJSON([]byte(`{"Status":0,"Answer":[{"type":1,"ttl":5,"data":"93.184.216.30"}]}`))
	if err != nil || len(ips) != 1 || ttl != 30*time.Second {
		t.Fatalf("ips=%v ttl=%v err=%v, want ttl clamped to 30s", ips, ttl, err)
	}
	if _, _, err := parseDoHJSON([]byte(`{"Status":2,"Answer":[]}`)); err == nil {
		t.Fatal("NXDOMAIN must return an error")
	}
	if _, _, err := parseDoHJSON([]byte(`not-json`)); err == nil {
		t.Fatal("invalid JSON must return an error")
	}
}

type fixedResolver struct {
	ips    []netip.Addr
	called atomic.Int32
}

func (f *fixedResolver) LookupIP(ctx context.Context, host string) ([]netip.Addr, error) {
	f.called.Add(1)
	return f.ips, nil
}

func TestDoHDialerConnectsResolvedAddressAndBypassesLocal(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok:" + r.Host))
	}))
	defer origin.Close()
	originAddr := strings.TrimPrefix(origin.URL, "http://")
	_, port, err := net.SplitHostPort(originAddr)
	if err != nil {
		t.Fatalf("split origin: %v", err)
	}

	resolver := &fixedResolver{ips: []netip.Addr{netip.MustParseAddr("127.0.0.1")}}
	dialer := &DoHDialer{resolver: resolver, dialer: &net.Dialer{Timeout: 5 * time.Second}, lookup: 2 * time.Second}
	client := &http.Client{Transport: &http.Transport{Proxy: nil, DialContext: dialer.DialContext}, Timeout: 5 * time.Second}
	resp, err := client.Get("http://poisoned.example:" + port + "/hello")
	if err != nil {
		t.Fatalf("GET via DoH dialer: %v", err)
	}
	body := make([]byte, 256)
	n, _ := resp.Body.Read(body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body[:n]) != "ok:poisoned.example:"+port {
		t.Fatalf("status=%d body=%q", resp.StatusCode, body[:n])
	}
	if resolver.called.Load() == 0 {
		t.Fatal("DoH resolver was not used for public hostname")
	}

	// IP literals must bypass DoH entirely.
	localResolver := &fixedResolver{ips: []netip.Addr{netip.MustParseAddr("93.184.216.99")}}
	localDialer := &DoHDialer{resolver: localResolver, dialer: &net.Dialer{Timeout: 5 * time.Second}, lookup: 2 * time.Second}
	localClient := &http.Client{Transport: &http.Transport{Proxy: nil, DialContext: localDialer.DialContext}, Timeout: 5 * time.Second}
	resp2, err := localClient.Get(origin.URL + "/local")
	if err != nil {
		t.Fatalf("GET local: %v", err)
	}
	_ = resp2.Body.Close()
	if localResolver.called.Load() != 0 {
		t.Fatal("IP literal must not call DoH")
	}
}

func TestDoHDialerFallsBackToSystemResolver(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("fallback"))
	}))
	defer origin.Close()
	originAddr := strings.TrimPrefix(origin.URL, "http://")
	_, port, err := net.SplitHostPort(originAddr)
	if err != nil {
		t.Fatalf("split origin: %v", err)
	}
	dialer := &DoHDialer{resolver: nil, dialer: &net.Dialer{Timeout: 5 * time.Second}, lookup: time.Second}
	client := &http.Client{Transport: &http.Transport{Proxy: nil, DialContext: dialer.DialContext}, Timeout: 5 * time.Second}
	resp, err := client.Get("http://localhost:" + port + "/")
	if err != nil {
		t.Fatalf("GET localhost: %v", err)
	}
	_ = resp.Body.Close()
}
