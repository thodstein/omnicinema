package tvmaze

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

func resetShowCache() {
	showCacheMu.Lock()
	showCache = make(map[string]cachedShowEntry)
	showCacheMu.Unlock()
}

type tvmazeRecorder struct {
	mu     sync.Mutex
	counts map[string]int
}

func newTVMazeRecorder() *tvmazeRecorder {
	return &tvmazeRecorder{counts: make(map[string]int)}
}

func (r *tvmazeRecorder) inc(key string) {
	r.mu.Lock()
	r.counts[key]++
	r.mu.Unlock()
}

func (r *tvmazeRecorder) get(key string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.counts[key]
}

const show82Fixture = `{
	"id":82,
	"name":"Игра престолов",
	"premiered":"2011-04-17",
	"image":{"medium":"https://static.tvmaze.com/show-medium.jpg","original":"https://static.tvmaze.com/show-original.jpg"},
	"network":{"name":"HBO"},
	"_embedded":{"episodes":[
		{"id":1001,"name":"Зима близко","season":1,"number":1,"airdate":"2011-04-17","airtime":"21:00","runtime":62,"rating":{"average":8.1},"image":{"medium":"https://static.tvmaze.com/ep1-med.jpg","original":"https://static.tvmaze.com/ep1-orig.jpg"},"summary":"<p>Пилот &amp; <b>начало</b></p>"},
		{"id":1002,"name":"Королевский тракт","season":1,"number":2,"airdate":"2011-04-24","airtime":"22:00","runtime":null,"rating":{"average":null},"image":null,"summary":null},
		{"id":1003,"name":"","season":1,"number":3,"airdate":"2011-05-01","airtime":"","runtime":55,"rating":{"average":7.5},"image":{"medium":null,"original":"https://static.tvmaze.com/ep3-orig.jpg"},"summary":""},
		{"id":1004,"name":"Спецвыпуск","season":0,"number":null,"airdate":"2010-12-05","airtime":"","runtime":10,"rating":{"average":null},"image":null,"summary":"Specials"},
		{"id":1005,"name":"Серия 2-1","season":2,"number":1,"airdate":"2012-04-01","airtime":"21:00","runtime":50,"rating":{"average":8.5},"image":{"medium":"https://static.tvmaze.com/s2e1.jpg"},"summary":"Season 2"},
		{"id":1006,"name":"Без даты","season":2,"number":2,"airdate":null,"airtime":null,"runtime":50,"rating":{"average":7.0},"image":null,"summary":"No date"}
	]}
}`

func TestTVMazeSeasonsSummaryAndEpisodes(t *testing.T) {
	resetShowCache()
	recorder := newTVMazeRecorder()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.inc(r.URL.Path)
		if r.URL.Path != "/shows/82" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("embed") != "episodes" {
			t.Errorf("embed = %q, want episodes", r.URL.Query().Get("embed"))
		}
		if !strings.Contains(r.Header.Get("User-Agent"), "OmniCinema") {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		_, _ = w.Write([]byte(show82Fixture))
	}))
	defer server.Close()
	client := New(server.URL, server.Client())

	summary, err := client.Seasons(context.Background(), "tvmaze:82", 0)
	if err != nil {
		t.Fatalf("Seasons summary: %v", err)
	}
	if len(summary) != 3 {
		t.Fatalf("seasons = %d, want 3: %+v", len(summary), summary)
	}
	if summary[0].SeasonNumber != 0 || summary[0].Name != "Спецвыпуски" || summary[0].EpisodeCount != 1 || summary[0].AirDate != "2010-12-05" {
		t.Fatalf("specials season wrong: %+v", summary[0])
	}
	if summary[1].SeasonNumber != 1 || summary[1].Name != "Сезон 1" || summary[1].EpisodeCount != 3 || summary[1].AirDate != "2011-04-17" {
		t.Fatalf("season 1 summary wrong: %+v", summary[1])
	}
	if summary[2].SeasonNumber != 2 || summary[2].EpisodeCount != 2 || summary[2].AirDate != "2012-04-01" {
		t.Fatalf("season 2 summary wrong: %+v", summary[2])
	}
	if summary[1].PosterURL != "https://static.tvmaze.com/show-medium.jpg" {
		t.Fatalf("poster = %q, want medium image", summary[1].PosterURL)
	}
	for _, season := range summary {
		if season.Episodes == nil || len(season.Episodes) != 0 {
			t.Fatalf("summary episodes must be non-nil empty: %+v", season)
		}
	}

	season1, err := client.Seasons(context.Background(), "tvmaze:82", 1)
	if err != nil {
		t.Fatalf("Seasons season 1: %v", err)
	}
	if len(season1) != 3 {
		t.Fatalf("seasons = %d, want 3", len(season1))
	}
	if len(season1[1].Episodes) != 3 {
		t.Fatalf("season 1 episodes = %d, want 3: %+v", len(season1[1].Episodes), season1[1].Episodes)
	}
	first := season1[1].Episodes[0]
	if first.SeasonNumber != 1 || first.EpisodeNumber != 1 || first.Name != "Зима близко" || first.Overview != "Пилот & начало" {
		t.Fatalf("episode 1 mapping wrong: %+v", first)
	}
	if first.AirDate != "2011-04-17" || first.StillURL != "https://static.tvmaze.com/ep1-med.jpg" || first.Runtime != 62 || first.Rating != 8.1 {
		t.Fatalf("episode 1 extras wrong: %+v", first)
	}
	second := season1[1].Episodes[1]
	if second.Name != "Королевский тракт" || second.StillURL != "" || second.Runtime != 0 || second.Rating != 0 || second.Overview != "" {
		t.Fatalf("episode 2 null handling wrong: %+v", second)
	}
	third := season1[1].Episodes[2]
	if third.Name != "Серия 3" || third.StillURL != "https://static.tvmaze.com/ep3-orig.jpg" || third.Rating != 7.5 {
		t.Fatalf("episode 3 fallback wrong: %+v", third)
	}
	if len(season1[0].Episodes) != 0 || len(season1[2].Episodes) != 0 {
		t.Fatalf("unrequested seasons must stay empty: %+v", season1)
	}

	season2, err := client.Seasons(context.Background(), "tvmaze:82", 2)
	if err != nil {
		t.Fatalf("Seasons season 2: %v", err)
	}
	if len(season2[2].Episodes) != 2 || len(season2[1].Episodes) != 0 {
		t.Fatalf("season 2 episodes mapping wrong: %+v", season2)
	}
	if season2[2].Episodes[1].EpisodeNumber != 2 || season2[2].Episodes[1].AirDate != "" {
		t.Fatalf("episode without airdate mapped wrong: %+v", season2[2].Episodes[1])
	}

	if calls := recorder.get("/shows/82"); calls != 1 {
		t.Fatalf("/shows/82 calls = %d, want 1 (show cached for 30 min)", calls)
	}
}

