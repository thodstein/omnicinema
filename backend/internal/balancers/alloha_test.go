package balancers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func TestAllohaCachesSuccessfulResolveWithTTL(t *testing.T) {
	var upstreamHits atomic.Int32
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		switch {
		case r.URL.Path == "/v2/movies/name/list":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{
				"name": "Кэш-фильм", "original_name": "Cache Movie", "year": 2025, "token": "tok-cache",
				"category": map[string]any{"slug": "movie"},
				"translations": []map[string]any{{
					"id": 66, "name": "Дубляж",
					"iframe": serverURL(r) + "/embed?translation=66",
				}},
			}}})
		case r.URL.Path == "/embed":
			_, _ = io.WriteString(w, allohaTestEmbedPage("777", "tok-cache"))
		case r.URL.Path == "/bnsi/movies/777":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hlsSource": []map[string]any{
					{"label": "(Russian) 4K - Дубляж", "quality": map[string]string{"2160": "https://cdn.example/777/4k.m3u8", "1080": "https://cdn.example/777/1080.m3u8"}},
					{"label": "(Russian) 720p - Дубляж", "quality": map[string]string{"720": "https://cdn.example/777/720.m3u8"}},
					{"label": "(English) Original", "quality": map[string]string{"1080": "https://cdn.example/777/en.m3u8"}},
				},
				"tracks": []map[string]any{{"kind": "captions", "src": "https://cdn.example/ru.vtt"}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	adapter := NewAlloha(server.URL+"/v2", "", "alloha-token", "", "", "", server.Client())
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	adapter.now = func() time.Time { return now }
	req := streams.ResolveRequest{Title: "Кэш-фильм", Category: "movies", Year: 2025}

	first, err := adapter.SearchRequest(context.Background(), req)
	if err != nil {
		t.Fatalf("first resolve: %v", err)
	}
	if len(first) == 0 {
		t.Fatal("first resolve returned no options")
	}
	if got := upstreamHits.Load(); got != 3 {
		t.Fatalf("cold resolve upstream hits = %d, want 3 (list+embed+bnsi)", got)
	}

	second, err := adapter.SearchRequest(context.Background(), req)
	if err != nil {
		t.Fatalf("cached resolve: %v", err)
	}
	if len(second) != len(first) {
		t.Fatalf("cached options = %d, want %d", len(second), len(first))
	}
	if got := upstreamHits.Load(); got != 3 {
		t.Fatalf("cache hit must not call upstream again, hits = %d", got)
	}
	// Mutating the returned slice must not corrupt the cache.
	second[0].Title = "mutated"

	now = now.Add(6 * time.Minute)
	third, err := adapter.SearchRequest(context.Background(), req)
	if err != nil {
		t.Fatalf("expired resolve: %v", err)
	}
	if len(third) == 0 || third[0].Title == "mutated" {
		t.Fatalf("expired cache entry must refetch clean options: %+v", third)
	}
	if got := upstreamHits.Load(); got != 6 {
		t.Fatalf("expired cache must hit upstream again, hits = %d, want 6", got)
	}
}

const allohaTestChallenge = "m4Zk0d5M5j0w4choxydIyB5xEW0UG1XWWEkbJNYxotptN5sl8wB0jP4JYLbOdEUDnTDzHGlWNQRLdSNRONOabMRT"

func allohaTestEmbedPage(numericID, tokenMovie string) string {
	return fmt.Sprintf(`<!doctype html><html><head><meta name="viewporti" content="%s"></head><body>
<script>
const userParam = {
  token: 'page-token',
  refToken: 'ref-token-value',
  loadId: 'load-id-value',
};
const movie = { id: '%s', type: 'movie' };
var log = 'id=1&type=m&token_movie=%s&id=%s';
</script></body></html>`, allohaTestChallenge, tokenMovie, tokenMovie, numericID)
}

