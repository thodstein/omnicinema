package dailymotion

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDailymotionSearchHomeAndIDs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/videos" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("search") == "" || !strings.Contains(r.URL.Query().Get("fields"), "thumbnail_480_url") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		limit := r.URL.Query().Get("limit")
		if limit != "2" && limit != "20" && limit != "24" {
			t.Errorf("unexpected limit %q", limit)
		}
		_, _ = io.WriteString(w, `{"page":1,"limit":2,"has_more":true,"list":[
			{"id":"x4tqxu","title":"Live Concert","thumbnail_480_url":"https://s.dmcdn.net/x4.jpg","url":"https://www.dailymotion.com/video/x4tqxu","duration":219,"created_time":1700000000,"owner":{"screenname":"MusicFest"}},
			{"id":"","title":"Broken"},
			{"id":"x4tqxu","title":"Duplicate"},
			{"id":"x90788y","title":"Clip 2","thumbnail_480_url":"https://s.dmcdn.net/x9.jpg","url":"https://www.dailymotion.com/video/x90788y","duration":17,"created_time":1600000000,"owner":{"screenname":"Clips"}}
		]}`)
	}))
	defer server.Close()

	client := New("dailymotion_concerts", server.URL, "https://cdndirector.dailymotion.com", "concerts", "concert", "Концерты", "live concert", server.Client())
	if client.ID() != "dailymotion_concerts" || len(client.Categories()) != 1 || client.Categories()[0] != "concerts" {
		t.Fatalf("provider metadata wrong")
	}
	cards, err := client.Search(context.Background(), "live concert", 2)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d: %+v", len(cards), cards)
	}
	first := cards[0]
	if first.ID != "dailymotion:x4tqxu" || first.MediaType != "concert" || first.Category != "concerts" ||
		first.Title != "Live Concert" || first.OriginalTitle != "MusicFest" || first.Year != 2023 ||
		first.PosterURL != "https://s.dmcdn.net/x4.jpg" || first.SourceURL != "https://www.dailymotion.com/video/x4tqxu" {
		t.Fatalf("unexpected card: %+v", first)
	}
	shelves, err := client.Home(context.Background(), "concerts")
	if err != nil || len(shelves) != 1 || shelves[0].Title != "Концерты" || len(shelves[0].Items) == 0 {
		t.Fatalf("Home: %+v, %v", shelves, err)
	}
	if other, err := client.Home(context.Background(), "clips"); err != nil || other != nil {
		t.Fatalf("wrong category Home = %+v, %v", other, err)
	}
	if _, err := client.Search(context.Background(), "   ", 5); err == nil {
		t.Fatal("empty query must fail")
	}
	if got := DailymotionID("dailymotion:x4tqxu", ""); got != "x4tqxu" {
		t.Fatalf("id from media = %q", got)
	}
	if got := DailymotionID("", "https://www.dailymotion.com/video/x90788y?playlist=1"); got != "x90788y" {
		t.Fatalf("id from url = %q", got)
	}
	if got := DailymotionID("", "https://dai.ly/x4tqxu"); got != "x4tqxu" {
		t.Fatalf("id from short url = %q", got)
	}
	if got := DailymotionID("", "https://example.com/none"); got != "" {
		t.Fatalf("unknown id = %q", got)
	}
	for _, bad := range []string{
		"dailymotion:../video/x71oeo5",
		"dailymotion:x71oeo5/../../admin",
		"dailymotion:x71oeo5?x=1",
		"dailymotion:",
		"https://www.dailymotion.com/video/../../etc/passwd",
		"javascript:alert(1)//video/x71oeo5",
		"file:///video/x71oeo5",
	} {
		if got := DailymotionID("", bad); got != "" {
			t.Errorf("unsafe Dailymotion id %q accepted as %q", bad, got)
		}
	}
	if got := DailymotionID("dailymotion:abc/def", ""); got != "" {
		t.Fatalf("media_id traversal accepted: %q", got)
	}
}

func TestDailymotionErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	client := New("dailymotion_concerts", server.URL, server.URL, "concerts", "concert", "", "live", server.Client())
	if _, err := client.Search(context.Background(), "music", 5); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("429 error = %v", err)
	}
	badJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{broken`)
	}))
	defer badJSON.Close()
	if _, err := New("dailymotion_concerts", badJSON.URL, badJSON.URL, "concerts", "concert", "", "live", badJSON.Client()).Search(context.Background(), "music", 5); err == nil {
		t.Fatal("bad JSON must fail")
	}
	if _, err := New("dailymotion_concerts", "", server.URL, "concerts", "concert", "", "live", server.Client()).Search(context.Background(), "music", 5); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("missing API base_url error = %v", err)
	}
}
