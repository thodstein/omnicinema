package anime365

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func anime365TestOptions(serverURL string) Options {
	return Options{
		ID:         "anime365",
		BaseURL:    serverURL + "/api",
		ShelfTitle: "Anime365",
	}
}

const anime365SearchFixture = `{"data":[
{"id":30414,"year":2023,"isHentai":0,"type":"tv","title":"Провожающая в последний путь Фрирен / Sousou no Frieren","titles":{"ru":"Провожающая в последний путь Фрирен","en":"Frieren: Beyond Journey's End","romaji":"Sousou no Frieren","ja":"葬送のフリーレン"},"posterUrl":"https://smotret-anime.online/posters/30414.41480234924.jpg","posterUrlSmall":"https://smotret-anime.online/posters/30414.small.jpg","myAnimeListScore":9.24,"descriptions":[{"source":"shikimori.me","value":"Одержав победу над <b>Королём</b> демонов."}],"genres":[{"id":2,"title":"Приключения"},{"id":10,"title":"Фэнтези"},{"id":2,"title":"приключения"}],"url":"https://smotret-anime.co/catalog/sousou-no-frieren-30414"},
{"id":3229,"year":2003,"isHentai":0,"titles":{"ru":"Аниматрица","en":"The Animatrix"},"posterUrl":"javascript:alert(1)","posterUrlSmall":"https://smotret-anime.online/posters/3229.small.jpg","myAnimeListScore":-1,"descriptions":[],"genres":[]},
{"id":3229,"year":2003,"isHentai":0,"titles":{"ru":"Дубликат"}},
{"id":5001,"year":2020,"isHentai":1,"titles":{"ru":"Взрослый тайтл"}},
{"id":0,"year":2020,"isHentai":0,"titles":{"ru":"Нулевой id"}},
{"id":6001,"year":2020,"isHentai":"0","title":"Fallback Title","posterUrl":"javascript:alert(1)","myAnimeListScore":"7.5","descriptions":[{"value":"   "},{"value":"Описание <i>фолбэка</i>"}]}
]}`

func TestAnime365ProviderSearch(t *testing.T) {
	var queries []string
	var lastUA, lastAccept string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/series" {
			http.NotFound(w, r)
			return
		}
		queries = append(queries, r.URL.RawQuery)
		lastUA = r.Header.Get("User-Agent")
		lastAccept = r.Header.Get("Accept")
		if r.URL.Query().Get("query") != "матрица" {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(anime365SearchFixture))
	}))
	defer server.Close()

	client := New(anime365TestOptions(server.URL))
	client.http = server.Client()
	cards, err := client.Search(context.Background(), "матрица", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 3 {
		t.Fatalf("cards = %d, want 3: %+v", len(cards), cards)
	}
	if len(queries) != 1 || !strings.Contains(queries[0], "limit=10") || lastUA != userAgent || lastAccept != "application/json" {
		t.Fatalf("queries=%v ua=%q accept=%q", queries, lastUA, lastAccept)
	}
	first := cards[0]
	if first.ID != "anime365:30414" || first.MediaType != "dorama" || first.Category != "doramas" {
		t.Fatalf("unexpected first card: %+v", first)
	}
	if first.Title != "Провожающая в последний путь Фрирен" || first.OriginalTitle != "Frieren: Beyond Journey's End" {
		t.Fatalf("unexpected titles: %+v", first)
	}
	if first.Year != 2023 || first.PosterURL != "https://smotret-anime.online/posters/30414.41480234924.jpg" {
		t.Fatalf("unexpected year/poster: %+v", first)
	}
	if first.Overview != "Одержав победу над Королём демонов." {
		t.Fatalf("overview = %q", first.Overview)
	}
	if len(first.Genres) != 2 || first.Genres[0] != "Приключения" || first.Genres[1] != "Фэнтези" {
		t.Fatalf("genres = %v", first.Genres)
	}
	if first.Rating != 9.24 || first.RatingSource != "myanimelist" {
		t.Fatalf("rating = %v %q", first.Rating, first.RatingSource)
	}
	if first.SourceURL != server.URL+"/catalog/30414" {
		t.Fatalf("source url = %q", first.SourceURL)
	}

	second := cards[1]
	if second.ID != "anime365:3229" || second.PosterURL != "https://smotret-anime.online/posters/3229.small.jpg" || second.Rating != 0 {
		t.Fatalf("unexpected second card: %+v", second)
	}
	if second.SourceURL != server.URL+"/catalog/3229" {
		t.Fatalf("second source url = %q", second.SourceURL)
	}

	third := cards[2]
	if third.ID != "anime365:6001" || third.Title != "Fallback Title" || third.PosterURL != "" {
		t.Fatalf("unexpected fallback card: %+v", third)
	}
	if third.Rating != 7.5 || third.Overview != "Описание фолбэка" {
		t.Fatalf("unexpected fallback rating/overview: %+v", third)
	}

	limited, err := client.Search(context.Background(), "матрица", 1)
	if err != nil || len(limited) != 1 || limited[0].ID != "anime365:30414" {
		t.Fatalf("limited = %+v, %v", limited, err)
	}
	if len(queries) != 2 || !strings.Contains(queries[1], "limit=1") {
		t.Fatalf("limited queries = %v", queries)
	}
}

