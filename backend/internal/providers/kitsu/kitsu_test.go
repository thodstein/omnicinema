package kitsu

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

const fixture = `{
  "data": [
    {
      "id": "47506",
      "type": "anime",
      "attributes": {
        "canonicalTitle": "Gravity Falls Season 2",
        "titles": {"en": "Gravity Falls Season 2", "ja_jp": "グラビティフォールズ"},
        "averageRating": "84.17",
        "ageRating": "PG",
        "startDate": "2014-08-01",
        "subtype": "TV",
        "status": "finished",
        "posterImage": {
          "medium": "https://cdn.example.test/medium47506.jpg",
          "large": "https://cdn.example.test/large47506.jpg",
          "original": "https://cdn.example.test/original47506.jpg"
        },
        "coverImage": {"large": "https://cdn.example.test/cover47506.jpg"},
        "synopsis": "Twins spend the summer with their great-uncle."
      }
    },
    {
      "id": "2",
      "type": "anime",
      "attributes": {
        "canonicalTitle": "Rated R Show",
        "titles": {"en": "Rated R Show", "ja_jp": "アール"},
        "averageRating": "70.0",
        "ageRating": "R",
        "startDate": "2005-01-01",
        "posterImage": {"medium": "https://cdn.example.test/m2.jpg", "large": "https://cdn.example.test/l2.jpg", "original": "https://cdn.example.test/o2.jpg"}
      }
    },
    {
      "id": "3",
      "type": "anime",
      "attributes": {
        "canonicalTitle": "No Rating Show",
        "titles": {"en": "No Rating Show"},
        "averageRating": null,
        "ageRating": null,
        "startDate": null,
        "posterImage": {"medium": null, "large": null, "original": null}
      }
    },
    {
      "id": "4",
      "type": "anime",
      "attributes": {
        "canonicalTitle": null,
        "titles": {"en": "Fallback EN", "ja_jp": "フォールバック"},
        "averageRating": "80.0",
        "ageRating": "pg",
        "startDate": "2020-01-15",
        "posterImage": {
          "medium": "https://cdn.example.test/medium4.jpg",
          "large": "javascript:alert(1)",
          "original": "https://cdn.example.test/original4.jpg"
        }
      }
    },
    {
      "id": "",
      "type": "anime",
      "attributes": {
        "canonicalTitle": "Empty ID",
        "titles": {"en": "Empty ID"},
        "ageRating": "PG"
      }
    },
    {
      "id": "6",
      "type": "anime",
      "attributes": {
        "canonicalTitle": null,
        "titles": {"ja_jp": "ネイティブのみ"},
        "averageRating": null,
        "ageRating": "G",
        "startDate": "2019-04-01",
        "posterImage": {
          "medium": null,
          "large": null,
          "original": "https://cdn.example.test/original6.jpg"
        }
      }
    }
  ],
  "included": [{"type": "categories", "id": "239", "attributes": {"title": "Kids"}}]
}`

func TestNewDefaults(t *testing.T) {
	client := New(" https://example.test/api/edge/ ", Options{}, nil)
	if client.ID() != "kitsu" {
		t.Fatalf("ID = %q", client.ID())
	}
	if cats := client.Categories(); len(cats) != 1 || cats[0] != "doramas" {
		t.Fatalf("Categories = %v", cats)
	}
	if client.baseURL != "https://example.test/api/edge" {
		t.Fatalf("baseURL = %q", client.baseURL)
	}
	if client.category != "doramas" || client.mediaType != "dorama" || client.shelfTitle != "Аниме" {
		t.Fatalf("defaults not applied: %+v", client)
	}
	if client.http == nil {
		t.Fatal("default http client not set")
	}
	if client.filterRatings {
		t.Fatal("filterRatings must be false without AllowedRatings")
	}

	custom := New("", Options{
		ID:             "kitsu_kids",
		Category:       "kids",
		MediaType:      "kids",
		ShelfTitle:     "Детям",
		AllowedRatings: []string{" pg ", "G", "  "},
	}, nil)
	if custom.ID() != "kitsu_kids" {
		t.Fatalf("custom ID = %q", custom.ID())
	}
	if cats := custom.Categories(); len(cats) != 1 || cats[0] != "kids" {
		t.Fatalf("custom Categories = %v", cats)
	}
	if !custom.filterRatings || !custom.allowedRatings["PG"] || !custom.allowedRatings["G"] || len(custom.allowedRatings) != 2 {
		t.Fatalf("allowlist = %v (filter=%v)", custom.allowedRatings, custom.filterRatings)
	}
	if custom.shelfTitle != "Детям" || custom.mediaType != "kids" {
		t.Fatalf("custom options lost: %+v", custom)
	}
}

