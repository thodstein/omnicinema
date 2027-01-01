package anilist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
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

type scheduleRequest struct {
	Query     string `json:"query"`
	Variables struct {
		IDs     []int  `json:"ids"`
		From    int64  `json:"from"`
		To      int64  `json:"to"`
		Page    int    `json:"page"`
		PerPage int    `json:"perPage"`
		Search  string `json:"search"`
	} `json:"variables"`
}

func decodeScheduleRequest(t *testing.T, r *http.Request) scheduleRequest {
	t.Helper()
	var parsed scheduleRequest
	if err := json.NewDecoder(r.Body).Decode(&parsed); err != nil {
		t.Errorf("decode schedule request: %v", err)
	}
	return parsed
}

func writeAiringResponse(t *testing.T, w http.ResponseWriter, hasNext bool, entries []string) {
	t.Helper()
	next := "false"
	if hasNext {
		next = "true"
	}
	_, _ = w.Write([]byte(`{"data":{"Page":{"pageInfo":{"hasNextPage":` + next + `},"airingSchedules":[` + strings.Join(entries, ",") + `]}}}`))
}

func TestScheduleEpisodesResolvesTitlesAndMapsWindow(t *testing.T) {
	from := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	to := time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)
	windowStart := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC).Unix()
	windowEnd := time.Date(2027, 1, 4, 23, 59, 59, 0, time.UTC).Unix()
	jan2Morning := time.Date(2027, 1, 2, 1, 15, 0, 0, time.UTC).Unix()
	jan3Morning := time.Date(2027, 1, 3, 10, 30, 0, 0, time.UTC).Unix()
	jan3Noon := time.Date(2027, 1, 3, 12, 0, 0, 0, time.UTC).Unix()

	var mu sync.Mutex
	var searchRequests []scheduleRequest
	var airingRequests []scheduleRequest

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := decodeScheduleRequest(t, r)
		switch {
		case strings.Contains(req.Query, "airingSchedules"):
			mu.Lock()
			airingRequests = append(airingRequests, req)
			mu.Unlock()
			writeAiringResponse(t, w, false, []string{
				fmt.Sprintf(`{"airingAt":%d,"episode":1,"media":{"id":20,"title":{"english":"Naruto"},"isAdult":false}}`, windowStart-1),
				fmt.Sprintf(`{"airingAt":%d,"episode":2,"media":{"id":20,"title":{"english":"Naruto","romaji":"NARUTO","native":"NARUTO -ナルト-"},"isAdult":false,"coverImage":{"large":"https://cdn.example.test/anilist20.jpg"}}}`, windowStart),
				fmt.Sprintf(`{"airingAt":%d,"episode":5,"media":{"id":20,"title":{"english":"Naruto"},"isAdult":false}}`, jan3Morning),
				fmt.Sprintf(`{"airingAt":%d,"episode":5,"media":{"id":20,"title":{"english":"Naruto"},"isAdult":false}}`, jan3Morning),
				fmt.Sprintf(`{"airingAt":%d,"episode":3,"media":{"id":21,"title":{"english":"ONE PIECE","romaji":"ONE PIECE"},"isAdult":false,"coverImage":{"large":"javascript:alert(1)"}}}`, jan2Morning),
				fmt.Sprintf(`{"airingAt":%d,"episode":1,"media":{"id":23,"title":{"english":"Adult Show"},"isAdult":true}}`, jan3Noon),
				fmt.Sprintf(`{"airingAt":%d,"episode":0,"media":{"id":22,"title":{"english":null,"romaji":null,"native":"Только нативное"},"isAdult":false}}`, windowEnd),
				fmt.Sprintf(`{"airingAt":%d,"episode":9,"media":{"id":20,"title":{"english":"Naruto"},"isAdult":false}}`, windowEnd+1),
			})
		case strings.Contains(req.Query, "media(search:"):
			mu.Lock()
			searchRequests = append(searchRequests, req)
			mu.Unlock()
			if req.Variables.Search == "One Piece" {
				_, _ = w.Write([]byte(`{"data":{"Page":{"media":[` +
					`{"id":99,"title":{"english":"One Piece Adult"},"seasonYear":1999,"isAdult":true},` +
					`{"id":21,"title":{"english":"ONE PIECE","romaji":"ONE PIECE","native":"ワンピース"},"seasonYear":1999,"isAdult":false}` +
					`]}}}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":{"Page":{"media":[]}}}`))
		default:
			t.Errorf("unexpected GraphQL query: %s", req.Query)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	client := New(server.URL, Options{}, server.Client())
	shows := []catalog.ScheduleShow{
		{MediaID: "anilist:20"},
		{Title: "One Piece", Year: 1999},
	}
	episodes, err := client.ScheduleEpisodes(context.Background(), shows, from, to)
	if err != nil {
		t.Fatalf("ScheduleEpisodes: %v", err)
	}
	if len(episodes) != 4 {
		t.Fatalf("episodes = %d, want 4: %+v", len(episodes), episodes)
	}
	first := episodes[0]
	if first.ShowTitle != "Naruto" || first.MediaID != "anilist:20" || first.Season != 0 || first.Episode != 2 ||
		first.Name != "Эпизод 2" || first.Airdate != "2027-01-02" || first.Airtime != "00:00" ||
		first.Network != "AniList" || first.ImageURL != "https://cdn.example.test/anilist20.jpg" || first.Overview != "" {
		t.Fatalf("first episode wrong: %+v", first)
	}
	second := episodes[1]
	if second.ShowTitle != "ONE PIECE" || second.MediaID != "anilist:21" || second.Season != 0 || second.Episode != 3 ||
		second.Name != "Эпизод 3" || second.Airdate != "2027-01-02" || second.Airtime != "01:15" ||
		second.Network != "AniList" || second.ImageURL != "" || second.Overview != "" {
		t.Fatalf("second episode wrong: %+v", second)
	}
	third := episodes[2]
	if third.ShowTitle != "Naruto" || third.MediaID != "anilist:20" || third.Episode != 5 || third.Name != "Эпизод 5" ||
		third.Airdate != "2027-01-03" || third.Airtime != "10:30" {
		t.Fatalf("third episode wrong: %+v", third)
	}
	fourth := episodes[3]
	if fourth.ShowTitle != "Только нативное" || fourth.MediaID != "anilist:22" || fourth.Episode != 0 ||
		fourth.Name != "" || fourth.Airdate != "2027-01-04" || fourth.Airtime != "23:59" {
		t.Fatalf("fourth episode wrong: %+v", fourth)
	}
	for _, episode := range episodes {
		if episode.MediaID == "anilist:23" {
			t.Fatalf("adult entry leaked into schedule: %+v", episode)
		}
	}

	if len(searchRequests) != 1 {
		t.Fatalf("search requests = %d, want 1: %+v", len(searchRequests), searchRequests)
	}
	search := searchRequests[0]
	if search.Variables.Search != "One Piece" || search.Variables.PerPage != 3 {
		t.Fatalf("search variables = %+v", search.Variables)
	}
	if !strings.Contains(search.Query, "Page(page: 1, perPage: $perPage)") ||
		!strings.Contains(search.Query, "media(search: $search, type: ANIME, isAdult: false)") {
		t.Fatalf("search query = %q", search.Query)
	}

	if len(airingRequests) != 1 {
		t.Fatalf("airing requests = %d, want 1: %+v", len(airingRequests), airingRequests)
	}
	airing := airingRequests[0]
	if len(airing.Variables.IDs) != 2 || airing.Variables.IDs[0] != 20 || airing.Variables.IDs[1] != 21 {
		t.Fatalf("airing media ids = %v, want [20 21]", airing.Variables.IDs)
	}
	if airing.Variables.From != windowStart-1 || airing.Variables.To != windowEnd+1 {
		t.Fatalf("airing window = (%d, %d), want (%d, %d) (exclusive lesser bound +1)", airing.Variables.From, airing.Variables.To, windowStart-1, windowEnd+1)
	}
	if airing.Variables.Page != 1 || airing.Variables.PerPage != 50 {
		t.Fatalf("airing paging = page %d perPage %d", airing.Variables.Page, airing.Variables.PerPage)
	}
	for _, fragment := range []string{
		"Page(page: $page, perPage: $perPage)",
		"pageInfo { hasNextPage }",
		"airingSchedules(mediaId_in: $ids, airingAt_greater: $from, airingAt_lesser: $to, sort: TIME)",
		"title { english romaji native }",
		"coverImage { large }",
	} {
		if !strings.Contains(airing.Query, fragment) {
			t.Fatalf("airing query missing %q: %s", fragment, airing.Query)
		}
	}
}

func TestScheduleEpisodesTitleSearchYearSelection(t *testing.T) {
	from := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	to := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	var searchQueries []string
	var airingIDs []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := decodeScheduleRequest(t, r)
		switch {
		case strings.Contains(req.Query, "media(search:"):
			mu.Lock()
			searchQueries = append(searchQueries, req.Variables.Search)
			mu.Unlock()
			switch req.Variables.Search {
			case "Exact Year":
				_, _ = w.Write([]byte(`{"data":{"Page":{"media":[` +
					`{"id":1,"title":{"english":"Exact Adult"},"seasonYear":2022,"isAdult":true},` +
					`{"id":10,"title":{"english":"Old Show"},"seasonYear":1999,"isAdult":false},` +
					`{"id":11,"title":{"english":"Exact Show"},"seasonYear":2022,"isAdult":false}` +
					`]}}}`))
			case "Near Year":
				_, _ = w.Write([]byte(`{"data":{"Page":{"media":[{"id":12,"title":{"english":"Near Show"},"seasonYear":2010,"isAdult":false}]}}}`))
			case "No Year":
				_, _ = w.Write([]byte(`{"data":{"Page":{"media":[{"id":13,"title":{"english":"No Year Show"},"seasonYear":null,"isAdult":false}]}}}`))
			case "Mismatch":
				_, _ = w.Write([]byte(`{"data":{"Page":{"media":[{"id":14,"title":{"english":"Far Show"},"seasonYear":2030,"isAdult":false}]}}}`))
			default:
				_, _ = w.Write([]byte(`{"data":{"Page":{"media":[]}}}`))
			}
		case strings.Contains(req.Query, "airingSchedules"):
			mu.Lock()
			airingIDs = append([]int{}, req.Variables.IDs...)
			mu.Unlock()
			writeAiringResponse(t, w, false, nil)
		default:
			t.Errorf("unexpected GraphQL query: %s", req.Query)
		}
	}))
	defer server.Close()

	client := New(server.URL, Options{}, server.Client())
	episodes, err := client.ScheduleEpisodes(context.Background(), []catalog.ScheduleShow{
		{Title: "Exact Year", Year: 2022},
		{Title: "Near Year", Year: 2011},
		{Title: "No Year", Year: 2005},
		{Title: "Mismatch", Year: 2022},
	}, from, to)
	if err != nil {
		t.Fatalf("ScheduleEpisodes: %v", err)
	}
	if episodes == nil || len(episodes) != 0 {
		t.Fatalf("episodes = %+v, want non-nil empty slice", episodes)
	}
	if len(airingIDs) != 3 || airingIDs[0] != 11 || airingIDs[1] != 12 || airingIDs[2] != 13 {
		t.Fatalf("airing ids = %v, want [11 12 13]", airingIDs)
	}
	if len(searchQueries) != 4 {
		t.Fatalf("search queries = %d, want 4: %v", len(searchQueries), searchQueries)
	}
}

