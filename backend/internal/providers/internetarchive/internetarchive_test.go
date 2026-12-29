package internetarchive

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestInternetArchiveProviderSearchHomeAndMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/advancedsearch.php":
			q := r.URL.Query()
			query := q.Get("q")
			if !strings.Contains(query, "mediatype:movies") || !strings.Contains(query, "feature_films") {
				t.Errorf("unexpected query: %q", query)
			}
			if q.Get("output") != "json" || q.Get("rows") == "" {
				t.Errorf("missing output/rows: %v", q)
			}
			if strings.Contains(query, "matrix") && !strings.Contains(query, `title:"matrix"`) {
				t.Errorf("title query not escaped/wrapped: %q", query)
			}
			if strings.Contains(query, "dracula") {
				_, _ = io.WriteString(w, `{"response":{"numFound":2,"docs":[
					{"identifier":"dracula-1931","title":"Dracula","year":1931,"description":"  <p>Classic &amp; silent</p>  ","subject":["Horror"," Classic ","Horror"],"language":"eng","downloads":5000},
					{"identifier":"../bad","title":"Bad","year":"1939","language":["eng","rus"],"downloads":1},
					{"identifier":"dracula-array-title","title":["Dracula","Array"],"year":"1939/1940","subject":"Drama; Sci-Fi"}
				]}}`)
				return
			}
			_, _ = io.WriteString(w, `{"response":{"numFound":1,"docs":[{"identifier":"ninja-connection","title":"Ninja Connection","year":1980,"downloads":1200}]}}`)
		case "/metadata/ninja-connection":
			_, _ = io.WriteString(w, `{"metadata":{"identifier":"ninja-connection","title":"Ninja Connection","language":"eng"},
				"files":[
					{"name":"Ninja-Connection.mp4","format":"MPEG4","size":"275662794","height":"480","width":"654","length":"5400.5"},
					{"name":"Ninja-Connection_512kb.mp4","format":"MPEG4","size":"100000000","height":"240","width":"320","length":"00:90:00"},
					{"name":"Ninja-Connection.webm","format":"WebM","size":"200000000","height":"720","width":"1280","length":"5400"},
					{"name":"../evil.mp4","format":"MPEG4","size":"200000000","height":"1080"},
					{"name":"cover.jpg","format":"JPEG","size":"1000"},
					{"name":"tiny.mp4","format":"MPEG4","size":"100","height":"1080"}
				]}`)
		case "/metadata/bad-id":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := New(server.URL, Options{ID: "ia", Category: "movies", ShelfTitle: "Архив"}, server.Client())
	if client.ID() != "ia" || len(client.Categories()) != 1 || client.Categories()[0] != "movies" {
		t.Fatalf("provider metadata wrong")
	}
	cards, err := client.Search(context.Background(), "dracula", 5)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2 (bad identifier skipped): %+v", len(cards), cards)
	}
	first := cards[0]
	if first.ID != "ia:dracula-1931" || first.MediaType != "movie" || first.Category != "movies" ||
		first.Title != "Dracula" || first.Year != 1931 ||
		first.PosterURL != server.URL+"/services/img/dracula-1931" ||
		first.SourceURL != server.URL+"/details/dracula-1931" {
		t.Fatalf("unexpected card: %+v", first)
	}
	if first.Overview != "Classic & silent" {
		t.Fatalf("overview = %q", first.Overview)
	}
	if len(first.Genres) != 2 || first.Genres[0] != "Horror" || first.Genres[1] != "Classic" {
		t.Fatalf("genres = %v, want [Horror Classic]", first.Genres)
	}
	if cards[1].Title != "Dracula, Array" || cards[1].Year != 1939 {
		t.Fatalf("flex values not parsed: %+v", cards[1])
	}
	if len(cards[1].Genres) != 2 || cards[1].Genres[0] != "Drama" || cards[1].Genres[1] != "Sci-Fi" {
		t.Fatalf("string subject genres = %v", cards[1].Genres)
	}
	if _, err := client.Search(context.Background(), "   ", 5); err == nil || !strings.Contains(err.Error(), "пустой") {
		t.Fatalf("empty query error = %v", err)
	}
	shelves, err := client.Home(context.Background(), "movies")
	if err != nil || len(shelves) != 1 || shelves[0].Title != "Архив" || len(shelves[0].Items) != 1 {
		t.Fatalf("Home: %+v, %v", shelves, err)
	}
	if other, err := client.Home(context.Background(), "series"); err != nil || other != nil {
		t.Fatalf("wrong category Home = %+v, %v", other, err)
	}

	meta, err := client.FetchMetadata(context.Background(), "ninja-connection")
	if err != nil {
		t.Fatalf("FetchMetadata: %v", err)
	}
	if meta.Title != "Ninja Connection" || len(meta.Files) != 6 {
		t.Fatalf("unexpected metadata: %+v", meta)
	}
	videos := VideoFiles(meta)
	if len(videos) != 3 {
		t.Fatalf("video files = %d, want 3 (traversal/tiny/non-video skipped): %+v", len(videos), videos)
	}
	if videos[0].Name != "Ninja-Connection.webm" || videos[0].Quality != "720p" || videos[0].Duration != 5400 {
		t.Fatalf("highest quality must be first: %+v", videos[0])
	}
	if videos[1].Name != "Ninja-Connection.mp4" || videos[1].Quality != "SD" {
		t.Fatalf("second video unexpected: %+v", videos[1])
	}
	if videos[2].Name != "Ninja-Connection_512kb.mp4" || videos[2].Duration != 5400 {
		t.Fatalf("hh:mm:ss length not parsed: %+v", videos[2])
	}
	download := client.DownloadURL("ninja-connection", "sub dir/Ninja Connection.mp4")
	parsed, err := url.Parse(download)
	if err != nil || !strings.HasPrefix(download, server.URL+"/download/ninja-connection/") || parsed.Path == "" {
		t.Fatalf("DownloadURL = %q, %v", download, err)
	}
	if _, err := client.FetchMetadata(context.Background(), "bad id"); err == nil {
		t.Fatal("invalid identifier must fail")
	}
	if _, err := client.FetchMetadata(context.Background(), "bad-id"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("HTTP error = %v", err)
	}
}

func TestInternetArchiveErrors(t *testing.T) {
	noBase := New("", Options{}, nil)
	if _, err := noBase.Search(context.Background(), "x", 5); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("empty base error = %v", err)
	}
	if _, err := noBase.Home(context.Background(), "movies"); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("empty base home error = %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "broken") {
			_, _ = io.WriteString(w, `{broken`)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	client := New(server.URL, Options{}, server.Client())
	if _, err := client.Search(context.Background(), "x", 5); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("HTTP error = %v", err)
	}
	client2 := New(server.URL+"/broken", Options{}, server.Client())
	if _, err := client2.Search(context.Background(), "x", 5); err == nil || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("JSON error = %v", err)
	}
}
