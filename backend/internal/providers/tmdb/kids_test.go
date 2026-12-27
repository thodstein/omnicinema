package tmdb

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestKidsSearchFiltersByCertificationAndGenres(t *testing.T) {
	var mu sync.Mutex
	detailCalls := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("api_key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if got := q.Get("language"); got != "ru-RU" {
			t.Errorf("language = %q", got)
		}
		if got := q.Get("include_adult"); got != "false" {
			t.Errorf("include_adult = %q", got)
		}
		mu.Lock()
		if strings.HasPrefix(r.URL.Path, "/movie/") || strings.HasPrefix(r.URL.Path, "/tv/") {
			detailCalls[r.URL.Path]++
		}
		mu.Unlock()
		switch r.URL.Path {
		case "/search/multi":
			if got := q.Get("query"); got != "сказка" {
				t.Errorf("query = %q", got)
			}
			_, _ = w.Write([]byte(`{"results":[
				{"id":101,"media_type":"movie","title":"Котёнок","original_title":"Kitten","release_date":"2022-04-01","vote_average":7.5,"poster_path":"/k.jpg","backdrop_path":"/kb.jpg","adult":false,"genre_ids":[16]},
				{"id":102,"media_type":"movie","title":"Страшилка","release_date":"2022-05-01","adult":false,"genre_ids":[16]},
				{"id":103,"media_type":"movie","title":"Не тот жанр","release_date":"2022-06-01","adult":false,"genre_ids":[27]},
				{"id":104,"media_type":"movie","title":"Без рейтинга","release_date":"2022-07-01","adult":false,"genre_ids":[10751]},
				{"id":201,"media_type":"tv","name":"Мультик","original_name":"Cartoon","first_air_date":"2023-01-05","vote_average":8.1,"poster_path":"/m.jpg","adult":false,"genre_ids":[10751]},
				{"id":202,"media_type":"tv","name":"Хоррор","first_air_date":"2023-02-05","adult":false,"genre_ids":[16]},
				{"id":203,"media_type":"tv","name":"Пустой","first_air_date":"2023-03-05","adult":false,"genre_ids":[16]},
				{"id":204,"media_type":"tv","name":"Без жанров","first_air_date":"2023-04-05","adult":false},
				{"id":205,"media_type":"tv","name":"Рейтинг RU","first_air_date":"2023-05-05","adult":false,"genre_ids":[16]},
				{"id":666,"media_type":"movie","title":"Adult film","adult":true,"genre_ids":[16]},
				{"id":999,"media_type":"person","name":"Актёр"}
			]}`))
		case "/movie/101/release_dates":
			_, _ = w.Write([]byte(`{"results":[
				{"iso_3166_1":"RU","release_dates":[{"certification":"6+"}]},
				{"iso_3166_1":"US","release_dates":[{"certification":"PG"}]}
			]}`))
		case "/movie/102/release_dates":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"R"}]}]}`))
		case "/movie/104/release_dates":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"   "}]}]}`))
		case "/tv/201/content_ratings":
			_, _ = w.Write([]byte(`{"results":[
				{"iso_3166_1":"RU","rating":"16+"},
				{"iso_3166_1":"US","rating":"TV-Y7"}
			]}`))
		case "/tv/202/content_ratings":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","rating":"TV-MA"}]}`))
		case "/tv/203/content_ratings":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","rating":""}]}`))
		case "/tv/205/content_ratings":
			_, _ = w.Write([]byte(`{"results":[
				{"iso_3166_1":"US","rating":""},
				{"iso_3166_1":"RU","rating":"6+"}
			]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := NewKids(server.URL, "test-key", "ru-RU",
		[]string{"0+", "6+", "G", "PG", "TV-Y", "TV-Y7", "TV-G"}, []int{16, 10751}, server.Client())
	if client.ID() != "tmdb_kids" {
		t.Fatalf("ID = %q", client.ID())
	}
	if cats := client.Categories(); len(cats) != 1 || cats[0] != "kids" {
		t.Fatalf("Categories = %v", cats)
	}

	cards, err := client.Search(context.Background(), "сказка", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 3 {
		t.Fatalf("expected 3 kids cards, got %d: %+v", len(cards), cards)
	}

	movie := cards[0]
	if movie.ID != "tmdb:101" || movie.TMDBID == nil || *movie.TMDBID != 101 ||
		movie.MediaType != "movie" || movie.Category != "kids" ||
		movie.Title != "Котёнок" || movie.OriginalTitle != "Kitten" || movie.Year != 2022 ||
		movie.RatingTMDB != 7.5 || movie.AgeRating != "PG" {
		t.Fatalf("unexpected movie card: %+v", movie)
	}
	if movie.PosterURL != "https://image.tmdb.org/t/p/w500/k.jpg" ||
		movie.BackdropURL != "https://image.tmdb.org/t/p/w1280/kb.jpg" {
		t.Fatalf("unexpected image urls: %+v", movie)
	}
	series := cards[1]
	if series.ID != "tmdb:201" || series.TMDBID == nil || *series.TMDBID != 201 ||
		series.MediaType != "series" || series.Category != "kids" ||
		series.Title != "Мультик" || series.OriginalTitle != "Cartoon" || series.Year != 2023 ||
		series.RatingTMDB != 8.1 || series.AgeRating != "TV-Y7" {
		t.Fatalf("unexpected series card: %+v", series)
	}
	if series.PosterURL != "https://image.tmdb.org/t/p/w500/m.jpg" {
		t.Fatalf("unexpected series poster: %+v", series)
	}
	if cards[2].ID != "tmdb:205" || cards[2].AgeRating != "6+" || cards[2].MediaType != "series" {
		t.Fatalf("unexpected RU fallback card: %+v", cards[2])
	}

	mu.Lock()
	defer mu.Unlock()
	for _, path := range []string{
		"/movie/101/release_dates",
		"/movie/102/release_dates",
		"/movie/104/release_dates",
		"/tv/201/content_ratings",
		"/tv/202/content_ratings",
		"/tv/203/content_ratings",
		"/tv/205/content_ratings",
	} {
		if detailCalls[path] != 1 {
			t.Errorf("detail %s calls = %d, want 1", path, detailCalls[path])
		}
	}
	for _, path := range []string{
		"/movie/103/release_dates",
		"/movie/666/release_dates",
		"/tv/204/content_ratings",
	} {
		if detailCalls[path] != 0 {
			t.Errorf("detail %s must be skipped, got %d calls", path, detailCalls[path])
		}
	}
	total := 0
	for _, n := range detailCalls {
		total += n
	}
	if total != 7 {
		t.Fatalf("total detail calls = %d, want 7", total)
	}
}

func TestKidsSearchLimitOrderAndDetailCap(t *testing.T) {
	order := []int{7, 3, 12, 1, 15, 9, 2, 14, 5, 11, 4, 13, 6, 10, 8}
	var mu sync.Mutex
	detailCounts := map[string]int{}
	var totalDetails int

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("api_key") != "test-key" || q.Get("include_adult") != "false" || q.Get("language") != "ru-RU" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/search/multi":
			var sb strings.Builder
			sb.WriteString(`{"results":[`)
			for i, id := range order {
				if i > 0 {
					sb.WriteString(",")
				}
				fmt.Fprintf(&sb, `{"id":%d,"media_type":"movie","title":"Мульт %d","release_date":"2020-01-01","vote_average":7,"poster_path":"/%d.jpg","adult":false,"genre_ids":[16]}`, id, id, id)
			}
			sb.WriteString(`]}`)
			_, _ = w.Write([]byte(sb.String()))
		case strings.HasPrefix(r.URL.Path, "/movie/") && strings.HasSuffix(r.URL.Path, "/release_dates"):
			mu.Lock()
			detailCounts[r.URL.Path]++
			totalDetails++
			mu.Unlock()
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"pg"}]}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := NewKids(server.URL, "test-key", "ru-RU", []string{"PG"}, []int{16}, server.Client())

	cards, err := client.Search(context.Background(), "мульт", 2)
	if err != nil {
		t.Fatalf("Search limit 2: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("expected limit 2, got %d", len(cards))
	}
	if cards[0].TMDBID == nil || *cards[0].TMDBID != order[0] || cards[1].TMDBID == nil || *cards[1].TMDBID != order[1] {
		t.Fatalf("search ranking order broken: %+v", cards)
	}
	if cards[0].AgeRating != "PG" {
		t.Fatalf("age rating must be normalized to PG, got %q", cards[0].AgeRating)
	}

	mu.Lock()
	if totalDetails != kidsDetailLimit {
		t.Errorf("detail requests = %d, want cap %d", totalDetails, kidsDetailLimit)
	}
	for i, id := range order {
		path := fmt.Sprintf("/movie/%d/release_dates", id)
		if i < kidsDetailLimit {
			if detailCounts[path] != 1 {
				t.Errorf("expected detail request for %s", path)
			}
		} else if detailCounts[path] != 0 {
			t.Errorf("detail request for %s exceeds cap", path)
		}
	}
	detailCounts = map[string]int{}
	totalDetails = 0
	mu.Unlock()

	all, err := client.Search(context.Background(), "мульт", 0)
	if err != nil {
		t.Fatalf("Search unlimited: %v", err)
	}
	if len(all) != kidsDetailLimit {
		t.Fatalf("expected %d cards without limit, got %d", kidsDetailLimit, len(all))
	}
	if all[0].TMDBID == nil || *all[0].TMDBID != order[0] ||
		all[len(all)-1].TMDBID == nil || *all[len(all)-1].TMDBID != order[kidsDetailLimit-1] {
		t.Fatalf("order broken: first=%+v last=%+v", all[0], all[len(all)-1])
	}
	mu.Lock()
	if totalDetails != kidsDetailLimit {
		t.Errorf("second call detail requests = %d, want %d", totalDetails, kidsDetailLimit)
	}
	mu.Unlock()
}

func TestKidsCertificationsFailClosed(t *testing.T) {
	movie := NewKids("https://tmdb.example", "key", "ru-RU", nil, nil, nil)
	if got := ExtractMovieCertification(MovieReleaseDates{Results: []MovieReleaseCountry{
		{Country: "CA", ReleaseDates: []MovieRelease{{Certification: "G"}}},
		{Country: "AU", ReleaseDates: []MovieRelease{{Certification: "PG"}}},
	}}); got != "" {
		t.Fatalf("non-US/RU movie cert must be ignored, got %q", got)
	}
	if got := ExtractMovieCertification(MovieReleaseDates{Results: []MovieReleaseCountry{
		{Country: "RU", ReleaseDates: []MovieRelease{{Certification: "6+"}}},
	}}); got != "6+" {
		t.Fatalf("RU movie cert = %q, want 6+", got)
	}
	if got := ExtractTVCertification(TVContentRatings{Results: []TVCertification{
		{Country: "CA", Rating: "G"},
		{Country: "AU", Rating: "PG"},
	}}); got != "" {
		t.Fatalf("non-US/RU TV cert must be ignored, got %q", got)
	}
	if !movie.ratingAllowed("movie", "PG") || !movie.ratingAllowed("movie", "6+") || movie.ratingAllowed("movie", "TV-Y7") {
		t.Fatal("movie certification matrix wrong")
	}
	if !movie.ratingAllowed("tv", "TV-Y7") || !movie.ratingAllowed("tv", "0+") || movie.ratingAllowed("tv", "PG") || movie.ratingAllowed("tv", "G") {
		t.Fatal("TV certification matrix must reject plain G/PG (fail closed)")
	}
}

func TestKidsSearchPartialDetailFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/search/multi":
			_, _ = w.Write([]byte(`{"results":[
				{"id":1,"media_type":"movie","title":"Ошибка","genre_ids":[16]},
				{"id":2,"media_type":"movie","title":"Успех","genre_ids":[16]},
				{"id":3,"media_type":"movie","title":"Взрослый рейтинг","genre_ids":[16]}
			]}`))
		case "/movie/1/release_dates":
			w.WriteHeader(http.StatusInternalServerError)
		case "/movie/2/release_dates":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"PG"}]}]}`))
		case "/movie/3/release_dates":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"R"}]}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := NewKids(server.URL, "test-key", "ru-RU", nil, []int{16}, server.Client())
	cards, err := client.Search(context.Background(), "фильм", 10)
	if err != nil {
		t.Fatalf("partial detail failure must not fail Search: %v", err)
	}
	if len(cards) != 1 || cards[0].ID != "tmdb:2" || cards[0].AgeRating != "PG" || cards[0].Category != "kids" {
		t.Fatalf("unexpected cards after partial failure: %+v", cards)
	}
}