func TestScheduleEpisodesIgnoresUnresolvableShows(t *testing.T) {
	from := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	to := time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	var searchCount, airingCount int
	var airingBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := decodeScheduleRequest(t, r)
		if strings.Contains(req.Query, "media(search:") {
			mu.Lock()
			searchCount++
			mu.Unlock()
			_, _ = w.Write([]byte(`{"data":{"Page":{"media":[]}}}`))
			return
		}
		mu.Lock()
		airingCount++
		body := airingBody
		mu.Unlock()
		if body != "" {
			_, _ = w.Write([]byte(body))
			return
		}
		writeAiringResponse(t, w, false, nil)
	}))
	defer server.Close()
	client := New(server.URL, Options{}, server.Client())
	counts := func() (int, int) {
		mu.Lock()
		defer mu.Unlock()
		return searchCount, airingCount
	}

	t.Run("empty shows", func(t *testing.T) {
		beforeSearch, beforeAiring := counts()
		episodes, err := client.ScheduleEpisodes(context.Background(), nil, from, to)
		if err != nil || episodes == nil || len(episodes) != 0 {
			t.Fatalf("episodes = %+v, err = %v; want non-nil empty, nil", episodes, err)
		}
		afterSearch, afterAiring := counts()
		if afterSearch != beforeSearch || afterAiring != beforeAiring {
			t.Fatalf("empty shows must not call the API")
		}
	})

	t.Run("non anilist media id without title", func(t *testing.T) {
		beforeSearch, beforeAiring := counts()
		episodes, err := client.ScheduleEpisodes(context.Background(), []catalog.ScheduleShow{{MediaID: "tvmaze:900"}}, from, to)
		if err != nil || episodes == nil || len(episodes) != 0 {
			t.Fatalf("episodes = %+v, err = %v; want non-nil empty, nil", episodes, err)
		}
		afterSearch, afterAiring := counts()
		if afterSearch != beforeSearch || afterAiring != beforeAiring {
			t.Fatalf("non-anilist show without title must not call the API")
		}
	})

	t.Run("malformed anilist media id", func(t *testing.T) {
		beforeSearch, beforeAiring := counts()
		episodes, err := client.ScheduleEpisodes(context.Background(), []catalog.ScheduleShow{{MediaID: "anilist:abc"}}, from, to)
		if err != nil || episodes == nil || len(episodes) != 0 {
			t.Fatalf("episodes = %+v, err = %v; want non-nil empty, nil", episodes, err)
		}
		afterSearch, afterAiring := counts()
		if afterSearch != beforeSearch || afterAiring != beforeAiring {
			t.Fatalf("malformed anilist id must not call the API")
		}
	})

	t.Run("inverted window", func(t *testing.T) {
		beforeSearch, beforeAiring := counts()
		episodes, err := client.ScheduleEpisodes(context.Background(), []catalog.ScheduleShow{{MediaID: "anilist:20"}}, to, from)
		if err != nil || episodes == nil || len(episodes) != 0 {
			t.Fatalf("episodes = %+v, err = %v; want non-nil empty, nil", episodes, err)
		}
		afterSearch, afterAiring := counts()
		if afterSearch != beforeSearch || afterAiring != beforeAiring {
			t.Fatalf("inverted window must not call the API")
		}
	})

	t.Run("unmatched title", func(t *testing.T) {
		beforeSearch, beforeAiring := counts()
		episodes, err := client.ScheduleEpisodes(context.Background(), []catalog.ScheduleShow{{Title: "Неизвестное аниме"}}, from, to)
		if err != nil || episodes == nil || len(episodes) != 0 {
			t.Fatalf("episodes = %+v, err = %v; want non-nil empty, nil", episodes, err)
		}
		afterSearch, afterAiring := counts()
		if afterSearch != beforeSearch+1 || afterAiring != beforeAiring {
			t.Fatalf("unmatched title calls = search %d->%d airing %d->%d", beforeSearch, afterSearch, beforeAiring, afterAiring)
		}
	})

	t.Run("adult entries only", func(t *testing.T) {
		mu.Lock()
		airingBody = `{"data":{"Page":{"pageInfo":{"hasNextPage":false},"airingSchedules":[` +
			`{"airingAt":1799000000,"episode":1,"media":{"id":23,"title":{"english":"Adult"},"isAdult":true}}]}}}`
		mu.Unlock()
		defer func() {
			mu.Lock()
			airingBody = ""
			mu.Unlock()
		}()
		episodes, err := client.ScheduleEpisodes(context.Background(), []catalog.ScheduleShow{{MediaID: "anilist:23"}}, from, to)
		if err != nil || episodes == nil || len(episodes) != 0 {
			t.Fatalf("adult-only episodes = %+v, err = %v; want non-nil empty, nil", episodes, err)
		}
	})

	t.Run("empty base url", func(t *testing.T) {
		_, err := New("", Options{}, nil).ScheduleEpisodes(context.Background(), []catalog.ScheduleShow{{MediaID: "anilist:20"}}, from, to)
		if err == nil || !strings.Contains(err.Error(), "AniList: base_url не задан") {
			t.Fatalf("err = %v, want base_url error", err)
		}
	})
}

