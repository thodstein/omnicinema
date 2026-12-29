package anilibria

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const searchFixture = `[
  {"id":3401,"year":2011,"alias":"mahou-shoujo-madoka-magica",
   "name":{"main":"Девочка-волшебница Мадока★Магика","english":"Mahou Shoujo Madoka★Magica"},
   "description":"<p>История о девочках-волшебницах &amp; их выборе</p><br>Вторая строка",
   "genres":["Комедия","Фэнтези"," Комедия "],
   "age_rating":{"label":"16+","is_adult":false},
   "poster":{"src":"/storage/releases/posters/3401/x.jpg","preview":"/storage/releases/posters/3401/p.jpg","optimized":{"src":"/storage/releases/posters/3401/x.webp"}}},
  {"id":100,"year":2020,
   "name":{"main":"","english":"Kids Anime"},
   "age_rating":{"label":" 6+ ","is_adult":false},
   "poster":"https://cdn.example/p100.jpg"},
  {"id":200,"year":2021,"alias":"adult-release",
   "name":{"main":"Adult Release"},
   "age_rating":{"label":"16+","is_adult":true}},
  {"id":300,"year":2022,"alias":"posters-object",
   "name":{"main":"Posters Object"},
   "posters":{"original":"https://cdn.example/orig.png","medium":"https://cdn.example/med.png"}}
]`

func newSearchFixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/app/search/releases" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if !strings.Contains(r.Header.Get("User-Agent"), "OmniCinema") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Query().Get("query") == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(searchFixture))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestSearchMapping(t *testing.T) {
	server := newSearchFixtureServer(t)
	client := New(server.URL, "", Options{}, server.Client())
	if client.ID() != "anilibria" {
		t.Fatalf("ID = %q, want anilibria", client.ID())
	}
	categories := client.Categories()
	if len(categories) != 1 || categories[0] != "doramas" {
		t.Fatalf("Categories = %v, want [doramas]", categories)
	}
	cards, err := client.Search(context.Background(), "madoka", 20)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 4 {
		t.Fatalf("cards = %d, want 4: %+v", len(cards), cards)
	}

	first := cards[0]
	if first.ID != "anilibria:3401" || first.MediaType != "dorama" || first.Category != "doramas" {
		t.Fatalf("unexpected first identity: %+v", first)
	}
	if first.Title != "Девочка-волшебница Мадока★Магика" || first.OriginalTitle != "Mahou Shoujo Madoka★Magica" || first.Year != 2011 {
		t.Fatalf("unexpected first titles: %+v", first)
	}
	if first.AgeRating != "16+" {
		t.Fatalf("AgeRating = %q, want 16+", first.AgeRating)
	}
	if first.PosterURL != server.URL+"/storage/releases/posters/3401/x.jpg" {
		t.Fatalf("PosterURL = %q", first.PosterURL)
	}
	if first.SourceURL != server.URL+"/anime/releases/release/mahou-shoujo-madoka-magica" {
		t.Fatalf("SourceURL = %q", first.SourceURL)
	}
	if first.Overview != "История о девочках-волшебницах & их выборе Вторая строка" {
		t.Fatalf("Overview = %q", first.Overview)
	}
	if len(first.Genres) != 2 || first.Genres[0] != "Комедия" || first.Genres[1] != "Фэнтези" {
		t.Fatalf("Genres = %v, want [Комедия Фэнтези]", first.Genres)
	}

	second := cards[1]
	if second.ID != "anilibria:100" || second.Title != "Kids Anime" || second.OriginalTitle != "Kids Anime" {
		t.Fatalf("unexpected second card: %+v", second)
	}
	if second.AgeRating != "6+" || second.PosterURL != "https://cdn.example/p100.jpg" || second.SourceURL != "" {
		t.Fatalf("unexpected second card fields: %+v", second)
	}
	if second.Overview != "" || second.Genres != nil {
		t.Fatalf("missing description/genres must stay empty: %+v", second)
	}

	third := cards[2]
	if third.ID != "anilibria:200" || third.AgeRating != "18+" || third.PosterURL != "" {
		t.Fatalf("adult release mapping broken: %+v", third)
	}
	if third.SourceURL != server.URL+"/anime/releases/release/adult-release" {
		t.Fatalf("third SourceURL = %q", third.SourceURL)
	}

	fourth := cards[3]
	if fourth.PosterURL != "https://cdn.example/orig.png" || fourth.AgeRating != "" {
		t.Fatalf("posters object mapping broken: %+v", fourth)
	}
}

