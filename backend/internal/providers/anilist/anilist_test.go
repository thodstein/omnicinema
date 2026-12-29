package anilist

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

const fixture = `{
  "data": {
    "Page": {
      "media": [
        {
          "id": 20,
          "idMal": 20,
          "title": {"romaji": "NARUTO", "english": "Naruto", "native": "NARUTO -ナルト-"},
          "seasonYear": 2002,
          "averageScore": 80,
          "episodes": 220,
          "format": "TV",
          "status": "FINISHED",
          "coverImage": {"large": "https://cdn.example.test/anilist20.jpg"},
          "siteUrl": "https://anilist.example.test/anime/20",
          "isAdult": false,
          "description": "<p>Ninja &amp; <i>ramen</i></p><br>Story",
          "genres": ["Action", " Action ", "Adventure"]
        },
        {
          "id": 21,
          "title": {"romaji": "Romaji Only", "english": null, "native": null},
          "seasonYear": 1999,
          "averageScore": 87,
          "coverImage": {"large": null},
          "siteUrl": "javascript:alert(1)",
          "isAdult": false
        },
        {
          "id": 22,
          "title": {"romaji": "", "english": "", "native": "Native Only"},
          "seasonYear": 2020,
          "averageScore": 0,
          "coverImage": {"large": "https://cdn.example.test/native22.jpg"},
          "siteUrl": "https://anilist.example.test/anime/22",
          "isAdult": false
        },
        {
          "id": 23,
          "title": {"romaji": "Adult Show", "english": "Adult Show"},
          "seasonYear": 2018,
          "isAdult": true
        },
        {
          "id": 0,
          "title": {"romaji": "Broken", "english": "Broken"},
          "isAdult": false
        },
        {
          "id": 24,
          "title": {"romaji": null, "english": null, "native": null},
          "isAdult": false
        }
      ]
    }
  }
}`

type captured struct {
	method, path                   string
	contentType, accept, userAgent string
	request                        gqlRequest
	bodyErr                        error
	rawBody                        string
}

func captureRequest(r *http.Request) captured {
	c := captured{
		method:      r.Method,
		path:        r.URL.Path,
		contentType: r.Header.Get("Content-Type"),
		accept:      r.Header.Get("Accept"),
		userAgent:   r.Header.Get("User-Agent"),
	}
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r.Body)
	c.rawBody = buf.String()
	decoder := json.NewDecoder(bytes.NewReader(buf.Bytes()))
	decoder.UseNumber()
	if err := decoder.Decode(&c.request); err != nil {
		c.bodyErr = err
	}
	return c
}

func TestNewDefaults(t *testing.T) {
	client := New(" https://example.test/graphql/ ", Options{}, nil)
	if client.ID() != "anilist" {
		t.Fatalf("ID = %q", client.ID())
	}
	if cats := client.Categories(); len(cats) != 1 || cats[0] != "doramas" {
		t.Fatalf("Categories = %v", cats)
	}
	if client.baseURL != "https://example.test/graphql" {
		t.Fatalf("baseURL = %q", client.baseURL)
	}
	if client.category != "doramas" || client.mediaType != "dorama" || client.shelfTitle != "Аниме" {
		t.Fatalf("defaults not applied: %+v", client)
	}
	if client.http == nil {
		t.Fatal("default http client not set")
	}

	custom := New("", Options{ID: "anilist_custom", Category: "anime", MediaType: "anime", ShelfTitle: "Аниме-2"}, nil)
	if custom.ID() != "anilist_custom" {
		t.Fatalf("custom ID = %q", custom.ID())
	}
	if cats := custom.Categories(); len(cats) != 1 || cats[0] != "anime" {
		t.Fatalf("custom Categories = %v", cats)
	}
	if custom.mediaType != "anime" || custom.shelfTitle != "Аниме-2" {
		t.Fatalf("custom options lost: %+v", custom)
	}
}