func TestAnime365ProviderHome(t *testing.T) {
	var gotLimit, gotOffset, gotQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/series" {
			http.NotFound(w, r)
			return
		}
		gotLimit = r.URL.Query().Get("limit")
		gotOffset = r.URL.Query().Get("offset")
		gotQuery = r.URL.Query().Get("query")
		_, _ = w.Write([]byte(`{"data":[{"id":30414,"year":2023,"isHentai":0,"titles":{"ru":"Фрирен","en":"Frieren"},"posterUrl":"https://smotret-anime.online/posters/30414.jpg","genres":[{"id":2,"title":"Приключения"}]}]}`))
	}))
	defer server.Close()

	client := New(anime365TestOptions(server.URL))
	client.http = server.Client()
	shelves, err := client.Home(context.Background(), "doramas")
	if err != nil || len(shelves) != 1 {
		t.Fatalf("Home = %+v, %v", shelves, err)
	}
	if gotLimit != "24" || gotOffset != "0" || gotQuery != "" {
		t.Fatalf("home request limit=%q offset=%q query=%q", gotLimit, gotOffset, gotQuery)
	}
	if shelves[0].ID != "anime365" || shelves[0].Title != "Anime365" || len(shelves[0].Items) != 1 {
		t.Fatalf("unexpected shelf: %+v", shelves[0])
	}
	if shelves[0].Items[0].ID != "anime365:30414" || shelves[0].Items[0].Title != "Фрирен" {
		t.Fatalf("unexpected home card: %+v", shelves[0].Items[0])
	}
	if shelves, err := client.Home(context.Background(), "movies"); err != nil || len(shelves) != 0 {
		t.Fatalf("unsupported category = %+v, %v", shelves, err)
	}

	rootClient := New(Options{BaseURL: server.URL})
	rootClient.http = server.Client()
	if rootClient.apiBase != server.URL+"/api" || rootClient.siteBase != server.URL {
		t.Fatalf("root base split wrong: api=%q site=%q", rootClient.apiBase, rootClient.siteBase)
	}
	if shelves, err := rootClient.Home(context.Background(), ""); err != nil || len(shelves) != 1 {
		t.Fatalf("root base Home = %+v, %v", shelves, err)
	}
	if rootClient.ID() != "anime365" || rootClient.shelfTitle != "Anime365" {
		t.Fatalf("defaults wrong: id=%q shelf=%q", rootClient.ID(), rootClient.shelfTitle)
	}
	if len(rootClient.Categories()) != 1 || rootClient.Categories()[0] != "doramas" {
		t.Fatalf("categories = %v", rootClient.Categories())
	}
}

func TestAnime365ProviderErrorsAndLimits(t *testing.T) {
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer empty.Close()
	client := New(anime365TestOptions(empty.URL))
	client.http = empty.Client()
	cards, err := client.Search(context.Background(), "нет такого", 5)
	if err != nil || len(cards) != 0 || cards == nil {
		t.Fatalf("empty = %#v, %v", cards, err)
	}

	malformed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":`))
	}))
	defer malformed.Close()
	client = New(anime365TestOptions(malformed.URL))
	client.http = malformed.Client()
	if _, err := client.Search(context.Background(), "фрирен", 5); err == nil || !strings.Contains(err.Error(), "некорректный JSON") {
		t.Fatalf("malformed error = %v", err)
	}

	wrongData := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"id":1}}`))
	}))
	defer wrongData.Close()
	client = New(anime365TestOptions(wrongData.URL))
	client.http = wrongData.Client()
	if _, err := client.Search(context.Background(), "фрирен", 5); err == nil {
		t.Fatal("object data must fail to unmarshal into list")
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	defer failing.Close()
	client = New(anime365TestOptions(failing.URL))
	client.http = failing.Client()
	if _, err := client.Search(context.Background(), "фрирен", 5); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("500 error = %v", err)
	}
	if _, err := client.Home(context.Background(), "doramas"); err == nil {
		t.Fatal("Home 500 must fail")
	}

	notFound := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer notFound.Close()
	client = New(anime365TestOptions(notFound.URL))
	client.http = notFound.Client()
	if _, err := client.Search(context.Background(), "фрирен", 5); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("404 error = %v", err)
	}

	oversized := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := strings.Repeat("a", 1<<20)
		for i := 0; i <= maxBodyBytes/(1<<20); i++ {
			_, _ = w.Write([]byte(chunk))
		}
	}))
	defer oversized.Close()
	client = New(anime365TestOptions(oversized.URL))
	client.http = oversized.Client()
	if _, err := client.Search(context.Background(), "фрирен", 5); err == nil || !strings.Contains(err.Error(), "слишком большой") {
		t.Fatalf("oversized error = %v", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	client = New(anime365TestOptions(slow.URL))
	client.http = slow.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if _, err := client.Search(ctx, "фрирен", 5); err == nil {
		t.Fatal("timeout must fail")
	}

	if _, err := New(Options{}).Search(context.Background(), "фрирен", 5); err == nil {
		t.Fatal("missing base_url must fail")
	}
	if _, err := New(anime365TestOptions(empty.URL)).Search(context.Background(), "  ", 5); err == nil {
		t.Fatal("empty query must fail")
	}
	if _, err := New(Options{}).Home(context.Background(), ""); err == nil {
		t.Fatal("Home without base_url must fail")
	}
}

func TestAnime365ResolveAPIBase(t *testing.T) {
	cases := []struct {
		base     string
		wantAPI  string
		wantSite string
	}{
		{"https://smotret-anime.online/api", "https://smotret-anime.online/api", "https://smotret-anime.online"},
		{"https://smotret-anime.online", "https://smotret-anime.online/api", "https://smotret-anime.online"},
		{"https://smotret-anime.online/api/", "https://smotret-anime.online/api", "https://smotret-anime.online"},
		{"", "", ""},
	}
	for _, tc := range cases {
		apiBase, siteBase := resolveAPIBase(tc.base)
		if apiBase != tc.wantAPI || siteBase != tc.wantSite {
			t.Fatalf("resolveAPIBase(%q) = %q, %q; want %q, %q", tc.base, apiBase, siteBase, tc.wantAPI, tc.wantSite)
		}
	}
}