func TestSearchAllowedRatings(t *testing.T) {
	server := newSearchFixtureServer(t)

	kids := New(server.URL, "anilibria_kids", Options{
		Category:       "kids",
		MediaType:      "anime",
		ShelfTitle:     "Аниме для детей",
		AllowedRatings: []string{" 0+ ", "6+"},
	}, server.Client())
	if kids.ID() != "anilibria_kids" || kids.Categories()[0] != "kids" {
		t.Fatalf("custom provider metadata mismatch: id=%q cats=%v", kids.ID(), kids.Categories())
	}
	cards, err := kids.Search(context.Background(), "madoka", 20)
	if err != nil {
		t.Fatalf("kids Search: %v", err)
	}
	if len(cards) != 1 || cards[0].ID != "anilibria:100" || cards[0].Title != "Kids Anime" {
		t.Fatalf("kids filter = %+v, want only 6+ card", cards)
	}

	teens := New(server.URL, "", Options{AllowedRatings: []string{"16+"}}, server.Client())
	cards, err = teens.Search(context.Background(), "madoka", 20)
	if err != nil {
		t.Fatalf("teens Search: %v", err)
	}
	// Adult release normalized to 18+; unrated release is dropped fail-closed.
	if len(cards) != 1 || cards[0].ID != "anilibria:3401" {
		t.Fatalf("16+ filter = %+v, want only anilibria:3401", cards)
	}
}

func TestSearchLimit(t *testing.T) {
	var builder strings.Builder
	builder.WriteByte('[')
	for i := 1; i <= 60; i++ {
		if i > 1 {
			builder.WriteByte(',')
		}
		fmt.Fprintf(&builder, `{"id":%d,"year":2020,"name":{"main":"Title %d"}}`, i, i)
	}
	builder.WriteByte(']')
	body := builder.String()

	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	client := New(server.URL, "", Options{}, server.Client())

	cards, err := client.Search(context.Background(), "title", 0)
	if err != nil {
		t.Fatalf("Search default: %v", err)
	}
	if len(cards) != 20 {
		t.Fatalf("default limit = %d, want 20", len(cards))
	}
	cards, err = client.Search(context.Background(), "title", 2)
	if err != nil {
		t.Fatalf("Search limit 2: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("limit 2 = %d, want 2", len(cards))
	}
	cards, err = client.Search(context.Background(), "title", 100)
	if err != nil {
		t.Fatalf("Search limit 100: %v", err)
	}
	if len(cards) != 50 {
		t.Fatalf("max limit = %d, want 50", len(cards))
	}
	if requests != 3 {
		t.Fatalf("requests = %d, want 3", requests)
	}
}

func TestSearchEmptyQueryAndBaseURL(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte(`[]`))
	}))
	defer server.Close()

	client := New(server.URL, "", Options{}, server.Client())
	if _, err := client.Search(context.Background(), "   ", 5); err == nil || !strings.Contains(err.Error(), "AniLibria") || !strings.Contains(err.Error(), "пуст") {
		t.Fatalf("empty query error = %v", err)
	}
	noBase := New("   ", "", Options{}, server.Client())
	if _, err := noBase.Search(context.Background(), "naruto", 5); err == nil || err.Error() != "AniLibria: base_url не задан" {
		t.Fatalf("empty base Search error = %v", err)
	}
	if _, err := noBase.Home(context.Background(), ""); err == nil || err.Error() != "AniLibria: base_url не задан" {
		t.Fatalf("empty base Home error = %v", err)
	}
	if requests != 0 {
		t.Fatalf("unexpected network calls: %d", requests)
	}
}

