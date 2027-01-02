package torrents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const animegardenTestPage1 = `{"status":"OK","resources":[
	{"id":2460773,"provider":"dmhy","providerId":"726840","title":"[GM-Team] Тест 01","href":"https://share.dmhy.org/topics/view/1.html","type":"动画","magnet":"magnet:?xt=urn:btih:2GNGSMW4EG3PVGHXHDKBCNHUIPXFK36O","size":3006476288,"createdAt":"2026-09-12T13:00:00.000Z"},
	{"id":2,"provider":"dmhy","title":"[Hex] Test 02","type":"动画","magnet":"magnet:?xt=urn:btih:ABCDEF0123456789ABCDEF0123456789ABCDEF01&dn=test","size":39426048,"createdAt":"2026-01-13T11:03:00.000Z"},
	{"id":3,"title":"No magnet","magnet":"","size":10},
	{"id":4,"title":"No btih","magnet":"magnet:?dn=NoHash","size":10},
	{"id":5,"title":"Bad hash","magnet":"magnet:?xt=urn:btih:not-a-valid-hash","size":10},
	{"id":6,"title":"[GM-Team] duplicate","magnet":"magnet:?xt=urn:btih:2GNGSMW4EG3PVGHXHDKBCNHUIPXFK36O","size":1}
],"pagination":{"page":1,"pageSize":50,"complete":false},"filter":{"search":["Тест"]}}`

const animegardenTestPage2 = `{"status":"OK","resources":[
	{"id":7,"provider":"moe","providerId":"66338e55bfe5da0007e84342","title":"[Fan] Тест 03","type":"音乐","magnet":"magnet:?xt=urn:btih:85E3BC0E655397E1F60FE5E9B564F807264F37EE","size":871208960,"createdAt":"2024-05-02T13:00:05.468Z"},
	{"id":8,"title":"[GM-Team] duplicate page2","magnet":"magnet:?xt=urn:btih:2GNGSMW4EG3PVGHXHDKBCNHUIPXFK36O","size":1}
],"pagination":{"page":2,"pageSize":50,"complete":false}}`

func TestAnimeGardenSearch(t *testing.T) {
	var gotPath string
	var rawQueries []string
	var gotSearch, gotPageSize, gotUserAgent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		rawQueries = append(rawQueries, r.URL.RawQuery)
		gotSearch = r.URL.Query().Get("search")
		gotPageSize = r.URL.Query().Get("pageSize")
		gotUserAgent = r.Header.Get("User-Agent")
		switch r.URL.Query().Get("page") {
		case "1":
			_, _ = w.Write([]byte(animegardenTestPage1))
		case "2":
			_, _ = w.Write([]byte(animegardenTestPage2))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	client := NewAnimeGarden(server.URL+"/", "animegarden_custom", server.Client())
	if client.ID() != "animegarden_custom" {
		t.Fatalf("id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "Тест")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotPath != "/resources" || gotSearch != "Тест" || gotPageSize != "50" || gotUserAgent != "OmniCinema-Hub/1.0" {
		t.Fatalf("request = path %q search %q pageSize %q ua %q", gotPath, gotSearch, gotPageSize, gotUserAgent)
	}
	if len(rawQueries) != 2 {
		t.Fatalf("requests = %d, want 2 (pages 1 and 2): %v", len(rawQueries), rawQueries)
	}
	wantPage1 := (url.Values{"page": {"1"}, "pageSize": {"50"}, "search": {"Тест"}}).Encode()
	wantPage2 := (url.Values{"page": {"2"}, "pageSize": {"50"}, "search": {"Тест"}}).Encode()
	if rawQueries[0] != wantPage1 || rawQueries[1] != wantPage2 {
		t.Fatalf("raw queries = %v, want [%q %q]", rawQueries, wantPage1, wantPage2)
	}
	if len(results) != 3 {
		t.Fatalf("results = %d, want 3: %+v", len(results), results)
	}

	first := results[0]
	if first.Title != "[GM-Team] Тест 01" ||
		first.MagnetURI != "magnet:?xt=urn:btih:2GNGSMW4EG3PVGHXHDKBCNHUIPXFK36O" ||
		first.InfoHash != "2gngsmw4eg3pvghxhdkbcnhuipxfk36o" ||
		first.SizeBytes != 3006476288 || first.Seeders != 0 ||
		first.Tracker != "AnimeGarden" || first.Category != "动画" ||
		first.PublishDate != "2026-09-12T13:00:00.000Z" {
		t.Fatalf("unexpected first result: %+v", first)
	}
	second := results[1]
	if second.Title != "[Hex] Test 02" ||
		second.MagnetURI != "magnet:?xt=urn:btih:ABCDEF0123456789ABCDEF0123456789ABCDEF01&dn=test" ||
		second.InfoHash != "abcdef0123456789abcdef0123456789abcdef01" ||
		second.SizeBytes != 39426048 {
		t.Fatalf("unexpected hex result: %+v", second)
	}
	third := results[2]
	if third.Title != "[Fan] Тест 03" ||
		third.InfoHash != "85e3bc0e655397e1f60fe5e9b564f807264f37ee" ||
		third.SizeBytes != 871208960 || third.Category != "音乐" ||
		third.PublishDate != "2024-05-02T13:00:05.468Z" {
		t.Fatalf("unexpected page2 result: %+v", third)
	}
}

func TestAnimeGardenEmptyStopsPagination(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte(`{"status":"OK","resources":[],"pagination":{"page":1,"pageSize":50,"complete":true},"filter":{"search":["none"]}}`))
	}))
	defer server.Close()
	client := NewAnimeGarden(server.URL, "", server.Client())
	if client.ID() != "animegarden_public" {
		t.Fatalf("default id = %q", client.ID())
	}
	results, err := client.Search(context.Background(), "none")
	if err != nil {
		t.Fatalf("empty result must not be an error: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("results = %d, want 0: %+v", len(results), results)
	}
	if requests != 1 {
		t.Fatalf("requests = %d, want 1 (no page2 after empty page1)", requests)
	}
}

