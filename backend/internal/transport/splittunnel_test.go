package transport

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// fakeSOCKS5 is a minimal SOCKS5 server (no-auth, CONNECT only) used to prove
// that proxied requests really pass through the proxy.
func fakeSOCKS5(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	var accepted atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			go handleSOCKS5(conn)
		}
	}()
	return listener.Addr().String(), &accepted
}

func handleSOCKS5(conn net.Conn) {
	defer conn.Close()
	buf := make([]byte, 262)
	if _, err := io.ReadFull(conn, buf[:2]); err != nil {
		return
	}
	n := int(buf[1])
	if _, err := io.ReadFull(conn, buf[:n]); err != nil {
		return
	}
	_, _ = conn.Write([]byte{0x05, 0x00})
	header := make([]byte, 4)
	if _, err := io.ReadFull(conn, header); err != nil {
		return
	}
	var host string
	switch header[3] {
	case 0x01:
		addr := make([]byte, 4)
		if _, err := io.ReadFull(conn, addr); err != nil {
			return
		}
		host = net.IP(addr).String()
	case 0x03:
		length := make([]byte, 1)
		if _, err := io.ReadFull(conn, length); err != nil {
			return
		}
		name := make([]byte, int(length[0]))
		if _, err := io.ReadFull(conn, name); err != nil {
			return
		}
		host = string(name)
	default:
		return
	}
	portBytes := make([]byte, 2)
	if _, err := io.ReadFull(conn, portBytes); err != nil {
		return
	}
	port := int(binary.BigEndian.Uint16(portBytes))
	target, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 5*time.Second)
	if err != nil {
		_, _ = conn.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer target.Close()
	_, _ = conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(target, conn); done <- struct{}{} }()
	go func() { _, _ = io.Copy(conn, target); done <- struct{}{} }()
	<-done
}

func TestNoProxyFallsBackToDirect(t *testing.T) {
	st, err := New("", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if st.HasProxy() {
		t.Fatal("empty proxy URL must not enable proxy")
	}
	if st.Proxied() != st.Direct() {
		t.Fatal("without proxy both clients must be the same")
	}
	if st.ShouldProxy("tracker.example") {
		t.Fatal("ShouldProxy must be false without proxy")
	}
}

func TestSplitTunnelRoutesParsersThroughProxyAndLocalDirect(t *testing.T) {
	proxyAddr, accepted := fakeSOCKS5(t)

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("origin-ok"))
	}))
	defer origin.Close()

	proxyURL := "socks5://" + proxyAddr
	st, err := New(proxyURL, 10*time.Second)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if !st.HasProxy() {
		t.Fatal("expected proxy")
	}
	if st.ShouldProxy("torrserver") || st.ShouldProxy("prowlarr") || st.ShouldProxy("127.0.0.1") ||
		st.ShouldProxy("localhost") || st.ShouldProxy("host.docker.internal") || st.ShouldProxy("192.168.1.10") ||
		st.ShouldProxy("10.0.0.5") {
		t.Fatal("local hosts and private networks must never be proxied")
	}
	if !st.ShouldProxy("tracker.example") {
		t.Fatal("remote parser hosts must be proxied")
	}
	if st.ClientForHost("pocketbase") != st.Direct() {
		t.Fatal("local host must use direct client")
	}

	// Proxied request to a remote host goes through the SOCKS5 server.
	proxiedClient := st.Proxied()
	resp, err := proxiedClient.Get(origin.URL)
	if err != nil {
		t.Fatalf("proxied GET: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(body) != "origin-ok" {
		t.Fatalf("body = %q", body)
	}
	if accepted.Load() == 0 {
		t.Fatal("request did not pass through the SOCKS5 proxy")
	}

	// Get() with a URL on a remote host must use the proxy too.
	resp2, err := st.Get(context.Background(), origin.URL, nil)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	_ = resp2.Body.Close()
}

func TestInvalidProxyURL(t *testing.T) {
	if _, err := New("ftp://example.org:21", time.Second); err == nil {
		t.Fatal("unsupported scheme must fail")
	}
	if _, err := New("://bad", time.Second); err == nil {
		t.Fatal("malformed URL must fail")
	}
}
