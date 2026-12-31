package peertube

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPeerTubeSearchErrorRedactsQuery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	baseURL := server.URL
	httpClient := server.Client()
	server.Close()

	client := New(peerTubeTestOptionsWithClient(baseURL, httpClient))
	query := "private search phrase"
	_, err := client.Search(context.Background(), query, 5)
	if err == nil {
		t.Fatal("closed PeerTube instance must fail")
	}
	msg := err.Error()
	for _, forbidden := range []string{query, "private+search+phrase", "search=", "nsfw=false"} {
		if strings.Contains(msg, forbidden) {
			t.Fatalf("PeerTube network error leaks query %q: %s", forbidden, msg)
		}
	}
	if !strings.Contains(msg, "peertube: поиск недоступен") {
		t.Fatalf("unexpected error context: %s", msg)
	}
}

func peerTubeTestOptionsWithClient(baseURL string, httpClient *http.Client) Options {
	opts := peertubeTestOptions(baseURL)
	opts.HTTPClient = httpClient
	return opts
}
