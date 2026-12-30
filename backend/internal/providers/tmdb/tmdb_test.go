package tmdb

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchAndHomeAgainstFixture(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("include_adult") != "false" {
			t.Errorf("include_adult must be false, got %q", r.URL.Query().Get("include_adult"))
		}
		switch r.URL.Path {
		case "/search/multi":
			if r.URL.Query().Get("query") != "дюна" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"results":[
				{"id":438631,"media_type":"movie","title":"Дюна","original_title":"Dune","release_date":"2021-09-15","vote_average":7.8,"poster_path":"/dune.jpg","backdrop_path":"/dune_bg.jpg","adult":false,"overview":"  Пустынная планета  ","genre_ids":[878,28,878,999999]},
				{"id":90228,"media_type":"tv","name":"Дюна: Пророчество","original_name":"Dune: Prophecy","first_air_date":"2024-11-17","vote_average":7.1,"poster_path":"/prophecy.jpg","adult":false,"overview":"Сериал о прошлом","genre_ids":[18,10765]},
				{"id":999,"media_type":"person","name":"Тимоти Шаламе"},
				{"id":666,"media_type":"movie","title":"Adult film","adult":true}
			]}`))
		case "/trending/all/week":
			_, _ = w.Write([]byte(`{"results":[{"id":1,"media_type":"movie","title":"Тренд","release_date":"2025-01-01"}]}`))
		case "/movie/now_playing":
			_, _ = w.Write([]byte(`{"results":[{"id":2,"title":"Новинка","release_date":"2026-02-02"}]}`))
		case "/tv/on_the_air":
			_, _ = w.Write([]byte(`{"results":[{"id":3,"name":"Онгоинг","first_air_date":"2026-03-03"}]}`))
		case "/trending/movie/week":
			_, _ = w.Write([]byte(`{"results":[{"id":1,"media_type":"movie","title":"Тренд","release_date":"2025-01-01"}]}`))
		case "/movie/popular":
			_, _ = w.Write([]byte(`{"results":[{"id":4,"title":"Популярный","release_date":"2024-04-04"}]}`))
		case "/tv/popular":
			_, _ = w.Write([]byte(`{"results":[{"id":5,"name":"Популярный сериал","first_air_date":"2024-05-05"}]}`))
		case "/movie/top_rated":
			_, _ = w.Write([]byte(`{"results":[{"id":6,"title":"Лучший","release_date":"2023-06-06"}]}`))
		case "/tv/top_rated":
			_, _ = w.Write([]byte(`{"results":[{"id":7,"name":"Лучший сериал","first_air_date":"2023-07-07"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := New(server.URL, "test-key", "ru-RU", server.Client())
	if client.ID() != "tmdb" || len(client.Categories()) != 2 {
		t.Fatal("provider metadata mismatch")
	}

	cards, err := client.Search(context.Background(), "дюна", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("expected 2 cards (person and adult filtered), got %d: %+v", len(cards), cards)
	}
	movie := cards[0]
	if movie.ID != "tmdb:438631" || movie.MediaType != "movie" || movie.Category != "movies" || movie.Year != 2021 || movie.TMDBID == nil || *movie.TMDBID != 438631 {
		t.Fatalf("unexpected movie card: %+v", movie)
	}
	if !strings.HasPrefix(movie.PosterURL, "https://image.tmdb.org/t/p/w500/") {
		t.Fatalf("poster url = %q", movie.PosterURL)
	}
	if movie.Overview != "Пустынная планета" {
		t.Fatalf("overview = %q", movie.Overview)
	}
	if len(movie.Genres) != 2 || movie.Genres[0] != "Фантастика" || movie.Genres[1] != "Боевик" {
		t.Fatalf("genres = %v, want [Фантастика Боевик]", movie.Genres)
	}
	series := cards[1]
	if series.MediaType != "series" || series.Category != "series" || series.Title != "Дюна: Пророчество" || series.Year != 2024 {
		t.Fatalf("unexpected series card: %+v", series)
	}
	if series.Overview != "Сериал о прошлом" || len(series.Genres) != 2 || series.Genres[0] != "Драма" || series.Genres[1] != "Фантастика и фэнтези" {
		t.Fatalf("unexpected series overview/genres: %+v", series)
	}

	shelves, err := client.Home(context.Background(), "")
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	if len(shelves) != 6 {
		t.Fatalf("expected 6 shelves, got %d", len(shelves))
	}
	titles := []string{shelves[0].Title, shelves[1].Title, shelves[2].Title, shelves[3].Title, shelves[4].Title, shelves[5].Title}
	if titles[0] != "Тренды недели" || titles[1] != "Новые релизы в 4K HDR" || titles[2] != "Онгоинги с новыми сериями" ||
		titles[3] != "Популярные фильмы" || titles[4] != "Популярные сериалы" || titles[5] != "Лучшие фильмы" {
		t.Fatalf("shelf titles = %v", titles)
	}
	if shelves[1].Items[0].Category != "movies" || shelves[2].Items[0].MediaType != "series" {
		t.Fatalf("shelf item mapping broken: %+v", shelves)
	}

	moviesOnly, err := client.Home(context.Background(), "movies")
	if err != nil || len(moviesOnly) != 4 {
		t.Fatalf("movies-only shelves: %+v, %v", moviesOnly, err)
	}
}

func TestErrorsAreReported(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	client := New(server.URL, "key", "", server.Client())
	if _, err := client.Search(context.Background(), "q", 5); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("expected HTTP 429 error, got %v", err)
	}
	noKey := New(server.URL, "", "", server.Client())
	if _, err := noKey.Search(context.Background(), "q", 5); err == nil {
		t.Fatal("missing API key must fail without network call")
	}
}

func TestGenreNamesMapping(t *testing.T) {
	if got := genreNames(nil); got != nil {
		t.Fatalf("nil ids => %v, want nil", got)
	}
	if got := genreNames([]int{999999, 0, -1}); got != nil {
		t.Fatalf("unknown ids => %v, want nil", got)
	}
	got := genreNames([]int{28, 12, 28, 16, 35})
	want := []string{"Боевик", "Приключения", "Мультфильм", "Комедия"}
	if len(got) != len(want) {
		t.Fatalf("genres = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("genres[%d] = %q, want %q (full %v)", i, got[i], want[i], got)
		}
	}
	for id, wantName := range map[int]string{
		80: "Криминал", 99: "Документальный", 18: "Драма", 10751: "Семейный",
		14: "Фэнтези", 36: "История", 27: "Ужасы", 10402: "Музыка",
		9648: "Детектив", 10749: "Мелодрама", 878: "Фантастика", 10770: "ТВ-фильм",
		53: "Триллер", 10752: "Военный", 37: "Вестерн", 10759: "Боевик и приключения",
		10762: "Детский", 10763: "Новости", 10764: "Реалити", 10765: "Фантастика и фэнтези",
		10766: "Мыльная опера", 10767: "Ток-шоу", 10768: "Война и политика",
	} {
		if name := tmdbGenresRU[id]; name != wantName {
			t.Fatalf("genre %d = %q, want %q", id, name, wantName)
		}
	}
}

func TestImageURLAndYearHelpers(t *testing.T) {
	if got := imageURL(defaultImageBase, ""); got != "" {
		t.Fatalf("empty path => %q", got)
	}
	if got := imageURL(defaultImageBase, "https://cdn.example/a.jpg"); got != "https://cdn.example/a.jpg" {
		t.Fatalf("absolute url => %q", got)
	}
	if parseYear("bad") != 0 || parseYear("2024-01-01") != 2024 || fmt.Sprint(parseYear("")) != "0" {
		t.Fatal("parseYear mismatch")
	}
}

func TestAsiaClientServesDoramas(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/search/tv":
			_, _ = w.Write([]byte(`{"results":[
				{"id":1,"name":"Корейская дорама","original_name":"Korean Drama","first_air_date":"2024-03-01","origin_country":["KR"],"vote_average":8.2,"poster_path":"/kr.jpg"},
				{"id":2,"name":"Американский сериал","original_name":"US Show","first_air_date":"2023-01-01","origin_country":["US"]},
				{"id":3,"name":"Японская дорама","original_name":"JP Drama","first_air_date":"2022-05-05","origin_country":["JP"]}
			]}`))
		case "/discover/tv":
			if got := r.URL.Query().Get("with_origin_country"); got != "KR|JP|CN|TW|TH" {
				t.Errorf("with_origin_country = %q", got)
			}
			if r.URL.Query().Get("sort_by") != "popularity.desc" {
				t.Errorf("sort_by = %q", r.URL.Query().Get("sort_by"))
			}
			_, _ = w.Write([]byte(`{"results":[{"id":5,"name":"Хит дорам","first_air_date":"2025-01-01","poster_path":"/hit.jpg"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := NewAsia(server.URL, "test-key", "ru-RU", []string{"KR", "JP", "CN", "TW", "TH"}, server.Client())
	if client.ID() != "tmdb_asia" || len(client.Categories()) != 1 || client.Categories()[0] != "doramas" {
		t.Fatal("asia provider metadata mismatch")
	}
	cards, err := client.Search(context.Background(), "дорама", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("expected KR+JP doramas only, got %d: %+v", len(cards), cards)
	}
	if cards[0].MediaType != "dorama" || cards[0].Category != "doramas" || cards[0].Year != 2024 || cards[0].Title != "Корейская дорама" {
		t.Fatalf("unexpected dorama card: %+v", cards[0])
	}
	if cards[0].PosterURL != "https://image.tmdb.org/t/p/w500/kr.jpg" {
		t.Fatalf("poster = %q", cards[0].PosterURL)
	}

	shelves, err := client.Home(context.Background(), "")
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	if len(shelves) != 1 || shelves[0].ID != "doramas" || shelves[0].Title != "Дорамы" || len(shelves[0].Items) != 1 {
		t.Fatalf("unexpected dorama shelves: %+v", shelves)
	}
	other, err := client.Home(context.Background(), "movies")
	if err != nil || len(other) != 0 {
		t.Fatalf("movies category must be empty for asia client: %+v, %v", other, err)
	}
}