func TestSearchMappingAndRatingFilter(t *testing.T) {
	var gotMethod, gotPath, gotRawQuery, gotAccept, gotUA string
	var gotQuery url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotRawQuery = r.URL.RawQuery
		gotQuery = r.URL.Query()
		gotAccept = r.Header.Get("Accept")
		gotUA = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()

	client := New(server.URL+"/", Options{AllowedRatings: []string{" pg "}}, server.Client())
	cards, err := client.Search(context.Background(), "  gravity falls  ", 5)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotMethod != http.MethodGet || gotPath != "/anime" {
		t.Fatalf("request = %s %s", gotMethod, gotPath)
	}
	if gotAccept != acceptJSONAPI {
		t.Fatalf("Accept = %q", gotAccept)
	}
	if !strings.Contains(gotUA, "OmniCinema") {
		t.Fatalf("User-Agent = %q", gotUA)
	}
	if gotQuery.Get("filter[text]") != "gravity falls" || gotQuery.Get("page[limit]") != "5" {
		t.Fatalf("query params = %v", gotQuery)
	}
	if gotQuery.Get("filter[categories]") != "kids" || gotQuery.Get("include") != "" {
		t.Fatalf("kids query params missing: %v", gotQuery)
	}
	for _, token := range []string{"filter%5Btext%5D=gravity+falls", "page%5Blimit%5D=5", "filter%5Bcategories%5D=kids"} {
		if !strings.Contains(gotRawQuery, token) {
			t.Fatalf("raw query %q does not contain %q", gotRawQuery, token)
		}
	}

	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2: %+v", len(cards), cards)
	}
	first := cards[0]
	if first.ID != "kitsu:47506" || first.MediaType != "dorama" || first.Category != "doramas" {
		t.Fatalf("unexpected first identity: %+v", first)
	}
	if first.Title != "Gravity Falls Season 2" || first.OriginalTitle != "Gravity Falls Season 2" || first.Year != 2014 {
		t.Fatalf("unexpected first title/year: %+v", first)
	}
	if first.PosterURL != "https://cdn.example.test/large47506.jpg" || first.AgeRating != "PG" {
		t.Fatalf("unexpected first poster/age: %+v", first)
	}
	if first.SourceURL != "" || first.RatingTMDB != 0 || first.RatingKP != 0 {
		t.Fatalf("unexpected first source/ratings: %+v", first)
	}
	if first.Overview != "Twins spend the summer with their great-uncle." {
		t.Fatalf("first overview = %q", first.Overview)
	}
	if math.Abs(first.Rating-8.417) > 1e-9 || first.RatingSource != "kitsu" {
		t.Fatalf("first rating = %v (%q), want 8.417 (kitsu)", first.Rating, first.RatingSource)
	}

	second := cards[1]
	if second.ID != "kitsu:4" || second.Title != "Fallback EN" || second.OriginalTitle != "Fallback EN" {
		t.Fatalf("unexpected fallback card: %+v", second)
	}
	if math.Abs(second.Rating-8.0) > 1e-9 || second.RatingSource != "kitsu" {
		t.Fatalf("fallback rating = %v (%q), want 8.0 (kitsu)", second.Rating, second.RatingSource)
	}
	if second.PosterURL != "https://cdn.example.test/medium4.jpg" {
		t.Fatalf("poster fallback = %q", second.PosterURL)
	}
	if second.AgeRating != "pg" || second.Year != 2020 {
		t.Fatalf("unexpected fallback age/year: %+v", second)
	}
	for _, card := range cards {
		if card.AgeRating == "R" || card.ID == "kitsu:3" || card.ID == "kitsu:6" {
			t.Fatalf("disallowed card leaked: %+v", card)
		}
	}
}