func TestTVMazeSeasonsSkipAndErrors(t *testing.T) {
	resetShowCache()
	recorder := newTVMazeRecorder()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.inc(r.URL.Path)
		if r.URL.Path == "/shows/500" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"id":9,"name":"Show","_embedded":{"episodes":[]}}`))
	}))
	defer server.Close()
	client := New(server.URL, server.Client())

	if seasons, err := client.Seasons(context.Background(), "tmdb:1399", 0); err != nil || seasons != nil {
		t.Fatalf("foreign prefix must return nil,nil: %+v, %v", seasons, err)
	}
	if seasons, err := client.Seasons(context.Background(), "tvmaze:abc", 0); err != nil || seasons == nil || len(seasons) != 0 {
		t.Fatalf("malformed id must return handled empty: %+v, %v", seasons, err)
	}
	if seasons, err := client.Seasons(context.Background(), "tvmaze:", 0); err != nil || seasons == nil || len(seasons) != 0 {
		t.Fatalf("empty id must return handled empty: %+v, %v", seasons, err)
	}
	if _, err := client.Seasons(context.Background(), "tvmaze:9", 101); err == nil || !strings.Contains(err.Error(), "сезон") {
		t.Fatalf("invalid season error = %v", err)
	}
	if _, err := client.Seasons(context.Background(), "tvmaze:500", 0); err == nil || !strings.Contains(err.Error(), "TVMaze") || !strings.Contains(err.Error(), "500") {
		t.Fatalf("HTTP error = %v", err)
	}
	emptySeason, err := client.Seasons(context.Background(), "tvmaze:9", 0)
	if err != nil || emptySeason == nil || len(emptySeason) != 0 {
		t.Fatalf("show without episodes must return handled empty: %+v, %v", emptySeason, err)
	}
	noBase := New("", server.Client())
	if _, err := noBase.Seasons(context.Background(), "tvmaze:9", 0); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("empty baseURL error = %v", err)
	}
	if recorder.get("/shows/9") != 1 {
		t.Fatalf("expected one network call for /shows/9, got %d", recorder.get("/shows/9"))
	}
}

func scheduleServer(t *testing.T, recorder *tvmazeRecorder) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.inc(r.URL.Path)
		switch r.URL.Path {
		case "/search/shows":
			switch r.URL.Query().Get("q") {
			case "Дом Дракона":
				_, _ = w.Write([]byte(`[
					{"score":0.9,"show":{"id":900,"name":"Дом Дракона","premiered":"2022-08-21"}},
					{"score":0.7,"show":{"id":901,"name":"Дом Дракона: Наследие","premiered":"2024-01-01"}},
					{"score":0.5,"show":{"id":902,"name":"Дом Дракона","premiered":"2005-01-01"}}
				]`))
			case "Matrix":
				_, _ = w.Write([]byte(`[
					{"score":0.8,"show":{"id":500,"name":"The Matrix","premiered":"1993-01-01"}},
					{"score":0.9,"show":{"id":501,"name":"Matrix","premiered":"1999-03-31"}},
					{"score":0.3,"show":{"id":503,"name":"Unrelated","premiered":"1999-01-01"}}
				]`))
			default:
				_, _ = w.Write([]byte(`[]`))
			}
		case "/shows/900":
			_, _ = w.Write([]byte(`{
				"id":900,"name":"House of the Dragon","premiered":"2022-08-21",
				"image":{"medium":"https://static.tvmaze.com/900.jpg","original":"https://static.tvmaze.com/900-orig.jpg"},
				"network":{"name":"HBO"},
				"_embedded":{"episodes":[
					{"id":9001,"name":"Наследник","season":1,"number":1,"airdate":"2027-01-02","airtime":"21:00","runtime":60,"rating":{"average":8.0},"image":{"medium":"https://static.tvmaze.com/e1.jpg"},"summary":"<p>Пилот</p>"},
					{"id":9002,"name":"Принц-разбойник","season":1,"number":2,"airdate":"2027-01-03","airtime":"21:00","image":{"medium":null,"original":"https://static.tvmaze.com/e2-orig.jpg"},"summary":"Второй"},
					{"id":9003,"name":"Третий","season":1,"number":3,"airdate":"2027-01-01","airtime":"20:00","image":null,"summary":"Третий"},
					{"id":9009,"name":"Наследник (дубль)","season":1,"number":1,"airdate":"2027-01-02","airtime":"21:00","summary":"Дубль"},
					{"id":9004,"name":"Вне окна позже","season":1,"number":4,"airdate":"2027-01-20","airtime":"21:00"},
					{"id":9005,"name":"Вне окна раньше","season":1,"number":5,"airdate":"2026-12-31","airtime":"21:00"},
					{"id":9006,"name":"Без даты","season":1,"number":6,"airdate":null}
				]}
			}`))
		case "/shows/501":
			_, _ = w.Write([]byte(`{
				"id":501,"name":"Matrix","premiered":"1999-03-31",
				"webChannel":{"name":"Netflix"},
				"_embedded":{"episodes":[
					{"id":5011,"name":"Reloaded","season":2,"number":1,"airdate":"2027-01-05","airtime":"10:00","image":{"medium":null,"original":"https://static.tvmaze.com/501-1.jpg"},"summary":"Neo"},
					{"id":5012,"name":"","season":2,"number":2,"airdate":"2027-01-02","airtime":"","summary":""}
				]}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestScheduleEpisodesWindowDedupeSortCache(t *testing.T) {
	resetShowCache()
	recorder := newTVMazeRecorder()
	server := scheduleServer(t, recorder)
	defer server.Close()
	client := New(server.URL, server.Client())

	from := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2027, 1, 7, 0, 0, 0, 0, time.UTC)
	shows := []catalog.ScheduleShow{
		{Title: "Дом Дракона", Year: 2022},
		{MediaID: "tvmaze:501", Title: "Матрица"},
		{Title: "Неизвестный"},
		{MediaID: "tvmaze:abc"},
	}
	episodes, err := client.ScheduleEpisodes(context.Background(), shows, from, to)
	if err != nil {
		t.Fatalf("ScheduleEpisodes: %v", err)
	}
	if len(episodes) != 5 {
		t.Fatalf("episodes = %d, want 5: %+v", len(episodes), episodes)
	}
	type wantEpisode struct {
		mediaID string
		airdate string
		airtime string
		season  int
		episode int
		name    string
	}
	wants := []wantEpisode{
		{"tvmaze:900", "2027-01-01", "20:00", 1, 3, "Третий"},
		{"tvmaze:900", "2027-01-02", "21:00", 1, 1, "Наследник"},
		{"tvmaze:501", "2027-01-02", "", 2, 2, "Серия 2"},
		{"tvmaze:900", "2027-01-03", "21:00", 1, 2, "Принц-разбойник"},
		{"tvmaze:501", "2027-01-05", "10:00", 2, 1, "Reloaded"},
	}
	for i, want := range wants {
		got := episodes[i]
		if got.MediaID != want.mediaID || got.Airdate != want.airdate || got.Airtime != want.airtime ||
			got.Season != want.season || got.Episode != want.episode || got.Name != want.name {
			t.Fatalf("episode[%d] = %+v, want %+v", i, got, want)
		}
	}
	first := episodes[1]
	if first.ShowTitle != "Дом Дракона" || first.Network != "HBO" || first.ImageURL != "https://static.tvmaze.com/e1.jpg" || first.Overview != "Пилот" {
		t.Fatalf("episode fields wrong: %+v", first)
	}
	if episodes[2].ShowTitle != "Матрица" || episodes[2].Network != "Netflix" || episodes[2].ImageURL != "" {
		t.Fatalf("webChannel fallback/title wrong: %+v", episodes[2])
	}
	if episodes[3].ImageURL != "https://static.tvmaze.com/e2-orig.jpg" {
		t.Fatalf("episode original image fallback = %q", episodes[3].ImageURL)
	}
	if episodes[0].ImageURL != "https://static.tvmaze.com/900.jpg" {
		t.Fatalf("episode show image fallback = %q", episodes[0].ImageURL)
	}
	if episodes[4].ImageURL != "https://static.tvmaze.com/501-1.jpg" || episodes[4].Overview != "Neo" {
		t.Fatalf("501 episode mapping wrong: %+v", episodes[4])
	}

	// Second call uses the per-show cache (no extra /shows requests).
	if _, err := client.ScheduleEpisodes(context.Background(), shows, from, to); err != nil {
		t.Fatalf("second ScheduleEpisodes: %v", err)
	}
	if recorder.get("/shows/900") != 1 || recorder.get("/shows/501") != 1 {
		t.Fatalf("show details cache miss: 900=%d 501=%d", recorder.get("/shows/900"), recorder.get("/shows/501"))
	}

	// Inclusive window boundaries and search matching by title + year ±1.
	jan2 := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	windowEpisodes, err := client.ScheduleEpisodes(context.Background(), []catalog.ScheduleShow{{Title: "Matrix", Year: 1999}}, jan2, jan2)
	if err != nil {
		t.Fatalf("window ScheduleEpisodes: %v", err)
	}
	if len(windowEpisodes) != 1 || windowEpisodes[0].MediaID != "tvmaze:501" || windowEpisodes[0].Episode != 2 || windowEpisodes[0].Name != "Серия 2" {
		t.Fatalf("window/filter matching wrong: %+v", windowEpisodes)
	}
	if recorder.get("/shows/500") != 0 {
		t.Fatalf("year filter must skip The Matrix (1993): /shows/500 calls = %d", recorder.get("/shows/500"))
	}
}