func TestScheduleEpisodesErrors(t *testing.T) {
	from := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	to := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	directShow := []catalog.ScheduleShow{{MediaID: "anilist:20"}}
	titleShow := []catalog.ScheduleShow{{Title: "Broken"}}

	t.Run("graphql error on airing schedules", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"data":null,"errors":[{"message":"Rate limit exceeded"}]}`))
		}))
		defer server.Close()
		_, err := New(server.URL, Options{}, server.Client()).ScheduleEpisodes(context.Background(), directShow, from, to)
		if err == nil || !strings.Contains(err.Error(), "AniList") || !strings.Contains(err.Error(), "GraphQL") ||
			!strings.Contains(err.Error(), "Rate limit exceeded") {
			t.Fatalf("err = %v, want AniList GraphQL error", err)
		}
	})

	t.Run("graphql error on title search", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"data":null,"errors":[{"message":"Search rejected"}]}`))
		}))
		defer server.Close()
		_, err := New(server.URL, Options{}, server.Client()).ScheduleEpisodes(context.Background(), titleShow, from, to)
		if err == nil || !strings.Contains(err.Error(), "AniList") || !strings.Contains(err.Error(), "GraphQL") ||
			!strings.Contains(err.Error(), "Search rejected") {
			t.Fatalf("err = %v, want AniList GraphQL error", err)
		}
	})

	t.Run("http errors", func(t *testing.T) {
		for _, status := range []int{http.StatusTooManyRequests, http.StatusInternalServerError} {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
			}))
			_, err := New(server.URL, Options{}, server.Client()).ScheduleEpisodes(context.Background(), directShow, from, to)
			server.Close()
			if err == nil || !strings.Contains(err.Error(), "AniList") || !strings.Contains(err.Error(), strconv.Itoa(status)) {
				t.Fatalf("status %d err = %v", status, err)
			}
			if status == http.StatusTooManyRequests && !strings.Contains(err.Error(), "лимит") {
				t.Fatalf("429 error should mention limit: %v", err)
			}
		}
	})

	t.Run("invalid json", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`not json`))
		}))
		defer server.Close()
		_, err := New(server.URL, Options{}, server.Client()).ScheduleEpisodes(context.Background(), directShow, from, to)
		if err == nil || !strings.Contains(err.Error(), "AniList") || !strings.Contains(err.Error(), "JSON") {
			t.Fatalf("err = %v, want AniList JSON error", err)
		}
	})

	t.Run("title search failure tolerated when direct id resolves", func(t *testing.T) {
		var airingCalled atomic.Bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			req := decodeScheduleRequest(t, r)
			if strings.Contains(req.Query, "media(search:") {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			airingCalled.Store(true)
			writeAiringResponse(t, w, false, nil)
		}))
		defer server.Close()
		episodes, err := New(server.URL, Options{}, server.Client()).ScheduleEpisodes(context.Background(),
			[]catalog.ScheduleShow{{MediaID: "anilist:20"}, {Title: "Broken"}}, from, to)
		if err != nil {
			t.Fatalf("partial ScheduleEpisodes: %v", err)
		}
		if !airingCalled.Load() {
			t.Fatal("airing schedules were not queried")
		}
		if episodes == nil || len(episodes) != 0 {
			t.Fatalf("episodes = %+v, want non-nil empty slice", episodes)
		}
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestScheduleEpisodesNetworkErrors(t *testing.T) {
	from := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	to := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	shows := []catalog.ScheduleShow{{MediaID: "anilist:20"}}

	t.Run("sanitized transport error", func(t *testing.T) {
		client := New("https://graphql.anilist.co", Options{}, &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return nil, &url.Error{
					Op:  "Post",
					URL: "https://graphql.anilist.co/?token=topsecret-token&x=1",
					Err: errors.New("dial tcp: lookup graphql.anilist.co?api_key=SUPERSECRET failed"),
				}
			}),
		})
		_, err := client.ScheduleEpisodes(context.Background(), shows, from, to)
		if err == nil || !strings.Contains(err.Error(), "AniList") || !strings.Contains(err.Error(), "запрос не выполнен") {
			t.Fatalf("err = %v, want AniList network error", err)
		}
		for _, leaked := range []string{"topsecret-token", "SUPERSECRET", "api_key=", "token="} {
			if strings.Contains(err.Error(), leaked) {
				t.Fatalf("error leaked %q: %q", leaked, err.Error())
			}
		}
	})

	t.Run("context canceled", func(t *testing.T) {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			writeAiringResponse(t, w, false, nil)
		}))
		defer server.Close()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := New(server.URL, Options{}, server.Client()).ScheduleEpisodes(ctx, shows, from, to)
		if err == nil || !strings.Contains(err.Error(), "AniList") || !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want AniList context canceled error", err)
		}
		if calls.Load() != 0 {
			t.Fatalf("server calls = %d, want 0", calls.Load())
		}
	})
}