func TestAnimeGardenPartialPage2Failure(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Query().Get("page") == "2" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"status":"OK","resources":[{"id":1,"title":"[GM] Item","type":"动画","magnet":"magnet:?xt=urn:btih:2GNGSMW4EG3PVGHXHDKBCNHUIPXFK36O","size":10}]}`))
	}))
	defer server.Close()
	client := NewAnimeGarden(server.URL, "animegarden_public", server.Client())
	results, err := client.Search(context.Background(), "item")
	if err != nil {
		t.Fatalf("partial page2 failure must keep page1 results: %v", err)
	}
	if requests != 2 {
		t.Fatalf("requests = %d, want 2", requests)
	}
	if len(results) != 1 || results[0].Title != "[GM] Item" {
		t.Fatalf("results = %+v, want page1 item", results)
	}
}

func TestAnimeGardenErrors(t *testing.T) {
	if _, err := NewAnimeGarden("http://example.invalid", "id", nil).Search(context.Background(), "   "); err == nil || !strings.Contains(err.Error(), "пустой") {
		t.Fatalf("empty query error = %v", err)
	}
	if _, err := NewAnimeGarden("", "id", nil).Search(context.Background(), "test"); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("missing base_url error = %v", err)
	}

	cases := []struct {
		name    string
		handler http.HandlerFunc
		wantErr string
	}{
		{
			name: "http-500",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
			},
			wantErr: "HTTP 500",
		},
		{
			name: "malformed-json",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"status":"OK","resources":[`))
			},
			wantErr: "AnimeGarden",
		},
		{
			name: "wrong-shape",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{}`))
			},
			wantErr: "AnimeGarden",
		},
		{
			name: "status-error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"status":"error","message":"bad query"}`))
			},
			wantErr: "bad query",
		},
		{
			name: "oversized",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(strings.Repeat("a", maxTorrentResponseBytes+10)))
			},
			wantErr: "лимит",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(tc.handler)
			defer server.Close()
			client := NewAnimeGarden(server.URL, "animegarden_public", server.Client())
			_, err := client.Search(context.Background(), "test")
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}

	t.Run("timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		}))
		defer server.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		client := NewAnimeGarden(server.URL, "animegarden_public", server.Client())
		if _, err := client.Search(ctx, "test"); err == nil {
			t.Fatal("expected timeout error")
		}
	})
}

func TestLiveAnimeGarden(t *testing.T) {
	base := torrentAggregatorLiveBase("OMNICINEMA_LIVE_ANIMEGARDEN_BASE", "https://api.animes.garden")
	if base == "" {
		t.Skip("OMNICINEMA_LIVE_ANIMEGARDEN_BASE не задан")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	client := NewAnimeGarden(base, "animegarden_public", &http.Client{Timeout: 20 * time.Second})
	results, err := client.Search(ctx, "test")
	if err != nil {
		t.Fatalf("AnimeGarden live search: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("AnimeGarden live search returned 0 results")
	}
	first := results[0]
	if first.Title == "" || first.InfoHash == "" || !strings.HasPrefix(strings.ToLower(first.MagnetURI), "magnet:?") || first.Tracker != "AnimeGarden" {
		t.Fatalf("AnimeGarden live first result invalid: %+v", first)
	}
	t.Logf("AnimeGarden live OK: %d results; first: title=%q hash=%s size=%d category=%q date=%s",
		len(results), first.Title, first.InfoHash, first.SizeBytes, first.Category, first.PublishDate)
}
