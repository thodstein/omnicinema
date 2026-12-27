package balancers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func TestCollapsMovieAndSeries(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/list":
			if r.URL.Query().Get("token") != "collaps-token" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"name":"Bad Request","message":"Invalid api token"}`)
				return
			}
			if r.Header.Get("Origin") != "https://kinokrad.my" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			name := r.URL.Query().Get("name")
			if name == "Дюна" {
				_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
					{"id": 36036, "name": "Дюна", "origin_name": "Dune", "year": 2021, "iframe_url": serverURL(r) + "/embed/movie/36036", "imdb_id": "tt1160419"},
				}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
				{"id": 74701, "name": "Дюна: Пророчество", "origin_name": "Dune: Prophecy", "year": 2024, "iframe_url": serverURL(r) + "/embed/movie/74701"},
			}})
		case r.URL.Path == "/embed/movie/36036":
			if r.URL.Query().Get("token") != "collaps-token" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = io.WriteString(w, `<script>makePlayer({ source: { dash: "https://cdn.example/x.mpd", hls: "https://cdn.example/master.m3u8?a=1\u0026b=2", audio: {"names":["Рус. Дубляжный","JASKIER"]}, cc: [{"url":"https://sub.example/ru.vtt","name":"Рус"}] } });</script>`)
		case r.URL.Path == "/embed/movie/74701":
			_, _ = io.WriteString(w, `<script>makePlayer({ playlist: { seasons: [{"season":1,"episodes":[{"episode":"1","dash":"https://cdnr.example/s1e1.mpd","audio":{"names":["Дубляж"]}},{"episode":"2","hls":"https://cdnr.example/1080/s1e2.m3u8","audio":{"names":["Дубляж","LostFilm"]},"cc":[{"url":"https://sub.example/e2.vtt","name":"Рус"}]}]}] } });</script>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	adapter := NewCollaps(server.URL, server.URL, "https://kinokrad.my", "collaps-token", "collaps_adapter", server.Client())
	if adapter.ID() != "collaps_adapter" {
		t.Fatalf("id = %q", adapter.ID())
	}
	movie, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", Year: 2021})
	if err != nil {
		t.Fatalf("movie SearchRequest: %v", err)
	}
	if len(movie) != 1 {
		t.Fatalf("movie options = %d: %+v", len(movie), movie)
	}
	opt := movie[0]
	if opt.ProviderName != "collaps_adapter" || opt.SourceType != "hls" || opt.PlayURL != "https://cdn.example/master.m3u8?a=1&b=2" || !opt.HasRUSubs {
		t.Fatalf("unexpected movie option: %+v", opt)
	}
	if opt.VoiceStudio == nil || *opt.VoiceStudio != "Рус. Дубляжный, JASKIER" {
		t.Fatalf("voice studio = %v", opt.VoiceStudio)
	}
	if !strings.HasPrefix(opt.SourceID, "collaps_adapter:collaps:36036:movie") {
		t.Fatalf("source id = %q", opt.SourceID)
	}

	series, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна: Пророчество", Season: 1, Episode: 2})
	if err != nil {
		t.Fatalf("series SearchRequest: %v", err)
	}
	if len(series) != 1 {
		t.Fatalf("series options = %d: %+v", len(series), series)
	}
	ep := series[0]
	if ep.Quality != "1080p" || ep.SourceType != "hls" || !ep.HasRUSubs || !strings.Contains(ep.Title, "сезон 1, серия 2") || !strings.Contains(ep.SourceID, ":s1:e2") {
		t.Fatalf("unexpected episode option: %+v", ep)
	}
	if ep.PlayURL != "https://cdnr.example/1080/s1e2.m3u8" || ep.VoiceStudio == nil || *ep.VoiceStudio != "Дубляж, LostFilm" {
		t.Fatalf("episode stream/voice wrong: %+v", ep)
	}
	// Missing episode must return an honest error.
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна: Пророчество", Season: 1, Episode: 9}); err == nil {
		t.Fatal("missing episode must fail")
	}
}

func TestCollapsFallbackEmbedHostAndErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list":
			_, _ = io.WriteString(w, `{"results":[{"id": 10, "name": "Фильм", "year": 2020, "iframe_url": ""}]}`)
		case "/embed/movie/10":
			_, _ = io.WriteString(w, `<script>makePlayer({ source: { hls: "https://cdn.example/film/720p.m3u8", audio: {"names":["Дубляж"]} } });</script>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	adapter := NewCollaps(server.URL, server.URL, "https://origin.example", "tok", "collaps_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм"})
	if err != nil || len(options) != 1 || options[0].Quality != "720p" {
		t.Fatalf("fallback embed host failed: %+v, %v", options, err)
	}
	if _, err := NewCollaps(server.URL, server.URL, "", "", "collaps_adapter", server.Client()).Search(context.Background(), "Фильм"); err == nil || !strings.Contains(err.Error(), "COLLAPS_TOKEN") {
		t.Fatalf("missing token error = %v", err)
	}
}

func serverURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