func TestSearchMapping(t *testing.T) {
	var got captured
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = captureRequest(r)
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()

	client := New(server.URL, Options{}, server.Client())
	cards, err := client.Search(context.Background(), "  naruto  ", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if got.bodyErr != nil {
		t.Fatalf("decode request body: %v (%s)", got.bodyErr, got.rawBody)
	}
	if got.method != http.MethodPost || got.path != "/" {
		t.Fatalf("request = %s %s", got.method, got.path)
	}
	if got.contentType != "application/json" || got.accept != "application/json" {
		t.Fatalf("headers: Content-Type=%q Accept=%q", got.contentType, got.accept)
	}
	if !strings.Contains(got.userAgent, "OmniCinema") {
		t.Fatalf("User-Agent = %q", got.userAgent)
	}
	if !strings.Contains(got.request.Query, "Page(page: 1, perPage: $perPage)") ||
		!strings.Contains(got.request.Query, "media(search: $search, type: ANIME, isAdult: false)") {
		t.Fatalf("GraphQL query = %q", got.request.Query)
	}
	if got.request.Variables["search"] != "naruto" {
		t.Fatalf("search variable = %#v", got.request.Variables["search"])
	}
	if perPage, ok := got.request.Variables["perPage"].(json.Number); !ok || perPage.String() != "10" {
		t.Fatalf("perPage variable = %#v", got.request.Variables["perPage"])
	}

	if len(cards) != 3 {
		t.Fatalf("cards = %d, want 3: %+v", len(cards), cards)
	}
	first := cards[0]
	if first.ID != "anilist:20" || first.MediaType != "dorama" || first.Category != "doramas" {
		t.Fatalf("unexpected first identity: %+v", first)
	}
	if first.Title != "Naruto" || first.OriginalTitle != "NARUTO -ナルト-" || first.Year != 2002 {
		t.Fatalf("unexpected first title/year: %+v", first)
	}
	if first.PosterURL != "https://cdn.example.test/anilist20.jpg" || first.SourceURL != "https://anilist.example.test/anime/20" {
		t.Fatalf("unexpected first links: %+v", first)
	}
	if first.AgeRating != "" || first.RatingTMDB != 0 || first.RatingKP != 0 {
		t.Fatalf("unexpected first age/ratings: %+v", first)
	}
	if math.Abs(first.Rating-8.0) > 1e-9 || first.RatingSource != "anilist" {
		t.Fatalf("first rating = %v (%q), want 8.0 (anilist)", first.Rating, first.RatingSource)
	}
	if first.Overview != "Ninja & ramen Story" {
		t.Fatalf("first overview = %q", first.Overview)
	}
	if len(first.Genres) != 2 || first.Genres[0] != "Action" || first.Genres[1] != "Adventure" {
		t.Fatalf("first genres = %v", first.Genres)
	}

	second := cards[1]
	if second.ID != "anilist:21" || second.Title != "Romaji Only" || second.OriginalTitle != "Romaji Only" || second.Year != 1999 {
		t.Fatalf("unexpected second card: %+v", second)
	}
	if second.PosterURL != "" || second.SourceURL != "" {
		t.Fatalf("unsafe/empty links must be dropped: %+v", second)
	}
	if second.Overview != "" || second.Genres != nil {
		t.Fatalf("missing description/genres must stay empty: %+v", second)
	}
	if math.Abs(second.Rating-8.7) > 1e-9 || second.RatingSource != "anilist" {
		t.Fatalf("second rating = %v (%q), want 8.7 (anilist)", second.Rating, second.RatingSource)
	}

	third := cards[2]
	if third.ID != "anilist:22" || third.Title != "Native Only" || third.OriginalTitle != "Native Only" || third.Year != 2020 {
		t.Fatalf("unexpected third card: %+v", third)
	}
	if third.Rating != 0 {
		t.Fatalf("third rating = %v, want 0", third.Rating)
	}
	if third.PosterURL != "https://cdn.example.test/native22.jpg" || third.SourceURL != "https://anilist.example.test/anime/22" {
		t.Fatalf("unexpected third links: %+v", third)
	}
}

func TestSearchLimit(t *testing.T) {
	var perPages []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := captureRequest(r)
		if got.bodyErr != nil {
			t.Errorf("decode request body: %v", got.bodyErr)
		}
		if perPage, ok := got.request.Variables["perPage"].(json.Number); ok {
			perPages = append(perPages, perPage.String())
		} else {
			perPages = append(perPages, "")
		}
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()

	client := New(server.URL, Options{}, server.Client())
	for _, tc := range []struct {
		limit int
		want  string
	}{
		{limit: 0, want: "20"},
		{limit: -5, want: "20"},
		{limit: 100, want: "50"},
		{limit: 7, want: "7"},
	} {
		if _, err := client.Search(context.Background(), "naruto", tc.limit); err != nil {
			t.Fatalf("Search(limit=%d): %v", tc.limit, err)
		}
		if got := perPages[len(perPages)-1]; got != tc.want {
			t.Fatalf("limit %d -> perPage=%q, want %q", tc.limit, got, tc.want)
		}
	}

	cards, err := client.Search(context.Background(), "naruto", 1)
	if err != nil {
		t.Fatalf("Search(limit=1): %v", err)
	}
	if len(cards) != 1 || cards[0].ID != "anilist:20" {
		t.Fatalf("limit=1 cards = %+v", cards)
	}
	if perPages[len(perPages)-1] != "1" {
		t.Fatalf("perPage = %q, want 1", perPages[len(perPages)-1])
	}
}

func TestSearchEmptyQuery(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()

	_, err := New(server.URL, Options{}, server.Client()).Search(context.Background(), "   ", 5)
	if err == nil || !strings.Contains(err.Error(), "AniList") || !strings.Contains(err.Error(), "пустой") {
		t.Fatalf("err = %v, want empty query error", err)
	}
	if calls != 0 {
		t.Fatalf("server calls = %d, want 0", calls)
	}
}

func TestEmptyBaseURL(t *testing.T) {
	client := New("", Options{}, nil)
	if _, err := client.Search(context.Background(), "naruto", 5); err == nil || !strings.Contains(err.Error(), "AniList: base_url не задан") {
		t.Fatalf("Search err = %v", err)
	}
	if _, err := client.Home(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "AniList: base_url не задан") {
		t.Fatalf("Home err = %v", err)
	}
}

func TestSearchHTTPErrors(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusServiceUnavailable} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
			}))
			defer server.Close()

			_, err := New(server.URL, Options{}, server.Client()).Search(context.Background(), "naruto", 5)
			if err == nil || !strings.Contains(err.Error(), "AniList") || !strings.Contains(err.Error(), strconv.Itoa(status)) {
				t.Fatalf("err = %v, want AniList HTTP %d", err, status)
			}
			if status == http.StatusTooManyRequests && !strings.Contains(err.Error(), "лимит") {
				t.Fatalf("429 error should mention limit: %v", err)
			}
		})
	}
}

func TestSearchInvalidJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not json`))
	}))
	defer server.Close()

	_, err := New(server.URL, Options{}, server.Client()).Search(context.Background(), "naruto", 5)
	if err == nil || !strings.Contains(err.Error(), "AniList") || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("err = %v, want AniList JSON error", err)
	}
}

func TestSearchGraphQLErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":null,"errors":[{"message":"Query validation failed"},{"message":"Too many requests"}]}`))
	}))
	defer server.Close()

	_, err := New(server.URL, Options{}, server.Client()).Search(context.Background(), "naruto", 5)
	if err == nil {
		t.Fatal("expected GraphQL error")
	}
	msg := err.Error()
	for _, want := range []string{"AniList", "GraphQL", "Query validation failed", "Too many requests"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("err = %q, want %q", msg, want)
		}
	}
}

func TestSearchContextCanceled(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := New(server.URL, Options{}, server.Client()).Search(ctx, "naruto", 5)
	if err == nil || !strings.Contains(err.Error(), "AniList") {
		t.Fatalf("err = %v, want context error", err)
	}
	if calls != 0 {
		t.Fatalf("server calls = %d, want 0", calls)
	}
}

func TestSearchBodyLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"Page":{"media":[]}}}`))
		_, _ = w.Write(bytes.Repeat([]byte(" "), maxBodyBytes))
	}))
	defer server.Close()

	_, err := New(server.URL, Options{}, server.Client()).Search(context.Background(), "naruto", 5)
	if err == nil || !strings.Contains(err.Error(), "AniList") || !strings.Contains(err.Error(), "лимит") {
		t.Fatalf("err = %v, want AniList body limit error", err)
	}
}

func TestHomeShelf(t *testing.T) {
	var requests []captured
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, captureRequest(r))
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()

	client := New(server.URL, Options{}, server.Client())
	for _, category := range []string{"", "doramas"} {
		shelves, err := client.Home(context.Background(), category)
		if err != nil {
			t.Fatalf("Home(%q): %v", category, err)
		}
		got := requests[len(requests)-1]
		if got.bodyErr != nil {
			t.Fatalf("decode request body: %v", got.bodyErr)
		}
		if !strings.Contains(got.request.Query, "sort: [POPULARITY_DESC]") ||
			!strings.Contains(got.request.Query, "media(type: ANIME, isAdult: false") {
			t.Fatalf("home GraphQL query = %q", got.request.Query)
		}
		if _, hasSearch := got.request.Variables["search"]; hasSearch {
			t.Fatalf("home query must not send search variable: %#v", got.request.Variables)
		}
		if perPage, ok := got.request.Variables["perPage"].(json.Number); !ok || perPage.String() != "20" {
			t.Fatalf("home perPage variable = %#v", got.request.Variables["perPage"])
		}
		if len(shelves) != 1 || shelves[0].ID != "doramas" || shelves[0].Title != "Аниме" {
			t.Fatalf("shelves = %+v", shelves)
		}
		if len(shelves[0].Items) != 3 {
			t.Fatalf("shelf items = %d, want 3: %+v", len(shelves[0].Items), shelves[0].Items)
		}
		for _, card := range shelves[0].Items {
			if card.ID == "anilist:23" {
				t.Fatalf("adult item leaked into home shelf: %+v", card)
			}
		}
	}
}

func TestHomeCategoryMismatch(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()

	shelves, err := New(server.URL, Options{}, server.Client()).Home(context.Background(), "kids")
	if err != nil {
		t.Fatalf("Home mismatch: %v", err)
	}
	if shelves != nil {
		t.Fatalf("shelves = %+v, want nil", shelves)
	}
	if calls != 0 {
		t.Fatalf("server calls = %d, want 0", calls)
	}
}

func TestHomeEmptyAndErrors(t *testing.T) {
	t.Run("empty media", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"data":{"Page":{"media":[]}}}`))
		}))
		defer server.Close()
		shelves, err := New(server.URL, Options{}, server.Client()).Home(context.Background(), "")
		if err != nil || shelves != nil {
			t.Fatalf("shelves = %+v, err = %v; want nil, nil", shelves, err)
		}
	})

	t.Run("adult filtered", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"data":{"Page":{"media":[{"id":1,"title":{"english":"Adult"},"isAdult":true}]}}}`))
		}))
		defer server.Close()
		shelves, err := New(server.URL, Options{}, server.Client()).Home(context.Background(), "")
		if err != nil || shelves != nil {
			t.Fatalf("shelves = %+v, err = %v; want nil, nil", shelves, err)
		}
	})

	t.Run("graphql errors", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"errors":[{"message":"Rate limit exceeded"}]}`))
		}))
		defer server.Close()
		_, err := New(server.URL, Options{}, server.Client()).Home(context.Background(), "")
		if err == nil || !strings.Contains(err.Error(), "AniList") || !strings.Contains(err.Error(), "Rate limit exceeded") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("http error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer server.Close()
		_, err := New(server.URL, Options{}, server.Client()).Home(context.Background(), "")
		if err == nil || !strings.Contains(err.Error(), "AniList") || !strings.Contains(err.Error(), "500") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("invalid json", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`not json`))
		}))
		defer server.Close()
		_, err := New(server.URL, Options{}, server.Client()).Home(context.Background(), "")
		if err == nil || !strings.Contains(err.Error(), "AniList") || !strings.Contains(err.Error(), "JSON") {
			t.Fatalf("err = %v", err)
		}
	})
}