func TestKidsHomeShelfAndDiscoverParams(t *testing.T) {
	var mu sync.Mutex
	requestCounts := map[string]int{}
	totalRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("api_key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if got := q.Get("language"); got != "ru-RU" {
			t.Errorf("language = %q", got)
		}
		if got := q.Get("include_adult"); got != "false" {
			t.Errorf("include_adult = %q", got)
		}
		mu.Lock()
		requestCounts[r.URL.Path]++
		totalRequests++
		mu.Unlock()
		switch r.URL.Path {
		case "/discover/movie":
			if got := q.Get("with_genres"); got != "16|10751" {
				t.Errorf("movie with_genres = %q", got)
			}
			if got := q.Get("certification_country"); got != "US" {
				t.Errorf("movie certification_country = %q", got)
			}
			if got := q.Get("certification.lte"); got != "PG" {
				t.Errorf("movie certification.lte = %q", got)
			}
			if got := q.Get("region"); got != "US" {
				t.Errorf("movie region = %q", got)
			}
			if got := q.Get("sort_by"); got != "popularity.desc" {
				t.Errorf("movie sort_by = %q", got)
			}
			_, _ = w.Write([]byte(`{"results":[
				{"id":301,"title":"Добрый мульт","original_title":"Good Toon","release_date":"2024-01-01","vote_average":8,"poster_path":"/301.jpg","adult":false,"genre_ids":[16]},
				{"id":302,"title":"Боевик","release_date":"2024-02-01","adult":false,"genre_ids":[28]},
				{"id":303,"title":"Семейный","release_date":"2024-03-01","adult":false,"genre_ids":[10751]},
				{"id":304,"title":"Adult","release_date":"2024-04-01","adult":true,"genre_ids":[16]},
				{"id":305,"title":"Без рейтинга","release_date":"2024-05-01","adult":false,"genre_ids":[16]}
			]}`))
		case "/discover/tv":
			if got := q.Get("with_genres"); got != "16|10751" {
				t.Errorf("tv with_genres = %q", got)
			}
			if got := q.Get("certification_country"); got != "" {
				t.Errorf("tv certification_country must not be sent (undocumented): %q", got)
			}
			if got := q.Get("certification.lte"); got != "" {
				t.Errorf("tv certification.lte must not be sent (undocumented): %q", got)
			}
			if got := q.Get("sort_by"); got != "popularity.desc" {
				t.Errorf("tv sort_by = %q", got)
			}
			_, _ = w.Write([]byte(`{"results":[
				{"id":401,"name":"Детский сериал","original_name":"Kids Show","first_air_date":"2024-06-01","vote_average":7,"poster_path":"/401.jpg","adult":false,"genre_ids":[16]},
				{"id":402,"name":"Взрослый сериал","first_air_date":"2024-07-01","adult":false,"genre_ids":[10751]},
				{"id":403,"name":"Общий сериал","first_air_date":"2024-08-01","adult":false,"genre_ids":[16]}
			]}`))
		case "/movie/301/release_dates":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"PG"}]}]}`))
		case "/movie/302/release_dates":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"R"}]}]}`))
		case "/movie/303/release_dates":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"G"}]}]}`))
		case "/movie/305/release_dates":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","release_dates":[{"certification":""}]}]}`))
		case "/tv/401/content_ratings":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","rating":"TV-Y"}]}`))
		case "/tv/402/content_ratings":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","rating":"TV-MA"}]}`))
		case "/tv/403/content_ratings":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","rating":"TV-G"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := NewKids(server.URL, "test-key", "ru-RU",
		[]string{"0+", "6+", "G", "PG", "TV-Y", "TV-Y7", "TV-G"}, []int{16, 10751}, server.Client())

	shelves, err := client.Home(context.Background(), "kids")
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	if len(shelves) != 1 || shelves[0].ID != "kids" || shelves[0].Title != "Детям" {
		t.Fatalf("unexpected shelves: %+v", shelves)
	}
	items := shelves[0].Items
	wantIDs := []string{"tmdb:301", "tmdb:303", "tmdb:401", "tmdb:403"}
	if len(items) != len(wantIDs) {
		t.Fatalf("expected %d items, got %d: %+v", len(wantIDs), len(items), items)
	}
	wantRatings := []string{"PG", "G", "TV-Y", "TV-G"}
	wantTypes := []string{"movie", "movie", "series", "series"}
	for i, item := range items {
		if item.ID != wantIDs[i] || item.AgeRating != wantRatings[i] || item.MediaType != wantTypes[i] || item.Category != "kids" {
			t.Fatalf("item[%d] = %+v", i, item)
		}
	}
	if items[0].Title != "Добрый мульт" || items[0].OriginalTitle != "Good Toon" || items[0].Year != 2024 || items[0].RatingTMDB != 8 {
		t.Fatalf("movie metadata lost: %+v", items[0])
	}
	if items[2].Title != "Детский сериал" || items[2].Year != 2024 {
		t.Fatalf("tv metadata lost: %+v", items[2])
	}

	mu.Lock()
	if requestCounts["/movie/304/release_dates"] != 0 {
		t.Errorf("adult card must not trigger detail requests")
	}
	if requestCounts["/movie/302/release_dates"] != 0 {
		t.Errorf("movie outside kids genres must not trigger detail requests (local genre filter)")
	}
	before := totalRequests
	mu.Unlock()

	other, err := client.Home(context.Background(), "movies")
	if err != nil || len(other) != 0 {
		t.Fatalf("wrong category must return nil shelf, got %+v, %v", other, err)
	}
	mu.Lock()
	if totalRequests != before {
		t.Errorf("wrong category must not hit network")
	}
	mu.Unlock()

	// Empty category is the default home request and must also build the shelf.
	all, err := client.Home(context.Background(), "")
	if err != nil || len(all) != 1 || all[0].ID != "kids" || len(all[0].Items) != len(wantIDs) {
		t.Fatalf("empty category home: %+v, %v", all, err)
	}
}

