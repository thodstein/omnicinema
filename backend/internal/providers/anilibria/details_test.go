package anilibria

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const release3401Fixture = `{
	"id":3401,
	"alias":"mahou-shoujo-madoka-magica",
	"year":2011,
	"name":{"main":"Девочка-волшебница Мадока★Магика","english":"Mahou Shoujo Madoka★Magica"},
	"description":"<p>История</p>",
	"poster":{"src":"/storage/releases/posters/3401/x.jpg"},
	"episodes":[
		{"ordinal":3,"name":"Третья серия","preview":"/storage/releases/episodes/3401/3.jpg"},
		{"ordinal":1,"name":"Первая серия","preview":{"src":"/storage/releases/episodes/3401/1.jpg"}},
		{"ordinal":2,"name":null,"preview":"https://cdn.example/ep2.jpg"},
		{"ordinal":0,"name":"Служебная"},
		{"ordinal":4,"name":"Четвёртая","preview":null}
	]
}`

type anilibriaRecorder struct {
	mu   sync.Mutex
	path []string
}

func (r *anilibriaRecorder) add(path string) {
	r.mu.Lock()
	r.path = append(r.path, path)
	r.mu.Unlock()
}

func (r *anilibriaRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.path)
}

func TestAnilibriaSeasonsMapping(t *testing.T) {
	recorder := &anilibriaRecorder{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.add(r.URL.Path)
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "OmniCinema") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Header.Get("Accept") != "application/json" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/api/v1/anime/releases/3401", "/api/v1/anime/releases/mahou-shoujo-madoka-magica":
			_, _ = w.Write([]byte(release3401Fixture))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := New(server.URL, "", Options{}, server.Client())

	summary, err := client.Seasons(context.Background(), "anilibria:3401", 0)
	if err != nil {
		t.Fatalf("Seasons summary: %v", err)
	}
	if len(summary) != 1 {
		t.Fatalf("seasons = %d, want 1: %+v", len(summary), summary)
	}
	season := summary[0]
	if season.SeasonNumber != 1 || season.Name != "Сезон 1" || season.EpisodeCount != 4 {
		t.Fatalf("season summary wrong: %+v", season)
	}
	if season.PosterURL != server.URL+"/storage/releases/posters/3401/x.jpg" {
		t.Fatalf("poster = %q", season.PosterURL)
	}
	if season.Episodes == nil || len(season.Episodes) != 0 {
		t.Fatalf("summary episodes must be non-nil empty: %+v", season.Episodes)
	}

	byAlias, err := client.Seasons(context.Background(), "anilibria:mahou-shoujo-madoka-magica", 1)
	if err != nil {
		t.Fatalf("Seasons by alias: %v", err)
	}
	if len(byAlias) != 1 || len(byAlias[0].Episodes) != 4 {
		t.Fatalf("episodes = %d, want 4: %+v", len(byAlias[0].Episodes), byAlias[0].Episodes)
	}
	episodes := byAlias[0].Episodes
	wantOrdinals := []int{1, 2, 3, 4}
	for i, want := range wantOrdinals {
		if episodes[i].EpisodeNumber != want || episodes[i].SeasonNumber != 1 {
			t.Fatalf("episode[%d] numbering wrong: %+v", i, episodes[i])
		}
	}
	if episodes[0].Name != "Первая серия" || episodes[0].StillURL != server.URL+"/storage/releases/episodes/3401/1.jpg" {
		t.Fatalf("episode 1 mapping wrong: %+v", episodes[0])
	}
	if episodes[1].Name != "Серия 2" || episodes[1].StillURL != "https://cdn.example/ep2.jpg" {
		t.Fatalf("episode 2 fallback wrong: %+v", episodes[1])
	}
	if episodes[2].Name != "Третья серия" || episodes[2].StillURL != server.URL+"/storage/releases/episodes/3401/3.jpg" {
		t.Fatalf("episode 3 mapping wrong: %+v", episodes[2])
	}
	if episodes[3].Name != "Четвёртая" || episodes[3].StillURL != "" {
		t.Fatalf("episode 4 mapping wrong: %+v", episodes[3])
	}

	otherSeason, err := client.Seasons(context.Background(), "anilibria:3401", 2)
	if err != nil || len(otherSeason) != 1 || len(otherSeason[0].Episodes) != 0 || otherSeason[0].EpisodeCount != 4 {
		t.Fatalf("season 2 must keep season 1 summary without episodes: %+v, %v", otherSeason, err)
	}
	if recorder.count() != 3 {
		t.Fatalf("requests = %d, want 3: %+v", recorder.count(), recorder.path)
	}
}

func TestAnilibriaSeasonsSkipAndErrors(t *testing.T) {
	recorder := &anilibriaRecorder{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.add(r.URL.Path)
		switch r.URL.Path {
		case "/api/v1/anime/releases/404":
			w.WriteHeader(http.StatusNotFound)
		case "/api/v1/anime/releases/500":
			w.WriteHeader(http.StatusInternalServerError)
		case "/api/v1/anime/releases/boom":
			_, _ = w.Write([]byte(`{not json`))
		case "/api/v1/anime/releases/bom":
			_, _ = w.Write([]byte("\xEF\xBB\xBF" + release3401Fixture))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := New(server.URL, "", Options{}, server.Client())

	if seasons, err := client.Seasons(context.Background(), "tmdb:1399", 0); err != nil || seasons != nil {
		t.Fatalf("foreign prefix must return nil,nil: %+v, %v", seasons, err)
	}
	for _, mediaID := range []string{"anilibria:", "anilibria:../secret", "anilibria:bad id"} {
		seasons, err := client.Seasons(context.Background(), mediaID, 0)
		if err != nil || seasons == nil || len(seasons) != 0 {
			t.Fatalf("invalid ref %q: seasons=%+v err=%v, want handled empty", mediaID, seasons, err)
		}
	}
	if recorder.count() != 0 {
		t.Fatalf("skipped/invalid refs must not call network: %+v", recorder.path)
	}

	if _, err := client.Seasons(context.Background(), "anilibria:3401", 101); err == nil || !strings.Contains(err.Error(), "сезон") {
		t.Fatalf("invalid season error = %v", err)
	}
	if _, err := client.Seasons(context.Background(), "anilibria:404", 0); err == nil || !strings.Contains(err.Error(), "AniLibria") || !strings.Contains(err.Error(), "404") {
		t.Fatalf("404 error = %v", err)
	}
	if _, err := client.Seasons(context.Background(), "anilibria:500", 0); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("500 error = %v", err)
	}
	if _, err := client.Seasons(context.Background(), "anilibria:boom", 0); err == nil || !strings.Contains(err.Error(), "разбор") {
		t.Fatalf("invalid JSON error = %v", err)
	}
	bom, err := client.Seasons(context.Background(), "anilibria:bom", 0)
	if err != nil || len(bom) != 1 || bom[0].EpisodeCount != 4 {
		t.Fatalf("BOM fixture failed: %+v, %v", bom, err)
	}
	noBase := New("", "", Options{}, server.Client())
	if _, err := noBase.Seasons(context.Background(), "anilibria:3401", 0); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("empty baseURL error = %v", err)
	}
}
