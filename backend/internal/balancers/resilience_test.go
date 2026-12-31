package balancers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func TestValidateEmbedURL(t *testing.T) {
	publicBase := "https://apbugall.org/v2"
	for _, raw := range []string{
		"http://127.0.0.1:8080/embed",
		"http://localhost/embed",
		"http://169.254.169.254/latest/meta-data",
		"http://192.168.1.10/embed",
		"http://[::1]/embed",
		"http://user:pass@example.com/embed",
		"ftp://example.com/embed",
		"http://metadata.google.internal/computeMetadata",
		"http://localhost.:8080/embed",
		"http://foo.localhost.:8080/embed",
		"http://host.docker.internal.:8080/embed",
	} {
		if _, err := validateEmbedURL(raw, publicBase); err == nil {
			t.Fatalf("embed URL %q must be rejected for a public manifest base", raw)
		}
	}
	if got, err := validateEmbedURL("https://embed.example/player?t=1", publicBase); err != nil || got != "https://embed.example/player?t=1" {
		t.Fatalf("public embed URL must be accepted: %q, %v", got, err)
	}
	// Local/test deployments (base URL itself local) may use local embeds.
	if _, err := validateEmbedURL("http://127.0.0.1:8080/embed", "http://127.0.0.1:9999/v2"); err != nil {
		t.Fatalf("local embed must be allowed for local base: %v", err)
	}
}

func TestSeriesTitleMatchesCompactSeasonEpisodeFormats(t *testing.T) {
	cases := []struct {
		title   string
		season  int
		episode int
		want    bool
	}{
		{"Show S01E01", 1, 1, true},
		{"Show - S1E1 (2020)", 1, 1, true},
		{"Show 1x01", 1, 1, true},
		{"Шоу 01 сезон 01 серия", 1, 1, true},
		{"Шоу 1 сезон 2 серия", 1, 1, false},
		{"Show S02E03", 1, 1, false},
		{"Show without markers", 1, 1, false},
	}
	for _, tc := range cases {
		got := seriesTitleMatches(tc.title, streams.ResolveRequest{Title: "Show", OriginalTitle: "Шоу"}, tc.season, tc.episode)
		if got != tc.want {
			t.Fatalf("seriesTitleMatches(%q, s%d e%d) = %v, want %v", tc.title, tc.season, tc.episode, got, tc.want)
		}
	}
}

func TestRedirectValidatingClientRejectsPrivateHop(t *testing.T) {
	base := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		header := make(http.Header)
		header.Set("Location", "http://localhost.:8080/secret")
		return &http.Response{
			StatusCode: http.StatusTemporaryRedirect,
			Header:     header,
			Body:       io.NopCloser(strings.NewReader("")),
			Request:    r,
		}, nil
	})}
	client := newRedirectValidatingClient(base, "https://apivb.com")
	resp, err := client.Get("https://apivb.com/start")
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("redirect to private host must be rejected")
	}
	if !strings.Contains(err.Error(), "локальный или приватный") {
		t.Fatalf("unexpected redirect error: %v", err)
	}
}

func TestAllohaRejectsLocalEmbedFromPublicBase(t *testing.T) {
	var embedCalled atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasPrefix(r.URL.Host, "127.0.0.1") {
			embedCalled.Add(1)
		}
		if strings.Contains(r.URL.Path, "/movies/name/list") {
			body := `{"data":[{"name":"Фильм","original_name":"Film","year":2020,"token":"tok-ssrf","category":{"slug":"movie"},"translations":[{"id":1,"name":"Дубляж","iframe":"http://127.0.0.1:8080/secret?token_movie=tok-ssrf&id=1"}]}]}`
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		}
		return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("not found"))}, nil
	})}
	adapter := NewAlloha("https://apbugall.org/v2", "", "alloha-token", "", "", "alloha_adapter", client)
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Фильм", Year: 2020, Category: "movies",
	})
	if err == nil || !strings.Contains(err.Error(), "локальный или приватный") {
		t.Fatalf("expected SSRF rejection error, got %v", err)
	}
	if embedCalled.Load() != 0 {
		t.Fatalf("local embed host must never be requested, calls = %d", embedCalled.Load())
	}
}