func TestKidsHomePartialDiscoverFailure(t *testing.T) {
	cases := []struct {
		name      string
		failMovie bool
		failTV    bool
		wantIDs   []string
		wantErr   bool
	}{
		{name: "tv fails", failTV: true, wantIDs: []string{"tmdb:1"}},
		{name: "movie fails", failMovie: true, wantIDs: []string{"tmdb:2"}},
		{name: "both fail", failMovie: true, failTV: true, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("api_key") != "test-key" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				switch r.URL.Path {
				case "/discover/movie":
					if tc.failMovie {
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					_, _ = w.Write([]byte(`{"results":[{"id":1,"title":"Добрый мульт","release_date":"2024-01-01","genre_ids":[16]}]}`))
				case "/discover/tv":
					if tc.failTV {
						w.WriteHeader(http.StatusBadGateway)
						return
					}
					_, _ = w.Write([]byte(`{"results":[{"id":2,"name":"Детский сериал","first_air_date":"2024-01-01","genre_ids":[16]}]}`))
				case "/movie/1/release_dates":
					_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"PG"}]}]}`))
				case "/tv/2/content_ratings":
					_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","rating":"TV-Y"}]}`))
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()

			client := NewKids(server.URL, "test-key", "ru-RU", nil, []int{16}, server.Client())
			shelves, err := client.Home(context.Background(), "kids")
			if tc.wantErr {
				if err == nil || len(shelves) != 0 {
					t.Fatalf("expected error, got shelves=%+v err=%v", shelves, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Home: %v", err)
			}
			if len(shelves) != 1 || len(shelves[0].Items) != len(tc.wantIDs) {
				t.Fatalf("unexpected shelves: %+v", shelves)
			}
			for i, id := range tc.wantIDs {
				if shelves[0].Items[i].ID != id {
					t.Fatalf("item[%d] ID = %q, want %q", i, shelves[0].Items[i].ID, id)
				}
			}
		})
	}
}

