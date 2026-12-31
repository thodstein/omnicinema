package omdb

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOMDbTransportErrorRedactsAPIKeyAndQuery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	baseURL := server.URL
	httpClient := server.Client()
	server.Close() // closed listener -> *url.Error with the full request URL

	client := New(Options{
		ID:         "omdb",
		BaseURL:    baseURL,
		Keys:       []string{"SUPERSECRET"},
		HTTPClient: httpClient,
	})
	_, err := client.LookupByIMDBID(context.Background(), "tt0133093")
	if err == nil {
		t.Fatal("closed OMDb endpoint must fail")
	}
	msg := err.Error()
	for _, forbidden := range []string{"SUPERSECRET", "apikey=", "apikey", "plot=short", "i=tt0133093"} {
		if strings.Contains(msg, forbidden) {
			t.Fatalf("OMDb network error leaks %q: %s", forbidden, msg)
		}
	}
	if !strings.Contains(msg, "omdb: запрос не выполнен") {
		t.Fatalf("unexpected error context: %s", msg)
	}
}

func TestOMDbTransportErrorPreservesDeadline(t *testing.T) {
	client := New(Options{
		ID:      "omdb",
		BaseURL: "https://www.omdbapi.com",
		Keys:    []string{"SUPERSECRET"},
		HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return nil, context.DeadlineExceeded
		})},
	})
	_, err := client.Search(context.Background(), "Matrix", 5)
	if err == nil {
		t.Fatal("deadline must fail")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("errors.Is(err, context.DeadlineExceeded) = false: %v", err)
	}
	if strings.Contains(err.Error(), "SUPERSECRET") || strings.Contains(err.Error(), "apikey") {
		t.Fatalf("deadline error leaked key: %v", err)
	}
}
