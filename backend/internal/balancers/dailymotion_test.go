package balancers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func TestDailymotionBalancerResolvesQualities(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/player/metadata/video/x4tqxu" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if !strings.Contains(r.Header.Get("Referer"), "127.0.0.1") {
			t.Errorf("referer missing: %q", r.Header.Get("Referer"))
		}
		_, _ = io.WriteString(w, `{"title":"Live Concert","qualities":{
			"auto":[{"type":"application/x-mpegURL","url":"https://cdn.dmcdn.net/auto.m3u8"}],
			"720":[{"type":"video/mp4","url":"https://cdn.dmcdn.net/720.mp4"}],
			"480":[{"type":"video/mp4","url":"https://cdn.dmcdn.net/480.mp4"}]
		}}`)
	}))
	defer server.Close()

	balancer := NewDailymotion(server.URL, "dailymotion", server.Client())
	if balancer.ID() != "dailymotion" {
		t.Fatalf("id = %q", balancer.ID())
	}
	options, err := balancer.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Live Concert", MediaID: "dailymotion:x4tqxu", SourceURL: "https://www.dailymotion.com/video/x4tqxu",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 3 {
		t.Fatalf("options = %d: %+v", len(options), options)
	}
	first := options[0]
	if first.SourceType != "hls" || first.PlayURL != "https://cdn.dmcdn.net/auto.m3u8" || first.Title != "Live Concert" || first.ProviderName != "dailymotion" {
		t.Fatalf("unexpected HLS option: %+v", first)
	}
	if options[1].Quality != "720p" || options[1].SourceType != "mp4" {
		t.Fatalf("unexpected 720p option: %+v", options[1])
	}
	// Check applicability for Dailymotion by id/URL.
	if !balancer.AppliesTo(streams.ResolveRequest{MediaID: "dailymotion:x4tqxu"}) ||
		!balancer.AppliesTo(streams.ResolveRequest{SourceURL: "https://www.dailymotion.com/video/x4tqxu"}) {
		t.Fatal("Dailymotion must apply when id/source_url is present")
	}
	if balancer.AppliesTo(streams.ResolveRequest{Title: "x"}) || balancer.AppliesTo(streams.ResolveRequest{MediaID: "anilibria:3401"}) {
		t.Fatal("Dailymotion must not apply without its id")
	}
	// Missing id -> no results, no error (request is not applicable).
	if opts, err := balancer.SearchRequest(context.Background(), streams.ResolveRequest{Title: "x"}); err != nil || len(opts) != 0 {
		t.Fatalf("missing id result = %+v, %v", opts, err)
	}
	if _, err := NewDailymotion("", "", nil).SearchRequest(context.Background(), streams.ResolveRequest{MediaID: "dailymotion:x"}); err == nil || !strings.Contains(err.Error(), "player_base_url") {
		t.Fatalf("missing base error = %v", err)
	}
}