func TestKidsHTTPErrorsAndMissingKey(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusInternalServerError} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
			}))
			defer server.Close()

			client := NewKids(server.URL, "test-key", "ru-RU", nil, nil, server.Client())
			if _, err := client.Search(context.Background(), "сказка", 5); err == nil || !strings.Contains(err.Error(), strconv.Itoa(status)) {
				t.Fatalf("Search error = %v, want HTTP %d", err, status)
			}
			if _, err := client.Home(context.Background(), "kids"); err == nil || !strings.Contains(err.Error(), strconv.Itoa(status)) {
				t.Fatalf("Home error = %v, want HTTP %d", err, status)
			}
		})
	}

	var mu sync.Mutex
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	noKey := NewKids(server.URL, "", "ru-RU", nil, nil, server.Client())
	if _, err := noKey.Search(context.Background(), "сказка", 5); err == nil {
		t.Fatal("Search without API key must fail")
	}
	if _, err := noKey.Home(context.Background(), "kids"); err == nil {
		t.Fatal("Home without API key must fail")
	}
	mu.Lock()
	defer mu.Unlock()
	if requests != 0 {
		t.Fatalf("missing API key must not perform network requests, got %d", requests)
	}
}

func TestKidsHelpersAndDefaults(t *testing.T) {
	if got := NormalizeRating(" pg "); got != "PG" {
		t.Fatalf("NormalizeRating = %q", got)
	}
	if got := NormalizeRating(""); got != "" {
		t.Fatalf("NormalizeRating empty = %q", got)
	}

	moviePayload := MovieReleaseDates{Results: []MovieReleaseCountry{
		{Country: "FR", ReleaseDates: []MovieRelease{{Certification: "TP"}}},
		{Country: "RU", ReleaseDates: []MovieRelease{{Certification: " 6+ "}}},
		{Country: "US", ReleaseDates: []MovieRelease{{Certification: ""}}},
	}}
	if got := ExtractMovieCertification(moviePayload); got != "6+" {
		t.Fatalf("movie certification RU fallback = %q", got)
	}
	moviePayload.Results = append(moviePayload.Results, MovieReleaseCountry{
		Country: "US", ReleaseDates: []MovieRelease{{Certification: "PG"}},
	})
	if got := ExtractMovieCertification(moviePayload); got != "PG" {
		t.Fatalf("movie certification must prefer US, got %q", got)
	}
	if got := ExtractMovieCertification(MovieReleaseDates{Results: []MovieReleaseCountry{
		{Country: "FR", ReleaseDates: []MovieRelease{{Certification: "TP"}}},
		{Country: "CA", ReleaseDates: []MovieRelease{{Certification: "G"}}},
	}}); got != "" {
		t.Fatalf("movie certification unknown country must be ignored, got %q", got)
	}
	if got := ExtractMovieCertification(MovieReleaseDates{}); got != "" {
		t.Fatalf("empty movie certification = %q", got)
	}

	tvPayload := TVContentRatings{Results: []TVCertification{
		{Country: "DE", Rating: "12"},
		{Country: "RU", Rating: "6+"},
		{Country: "US", Rating: "TV-Y7"},
	}}
	if got := ExtractTVCertification(tvPayload); got != "TV-Y7" {
		t.Fatalf("tv certification must prefer US, got %q", got)
	}
	if got := ExtractTVCertification(TVContentRatings{Results: []TVCertification{
		{Country: "US", Rating: ""},
		{Country: "RU", Rating: "6+"},
	}}); got != "6+" {
		t.Fatalf("tv certification RU fallback = %q", got)
	}
	if got := ExtractTVCertification(TVContentRatings{Results: []TVCertification{
		{Country: "DE", Rating: "12"},
		{Country: "AU", Rating: "PG"},
	}}); got != "" {
		t.Fatalf("tv certification unknown country must be ignored, got %q", got)
	}
	if got := ExtractTVCertification(TVContentRatings{Results: []TVCertification{
		{Country: "US", Certification: "TV-G"},
	}}); got != "TV-G" {
		t.Fatalf("tv certification legacy field = %q", got)
	}
	if got := ExtractTVCertification(TVContentRatings{}); got != "" {
		t.Fatalf("empty tv certification = %q", got)
	}

	// Empty allowlist and genres: default allowlist, genre filter disabled.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/search/multi":
			_, _ = w.Write([]byte(`{"results":[
				{"id":1,"media_type":"movie","title":"Без жанров","release_date":"2020-01-01"},
				{"id":2,"media_type":"movie","title":"Взрослый","release_date":"2020-01-01"},
				{"id":3,"media_type":"tv","name":"Детский","first_air_date":"2021-01-01"}
			]}`))
		case "/movie/1/release_dates":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"PG"}]}]}`))
		case "/movie/2/release_dates":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"NC-17"}]}]}`))
		case "/tv/3/content_ratings":
			_, _ = w.Write([]byte(`{"results":[{"iso_3166_1":"US","rating":"TV-Y7"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := NewKids(server.URL, "test-key", "ru-RU", nil, nil, server.Client())
	for _, rating := range defaultKidsCertifications {
		mediaType := "movie"
		if strings.HasPrefix(strings.ToUpper(rating), "TV-") {
			mediaType = "tv"
		}
		if !client.ratingAllowed(mediaType, rating) {
			t.Errorf("default allowlist must include %q for %s", rating, mediaType)
		}
	}
	if client.ratingAllowed("movie", "R") || client.ratingAllowed("movie", "") || client.ratingAllowed("tv", "PG") {
		t.Error("default allowlist must reject R/empty/G-PG-for-TV")
	}
	cards, err := client.Search(context.Background(), "мульт", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 || cards[0].ID != "tmdb:1" || cards[0].AgeRating != "PG" ||
		cards[1].ID != "tmdb:3" || cards[1].AgeRating != "TV-Y7" {
		t.Fatalf("defaults search cards = %+v", cards)
	}

	custom := NewKids(server.URL, "test-key", "ru-RU", []string{" pg "}, []int{16}, nil)
	if len(custom.certifications) != 1 || custom.certifications[0] != "PG" {
		t.Fatalf("custom allowlist normalized = %v", custom.certifications)
	}
	if !custom.ratingAllowed("movie", "PG") || custom.ratingAllowed("movie", "G") {
		t.Fatal("custom allowlist check failed")
	}
	if custom.genresQuery() != "16" {
		t.Fatalf("genresQuery = %q", custom.genresQuery())
	}
	if got := (&Client{genres: []int{16, 10751}}).genresQuery(); got != "16|10751" {
		t.Fatalf("genresQuery multi = %q", got)
	}
}
