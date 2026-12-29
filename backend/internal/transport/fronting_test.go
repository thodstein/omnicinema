package transport

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func testTLSCertificate(t *testing.T, dnsName string) (tls.Certificate, *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: dnsName},
		DNSNames:              []string{dnsName},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	tlsCert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	return tlsCert, cert
}

func TestNewSNIFrontedClientValidatesInput(t *testing.T) {
	for _, sni := range []string{"", "  ", "bad sni", "host:443", "https://example.com", "bad\nsni", ".example.com", "example.com."} {
		if _, err := NewSNIFrontedClient(sni, time.Second); err == nil {
			t.Fatalf("NewSNIFrontedClient(%q) must fail", sni)
		}
	}
}

func TestSNIFrontedClientSendsDecoySNIAndVerifiesRealHost(t *testing.T) {
	tlsCert, cert := testTLSCertificate(t, "fronted.test")
	sniCh := make(chan string, 4)
	cfg := &tls.Config{
		Certificates: []tls.Certificate{tlsCert},
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			sniCh <- hello.ServerName
			return nil, nil
		},
	}
	listener, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "fronted.test" {
			http.Error(w, "unexpected host "+r.Host, http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, "fronted-ok")
	})}
	go func() { _ = server.Serve(listener) }()
	defer func() {
		_ = server.Close()
		_ = listener.Close()
	}()

	roots := x509.NewCertPool()
	roots.AddCert(cert)
	dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, listener.Addr().String())
	}
	client, err := newSNIFrontedClient("decoy.example", 5*time.Second, roots, dial)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Get("https://fronted.test/hello")
	if err != nil {
		t.Fatalf("fronted GET: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "fronted-ok" {
		t.Fatalf("unexpected response %d %q", resp.StatusCode, body)
	}
	select {
	case got := <-sniCh:
		if got != "decoy.example" {
			t.Fatalf("TLS SNI = %q, want decoy.example", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no TLS ClientHello captured")
	}

	// The same certificate must fail for a different real hostname.
	bad, err := newSNIFrontedClient("decoy.example", 5*time.Second, roots, dial)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bad.Get("https://wrong.test/"); err == nil || !strings.Contains(err.Error(), "проверка сертификата") {
		t.Fatalf("wrong host must fail verification, got %v", err)
	}
}
