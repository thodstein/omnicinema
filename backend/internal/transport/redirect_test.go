package transport

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestRedirectGuardedClientBlocksInternalRedirects(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("internal-secret"))
	}))
	defer target.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/secret", http.StatusFound)
	}))
	defer origin.Close()

	client := NewRedirectGuardedClient(&http.Client{})
	req, err := http.NewRequest(http.MethodGet, origin.URL+"/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("redirect to loopback test server must be blocked")
	}
	if !strings.Contains(err.Error(), "редирект на локальный или приватный адрес") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateRedirectURL(t *testing.T) {
	allowed := []string{
		"https://www.omdbapi.com/?i=tt0133093",
		"https://api.themoviedb.org/3/movie/1",
		"http://api.example.com/path?q=1",
	}
	for _, raw := range allowed {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("parse %s: %v", raw, err)
		}
		if err := ValidateRedirectURL(u); err != nil {
			t.Errorf("%s must be allowed, got %v", raw, err)
		}
	}
	blocked := []string{
		"ftp://example.com/file",
		"file:///etc/passwd",
		"https://user:pass@example.com/",
		"http://localhost/x",
		"http://localhost./x",
		"http://127.0.0.1/x",
		"http://10.0.0.1/x",
		"http://172.16.0.1/x",
		"http://192.168.1.1/x",
		"http://169.254.169.254/latest/meta-data",
		"http://100.64.0.1/x",
		"http://198.51.100.1/x",
		"http://[::1]/x",
		"http://[fc00::1]/x",
		"http://[fe80::1]/x",
		"http://[::ffff:127.0.0.1]/x",
		"http://93.184.216.34/literal",
		"http://printer/x",
		"http://service.local/x",
		"http://box.lan/x",
		"http://host.internal/x",
		"http://thing.home.arpa/x",
		"http://host.docker.internal/x",
	}
	for _, raw := range blocked {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("parse %s: %v", raw, err)
		}
		if err := ValidateRedirectURL(u); err == nil {
			t.Errorf("%s must be blocked", raw)
		}
	}
}

func TestRedirectGuardedClientHopLimitAndPreviousPolicy(t *testing.T) {
	base := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return errors.New("previous-policy")
	}}
	client := NewRedirectGuardedClient(base)
	if client == base {
		t.Fatal("client must be a copy")
	}
	req, _ := http.NewRequest(http.MethodGet, "https://api.example.com/next", nil)

	// 10 hops must fail with the hop limit before the previous policy runs.
	if err := client.CheckRedirect(req, make([]*http.Request, maxGuardedRedirects)); err == nil || !strings.Contains(err.Error(), "слишком много редиректов") {
		t.Fatalf("hop limit error = %v", err)
	}
	// A safe redirect reaches the base client's previous policy.
	if err := client.CheckRedirect(req, make([]*http.Request, 1)); err == nil || !strings.Contains(err.Error(), "previous-policy") {
		t.Fatalf("previous policy must be preserved, got %v", err)
	}
	// An unsafe redirect is blocked before the previous policy runs.
	bad, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/internal", nil)
	if err := client.CheckRedirect(bad, make([]*http.Request, 1)); err == nil || !strings.Contains(err.Error(), "редирект на локальный или приватный адрес") {
		t.Fatalf("unsafe redirect error = %v", err)
	}
	if NewRedirectGuardedClient(nil) == nil {
		t.Fatal("nil base must return a usable client")
	}
}