func TestAllohaMovieAndSerial(t *testing.T) {
	var mu sync.Mutex
	var embedRequests []string
	var bnsiBodies []string
	expectedBorth, err := allohaBorthFromMeta(allohaTestChallenge)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v2/movies/name/list":
			if r.Header.Get("Authorization") != "Bearer alloha-token" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"error":{"code":"TOKEN_REQUIRED"}}`)
				return
			}
			name := r.URL.Query().Get("name")
			if name == "Дюна" {
				movieItem := map[string]any{
					"name": "Дюна", "original_name": "Dune", "year": 2021, "token": "tok-movie",
					"category": map[string]any{"slug": "movie"},
					"translations": []map[string]any{
						{"id": 87, "name": "Профессиональный многоголосый", "iframe": serverURL(r) + "/embed/movie?translation=87"},
						{"id": 66, "name": "Дубляж", "iframe": serverURL(r) + "/embed/movie?translation=66"},
					},
				}
				wrongYear := map[string]any{
					"name": "Дюна: Часть вторая", "original_name": "Dune: Part Two", "year": 2024, "token": "tok-wrong",
					"category":     map[string]any{"slug": "movie"},
					"translations": []map[string]any{{"id": 1, "name": "Дубляж", "iframe": serverURL(r) + "/embed/movie?translation=1"}},
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{movieItem, wrongYear}})
				return
			}
			episodes := []map[string]any{
				{"episode": 1, "translations": []map[string]any{{"id": 30, "name": "Jaskier", "iframe": serverURL(r) + "/embed/movie?season=1&episode=1&translation=30"}}},
				{"episode": 2, "translations": []map[string]any{{"id": 30, "name": "Jaskier", "iframe": serverURL(r) + "/embed/movie?season=1&episode=2&translation=30"}}},
			}
			seriesItem := map[string]any{
				"name": "Дюна: Пророчество", "original_name": "Dune: Prophecy", "year": 2024, "token": "tok-series",
				"category": map[string]any{"slug": "serial"},
				"seasons":  []map[string]any{{"season": 1, "episodes": episodes}},
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{seriesItem}})
		case r.URL.Path == "/v2/movies/search":
			if r.URL.Query().Get("imdb") != "tt1160419" || r.Header.Get("Authorization") != "Bearer alloha-token" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"name": "Дюна", "original_name": "Dune", "year": 2021, "token": "tok-imdb",
				"category": map[string]any{"slug": "movie"},
				"translations": []map[string]any{
					{"id": 66, "name": "Дубляж", "iframe": serverURL(r) + "/embed/movie?translation=66"},
				},
			}})
		case r.URL.Path == "/embed/movie":
			if r.Header.Get("Referer") != "https://apbugall.org/" || !strings.Contains(r.Header.Get("User-Agent"), "Chrome/") {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			translation := r.URL.Query().Get("translation")
			season := r.URL.Query().Get("season")
			episode := r.URL.Query().Get("episode")
			mu.Lock()
			embedRequests = append(embedRequests, r.URL.RawQuery)
			mu.Unlock()
			numericID := "101"
			switch translation {
			case "66":
				numericID = "102"
			case "30":
				if episode == "2" {
					numericID = "202"
				} else {
					numericID = "201"
				}
			}
			_, _ = io.WriteString(w, allohaTestEmbedPage(numericID, "tok"))
			_ = season
		case strings.HasPrefix(r.URL.Path, "/bnsi/movies/"):
			if r.Header.Get("Borth") != strings.Repeat("0", 64)+"|"+expectedBorth {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, "not found")
				return
			}
			if r.Header.Get("Origin") != serverURL(r) && !strings.HasPrefix(r.Header.Get("Origin"), "http://") {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			bodyBytes, _ := io.ReadAll(r.Body)
			form, _ := url.ParseQuery(string(bodyBytes))
			if form.Get("token") != "page-token" || form.Get("lid") != "load-id-value" || form.Get("_ref") != "ref-token-value" || form.Get("av1") != "true" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			bnsiBodies = append(bnsiBodies, r.URL.Path+"?"+string(bodyBytes))
			mu.Unlock()
			id := strings.TrimPrefix(r.URL.Path, "/bnsi/movies/")
			switch id {
			case "101", "102":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"hlsSource": []map[string]any{{
						"label": "(Russian) DTS HD 51 - Дубляж",
						"quality": map[string]string{
							"1080": "https://cdn.example/" + id + "/1080.m3u8 or https://mirror.example/" + id + "/1080.m3u8",
							"720":  fmt.Sprintf("https://cdn.example/%s/720.m3u8", id),
						},
					}},
					"tracks": []map[string]any{{"kind": "captions", "src": "https://cdn.example/ru.vtt"}},
				})
			case "201", "202":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"hlsSource": []map[string]any{
						{"label": "(Russian) AC3 - LostFilm", "quality": map[string]string{"1080": "https://cdn.example/" + id + "/lostfilm/1080.m3u8"}},
						{"label": "(English) DTS - Original", "quality": map[string]string{"720": "https://cdn.example/" + id + "/original/720.m3u8"}},
					},
				})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	adapter := NewAlloha(server.URL+"/v2", server.URL, "alloha-token", "", "", "alloha_adapter", server.Client())
	if adapter.ID() != "alloha_adapter" {
		t.Fatalf("id = %q", adapter.ID())
	}
	movie, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", Year: 2021})
	if err != nil {
		t.Fatalf("movie SearchRequest: %v", err)
	}
	if len(movie) != 4 {
		t.Fatalf("movie options = %d, want 4 (2 translations x 2 qualities merged with voice labels): %+v", len(movie), movie)
	}
	voices := map[string]bool{}
	for _, opt := range movie {
		if opt.ProviderName != "alloha_adapter" || opt.SourceType != "hls" || !opt.HasRUSubs {
			t.Fatalf("unexpected movie option: %+v", opt)
		}
		if opt.Headers["Origin"] != server.URL {
			t.Fatalf("stream Origin header missing: %+v", opt.Headers)
		}
		if opt.VoiceStudio != nil {
			voices[*opt.VoiceStudio] = true
		}
		if strings.Contains(opt.PlayURL, "mirror.example") {
			t.Fatalf("second alternative URL must not be primary: %q", opt.PlayURL)
		}
		if strings.Contains(opt.PlayURL, "1080.m3u8") &&
			(len(opt.FallbackURLs) != 1 || !strings.Contains(opt.FallbackURLs[0], "mirror.example")) {
			t.Fatalf("mirror URL must be exposed as fallback_urls: %+v", opt.FallbackURLs)
		}
	}
	if !voices["Дубляж"] || !voices["Профессиональный многоголосый"] {
		t.Fatalf("voices = %v", voices)
	}
	if len(bnsiBodies) != 2 {
		t.Fatalf("bnsi requests = %d, want 2 (short translation probes next): %v", len(bnsiBodies), bnsiBodies)
	}
	preferred, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Дюна", Year: 2021, PreferredStudio: "Дубляж",
	})
	if err != nil || len(preferred) != 4 {
		t.Fatalf("preferred studio request: %+v, %v", preferred, err)
	}
	if !strings.Contains(preferred[0].PlayURL, "/102/") || !strings.Contains(preferred[1].PlayURL, "/102/") {
		t.Fatalf("preferred translation iframe was not prioritized: %+v", preferred)
	}

	series, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Дюна: Пророчество", Season: 1, Episode: 2,
	})
	if err != nil {
		t.Fatalf("series SearchRequest: %v", err)
	}
	if len(series) != 2 {
		t.Fatalf("series options = %d: %+v", len(series), series)
	}
	foundEpisode := false
	for _, opt := range series {
		if strings.Contains(opt.SourceID, ":s1:e2") && strings.Contains(opt.Title, "сезон 1, серия 2") {
			foundEpisode = true
		}
		if opt.Headers["Origin"] != server.URL {
			t.Fatalf("series stream Origin header missing: %+v", opt.Headers)
		}
	}
	if !foundEpisode {
		t.Fatalf("series options lack season/episode metadata: %+v", series)
	}

	byIMDB, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", IMDBID: "tt1160419"})
	if err != nil || len(byIMDB) != 2 {
		t.Fatalf("imdb search: %+v, %v", byIMDB, err)
	}

	// Unrelated search hits must never resolve.
	serverMismatch := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":[{"name":"Совсем другой фильм","original_name":"Other","year":2021,"token":"x","translations":[{"id":1,"name":"Дубляж","iframe":"https://example/embed"}]}]}`)
	}))
	defer serverMismatch.Close()
	mismatch := NewAlloha(serverMismatch.URL+"/v2", "", "tok", "", "", "alloha_adapter", serverMismatch.Client())
	if _, err := mismatch.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Матрица", Year: 1999}); err == nil {
		t.Fatal("mismatched title must not resolve")
	}

	// Wrong year for the same title must not resolve.
	wrongYearAdapter := NewAlloha(server.URL+"/v2", server.URL, "alloha-token", "", "", "alloha_adapter", server.Client())
	if _, err := wrongYearAdapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", Year: 1999}); err == nil {
		t.Fatal("wrong year must not resolve")
	}
}

