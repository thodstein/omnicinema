package balancers

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func TestAllohaTokenRotationStatusesAndStickyActive(t *testing.T) {
	for _, status := range []int{
		http.StatusUnauthorized,
		http.StatusForbidden,
		http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout,
	} {
		status := status
		t.Run(http.StatusText(status), func(t *testing.T) {
			var mu sync.Mutex
			var authHeaders []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				auth := r.Header.Get("Authorization")
				mu.Lock()
				authHeaders = append(authHeaders, auth)
				mu.Unlock()
				if auth == "Bearer bad-token" {
					w.WriteHeader(status)
					return
				}
				if auth != "Bearer good-token" {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				_, _ = io.WriteString(w, `{"ok":true}`)
			}))
			defer server.Close()

			adapter := NewAllohaWithTokens(
				server.URL+"/v2", "",
				[]string{"bad-token", "good-token"},
				"", "", "alloha_adapter", server.Client(),
			)
			body, err := adapter.apiGet(context.Background(), server.URL+"/v2/movies/name/list?name=x")
			if err != nil {
				t.Fatalf("apiGet rotation failed: %v", err)
			}
			if body != `{"ok":true}` {
				t.Fatalf("body = %q", body)
			}

			mu.Lock()
			firstCall := append([]string(nil), authHeaders...)
			mu.Unlock()
			if len(firstCall) != 2 || firstCall[0] != "Bearer bad-token" || firstCall[1] != "Bearer good-token" {
				t.Fatalf("first rotation headers = %v", firstCall)
			}

			// The successful fallback becomes active: the next call must try it first.
			if _, err := adapter.apiGet(context.Background(), server.URL+"/v2/movies/name/list?name=x"); err != nil {
				t.Fatalf("second apiGet: %v", err)
			}
			mu.Lock()
			secondCall := append([]string(nil), authHeaders[len(firstCall):]...)
			mu.Unlock()
			if len(secondCall) != 1 || secondCall[0] != "Bearer good-token" {
				t.Fatalf("sticky token headers = %v", secondCall)
			}
		})
	}
}

func TestAllohaTokenRotationDoesNotRetryClientErrors(t *testing.T) {
	var mu sync.Mutex
	var authHeaders []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		authHeaders = append(authHeaders, r.Header.Get("Authorization"))
		mu.Unlock()
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()

	adapter := NewAllohaWithTokens(
		server.URL+"/v2", "",
		[]string{"first", "second"},
		"", "", "alloha_adapter", server.Client(),
	)
	if _, err := adapter.apiGet(context.Background(), server.URL+"/v2/movies/name/list?name=x"); err == nil || !strings.Contains(err.Error(), "HTTP 400") {
		t.Fatalf("HTTP 400 error = %v", err)
	}
	mu.Lock()
	headers := append([]string(nil), authHeaders...)
	mu.Unlock()
	if len(headers) != 1 || headers[0] != "Bearer first" {
		t.Fatalf("non-retryable status must not rotate tokens: %v", headers)
	}
}

func TestAllohaTokenRotationOnNetworkError(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		auth := r.Header.Get("Authorization")
		mu.Lock()
		calls = append(calls, auth)
		mu.Unlock()
		if auth == "Bearer bad" {
			return nil, errors.New("dial tcp: connection reset")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"data":[]}`)),
		}, nil
	})}

	adapter := NewAllohaWithTokens("https://apbugall.example/v2", "", []string{"bad", "good"}, "", "", "alloha_adapter", client)
	body, err := adapter.apiGet(context.Background(), "https://apbugall.example/v2/movies/name/list?name=x")
	if err != nil {
		t.Fatalf("network-error rotation failed: %v", err)
	}
	if body != `{"data":[]}` {
		t.Fatalf("body = %q", body)
	}
	mu.Lock()
	got := append([]string(nil), calls...)
	mu.Unlock()
	if len(got) != 2 || got[0] != "Bearer bad" || got[1] != "Bearer good" {
		t.Fatalf("network rotation calls = %v", got)
	}
}

func TestAllohaTokenRotationAllTokensFailAndCancellation(t *testing.T) {
	var hits int
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	adapter := NewAllohaWithTokens(server.URL+"/v2", "", []string{"a", "b"}, "", "", "alloha_adapter", server.Client())
	if _, err := adapter.apiGet(context.Background(), server.URL+"/v2/movies/name/list?name=x"); err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("all tokens failing error = %v", err)
	}
	mu.Lock()
	gotHits := hits
	mu.Unlock()
	if gotHits != 2 {
		t.Fatalf("all tokens must be tried once: hits = %d, want 2", gotHits)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := adapter.apiGet(ctx, server.URL+"/v2/movies/name/list?name=x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context error = %v, want context.Canceled", err)
	}
	mu.Lock()
	afterCancel := hits
	mu.Unlock()
	if afterCancel != gotHits {
		t.Fatalf("cancelled request must not hit upstream: hits = %d, want %d", afterCancel, gotHits)
	}
}

func TestAllohaTokenPoolNormalizationAndMissingTokens(t *testing.T) {
	adapter := NewAllohaWithTokens("https://apbugall.example/v2", "", []string{" ", " tok ", "tok", ""}, "", "", "alloha_adapter", nil)
	attempts := adapter.orderedTokens()
	if len(attempts) != 1 || attempts[0].value != "tok" || attempts[0].index != 0 {
		t.Fatalf("normalized tokens = %+v", attempts)
	}
	empty := NewAllohaWithTokens("https://apbugall.example/v2", "", nil, "", "", "alloha_adapter", nil)
	if _, err := empty.apiGet(context.Background(), "https://apbugall.example/v2/movies/name/list?name=x"); err == nil || !strings.Contains(err.Error(), "ALLOHA_TOKEN") {
		t.Fatalf("empty token pool error = %v", err)
	}
}

func TestAllohaSearchUsesFallbackTokenLivePath(t *testing.T) {
	var mu sync.Mutex
	var listAuth []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/movies/name/list" {
			http.NotFound(w, r)
			return
		}
		auth := r.Header.Get("Authorization")
		mu.Lock()
		listAuth = append(listAuth, auth)
		mu.Unlock()
		if auth == "Bearer expired" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"data":[]}`)
	}))
	defer server.Close()

	adapter := NewAllohaWithTokens(
		server.URL+"/v2", "",
		[]string{"expired", "working"},
		"", "", "alloha_adapter", server.Client(),
	)
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Нет такого фильма", Year: 2021})
	if err == nil {
		t.Fatal("empty search must fail")
	}
	mu.Lock()
	headers := append([]string(nil), listAuth...)
	mu.Unlock()
	if len(headers) != 2 || headers[0] != "Bearer expired" || headers[1] != "Bearer working" {
		t.Fatalf("search token rotation headers = %v", headers)
	}
}