func TestSearchWithoutRatingFilter(t *testing.T) {
	var gotQuery url.Values
	var gotRawQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		gotRawQuery = r.URL.RawQuery
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()

	client := New(server.URL, Options{}, server.Client())
	cards, err := client.Search(context.Background(), "gravity", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotQuery.Get("filter[categories]") != "" || gotQuery.Get("include") != "" {
		t.Fatalf("unexpected kids params without kids mode: %v", gotQuery)
	}
	if strings.Contains(gotRawQuery, "categories") {
		t.Fatalf("raw query must not include categories: %q", gotRawQuery)
	}
	if len(cards) != 5 {
		t.Fatalf("cards = %d, want 5: %+v", len(cards), cards)
	}

	byID := make(map[string]catalog.MediaCard, len(cards))
	for _, card := range cards {
		if card.RatingTMDB != 0 || card.RatingKP != 0 || card.SourceURL != "" {
			t.Fatalf("unexpected rating/source mapping: %+v", card)
		}
		byID[card.ID] = card
	}
	ratedR := byID["kitsu:2"]
	unrated := byID["kitsu:3"]
	native := byID["kitsu:6"]
	if ratedR.AgeRating != "R" || unrated.AgeRating != "" {
		t.Fatalf("age ratings = R:%q unrated:%q", ratedR.AgeRating, unrated.AgeRating)
	}
	if math.Abs(ratedR.Rating-7.0) > 1e-9 || ratedR.RatingSource != "kitsu" {
		t.Fatalf("ratedR rating = %v (%q), want 7.0 (kitsu)", ratedR.Rating, ratedR.RatingSource)
	}
	if unrated.Rating != 0 {
		t.Fatalf("unrated Rating = %v, want 0", unrated.Rating)
	}
	if native.Title != "ネイティブのみ" || native.OriginalTitle != "ネイティブのみ" {
		t.Fatalf("ja_jp fallback title = %+v", native)
	}
	if native.PosterURL != "https://cdn.example.test/original6.jpg" || native.Year != 2019 {
		t.Fatalf("original poster fallback = %+v", native)
	}
	if unrated.Year != 0 || unrated.PosterURL != "" || unrated.Overview != "" {
		t.Fatalf("null fields should map to zero values: %+v", unrated)
	}
	if got := cleanSynopsis("<p>Hello &amp; <b>world</b></p>"); got != "Hello & world" {
		t.Fatalf("cleanSynopsis = %q", got)
	}
}

func TestSearchLimit(t *testing.T) {
	var limits []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limits = append(limits, r.URL.Query().Get("page[limit]"))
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
		{limit: 50, want: "20"},
		{limit: 7, want: "7"},
	} {
		if _, err := client.Search(context.Background(), "gravity", tc.limit); err != nil {
			t.Fatalf("Search(limit=%d): %v", tc.limit, err)
		}
		if got := limits[len(limits)-1]; got != tc.want {
			t.Fatalf("limit %d -> page[limit]=%q, want %q", tc.limit, got, tc.want)
		}
	}

	cards, err := client.Search(context.Background(), "gravity", 1)
	if err != nil {
		t.Fatalf("Search(limit=1): %v", err)
	}
	if len(cards) != 1 || cards[0].ID != "kitsu:47506" {
		t.Fatalf("limit=1 cards = %+v", cards)
	}
	if limits[len(limits)-1] != "1" {
		t.Fatalf("page[limit] = %q, want 1", limits[len(limits)-1])
	}
}