func TestTVMazeDetailsTimeout(t *testing.T) {
	resetShowCache()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	client := New(server.URL, server.Client())
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := client.Seasons(ctx, "tvmaze:900", 0); err == nil {
		t.Fatal("Seasons timeout must return an error")
	}
	if _, err := client.ScheduleEpisodes(ctx, []catalog.ScheduleShow{{MediaID: "tvmaze:900"}},
		time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 7, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("ScheduleEpisodes timeout must return an error")
	}
}

func TestScheduleEpisodesErrorsAndDegradation(t *testing.T) {
	resetShowCache()
	recorder := newTVMazeRecorder()
	server := scheduleServer(t, recorder)
	defer server.Close()
	client := New(server.URL, server.Client())

	from := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2027, 1, 7, 0, 0, 0, 0, time.UTC)

	// Unmatched show is skipped without error.
	unmatched, err := client.ScheduleEpisodes(context.Background(), []catalog.ScheduleShow{{Title: "Неизвестный"}}, from, to)
	if err != nil || unmatched == nil || len(unmatched) != 0 {
		t.Fatalf("unmatched = %+v, %v", unmatched, err)
	}
	// Empty request / inverted window are handled empty.
	empty, err := client.ScheduleEpisodes(context.Background(), nil, from, to)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty shows = %+v, %v", empty, err)
	}
	inverted, err := client.ScheduleEpisodes(context.Background(), []catalog.ScheduleShow{{MediaID: "tvmaze:900"}}, to, from)
	if err != nil || inverted == nil || len(inverted) != 0 {
		t.Fatalf("inverted window = %+v, %v", inverted, err)
	}
	// Partial failure still returns resolved shows.
	partial, err := client.ScheduleEpisodes(context.Background(), []catalog.ScheduleShow{
		{MediaID: "tvmaze:404"},
		{MediaID: "tvmaze:900"},
	}, from, to)
	if err != nil || len(partial) != 3 {
		t.Fatalf("partial failure = %+v, %v", partial, err)
	}
	// All requested shows failing surfaces an error.
	if _, err := client.ScheduleEpisodes(context.Background(), []catalog.ScheduleShow{{MediaID: "tvmaze:404"}}, from, to); err == nil || !strings.Contains(err.Error(), "TVMaze") {
		t.Fatalf("all-failing error = %v", err)
	}
	noBase := New("", server.Client())
	if _, err := noBase.ScheduleEpisodes(context.Background(), []catalog.ScheduleShow{{MediaID: "tvmaze:900"}}, from, to); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("empty baseURL error = %v", err)
	}
}
