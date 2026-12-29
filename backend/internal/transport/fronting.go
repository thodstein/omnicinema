package transport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// NewSNIFrontedClient returns an HTTP client that connects directly to the
// target host with a decoy TLS SNI while keeping the original Host header and
// verifying the server certificate against the real hostname. It is a fallback
// for ISP-level SNI blocking (for example, Rezka behind SNI filters): the
// remote server must route the request by Host header and present a
// certificate valid for the real hostname.
func NewSNIFrontedClient(decoySNI string, timeout time.Duration) (*http.Client, error) {
	return newSNIFrontedClient(decoySNI, timeout, nil, nil)
}

func newSNIFrontedClient(
	decoySNI string,
	timeout time.Duration,
	roots *x509.CertPool,
	dialAddr func(ctx context.Context, network, addr string) (net.Conn, error),
) (*http.Client, error) {
	decoySNI = strings.TrimSpace(decoySNI)
	if decoySNI == "" {
		return nil, fmt.Errorf("fronting: пустой SNI")
	}
	if !validFrontingSNI(decoySNI) {
		return nil, fmt.Errorf("fronting: некорректный SNI %q", decoySNI)
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if roots == nil {
		if system, err := x509.SystemCertPool(); err == nil && system != nil {
			roots = system
		} else {
			roots = x509.NewCertPool()
		}
	}
	if dialAddr == nil {
		dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
		dialAddr = dialer.DialContext
	}
	dialTLS := func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := dialAddr(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		host, _, splitErr := net.SplitHostPort(addr)
		if splitErr != nil {
			_ = conn.Close()
			return nil, splitErr
		}
		cfg := &tls.Config{
			ServerName:         decoySNI,
			InsecureSkipVerify: true, // replaced by VerifyConnection against the real host
			MinVersion:         tls.VersionTLS12,
			NextProtos:         []string{"http/1.1"},
			VerifyConnection: func(state tls.ConnectionState) error {
				if len(state.PeerCertificates) == 0 {
					return fmt.Errorf("fronting: сервер %s не прислал сертификат", host)
				}
				intermediates := x509.NewCertPool()
				for _, cert := range state.PeerCertificates[1:] {
					intermediates.AddCert(cert)
				}
				if _, verifyErr := state.PeerCertificates[0].Verify(x509.VerifyOptions{
					DNSName:       host,
					Roots:         roots,
					Intermediates: intermediates,
				}); verifyErr != nil {
					return fmt.Errorf("fronting: проверка сертификата %s: %w", host, verifyErr)
				}
				return nil
			},
		}
		tlsConn := tls.Client(conn, cfg)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, err
		}
		return tlsConn, nil
	}
	directDialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           directDialer.DialContext,
		DialTLSContext:        dialTLS,
		ForceAttemptHTTP2:     false,
		ResponseHeaderTimeout: 20 * time.Second,
		MaxIdleConns:          16,
		IdleConnTimeout:       60 * time.Second,
	}
	return &http.Client{Transport: transport, Timeout: timeout}, nil
}

func validFrontingSNI(value string) bool {
	if len(value) > 253 || strings.HasPrefix(value, ".") || strings.HasSuffix(value, ".") || strings.HasPrefix(value, "-") {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '-':
		default:
			return false
		}
	}
	return true
}