func TestScheduleEpisodesPaginatesAndBatchesMediaIDs(t *testing.T) {
	from := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	to := time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)
	t1 := time.Date(2027, 1, 2, 5, 0, 0, 0, time.UTC).Unix()
	t2 := time.Date(2027, 1, 2, 6, 0, 0, 0, time.UTC).Unix()
	t3 := time.Date(2027, 1, 3, 7, 0, 0, 0, time.UTC).Unix()
	type airingCall struct {
		ids     []int
		page    int
		perPage int
	}
	var mu sync.Mutex
	var calls []airingCall
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := decodeScheduleRequest(t, r)
		if !strings.Contains(req.Query, "airingSchedules") {
			t.Errorf("unexpected GraphQL query: %s", req.Query)
			return
		}
		mu.Lock()
		calls = append(calls, airingCall{ids: append([]int{}, req.Variables.IDs...), page: req.Variables.Page, perPage: req.Variables.PerPage})
		mu.Unlock()
		if len(req.Variables.IDs) == 0 {
			t.Errorf("empty media id list")
			return
		}
		firstID := req.Variables.IDs[0]
		switch {
		case firstID == 1 && req.Variables.Page == 1:
			writeAiringResponse(t, w, true, []string{
				fmt.Sprintf(`{"airingAt":%d,"episode":1,"media":{"id":1,"title":{"english":"Batch One"},"isAdult":false}}`, t1),
			})
		case firstID == 1 && req.Variables.Page == 2:
			writeAiringResponse(t, w, false, []string{
				fmt.Sprintf(`{"airingAt":%d,"episode":2,"media":{"id":50,"title":{"english":"Batch Fifty"},"isAdult":false}}`, t2),
			})
		case firstID == 51 && req.Variables.Page == 1:
			writeAiringResponse(t, w, false, []string{
				fmt.Sprintf(`{"airingAt":%d,"episode":1,"media":{"id":60,"title":{"english":"Batch Sixty"},"isAdult":false}}`, t3),
			})
		default:
			t.Errorf("unexpected airing request ids=%v page=%d", req.Variables.IDs, req.Variables.Page)
		}
	}))
	defer server.Close()

	shows := make([]catalog.ScheduleShow, 0, 60)
	for id := 60; id >= 1; id-- {
		shows = append(shows, catalog.ScheduleShow{MediaID: "anilist:" + strconv.Itoa(id)})
	}
	episodes, err := New(server.URL, Options{}, server.Client()).ScheduleEpisodes(context.Background(), shows, from, to)
	if err != nil {
		t.Fatalf("ScheduleEpisodes: %v", err)
	}
	if len(calls) != 3 {
		t.Fatalf("airing calls = %d, want 3: %+v", len(calls), calls)
	}
	if len(calls[0].ids) != 50 || calls[0].ids[0] != 1 || calls[0].ids[49] != 50 || calls[0].page != 1 || calls[0].perPage != 50 {
		t.Fatalf("first batch call wrong: %+v", calls[0])
	}
	if len(calls[1].ids) != 50 || calls[1].page != 2 || calls[1].perPage != 50 {
		t.Fatalf("second page call wrong: %+v", calls[1])
	}
	if len(calls[2].ids) != 10 || calls[2].ids[0] != 51 || calls[2].ids[9] != 60 || calls[2].page != 1 {
		t.Fatalf("second batch call wrong: %+v", calls[2])
	}
	if len(episodes) != 3 {
		t.Fatalf("episodes = %d, want 3: %+v", len(episodes), episodes)
	}
	if episodes[0].MediaID != "anilist:1" || episodes[0].Episode != 1 || episodes[0].Airtime != "05:00" ||
		episodes[1].MediaID != "anilist:50" || episodes[1].Episode != 2 || episodes[1].Airtime != "06:00" ||
		episodes[2].MediaID != "anilist:60" || episodes[2].Episode != 1 || episodes[2].Airtime != "07:00" {
		t.Fatalf("paginated episodes wrong: %+v", episodes)
	}
}