func TestAllohaValidationAndErrors(t *testing.T) {
	if _, err := NewAlloha("https://api.example", "https://link.example", "", "", "", "alloha_adapter", nil).Search(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), "ALLOHA_TOKEN") {
		t.Fatalf("missing token error = %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/movies/name/list" {
			_, _ = io.WriteString(w, `{"data":[]}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	adapter := NewAlloha(server.URL+"/v2", server.URL, "tok", "", "", "alloha_adapter", server.Client())
	if _, err := adapter.Search(context.Background(), "нет такого"); err == nil {
		t.Fatal("empty search must fail")
	}
}

func TestAllohaHelpers(t *testing.T) {
	if got := cleanAllohaLabel("(Russian) DTS HD 51 - MVO LostFilm"); got != "MVO LostFilm" {
		t.Fatalf("clean label = %q", got)
	}
	if got := cleanAllohaLabel("(Russian) Профессиональный (дублированный)"); got != "Профессиональный (дублированный)" {
		t.Fatalf("clean label = %q", got)
	}
	urls := allohaPlayURLs(`https:\/\/a.example\/x.m3u8 or https://b.example/y.m3u8 or https://a.example/x.m3u8`)
	if len(urls) != 2 || urls[0] != "https://a.example/x.m3u8" || urls[1] != "https://b.example/y.m3u8" {
		t.Fatalf("play urls = %q", urls)
	}
	if none := allohaPlayURLs("not-a-url"); len(none) != 0 {
		t.Fatalf("invalid urls must be dropped: %q", none)
	}
}
