package tmdb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

type requestRecord struct {
	Path     string
	Language string
	Query    map[string]string
}

type requestRecorder struct {
	mu       sync.Mutex
	requests []requestRecord
}

func (r *requestRecorder) add(req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests = append(r.requests, requestRecord{
		Path:     req.URL.Path,
		Language: req.URL.Query().Get("language"),
		Query: map[string]string{
			"api_key":       req.URL.Query().Get("api_key"),
			"include_adult": req.URL.Query().Get("include_adult"),
			"query":         req.URL.Query().Get("query"),
			"year":          req.URL.Query().Get("year"),
			"first_air":     req.URL.Query().Get("first_air_date_year"),
		},
	})
}

func (r *requestRecorder) all() []requestRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]requestRecord, len(r.requests))
	copy(out, r.requests)
	return out
}

func (r *requestRecorder) countPath(path string) int {
	count := 0
	for _, record := range r.all() {
		if record.Path == path {
			count++
		}
	}
	return count
}

func (r *requestRecorder) total() int { return len(r.all()) }

func TestTMDBSeasonsSummaryAndEpisodes(t *testing.T) {
	recorder := &requestRecorder{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.add(r)
		switch r.URL.Path {
		case "/tv/1399":
			_, _ = w.Write([]byte(`{"id":1399,"name":"Игра престолов","seasons":[
				{"season_number":0,"name":"Спецвыпуски","episode_count":2,"air_date":"2010-12-05","poster_path":"/s0.jpg"},
				{"season_number":1,"name":"Сезон 1","episode_count":2,"air_date":"2011-04-17","poster_path":"/s1.jpg"},
				{"season_number":2,"name":"Сезон 2","episode_count":1,"air_date":"2012-04-01","poster_path":"/s2.jpg"}
			]}`))
		case "/tv/1399/season/1":
			_, _ = w.Write([]byte(`{"season_number":1,"name":"Сезон 1","air_date":"2011-04-17","poster_path":"/s1.jpg","episodes":[
				{"season_number":1,"episode_number":2,"name":"Королевский тракт","overview":"Вторая серия","air_date":"2011-04-24","still_path":"/e2.jpg","runtime":55,"vote_average":8.3},
				{"season_number":1,"episode_number":1,"name":"Зима близко","overview":"Первая серия","air_date":"2011-04-17","still_path":"/e1.jpg","runtime":62,"vote_average":8.1}
			]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := New(server.URL, "test-key", "ru-RU", server.Client())

	summary, err := client.Seasons(context.Background(), "tmdb:1399", 0)
	if err != nil {
		t.Fatalf("Seasons summary: %v", err)
	}
	if len(summary) != 3 {
		t.Fatalf("summary seasons = %d, want 3: %+v", len(summary), summary)
	}
	if summary[0].SeasonNumber != 0 || summary[0].Name != "Спецвыпуски" || summary[0].EpisodeCount != 2 {
		t.Fatalf("special season mapping wrong: %+v", summary[0])
	}
	if summary[1].SeasonNumber != 1 || summary[1].Name != "Сезон 1" || summary[1].EpisodeCount != 2 || summary[1].AirDate != "2011-04-17" {
		t.Fatalf("season 1 summary wrong: %+v", summary[1])
	}
	if summary[1].PosterURL != "https://image.tmdb.org/t/p/w500/s1.jpg" {
		t.Fatalf("poster url = %q", summary[1].PosterURL)
	}
	for _, s := range summary {
		if s.Episodes == nil || len(s.Episodes) != 0 {
			t.Fatalf("summary episodes must be non-nil empty: %+v", s.Episodes)
		}
	}
	if recorder.countPath("/tv/1399/season/1") != 0 {
		t.Fatal("summary request must not fetch season episodes")
	}
	for _, req := range recorder.all() {
		if req.Query["api_key"] != "test-key" || req.Query["include_adult"] != "false" {
			t.Fatalf("request params wrong: %+v", req)
		}
		if req.Language != "ru-RU" {
			t.Fatalf("language = %q, want ru-RU (no fallback for complete payload)", req.Language)
		}
	}

	withEpisodes, err := client.Seasons(context.Background(), "tmdb:1399", 1)
	if err != nil {
		t.Fatalf("Seasons season 1: %v", err)
	}
	if len(withEpisodes) != 3 {
		t.Fatalf("seasons = %d, want 3", len(withEpisodes))
	}
	season1 := withEpisodes[1]
	if len(season1.Episodes) != 2 {
		t.Fatalf("season 1 episodes = %d, want 2", len(season1.Episodes))
	}
	first := season1.Episodes[0]
	if first.SeasonNumber != 1 || first.EpisodeNumber != 1 || first.Name != "Зима близко" || first.Overview != "Первая серия" {
		t.Fatalf("episode 1 mapping wrong: %+v", first)
	}
	if first.AirDate != "2011-04-17" || first.StillURL != "https://image.tmdb.org/t/p/w300/e1.jpg" || first.Runtime != 62 || first.Rating != 8.1 {
		t.Fatalf("episode 1 extras wrong: %+v", first)
	}
	if season1.Episodes[1].EpisodeNumber != 2 {
		t.Fatalf("episodes must be sorted by number: %+v", season1.Episodes)
	}
	if len(withEpisodes[2].Episodes) != 0 || withEpisodes[2].Episodes == nil {
		t.Fatalf("unrequested season episodes must stay non-nil empty: %+v", withEpisodes[2].Episodes)
	}
	if recorder.countPath("/tv/1399") != 2 {
		t.Fatalf("/tv/1399 calls = %d, want 2 (summary + season request, no en-US)", recorder.countPath("/tv/1399"))
	}
}

func TestTMDBSeasonsEnglishFallback(t *testing.T) {
	recorder := &requestRecorder{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.add(r)
		language := r.URL.Query().Get("language")
		switch {
		case r.URL.Path == "/tv/200" && language == "ru-RU":
			_, _ = w.Write([]byte(`{"id":200,"seasons":[{"season_number":1,"name":"","episode_count":1,"air_date":"","poster_path":""}]}`))
		case r.URL.Path == "/tv/200/season/1" && language == "ru-RU":
			_, _ = w.Write([]byte(`{"season_number":1,"name":"","episodes":[{"season_number":1,"episode_number":1,"name":"","overview":"","air_date":"","still_path":""}]}`))
		case r.URL.Path == "/tv/200" && language == "en-US":
			_, _ = w.Write([]byte(`{"id":200,"seasons":[{"season_number":1,"name":"Season 1","episode_count":1,"air_date":"2020-01-01","poster_path":"/en.jpg"}]}`))
		case r.URL.Path == "/tv/200/season/1" && language == "en-US":
			_, _ = w.Write([]byte(`{"season_number":1,"name":"Season 1","episodes":[{"season_number":1,"episode_number":1,"name":"Pilot","overview":"English overview","air_date":"2020-01-01","still_path":"/en-still.jpg"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := New(server.URL, "test-key", "ru-RU", server.Client())
	seasons, err := client.Seasons(context.Background(), "tmdb:200", 1)
	if err != nil {
		t.Fatalf("Seasons: %v", err)
	}
	if len(seasons) != 1 {
		t.Fatalf("seasons = %+v", seasons)
	}
	season := seasons[0]
	if season.Name != "Season 1" || season.AirDate != "2020-01-01" || season.PosterURL != "https://image.tmdb.org/t/p/w500/en.jpg" {
		t.Fatalf("fallback season fields wrong: %+v", season)
	}
	if len(season.Episodes) != 1 {
		t.Fatalf("fallback episodes = %+v", season.Episodes)
	}
	episode := season.Episodes[0]
	if episode.Name != "Pilot" || episode.Overview != "English overview" || episode.StillURL != "https://image.tmdb.org/t/p/w300/en-still.jpg" {
		t.Fatalf("fallback episode fields wrong: %+v", episode)
	}
	if recorder.countPath("/tv/200") != 2 || recorder.countPath("/tv/200/season/1") != 2 {
		t.Fatalf("expected ru-RU + en-US fetches, got %+v", recorder.all())
	}
}

func TestTMDBSeasonsEnglishFallbackKeepsRussianFields(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		language := r.URL.Query().Get("language")
		switch {
		case r.URL.Path == "/tv/201" && language == "ru-RU":
			_, _ = w.Write([]byte(`{"id":201,"seasons":[{"season_number":1,"name":"Сезон 1","episode_count":1,"air_date":"2021-01-01","poster_path":"/ru.jpg"}]}`))
		case r.URL.Path == "/tv/201/season/1" && language == "ru-RU":
			_, _ = w.Write([]byte(`{"season_number":1,"name":"Сезон 1","episodes":[{"season_number":1,"episode_number":1,"name":"Пилот","overview":"","air_date":"2021-01-01","still_path":"/ru-still.jpg"}]}`))
		case r.URL.Path == "/tv/201" && language == "en-US":
			_, _ = w.Write([]byte(`{"id":201,"seasons":[{"season_number":1,"name":"Season 1","episode_count":1,"air_date":"2021-01-01","poster_path":"/en.jpg"}]}`))
		case r.URL.Path == "/tv/201/season/1" && language == "en-US":
			_, _ = w.Write([]byte(`{"season_number":1,"name":"Season 1","episodes":[{"season_number":1,"episode_number":1,"name":"Pilot","overview":"Overview EN","air_date":"2021-01-01","still_path":"/en-still.jpg"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	seasons, err := New(server.URL, "test-key", "ru-RU", server.Client()).Seasons(context.Background(), "tmdb:201", 1)
	if err != nil {
		t.Fatalf("Seasons: %v", err)
	}
	if seasons[0].Name != "Сезон 1" || seasons[0].PosterURL != "https://image.tmdb.org/t/p/w500/ru.jpg" {
		t.Fatalf("russian season fields must be kept: %+v", seasons[0])
	}
	episode := seasons[0].Episodes[0]
	if episode.Name != "Пилот" || episode.Overview != "Overview EN" {
		t.Fatalf("merge must keep russian name and fill empty overview: %+v", episode)
	}
}

func TestTMDBSeasonsSkipPrefixesAndErrors(t *testing.T) {
	recorder := &requestRecorder{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.add(r)
		switch r.URL.Path {
		case "/tv/1399":
			_, _ = w.Write([]byte(`{"id":1399,"seasons":[{"season_number":1,"name":"Сезон 1","episode_count":1}]}`))
		case "/tv/404":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()

	client := New(server.URL, "test-key", "ru-RU", server.Client())

	if seasons, err := client.Seasons(context.Background(), "tvmaze:1", 0); err != nil || seasons != nil {
		t.Fatalf("foreign prefix must return nil,nil: %+v, %v", seasons, err)
	}
	asia := NewAsia(server.URL, "test-key", "ru-RU", nil, server.Client())
	if seasons, err := asia.Seasons(context.Background(), "tmdb:1399", 0); err != nil || seasons != nil {
		t.Fatalf("tmdb_asia must skip seasons: %+v, %v", seasons, err)
	}
	kids := NewKids(server.URL, "test-key", "ru-RU", nil, nil, server.Client())
	if seasons, err := kids.Seasons(context.Background(), "tmdb:1399", 0); err != nil || seasons != nil {
		t.Fatalf("tmdb_kids must skip seasons: %+v, %v", seasons, err)
	}
	if recorder.total() != 0 {
		t.Fatalf("skipped providers must not call network: %+v", recorder.all())
	}

	for _, mediaID := range []string{"tmdb:abc", "tmdb:0", "tmdb:01399", "tmdb:"} {
		seasons, err := client.Seasons(context.Background(), mediaID, 0)
		if err != nil || seasons == nil || len(seasons) != 0 {
			t.Fatalf("malformed id %q: seasons=%+v err=%v, want handled empty", mediaID, seasons, err)
		}
	}
	if recorder.total() != 0 {
		t.Fatalf("malformed ids must not call network: %+v", recorder.all())
	}

	if _, err := client.Seasons(context.Background(), "tmdb:1399", 101); err == nil || !strings.Contains(err.Error(), "сезон") {
		t.Fatalf("invalid season error = %v", err)
	}
	if _, err := client.Seasons(context.Background(), "tmdb:404", 0); err == nil || !strings.Contains(err.Error(), "TMDB") || !strings.Contains(err.Error(), "404") {
		t.Fatalf("HTTP error = %v", err)
	}
	noKey := New(server.URL, "", "ru-RU", server.Client())
	if _, err := noKey.Seasons(context.Background(), "tmdb:1399", 0); err == nil || !strings.Contains(err.Error(), "TMDB_API_KEY") {
		t.Fatalf("missing key error = %v", err)
	}
}

func TestTMDBVideosMappingSortingAndFiltering(t *testing.T) {
	recorder := &requestRecorder{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.add(r)
		if r.URL.Path != "/movie/603/videos" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"id":603,"results":[
			{"key":"vimeo1","name":"Vimeo Trailer","site":"Vimeo","type":"Trailer","official":true,"iso_639_1":"ru","published_at":"2010-01-01T00:00:00.000Z"},
			{"key":"clip1","name":"Clip 1","site":"YouTube","type":"Clip","official":false,"iso_639_1":"ru","published_at":"2015-01-01T00:00:00.000Z"},
			{"key":"trailer-ru-2010","name":"Трейлер 2010","site":"YouTube","type":"Trailer","official":true,"iso_639_1":"ru","published_at":"2010-01-01T00:00:00.000Z"},
			{"key":"trailer-ru-2011","name":"Трейлер 2011","site":"YouTube","type":"Trailer","official":true,"iso_639_1":"ru","published_at":"2011-01-01T00:00:00.000Z"},
			{"key":"trailer-en","name":"Trailer EN","site":"YouTube","type":"Trailer","official":true,"iso_639_1":"en","published_at":"2020-01-01T00:00:00.000Z"},
			{"key":"trailer-nonoff","name":"Fan Trailer","site":"YouTube","type":"Trailer","official":false,"iso_639_1":"ru","published_at":"2022-01-01T00:00:00.000Z"},
			{"key":"teaser-ru","name":"Тизер","site":"YouTube","type":"Teaser","official":true,"iso_639_1":"ru","published_at":"2019-01-01T00:00:00.000Z"},
			{"key":"featurette","name":"Featurette","site":"YouTube","type":"Featurette","official":true,"iso_639_1":"ru","published_at":"2018-01-01T00:00:00.000Z"},
			{"key":"clip2","name":"Clip 2","site":"YouTube","type":"Clip","official":true,"iso_639_1":"en","published_at":"2017-01-01T00:00:00.000Z"},
			{"key":"teaser-en","name":"Teaser EN","site":"YouTube","type":"Teaser","official":false,"iso_639_1":"en","published_at":"2016-01-01T00:00:00.000Z"},
			{"key":"  ","name":"Empty key","site":"YouTube","type":"Trailer","official":true}
		]}`))
	}))
	defer server.Close()

	client := New(server.URL, "test-key", "ru-RU", server.Client())
	videos, err := client.Videos(context.Background(), catalog.VideoRequest{MediaID: "tmdb:603", MediaType: "movie"})
	if err != nil {
		t.Fatalf("Videos: %v", err)
	}
	if len(videos) != 8 {
		t.Fatalf("videos = %d, want 8 (cap): %+v", len(videos), videos)
	}
	wantKeys := []string{"trailer-ru-2011", "trailer-ru-2010", "trailer-en", "trailer-nonoff", "teaser-ru", "teaser-en", "clip2", "clip1"}
	for i, want := range wantKeys {
		if videos[i].Key != want {
			t.Fatalf("videos[%d].Key = %q, want %q (full: %+v)", i, videos[i].Key, want, videos)
		}
	}
	first := videos[0]
	if first.Name != "Трейлер 2011" || first.Site != "YouTube" || first.Type != "Trailer" || !first.Official || first.Language != "ru" || first.PublishedAt != "2011-01-01" {
		t.Fatalf("video mapping wrong: %+v", first)
	}
	records := recorder.all()
	if len(records) != 1 || records[0].Path != "/movie/603/videos" || records[0].Language != "ru-RU" {
		t.Fatalf("unexpected requests: %+v", records)
	}
	if records[0].Query["api_key"] != "test-key" || records[0].Query["include_adult"] != "false" {
		t.Fatalf("request params wrong: %+v", records[0])
	}
}

func TestTMDBVideosTypeRoutingAndTitleSearch(t *testing.T) {
	recorder := &requestRecorder{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.add(r)
		switch r.URL.Path {
		case "/movie/603/videos", "/tv/1399/videos":
			_, _ = w.Write([]byte(`{"results":[{"key":"yt","name":"Trailer","site":"YouTube","type":"Trailer","official":true,"iso_639_1":"ru","published_at":"2020-01-01T00:00:00.000Z"}]}`))
		case "/search/movie":
			_, _ = w.Write([]byte(`{"results":[
				{"id":1,"title":"Adult","adult":true},
				{"id":603,"title":"Матрица","adult":false}
			]}`))
		case "/search/tv":
			_, _ = w.Write([]byte(`{"results":[{"id":1399,"name":"Игра престолов","adult":false}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := New(server.URL, "test-key", "ru-RU", server.Client())

	// media_type drives movie vs tv endpoint for tmdb ids.
	for _, mediaType := range []string{"series", "dorama", "anime", "ai_series"} {
		if _, err := client.Videos(context.Background(), catalog.VideoRequest{MediaID: "tmdb:1399", MediaType: mediaType}); err != nil {
			t.Fatalf("Videos tv %s: %v", mediaType, err)
		}
	}
	if got := recorder.countPath("/tv/1399/videos"); got != 4 {
		t.Fatalf("tv videos calls = %d, want 4", got)
	}
	if _, err := client.Videos(context.Background(), catalog.VideoRequest{MediaID: "tmdb:603"}); err != nil {
		t.Fatalf("Videos movie: %v", err)
	}
	if got := recorder.countPath("/movie/603/videos"); got != 1 {
		t.Fatalf("movie videos calls = %d, want 1", got)
	}

	recorder.mu.Lock()
	recorder.requests = nil
	recorder.mu.Unlock()

	// Non-tmdb id + title + media_type resolves through TMDB search.
	videos, err := client.Videos(context.Background(), catalog.VideoRequest{MediaID: "yts:1", Title: "Матрица", Year: 1999, MediaType: "movie"})
	if err != nil || len(videos) != 1 {
		t.Fatalf("title search movie: %+v, %v", videos, err)
	}
	records := recorder.all()
	if len(records) != 2 || records[0].Path != "/search/movie" || records[1].Path != "/movie/603/videos" {
		t.Fatalf("title search requests = %+v", records)
	}
	if records[0].Query["query"] != "Матрица" || records[0].Query["year"] != "1999" {
		t.Fatalf("movie search params = %+v", records[0])
	}

	recorder.mu.Lock()
	recorder.requests = nil
	recorder.mu.Unlock()
	videos, err = client.Videos(context.Background(), catalog.VideoRequest{Title: "Игра престолов", Year: 2011, MediaType: "series"})
	if err != nil || len(videos) != 1 {
		t.Fatalf("title search tv: %+v, %v", videos, err)
	}
	records = recorder.all()
	if len(records) != 2 || records[0].Path != "/search/tv" || records[1].Path != "/tv/1399/videos" {
		t.Fatalf("tv title search requests = %+v", records)
	}
	if records[0].Query["first_air"] != "2011" {
		t.Fatalf("tv search year param = %+v", records[0])
	}

	recorder.mu.Lock()
	recorder.requests = nil
	recorder.mu.Unlock()
	// Non-tmdb media id without title/media_type is not handled (nil) so other
	// providers / their errors are not masked; no HTTP is made.
	for _, req := range []catalog.VideoRequest{
		{MediaID: "anilibria:3401"},
		{Title: "Матрица"},
		{MediaID: "anilibria:3401", Title: "Матрица"},
	} {
		videos, err := client.Videos(context.Background(), req)
		if err != nil || videos != nil {
			t.Fatalf("request %+v: videos=%+v err=%v, want nil (not handled)", req, videos, err)
		}
	}
	if recorder.total() != 0 {
		t.Fatalf("requests without lookup inputs must be zero: %+v", recorder.all())
	}

	asia := NewAsia(server.URL, "test-key", "ru-RU", nil, server.Client())
	if videos, err := asia.Videos(context.Background(), catalog.VideoRequest{MediaID: "tmdb:603"}); err != nil || videos != nil {
		t.Fatalf("tmdb_asia must skip videos: %+v, %v", videos, err)
	}
}

func TestTMDBVideosFallbackEnglishAndErrors(t *testing.T) {
	recorder := &requestRecorder{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.add(r)
		language := r.URL.Query().Get("language")
		switch {
		case r.URL.Path == "/movie/603/videos" && language == "ru-RU":
			_, _ = w.Write([]byte(`{"results":[{"key":"v","name":"Vimeo","site":"Vimeo","type":"Trailer","official":true,"iso_639_1":"ru"}]}`))
		case r.URL.Path == "/movie/603/videos" && language == "en-US":
			_, _ = w.Write([]byte(`{"results":[{"key":"yt-en","name":"Trailer","site":"YouTube","type":"Trailer","official":true,"iso_639_1":"en","published_at":"2010-01-01T00:00:00.000Z"}]}`))
		case r.URL.Path == "/movie/604/videos":
			w.WriteHeader(http.StatusInternalServerError)
		case r.URL.Path == "/search/movie":
			w.WriteHeader(http.StatusBadGateway)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := New(server.URL, "test-key", "ru-RU", server.Client())

	videos, err := client.Videos(context.Background(), catalog.VideoRequest{MediaID: "tmdb:603"})
	if err != nil || len(videos) != 1 || videos[0].Key != "yt-en" {
		t.Fatalf("fallback result = %+v, %v", videos, err)
	}
	if recorder.countPath("/movie/603/videos") != 2 {
		t.Fatalf("expected primary + en-US fetch: %+v", recorder.all())
	}
	if _, err := client.Videos(context.Background(), catalog.VideoRequest{MediaID: "tmdb:604"}); err == nil || !strings.Contains(err.Error(), "TMDB") {
		t.Fatalf("videos HTTP error = %v", err)
	}
	if _, err := client.Videos(context.Background(), catalog.VideoRequest{Title: "Матрица", MediaType: "movie"}); err == nil || !strings.Contains(err.Error(), "TMDB") {
		t.Fatalf("search HTTP error = %v", err)
	}
}

func TestTMDBSearchPeople(t *testing.T) {
	recorder := &requestRecorder{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.add(r)
		if r.URL.Path != "/search/person" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"results":[
			{"id":1,"name":"Adult Person","adult":true},
			{"id":525,"name":"Кристофер Нолан","profile_path":"/nolan.jpg","known_for_department":"Directing","adult":false,"known_for":[{"title":"Начало"},{"name":"Сеанс"},{"title":"Начало"},{"title":"   "}]},
			{"id":2,"name":"   ","profile_path":"/x.jpg"},
			{"id":0,"name":"Zero"},
			{"id":3,"name":"Актриса","profile_path":"","known_for_department":"Acting","known_for":[]},
			{"id":4,"name":"Ещё Персона","profile_path":"/more.jpg","known_for_department":"Writing","known_for":[{"title":"Фильм"}]}
		]}`))
	}))
	defer server.Close()
	client := New(server.URL, "test-key", "ru-RU", server.Client())

	people, err := client.SearchPeople(context.Background(), "  нолан  ", 0)
	if err != nil {
		t.Fatalf("SearchPeople: %v", err)
	}
	if len(people) != 3 {
		t.Fatalf("people = %d, want 3: %+v", len(people), people)
	}
	first := people[0]
	if first.ID != 525 || first.Name != "Кристофер Нолан" || first.ProfileURL != "https://image.tmdb.org/t/p/w185/nolan.jpg" || first.KnownForDepartment != "Directing" {
		t.Fatalf("person mapping wrong: %+v", first)
	}
	if len(first.KnownFor) != 2 || first.KnownFor[0] != "Начало" || first.KnownFor[1] != "Сеанс" {
		t.Fatalf("known_for mapping wrong: %+v", first.KnownFor)
	}
	if people[1].ProfileURL != "" || people[1].KnownFor == nil || len(people[1].KnownFor) != 0 {
		t.Fatalf("empty profile/known_for must stay non-nil: %+v", people[1])
	}
	records := recorder.all()
	if len(records) != 1 || records[0].Path != "/search/person" || records[0].Query["query"] != "нолан" || records[0].Language != "ru-RU" || records[0].Query["include_adult"] != "false" {
		t.Fatalf("search request wrong: %+v", records)
	}

	limited, err := client.SearchPeople(context.Background(), "нолан", 1)
	if err != nil || len(limited) != 1 || limited[0].ID != 525 {
		t.Fatalf("limit 1 = %+v, %v", limited, err)
	}
	if _, err := client.SearchPeople(context.Background(), "   ", 5); err == nil {
		t.Fatal("empty query must error")
	}
	kids := NewKids(server.URL, "test-key", "ru-RU", nil, nil, server.Client())
	if got, err := kids.SearchPeople(context.Background(), "нолан", 5); err != nil || got != nil {
		t.Fatalf("tmdb_kids must skip people: %+v, %v", got, err)
	}
}

func TestTMDBPersonWorks(t *testing.T) {
	recorder := &requestRecorder{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.add(r)
		switch r.URL.Path {
		case "/person/525":
			_, _ = w.Write([]byte(`{"id":525,"name":"Кристофер Нолан","profile_path":"/nolan.jpg","known_for_department":"Directing"}`))
		case "/person/525/combined_credits":
			_, _ = w.Write([]byte(`{
				"cast":[
					{"id":27205,"media_type":"movie","title":"Начало","original_title":"Inception","release_date":"2010-07-16","vote_average":8.4,"poster_path":"/inception.jpg","backdrop_path":"/inception_bg.jpg","overview":"  Сон внутри сна  ","genre_ids":[878,28],"adult":false,"popularity":80.5,"vote_count":30000},
					{"id":1399,"media_type":"tv","name":"Игра престолов","original_name":"Game of Thrones","first_air_date":"2011-04-17","vote_average":8.4,"poster_path":"/got.jpg","genre_ids":[18,10765],"adult":false,"popularity":90.1,"vote_count":20000},
					{"id":999,"media_type":"movie","title":"Adult Movie","adult":true,"popularity":99.0},
					{"id":5,"media_type":"person","name":"Someone","popularity":99.0},
					{"id":0,"media_type":"movie","title":"Zero","popularity":99.0},
					{"id":777,"media_type":"movie","title":"   ","popularity":99.0}
				],
				"crew":[
					{"id":27205,"media_type":"movie","title":"Начало","popularity":80.5,"vote_count":30000},
					{"id":550,"media_type":"movie","title":"Бойцовский клуб","original_title":"Fight Club","release_date":"1999-10-15","vote_average":8.4,"genre_ids":[18,53],"adult":false,"popularity":50.0,"vote_count":25000},
					{"id":603,"media_type":"movie","title":"Матрица","release_date":"1999-03-31","vote_average":8.2,"genre_ids":[28,878],"adult":false,"popularity":50.0,"vote_count":10000},
					{"id":888,"title":"No Media Type","popularity":99.0}
				]
			}`))
		case "/person/404":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := New(server.URL, "test-key", "ru-RU", server.Client())

	person, items, err := client.PersonWorks(context.Background(), 525, 10)
	if err != nil {
		t.Fatalf("PersonWorks: %v", err)
	}
	if person.ID != 525 || person.Name != "Кристофер Нолан" || person.ProfileURL != "https://image.tmdb.org/t/p/w185/nolan.jpg" || person.KnownForDepartment != "Directing" {
		t.Fatalf("person mapping wrong: %+v", person)
	}
	if len(person.KnownFor) != 3 || person.KnownFor[0] != "Игра престолов" || person.KnownFor[1] != "Начало" || person.KnownFor[2] != "Бойцовский клуб" {
		t.Fatalf("person known_for = %+v", person.KnownFor)
	}
	if len(items) != 4 {
		t.Fatalf("items = %d, want 4: %+v", len(items), items)
	}
	wantIDs := []string{"tmdb:1399", "tmdb:27205", "tmdb:550", "tmdb:603"}
	for i, want := range wantIDs {
		if items[i].ID != want {
			t.Fatalf("items[%d].ID = %q, want %q (full: %+v)", i, items[i].ID, want, items)
		}
	}
	tv := items[0]
	if tv.MediaType != "series" || tv.Category != "series" || tv.Title != "Игра престолов" || tv.OriginalTitle != "Game of Thrones" || tv.Year != 2011 {
		t.Fatalf("tv card mapping wrong: %+v", tv)
	}
	if tv.TMDBID == nil || *tv.TMDBID != 1399 || tv.RatingTMDB != 8.4 {
		t.Fatalf("tv card ids/rating wrong: %+v", tv)
	}
	if tv.PosterURL != "https://image.tmdb.org/t/p/w500/got.jpg" {
		t.Fatalf("tv poster = %q", tv.PosterURL)
	}
	if len(tv.Genres) != 2 || tv.Genres[0] != "Драма" || tv.Genres[1] != "Фантастика и фэнтези" {
		t.Fatalf("tv genres = %v", tv.Genres)
	}
	movie := items[1]
	if movie.MediaType != "movie" || movie.Category != "movies" || movie.Title != "Начало" || movie.Year != 2010 || movie.Overview != "Сон внутри сна" {
		t.Fatalf("movie card mapping wrong: %+v", movie)
	}
	if movie.BackdropURL != "https://image.tmdb.org/t/p/w1280/inception_bg.jpg" {
		t.Fatalf("movie backdrop = %q", movie.BackdropURL)
	}
	if len(movie.Genres) != 2 || movie.Genres[0] != "Фантастика" || movie.Genres[1] != "Боевик" {
		t.Fatalf("movie genres = %v", movie.Genres)
	}

	limitedPerson, limitedItems, err := client.PersonWorks(context.Background(), 525, 2)
	if err != nil || limitedPerson.ID != 525 || len(limitedItems) != 2 || limitedItems[1].ID != "tmdb:27205" {
		t.Fatalf("limit 2 works = %+v | %+v | %v", limitedPerson, limitedItems, err)
	}
	if recorder.countPath("/person/525") != 2 || recorder.countPath("/person/525/combined_credits") != 2 {
		t.Fatalf("expected person + credits per call: %+v", recorder.all())
	}

	if _, _, err := client.PersonWorks(context.Background(), 404, 5); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("404 error = %v", err)
	}
	if _, _, err := client.PersonWorks(context.Background(), 0, 5); err == nil {
		t.Fatal("person id 0 must error")
	}
	asia := NewAsia(server.URL, "test-key", "ru-RU", nil, server.Client())
	person, items, err = asia.PersonWorks(context.Background(), 525, 5)
	if err != nil || person.ID != 0 || items != nil {
		t.Fatalf("tmdb_asia must skip person works: %+v %+v %v", person, items, err)
	}
}

func TestTMDBAiringToday(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/airing_today":
			_, _ = w.Write([]byte(`{"results":[
				{"id":10,"name":"Сегодня","first_air_date":"2026-01-01","vote_average":7.5,"poster_path":"/10.jpg","genre_ids":[18]},
				{"id":11,"name":"Общий","first_air_date":"2025-01-01","adult":false},
				{"id":12,"name":"Adult","adult":true}
			]}`))
		case "/tv/on_the_air":
			_, _ = w.Write([]byte(`{"results":[
				{"id":11,"name":"Общий","first_air_date":"2025-01-01"},
				{"id":13,"name":"В эфире","first_air_date":"2024-05-05"}
			]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := New(server.URL, "test-key", "ru-RU", server.Client())

	cards, err := client.AiringToday(context.Background())
	if err != nil {
		t.Fatalf("AiringToday: %v", err)
	}
	if len(cards) != 3 {
		t.Fatalf("cards = %d, want 3 (dedupe + adult filter): %+v", len(cards), cards)
	}
	if cards[0].ID != "tmdb:10" || cards[0].MediaType != "series" || cards[0].Category != "series" || cards[0].Title != "Сегодня" || cards[0].Year != 2026 {
		t.Fatalf("first airing card wrong: %+v", cards[0])
	}
	if cards[1].ID != "tmdb:11" || cards[2].ID != "tmdb:13" {
		t.Fatalf("airing order/dedupe wrong: %+v", cards)
	}

	// Single endpoint failure degrades gracefully.
	partialServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tv/airing_today" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"results":[{"id":21,"name":"Онгоинг","first_air_date":"2025-02-02"}]}`))
	}))
	defer partialServer.Close()
	partial, err := New(partialServer.URL, "test-key", "ru-RU", partialServer.Client()).AiringToday(context.Background())
	if err != nil || len(partial) != 1 || partial[0].ID != "tmdb:21" {
		t.Fatalf("partial airing = %+v, %v", partial, err)
	}

	// Both failing surfaces an error.
	errorServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer errorServer.Close()
	if _, err := New(errorServer.URL, "test-key", "ru-RU", errorServer.Client()).AiringToday(context.Background()); err == nil {
		t.Fatal("both endpoints failing must error")
	}
	asia := NewAsia(server.URL, "test-key", "ru-RU", nil, server.Client())
	if cards, err := asia.AiringToday(context.Background()); err != nil || cards != nil {
		t.Fatalf("tmdb_asia must skip airing: %+v, %v", cards, err)
	}
}

func TestTMDBExtrasTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	client := New(server.URL, "test-key", "ru-RU", server.Client())

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := client.Seasons(ctx, "tmdb:1399", 0); err == nil {
		t.Fatal("Seasons timeout must return an error")
	}
	if _, err := client.Videos(ctx, catalog.VideoRequest{MediaID: "tmdb:603"}); err == nil {
		t.Fatal("Videos timeout must return an error")
	}
}