func TestSearchKidsCategoryWithoutAllowlist(t *testing.T) {
	var gotQuery url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()

	client := New(server.URL, Options{ID: "kitsu_kids", Category: "kids", MediaType: "kids", ShelfTitle: "Детям"}, server.Client())
	cards, err := client.Search(context.Background(), "gravity", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotQuery.Get("filter[text]") != "gravity" || gotQuery.Get("filter[categories]") != "kids" || gotQuery.Get("include") != "" {
		t.Fatalf("kids query params = %v", gotQuery)
	}
	if len(cards) != 5 {
		t.Fatalf("cards = %d, want 5 (no allowlist configured)", len(cards))
	}
	if cards[0].Category != "kids" || cards[0].MediaType != "kids" {
		t.Fatalf("kids card identity = %+v", cards[0])
	}
}

func TestSearchEmptyQuery(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()

	_, err := New(server.URL, Options{}, server.Client()).Search(context.Background(), "   ", 5)
	if err == nil || !strings.Contains(err.Error(), "Kitsu") || !strings.Contains(err.Error(), "пустой") {
		t.Fatalf("err = %v, want empty query error", err)
	}
	if calls != 0 {
		t.Fatalf("server calls = %d, want 0", calls)
	}
}

func TestEmptyBaseURL(t *testing.T) {
	client := New("", Options{}, nil)
	if _, err := client.Search(context.Background(), "naruto", 5); err == nil || !strings.Contains(err.Error(), "Kitsu: base_url не задан") {
		t.Fatalf("Search err = %v", err)
	}
	kids := New("   ", Options{Category: "kids"}, nil)
	if _, err := kids.Home(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "Kitsu: base_url не задан") {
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
			if err == nil || !strings.Contains(err.Error(), "Kitsu") || !strings.Contains(err.Error(), strconv.Itoa(status)) {
				t.Fatalf("err = %v, want Kitsu HTTP %d", err, status)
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
	if err == nil || !strings.Contains(err.Error(), "Kitsu") || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("err = %v, want Kitsu JSON error", err)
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
	if err == nil || !strings.Contains(err.Error(), "Kitsu") {
		t.Fatalf("err = %v, want context error", err)
	}
	if calls != 0 {
		t.Fatalf("server calls = %d, want 0", calls)
	}
}

func TestHomeKidsShelf(t *testing.T) {
	var gotQuery url.Values
	var gotRawQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		gotRawQuery = r.URL.RawQuery
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()

	client := New(server.URL, Options{
		ID:             "kitsu_kids",
		Category:       "kids",
		MediaType:      "kids",
		ShelfTitle:     "Детям",
		AllowedRatings: []string{"PG"},
	}, server.Client())
	shelves, err := client.Home(context.Background(), "kids")
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	if gotQuery.Get("filter[categories]") != "kids" || gotQuery.Get("sort") != "-averageRating" ||
		gotQuery.Get("include") != "" || gotQuery.Get("page[limit]") != "20" {
		t.Fatalf("home query params = %v", gotQuery)
	}
	if gotQuery.Get("filter[text]") != "" {
		t.Fatalf("home must not send filter[text]: %v", gotQuery)
	}
	for _, token := range []string{"filter%5Bcategories%5D=kids", "sort=-averageRating", "page%5Blimit%5D=20"} {
		if !strings.Contains(gotRawQuery, token) {
			t.Fatalf("raw query %q does not contain %q", gotRawQuery, token)
		}
	}
	if len(shelves) != 1 {
		t.Fatalf("shelves = %+v, want 1", shelves)
	}
	shelf := shelves[0]
	if shelf.ID != "kids" || shelf.Title != "Детям" {
		t.Fatalf("shelf header = %+v", shelf)
	}
	if len(shelf.Items) != 2 {
		t.Fatalf("shelf items = %d, want 2: %+v", len(shelf.Items), shelf.Items)
	}
	for _, card := range shelf.Items {
		if card.Category != "kids" || card.MediaType != "kids" {
			t.Fatalf("kids card identity = %+v", card)
		}
		if card.AgeRating != "PG" && card.AgeRating != "pg" {
			t.Fatalf("disallowed rating in kids shelf: %+v", card)
		}
	}
}

func TestHomeDefaultShelf(t *testing.T) {
	var gotQuery url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()

	client := New(server.URL, Options{}, server.Client())
	for _, category := range []string{"", "doramas"} {
		shelves, err := client.Home(context.Background(), category)
		if err != nil {
			t.Fatalf("Home(%q): %v", category, err)
		}
		if gotQuery.Get("sort") != "-averageRating" || gotQuery.Get("page[limit]") != "20" {
			t.Fatalf("home query params = %v", gotQuery)
		}
		if gotQuery.Get("filter[categories]") != "" || gotQuery.Get("include") != "" || gotQuery.Get("filter[text]") != "" {
			t.Fatalf("default home must not send kids/text filters: %v", gotQuery)
		}
		if len(shelves) != 1 || shelves[0].ID != "doramas" || shelves[0].Title != "Аниме" {
			t.Fatalf("shelves = %+v", shelves)
		}
		if len(shelves[0].Items) != 5 {
			t.Fatalf("default shelf items = %d, want 5", len(shelves[0].Items))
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

	client := New(server.URL, Options{Category: "kids", AllowedRatings: []string{"PG"}}, server.Client())
	shelves, err := client.Home(context.Background(), "doramas")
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
	t.Run("empty data", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"data":[]}`))
		}))
		defer server.Close()
		shelves, err := New(server.URL, Options{}, server.Client()).Home(context.Background(), "")
		if err != nil || shelves != nil {
			t.Fatalf("shelves = %+v, err = %v; want nil, nil", shelves, err)
		}
	})

	t.Run("filtered to empty", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"data":[{"id":"2","type":"anime","attributes":{"canonicalTitle":"Rated R Show","ageRating":"R"}}]}`))
		}))
		defer server.Close()
		shelves, err := New(server.URL, Options{Category: "kids", AllowedRatings: []string{"PG"}}, server.Client()).Home(context.Background(), "kids")
		if err != nil || shelves != nil {
			t.Fatalf("shelves = %+v, err = %v; want nil, nil", shelves, err)
		}
	})

	t.Run("http error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer server.Close()
		_, err := New(server.URL, Options{}, server.Client()).Home(context.Background(), "")
		if err == nil || !strings.Contains(err.Error(), "Kitsu") || !strings.Contains(err.Error(), "500") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("invalid json", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`not json`))
		}))
		defer server.Close()
		_, err := New(server.URL, Options{}, server.Client()).Home(context.Background(), "")
		if err == nil || !strings.Contains(err.Error(), "Kitsu") || !strings.Contains(err.Error(), "JSON") {
			t.Fatalf("err = %v", err)
		}
	})
}
