package youtube

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestYouTubeSearchErrorRedactsQuery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	baseURL := server.URL
	httpClient := server.Client()
	server.Close()

	opts := youtubeOptions(baseURL)
	opts.BaseURL = baseURL
	client := New(opts)
	client.http = httpClient
	query := "private search phrase"
	_, err := client.Search(context.Background(), query, 5)
	if err == nil {
		t.Fatal("closed Piped instance must fail")
	}
	msg := err.Error()
	for _, forbidden := range []string{query, "private+search+phrase", "private%20search", "q=", "filter=videos"} {
		if strings.Contains(msg, forbidden) {
			t.Fatalf("YouTube network error leaks query %q: %s", forbidden, msg)
		}
	}
	if !strings.Contains(msg, "youtube: Piped недоступен") {
		t.Fatalf("unexpected error context: %s", msg)
	}
}