func TestDescriptionAndGenresFlexibleShapes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[
			{"id":1,"name":{"main":"Строковые жанры"},"description":["Первая строка","Вторая строка"],"genres":"Комедия, Фэнтези; Комедия"},
			{"id":2,"name":{"main":"Объектные жанры"},"genres":[{"name":"Драма"},{"title":"Триллер"},{"description":""},123],"description":{"unexpected":true}},
			{"id":3,"name":{"main":"Без описания"},"genres":null,"description":null}
		]`))
	}))
	defer server.Close()
	client := New(server.URL, "", Options{}, server.Client())
	cards, err := client.Search(context.Background(), "q", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 3 {
		t.Fatalf("cards = %d, want 3: %+v", len(cards), cards)
	}
	if cards[0].Overview != "Первая строка Вторая строка" {
		t.Fatalf("array description = %q", cards[0].Overview)
	}
	if len(cards[0].Genres) != 2 || cards[0].Genres[0] != "Комедия" || cards[0].Genres[1] != "Фэнтези" {
		t.Fatalf("string genres = %v", cards[0].Genres)
	}
	if cards[1].Overview != "" {
		t.Fatalf("object description must be ignored: %q", cards[1].Overview)
	}
	if len(cards[1].Genres) != 2 || cards[1].Genres[0] != "Драма" || cards[1].Genres[1] != "Триллер" {
		t.Fatalf("object genres = %v", cards[1].Genres)
	}
	if cards[2].Overview != "" || cards[2].Genres != nil {
		t.Fatalf("null fields = %+v", cards[2])
	}
}

func TestSearchEnvelopeFormats(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		wantID  string
		wantTtl string
	}{
		{
			name:    "data object",
			body:    `{"data":[{"id":11,"name":{"main":"Первый"}}]}`,
			wantID:  "anilibria:11",
			wantTtl: "Первый",
		},
		{
			name:    "content object with BOM",
			body:    "\xEF\xBB\xBF" + `{"content":[{"id":22,"name":{"main":"Второй"}}]}`,
			wantID:  "anilibria:22",
			wantTtl: "Второй",
		},
		{
			name:    "plain array",
			body:    `[{"id":33,"name":{"main":"Третий"}}]`,
			wantID:  "anilibria:33",
			wantTtl: "Третий",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client := New(server.URL, "", Options{}, server.Client())
			cards, err := client.Search(context.Background(), "q", 5)
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			if len(cards) != 1 || cards[0].ID != tc.wantID || cards[0].Title != tc.wantTtl {
				t.Fatalf("cards = %+v", cards)
			}
		})
	}
}

func TestSearchHTTPAndJSONErrors(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		body       string
		wantSubstr []string
	}{
		{name: "500", status: http.StatusInternalServerError, body: "boom", wantSubstr: []string{"AniLibria", "500"}},
		{name: "503", status: http.StatusServiceUnavailable, body: "down", wantSubstr: []string{"AniLibria", "503", "недоступен"}},
		{name: "429", status: http.StatusTooManyRequests, body: "slow down", wantSubstr: []string{"AniLibria", "429", "лимит"}},
		{name: "broken json", status: http.StatusOK, body: `{not json`, wantSubstr: []string{"AniLibria", "разбор"}},
		{name: "html instead of json", status: http.StatusOK, body: `<html>error</html>`, wantSubstr: []string{"AniLibria"}},
		{name: "empty body", status: http.StatusOK, body: "  ", wantSubstr: []string{"AniLibria", "пуст"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client := New(server.URL, "", Options{}, server.Client())
			_, err := client.Search(context.Background(), "q", 5)
			if err == nil {
				t.Fatal("expected error")
			}
			for _, want := range tc.wantSubstr {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q does not contain %q", err.Error(), want)
				}
			}
		})
	}
}

func TestSearchContextCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer server.Close()
	client := New(server.URL, "", Options{}, server.Client())

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Search(canceled, "q", 5); err == nil || !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "AniLibria") {
		t.Fatalf("canceled error = %v", err)
	}

	timed, stop := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer stop()
	if _, err := client.Search(timed, "q", 5); err == nil || !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "AniLibria") {
		t.Fatalf("timeout error = %v", err)
	}
}

func TestHomeShelfAndParams(t *testing.T) {
	var lastQuery url.Values
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/anime/catalog/releases" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		requests++
		lastQuery = r.URL.Query()
		_, _ = w.Write([]byte(`{
			"data":[
				{"id":10,"year":2023,"alias":"catalog-one","name":{"main":"Каталог 1","english":"Catalog One"},"age_rating":{"label":"6+","is_adult":false},"poster":{"src":"/storage/10.jpg"}},
				{"id":11,"year":2024,"name":{"main":"Каталог 2"},"age_rating":{"label":"16+","is_adult":false}}
			],
			"meta":{"pagination":{"total":2,"count":2,"per_page":24,"current_page":1}}
		}`))
	}))
	defer server.Close()

	client := New(server.URL, "", Options{
		Category:   "doramas",
		MediaType:  "dorama",
		ShelfTitle: "Аниме",
		Genre:      "8",
	}, server.Client())
	shelves, err := client.Home(context.Background(), "")
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	if len(shelves) != 1 {
		t.Fatalf("shelves = %d, want 1: %+v", len(shelves), shelves)
	}
	shelf := shelves[0]
	if shelf.ID != "doramas" || shelf.Title != "Аниме" || len(shelf.Items) != 2 {
		t.Fatalf("unexpected shelf: %+v", shelf)
	}
	first := shelf.Items[0]
	if first.ID != "anilibria:10" || first.Title != "Каталог 1" || first.OriginalTitle != "Catalog One" || first.PosterURL != server.URL+"/storage/10.jpg" {
		t.Fatalf("unexpected catalog card: %+v", first)
	}
	if lastQuery.Get("page") != "1" || lastQuery.Get("limit") != "24" || lastQuery.Get("f[genres]") != "8" {
		t.Fatalf("catalog query = %v", lastQuery)
	}
	if requests != 1 {
		t.Fatalf("requests = %d, want 1", requests)
	}

	// Matching explicit category works too.
	if shelves, err = client.Home(context.Background(), "doramas"); err != nil || len(shelves) != 1 {
		t.Fatalf("Home(doramas) = %+v, err=%v", shelves, err)
	}
	if requests != 2 {
		t.Fatalf("requests = %d, want 2", requests)
	}

	// Foreign category is ignored without a network call.
	if shelves, err = client.Home(context.Background(), "movies"); err != nil || shelves != nil {
		t.Fatalf("Home(movies) = %+v, err=%v", shelves, err)
	}
	if requests != 2 {
		t.Fatalf("foreign category triggered request: %d", requests)
	}

	// Default shelf title and no genre filter.
	defaultClient := New(server.URL, "", Options{}, server.Client())
	shelves, err = defaultClient.Home(context.Background(), "")
	if err != nil {
		t.Fatalf("default Home: %v", err)
	}
	if len(shelves) != 1 || shelves[0].Title != "Аниме" || shelves[0].ID != "doramas" {
		t.Fatalf("default shelf = %+v", shelves)
	}
	if lastQuery.Get("f[genres]") != "" || strings.Contains(lastQuery.Encode(), "genres") {
		t.Fatalf("unexpected genre filter in default query: %v", lastQuery)
	}
}

func TestHomeEmptyAndErrors(t *testing.T) {
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[],"meta":{}}`))
	}))
	defer empty.Close()
	client := New(empty.URL, "", Options{}, empty.Client())
	if shelves, err := client.Home(context.Background(), ""); err != nil || shelves != nil {
		t.Fatalf("empty Home = %+v, err=%v", shelves, err)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failing.Close()
	failClient := New(failing.URL, "", Options{}, failing.Client())
	if _, err := failClient.Home(context.Background(), "doramas"); err == nil || !strings.Contains(err.Error(), "AniLibria") || !strings.Contains(err.Error(), "500") {
		t.Fatalf("Home error = %v", err)
	}

	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<!DOCTYPE html><html></html>`))
	}))
	defer broken.Close()
	brokenClient := New(broken.URL, "", Options{}, broken.Client())
	if _, err := brokenClient.Home(context.Background(), "doramas"); err == nil || !strings.Contains(err.Error(), "AniLibria") {
		t.Fatalf("broken Home error = %v", err)
	}
}