func TestScheduleEpisodesZeroYearRequiresTitleMatch(t *testing.T) {
	from := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	to := from
	var mu sync.Mutex
	var airingIDs []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := decodeScheduleRequest(t, r)
		switch {
		case strings.Contains(req.Query, "media(search:"):
			switch strings.ToLower(strings.TrimSpace(req.Variables.Search)) {
			case "naruto":
				// The first fuzzy hit is unrelated; the second matches exactly.
				_, _ = w.Write([]byte(`{"data":{"Page":{"media":[` +
					`{"id":70,"title":{"english":"Boruto"},"seasonYear":2017,"isAdult":false},` +
					`{"id":71,"title":{"english":"NARUTO"},"seasonYear":2002,"isAdult":false}` +
					`]}}}`))
			case "sword art online":
				_, _ = w.Write([]byte(`{"data":{"Page":{"media":[` +
					`{"id":72,"title":{"english":"Sword Art Online"},"seasonYear":2012,"isAdult":false}` +
					`]}}}`))
			case "дом дракона":
				// Non-anime show: the only hit is an unrelated anime title.
				_, _ = w.Write([]byte(`{"data":{"Page":{"media":[` +
					`{"id":73,"title":{"english":"House of the Dragon"},"seasonYear":2022,"isAdult":false}` +
					`]}}}`))
			default:
				_, _ = w.Write([]byte(`{"data":{"Page":{"media":[]}}}`))
			}
		case strings.Contains(req.Query, "airingSchedules"):
			mu.Lock()
			airingIDs = append([]int{}, req.Variables.IDs...)
			mu.Unlock()
			writeAiringResponse(t, w, false, nil)
		default:
			t.Errorf("unexpected GraphQL query: %s", req.Query)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	client := New(server.URL, Options{}, server.Client())
	episodes, err := client.ScheduleEpisodes(context.Background(), []catalog.ScheduleShow{
		{Title: "Naruto"},
		{Title: "sword art online"},
		{Title: "Дом Дракона"},
	}, from, to)
	if err != nil {
		t.Fatalf("ScheduleEpisodes: %v", err)
	}
	if episodes == nil || len(episodes) != 0 {
		t.Fatalf("episodes = %+v, want non-nil empty slice", episodes)
	}
	mu.Lock()
	got := append([]int{}, airingIDs...)
	mu.Unlock()
	if len(got) != 2 || got[0] != 71 || got[1] != 72 {
		t.Fatalf("airing ids = %v, want [71 72] (fuzzy/unrelated hits skipped)", got)
	}
}

func TestScheduleEpisodesDedupesAndCapsTitleLookups(t *testing.T) {
	from := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	to := from
	var mu sync.Mutex
	searchCount := 0
	var airingIDs []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := decodeScheduleRequest(t, r)
		if strings.Contains(req.Query, "media(search:") {
			mu.Lock()
			searchCount++
			mu.Unlock()
			var n int
			_, _ = fmt.Sscanf(strings.TrimSpace(req.Variables.Search), "Show %d", &n)
			_, _ = w.Write([]byte(fmt.Sprintf(
				`{"data":{"Page":{"media":[{"id":%d,"title":{"english":"Show %d"},"seasonYear":2020,"isAdult":false}]}}}`,
				200+n, n)))
			return
		}
		mu.Lock()
		airingIDs = append([]int{}, req.Variables.IDs...)
		mu.Unlock()
		writeAiringResponse(t, w, false, nil)
	}))
	defer server.Close()

	shows := make([]catalog.ScheduleShow, 0, 16)
	for i := 0; i < 14; i++ {
		shows = append(shows, catalog.ScheduleShow{Title: fmt.Sprintf("Show %d", i), Year: 2020})
	}
	// Same normalized title+year must not trigger a second lookup.
	shows = append(shows,
		catalog.ScheduleShow{Title: "  SHOW 0! ", Year: 2020},
		catalog.ScheduleShow{Title: "show 0", Year: 2020},
	)
	client := New(server.URL, Options{}, server.Client())
	episodes, err := client.ScheduleEpisodes(context.Background(), shows, from, to)
	if err != nil {
		t.Fatalf("ScheduleEpisodes: %v", err)
	}
	if episodes == nil || len(episodes) != 0 {
		t.Fatalf("episodes = %+v, want non-nil empty slice", episodes)
	}
	mu.Lock()
	gotSearches := searchCount
	gotIDs := append([]int{}, airingIDs...)
	mu.Unlock()
	if gotSearches != scheduleMaxTitleLookups {
		t.Fatalf("title searches = %d, want cap %d", gotSearches, scheduleMaxTitleLookups)
	}
	if len(gotIDs) != scheduleMaxTitleLookups {
		t.Fatalf("airing ids = %d, want %d", len(gotIDs), scheduleMaxTitleLookups)
	}
	for i, id := range gotIDs {
		if id != 200+i {
			t.Fatalf("airing ids[%d] = %d, want %d (%v)", i, id, 200+i, gotIDs)
		}
	}
}

func TestNormalizeScheduleTitle(t *testing.T) {
	cases := map[string]string{
		"  Sword Art Online: Alicization! ": "sword art online alicization",
		"NARUTO -ナルト-":                      "naruto ナルト",
		"Матрица: Перезагрузка":             "матрица перезагрузка",
		"   ": "",
	}
	for input, want := range cases {
		if got := normalizeScheduleTitle(input); got != want {
			t.Fatalf("normalizeScheduleTitle(%q) = %q, want %q", input, got, want)
		}
	}
	if scheduleTitleMatches("", catalog.MediaCard{Title: "Naruto"}) {
		t.Fatal("empty title must never match")
	}
	card := catalog.MediaCard{Title: "Sword Art Online", OriginalTitle: "ソードアート・オンライン"}
	if !scheduleTitleMatches("sword art online", card) || !scheduleTitleMatches("ソードアート・オンライン", card) {
		t.Fatal("expected title and original title to match")
	}
	if scheduleTitleMatches("Sword Art Online Alternative", card) {
		t.Fatal("longer title must not match")
	}
}
