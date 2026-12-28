package balancers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func TestAllohaMovieAndSerial(t *testing.T) {
	var directMu sync.Mutex
	var directRequests []string
	recordDirect := func(rawQuery string) {
		directMu.Lock()
		directRequests = append(directRequests, rawQuery)
		directMu.Unlock()
	}
	snapshotDirect := func() []string {
		directMu.Lock()
		defer directMu.Unlock()
		return append([]string(nil), directRequests...)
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
				_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{
					"name": "Дюна", "original_name": "Dune", "year": 2021, "token": "tok-movie",
					"category": map[string]any{"slug": "movie"},
					"translations": []map[string]any{
						{"id": 87, "name": "Профессиональный многоголосый", "quality": "BDRip", "uhd": false},
						{"id": 66, "name": "Дубляж", "quality": "1080p", "uhd": true},
					},
				}}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{
				"name": "Дюна: Пророчество", "original_name": "Dune: Prophecy", "year": 2024, "token": "tok-series",
				"category": map[string]any{"slug": "serial"},
				"seasons": []map[string]any{{"season": 1, "episodes": []map[string]any{
					{"episode": 1, "translations": []map[string]any{{"id": 30, "name": "Jaskier"}}},
					{"episode": 2, "translations": []map[string]any{{"id": 30, "name": "Jaskier"}}},
				}}},
			}}})
		case r.URL.Path == "/v2/movies/search":
			if r.URL.Query().Get("imdb") != "tt1160419" || r.Header.Get("Authorization") != "Bearer alloha-token" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"name": "Дюна", "original_name": "Dune", "year": 2021, "token": "tok-imdb",
				"category":     map[string]any{"slug": "movie"},
				"translations": []map[string]any{{"id": 87, "name": "Профессиональный многоголосый", "quality": "BDRip"}},
			}})
		case r.URL.Path == "/direct":
			recordDirect(r.URL.RawQuery)
			if r.URL.Query().Get("secret_token") != "alloha-secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			translation := r.URL.Query().Get("translation")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"file": map[string]any{
				"tracks": []map[string]any{{"label": "Русские субтитры", "src": "https://cdn.example/ru.vtt"}},
				"hlsSource": []map[string]any{
					{"default": false, "quality": map[string]string{"720": fmt.Sprintf("https://cdn.example/%s/720.m3u8", translation)}},
					{"default": true, "quality": map[string]string{
						"1080": fmt.Sprintf("https://cdn.example/%s/1080.m3u8", translation),
						"480":  fmt.Sprintf("https://cdn.example/%s/480.m3u8", translation),
					}},
				},
			}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	adapter := NewAlloha(server.URL+"/v2", server.URL, "alloha-token", "alloha-secret", "203.0.113.5", "alloha_adapter", server.Client())
	if adapter.ID() != "alloha_adapter" {
		t.Fatalf("id = %q", adapter.ID())
	}
	movie, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", Year: 2021})
	if err != nil {
		t.Fatalf("movie SearchRequest: %v", err)
	}
	if len(movie) != 4 {
		t.Fatalf("movie options = %d, want 4 (2 translations x 2 default qualities): %+v", len(movie), movie)
	}
	voices := map[string]bool{}
	for _, opt := range movie {
		if opt.ProviderName != "alloha_adapter" || opt.SourceType != "hls" || !opt.HasRUSubs {
			t.Fatalf("unexpected movie option: %+v", opt)
		}
		if opt.VoiceStudio != nil {
			voices[*opt.VoiceStudio] = true
		}
	}
	if !voices["Профессиональный многоголосый"] || !voices["Дубляж"] {
		t.Fatalf("voices = %v", voices)
	}
	movieDirect := snapshotDirect()
	if len(movieDirect) != 2 {
		t.Fatalf("direct requests = %d: %v", len(movieDirect), movieDirect)
	}
	for _, raw := range movieDirect {
		if !strings.Contains(raw, "token_movie=tok-movie") || !strings.Contains(raw, "ip=203.0.113.5") {
			t.Fatalf("direct query missing params: %s", raw)
		}
	}

	series, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Дюна: Пророчество", Season: 1, Episode: 2,
	})
	if err != nil {
		t.Fatalf("series SearchRequest: %v", err)
	}
	seriesDirect := snapshotDirect()
	lastDirect := ""
	if len(seriesDirect) > 0 {
		lastDirect = seriesDirect[len(seriesDirect)-1]
	}
	if len(series) == 0 || !strings.Contains(series[0].SourceID, ":s1:e2") || !strings.Contains(lastDirect, "season=1") || !strings.Contains(lastDirect, "episode=2") {
		t.Fatalf("series options/query wrong: %+v / %v", series, seriesDirect)
	}

	// IMDB id search resolves directly through /movies/search.
	byIMDB, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", IMDBID: "tt1160419"})
	if err != nil || len(byIMDB) != 2 {
		t.Fatalf("imdb search: %+v, %v", byIMDB, err)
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