func TestAllohaDoesNotCachePartialResult(t *testing.T) {
	var upstreamHits atomic.Int32
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		switch r.URL.Path {
		case "/v2/movies/name/list":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{
				"name": "Частичный", "original_name": "Partial", "year": 2025, "token": "tok-part",
				"category": map[string]any{"slug": "movie"},
				"translations": []map[string]any{
					{"id": 1, "name": "Дубляж", "iframe": server.URL + "/embed?translation=1"},
					{"id": 2, "name": "Многоголосый", "iframe": server.URL + "/embed?translation=2"},
				},
			}}})
		case "/embed":
			numericID := "501"
			if r.URL.Query().Get("translation") == "2" {
				numericID = "502"
			}
			_, _ = io.WriteString(w, allohaTestEmbedPage(numericID, "tok-part"))
		case "/bnsi/movies/501":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hlsSource": []map[string]any{{
					"label":   "(Russian) 1080p - Дубляж",
					"quality": map[string]string{"1080": "https://cdn.example/501/1080.m3u8"},
				}},
				"tracks": []map[string]any{{"kind": "captions", "src": "https://cdn.example/ru.vtt"}},
			})
		case "/bnsi/movies/502":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	adapter := NewAlloha(server.URL+"/v2", "", "alloha-token", "", "", "", server.Client())
	req := streams.ResolveRequest{Title: "Частичный", Category: "movies", Year: 2025}
	first, err := adapter.SearchRequest(context.Background(), req)
	if err != nil || len(first) == 0 {
		t.Fatalf("partial resolve must still return available options: %d, %v", len(first), err)
	}
	hitsAfterFirst := upstreamHits.Load()
	second, err := adapter.SearchRequest(context.Background(), req)
	if err != nil || len(second) == 0 {
		t.Fatalf("second resolve: %d, %v", len(second), err)
	}
	if upstreamHits.Load() == hitsAfterFirst {
		t.Fatal("incomplete Alloha result must not be cached for 5 minutes")
	}
}

func TestBalancerCategoriesFollowManifest(t *testing.T) {
	alloha := NewAlloha("https://example.test/v2", "", "tok", "", "", "alloha_adapter", nil)
	alloha.SetCategories([]string{"movies", "series"})
	if !alloha.AppliesTo(streams.ResolveRequest{Category: "movies"}) {
		t.Fatal("alloha must accept manifest category movies")
	}
	if alloha.AppliesTo(streams.ResolveRequest{Category: "kids"}) {
		t.Fatal("alloha must reject categories outside the manifest list")
	}
	if !alloha.AppliesTo(streams.ResolveRequest{Category: ""}) {
		t.Fatal("empty category (all) must match")
	}

	collaps := NewCollaps("https://example.test", "", "", "tok", "collaps_adapter", nil)
	collaps.SetCategories([]string{"movies", "series", "kids"})
	if !collaps.AppliesTo(streams.ResolveRequest{Category: "kids"}) ||
		collaps.AppliesTo(streams.ResolveRequest{Category: "doramas"}) {
		t.Fatal("collaps must follow manifest categories")
	}

	kodik := NewKodik("https://example.test", "https://player.example", "tok", "kodik", nil)
	kodik.SetCategories([]string{"movies"})
	if !kodik.AppliesTo(streams.ResolveRequest{Category: "movies"}) ||
		kodik.AppliesTo(streams.ResolveRequest{Category: "series"}) {
		t.Fatal("kodik must follow manifest categories")
	}

	rezka := NewRezka("https://example.test", nil, "", "rezka_adapter", nil)
	rezka.SetCategories([]string{"movies", "series"})
	if !rezka.AppliesTo(streams.ResolveRequest{Category: "series"}) ||
		rezka.AppliesTo(streams.ResolveRequest{Category: "kids"}) {
		t.Fatal("rezka must follow manifest categories")
	}
}

func TestFilterKodikResultsMatchesTitleAndYear(t *testing.T) {
	items := []kodikResult{
		{Title: "Матрица", TitleOrig: "The Matrix", Year: 1999},
		{Title: "Матрица", TitleOrig: "The Matrix", Year: 2021},
		{Title: "Другой фильм", TitleOrig: "Other", Year: 1999},
	}
	got := filterKodikResults(items, streams.ResolveRequest{Title: "Матрица", OriginalTitle: "The Matrix", Year: 1999})
	if len(got) != 1 || got[0].Year != 1999 {
		t.Fatalf("year/title filter = %+v", got)
	}
	if none := filterKodikResults(items, streams.ResolveRequest{Title: "Неизвестный", Year: 1999}); len(none) != 0 {
		t.Fatalf("unrelated titles must be dropped: %+v", none)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
