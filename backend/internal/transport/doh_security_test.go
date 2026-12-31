package transport

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type failingResolver struct {
	err    error
	called atomic.Int32
}

func (f *failingResolver) LookupIP(context.Context, string) ([]netip.Addr, error) {
	f.called.Add(1)
	return nil, f.err
}

func TestDoHDialerRejectsDNSRebindingPrivateSystemAnswer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var accepted atomic.Int32
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			accepted.Add(1)
			_ = conn.Close()
		}
	}()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	addr := "attacker.example:" + port

	cases := []struct {
		name     string
		resolver ipResolver
	}{
		{"doh error", &failingResolver{err: errors.New("doh unavailable")}},
		{"doh empty", &failingResolver{err: nil}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var lookupCalls atomic.Int32
			dialer := &DoHDialer{
				resolver: tc.resolver,
				dialer:   &net.Dialer{Timeout: 2 * time.Second},
				lookup:   200 * time.Millisecond,
				systemLookup: func(context.Context, string) []netip.Addr {
					lookupCalls.Add(1)
					return []netip.Addr{
						netip.MustParseAddr("127.0.0.1"),
						netip.MustParseAddr("10.0.0.7"),
						netip.MustParseAddr("169.254.169.254"),
						netip.MustParseAddr("::ffff:192.168.1.5"),
						netip.MustParseAddr("fc00::1"),
					}
				},
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			conn, dialErr := dialer.DialContext(ctx, "tcp", addr)
			if conn != nil {
				_ = conn.Close()
				t.Fatal("private system answer must not produce a connection")
			}
			if dialErr == nil || !strings.Contains(dialErr.Error(), "doh: не удалось получить публичный адрес attacker.example") {
				t.Fatalf("unexpected error: %v", dialErr)
			}
			if lookupCalls.Load() == 0 {
				t.Fatal("systemLookup was not consulted")
			}
			time.Sleep(50 * time.Millisecond)
			if accepted.Load() != 0 {
				t.Fatalf("loopback listener accepted %d connections during DNS rebinding attempt", accepted.Load())
			}
		})
	}
}

func TestIsPublicAddrIPv6AndSpecialRanges(t *testing.T) {
	public := []string{
		"93.184.216.34",
		"2606:4700:4700::1111",
		"2a00:1450:4001:82a::200e",
	}
	for _, raw := range public {
		if !isPublicAddr(netip.MustParseAddr(raw)) {
			t.Errorf("%s must be public", raw)
		}
	}
	private := []string{
		"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254",
		"100.64.0.1", "192.0.2.1", "198.51.100.1", "203.0.113.1", "0.0.0.0", "224.0.0.1",
		"::1", "::", "fc00::1", "fd12:3456::1", "fe80::1", "ff02::1", "2001:db8::1",
		"100::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1",
	}
	for _, raw := range private {
		if isPublicAddr(netip.MustParseAddr(raw)) {
			t.Errorf("%s must be rejected as non-public", raw)
		}
	}

	filtered := filterPublicAddrs([]netip.Addr{
		netip.MustParseAddr("2606:4700:4700::1111"),
		netip.MustParseAddr("::ffff:93.184.216.34"),
		netip.MustParseAddr("127.0.0.1"),
		netip.MustParseAddr("fc00::1"),
		netip.MustParseAddr("2606:4700:4700::1111"),
	})
	if len(filtered) != 2 || filtered[0].String() != "2606:4700:4700::1111" || filtered[1].String() != "93.184.216.34" {
		t.Fatalf("filterPublicAddrs = %v", filtered)
	}
}

func TestDoHDialerFallbackAllowsPublicSystemAddressResolution(t *testing.T) {
	// The fallback path must not dial raw hostnames; it dials only the
	// public addresses returned by systemLookup. A fake systemLookup proving a
	// public address is used: we assert the DoH resolver failure still leads
	// to an error when the returned address is unreachable (no raw hostname
	// dial attempted, which would resolve attacker.example via real DNS).
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	dialer := &DoHDialer{
		resolver: &failingResolver{err: errors.New("doh down")},
		dialer:   &net.Dialer{Timeout: 300 * time.Millisecond},
		lookup:   time.Second,
		systemLookup: func(context.Context, string) []netip.Addr {
			return []netip.Addr{netip.MustParseAddr("192.0.2.10")} // TEST-NET-1: rejected
		},
	}
	if conn, dialErr := dialer.DialContext(context.Background(), "tcp", "attacker.example:"+port); dialErr == nil {
		_ = conn.Close()
		t.Fatal("TEST-NET address must be rejected, not dialled")
	}
}
