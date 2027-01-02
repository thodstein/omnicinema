package animevost

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func animevostTestOptions(serverURL string) Options {
	return Options{
		ID:                "animevost",
		BaseURL:           serverURL,
		ShelfTitle:        "АнимеВост",
		SourceURLTemplate: "https://animevost.example/watch/{video_id}",
	}
}

func shortstoryBlock(link, title, year, genres, poster, desc string) string {
	var b strings.Builder
	b.WriteString(`<div class="shortstory"><div class="shortstoryHead"><h2><a href="`)
	b.WriteString(link)
	b.WriteString(`">`)
	b.WriteString(title)
	b.WriteString(`</a></h2></div><div class="shortstoryContent"><div style="width: 240px;">`)
	if poster != "" {
		b.WriteString(`<img class="imgRadius" src="`)
		b.WriteString(poster)
		b.WriteString(`" alt="poster" />`)
	}
	b.WriteString(`</div>`)
	if year != "" {
		b.WriteString(`<p><strong>Год выхода: </strong>` + year + `</p>`)
	}
	if genres != "" {
		b.WriteString(`<p><strong>Жанр: </strong>` + genres + `</p>`)
	}
	b.WriteString(`<p><strong>Тип: </strong>ТВ</p>`)
	if desc != "" {
		b.WriteString(`<p><strong>Описание: </strong>` + desc + `</p>`)
	}
	b.WriteString(`</div></div>`)
	return b.String()
}

func TestAnimeVostProviderSearch(t *testing.T) {
	var gotQuery, gotUA, gotAcceptLanguage string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/index.php" {
			http.NotFound(w, r)
			return
		}
		gotQuery = r.URL.RawQuery
		gotUA = r.Header.Get("User-Agent")
		gotAcceptLanguage = r.Header.Get("Accept-Language")
		if r.URL.Query().Get("do") != "search" || r.URL.Query().Get("mode") != "advanced" ||
			r.URL.Query().Get("subaction") != "search" || r.URL.Query().Get("story") != "наруто" ||
			r.URL.Query().Get("full_search") != "1" {
			t.Errorf("unexpected search query: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body><div id="dle-content">` +
			shortstoryBlock(server.URL+"/tip/tv/1805-boruto-naruto-next-generations1112.html",
				"Боруто: Новое поколение Наруто / Boruto: Naruto Next Generations [1-293 из 293]",
				"2017", "приключения, боевые искусства, сёнэн", "/uploads/posts/2021-12/1639855976_1.jpg?v2",
				"И снова нас &laquo;возвращают&raquo; в мир <b>шиноби</b>.") +
			shortstoryBlock("/tip/ona/4085-demons-crest.html", "Герб демонов / Demons Crest [1-10 из 12+]",
				"2026", "фэнтези, экшен", "/uploads/posts/2026-11/1794045160_1.png",
				"Шестиклассник <i>Юма</i> и его сестра.") +
			// duplicate id must be dropped
			shortstoryBlock("/tip/ona/4085-demons-crest.html", "Дубликат / Duplicate", "2026", "", "", "") +
			// non-http link: id comes from the raw path and SourceURL falls back to the template
			shortstoryBlock("ftp://animevost.example/tip/tv/777-template-link.html", "Шаблонная ссылка [1 из 12]", "2025", "", "", "") +
			// no id in the link must be skipped
			shortstoryBlock("/tip/tv/no-id-here.html", "Без идентификатора", "2025", "", "", "") +
			`</div></body></html>`))
	}))
	defer server.Close()

	client := New(animevostTestOptions(server.URL))
	client.http = server.Client()
	cards, err := client.Search(context.Background(), "наруто", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 3 {
		t.Fatalf("cards = %d, want 3: %+v", len(cards), cards)
	}
	if !strings.Contains(gotQuery, "story=%D0%BD%D0%B0%D1%80%D1%83%D1%82%D0%BE") {
		t.Fatalf("search query = %q", gotQuery)
	}
	if !strings.Contains(gotUA, "Chrome") || !strings.Contains(gotAcceptLanguage, "ru-RU") {
		t.Fatalf("headers = ua=%q lang=%q", gotUA, gotAcceptLanguage)
	}

	first := cards[0]
	if first.ID != "animevost:1805" || first.MediaType != "dorama" || first.Category != "doramas" {
		t.Fatalf("unexpected first card identity: %+v", first)
	}
	if first.Title != "Боруто: Новое поколение Наруто" || first.OriginalTitle != "Boruto: Naruto Next Generations" {
		t.Fatalf("unexpected titles: %+v", first)
	}
	if first.Year != 2017 {
		t.Fatalf("year = %d", first.Year)
	}
	if len(first.Genres) != 3 || first.Genres[0] != "приключения" || first.Genres[1] != "боевые искусства" || first.Genres[2] != "сёнэн" {
		t.Fatalf("genres = %v", first.Genres)
	}
	if first.PosterURL != server.URL+"/uploads/posts/2021-12/1639855976_1.jpg?v2" {
		t.Fatalf("poster = %q", first.PosterURL)
	}
	if !strings.Contains(first.Overview, "«возвращают»") || !strings.Contains(first.Overview, "шиноби") || strings.Contains(first.Overview, "<b>") {
		t.Fatalf("overview = %q", first.Overview)
	}
	if first.SourceURL != server.URL+"/tip/tv/1805-boruto-naruto-next-generations1112.html" {
		t.Fatalf("source url = %q", first.SourceURL)
	}

	second := cards[1]
	if second.ID != "animevost:4085" || second.Title != "Герб демонов" || second.OriginalTitle != "Demons Crest" {
		t.Fatalf("unexpected second card: %+v", second)
	}
	if second.PosterURL != server.URL+"/uploads/posts/2026-11/1794045160_1.png" || second.SourceURL != server.URL+"/tip/ona/4085-demons-crest.html" {
		t.Fatalf("unexpected second urls: %+v", second)
	}

	third := cards[2]
	if third.ID != "animevost:777" || third.SourceURL != "https://animevost.example/watch/777" {
		t.Fatalf("unexpected template fallback card: %+v", third)
	}

	// Limit handling.
	limited, err := client.Search(context.Background(), "наруто", 1)
	if err != nil || len(limited) != 1 || limited[0].ID != "animevost:1805" {
		t.Fatalf("limited search = %+v, %v", limited, err)
	}
}

func TestAnimeVostProviderHome(t *testing.T) {
	var homeHits, searchHits int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			homeHits++
			_, _ = w.Write([]byte(`<html><body>` +
				shortstoryBlock("/tip/tv/4165-xing-men.html", "Звёздные врата / Xing Men [1-2 из 12+]",
					"2027", "приключения, фэнтези, триллер", "/uploads/posts/2027-01/1798872562_1.jpg", "Описание тайтла.") +
				`</body></html>`))
		case "/index.php":
			searchHits++
			if r.URL.Query().Get("story") != "наруто" {
				t.Errorf("home query story = %q", r.URL.Query().Get("story"))
			}
			_, _ = w.Write([]byte(`<html><body>` +
				shortstoryBlock("/tip/tv/1805-boruto.html", "Боруто [1-293 из 293]", "2017", "сёнэн", "", "Описание поиска.") +
				`</body></html>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := New(animevostTestOptions(server.URL))
	client.http = server.Client()
	shelves, err := client.Home(context.Background(), "doramas")
	if err != nil || len(shelves) != 1 {
		t.Fatalf("Home = %+v, %v", shelves, err)
	}
	if shelves[0].ID != "animevost" || shelves[0].Title != "АнимеВост" || len(shelves[0].Items) != 1 {
		t.Fatalf("unexpected shelf: %+v", shelves[0])
	}
	card := shelves[0].Items[0]
	if card.ID != "animevost:4165" || card.Title != "Звёздные врата" || card.OriginalTitle != "Xing Men" || card.Year != 2027 {
		t.Fatalf("unexpected home card: %+v", card)
	}
	if homeHits != 1 || searchHits != 0 {
		t.Fatalf("hits home=%d search=%d", homeHits, searchHits)
	}
	if other, err := client.Home(context.Background(), "movies"); err != nil || len(other) != 0 {
		t.Fatalf("unsupported category = %+v, %v", other, err)
	}

	// Manifest query switches the home shelf to the advanced search results.
	queryClient := New(Options{ID: "animevost_custom", BaseURL: server.URL, Query: "наруто", ShelfTitle: "Аниме по запросу"})
	queryClient.http = server.Client()
	shelves, err = queryClient.Home(context.Background(), "")
	if err != nil || len(shelves) != 1 || shelves[0].Title != "Аниме по запросу" || len(shelves[0].Items) != 1 {
		t.Fatalf("query Home = %+v, %v", shelves, err)
	}
	if searchHits != 1 || shelves[0].Items[0].ID != "animevost:1805" {
		t.Fatalf("query Home did not use search: hits=%d shelf=%+v", searchHits, shelves)
	}
}

func TestAnimeVostProviderErrorsAndLimits(t *testing.T) {
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><body><div id="dle-content">К сожалению, поиск по сайту не дал никаких результатов.</div></body></html>`))
	}))
	defer empty.Close()
	client := New(animevostTestOptions(empty.URL))
	client.http = empty.Client()
	cards, err := client.Search(context.Background(), "нет такого", 5)
	if err != nil || len(cards) != 0 {
		t.Fatalf("empty search = %v, %v", cards, err)
	}

	malformed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><div class="shortstory"><div class="shortstoryHead">broken`))
	}))
	defer malformed.Close()
	client = New(animevostTestOptions(malformed.URL))
	client.http = malformed.Client()
	cards, err = client.Search(context.Background(), "broken", 5)
	if err != nil || len(cards) != 0 {
		t.Fatalf("malformed page = %v, %v", cards, err)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	defer failing.Close()
	client = New(animevostTestOptions(failing.URL))
	client.http = failing.Client()
	if _, err := client.Search(context.Background(), "наруто", 5); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("500 error = %v", err)
	}
	if _, err := client.Home(context.Background(), ""); err == nil {
		t.Fatal("Home 500 must fail")
	}

	notFound := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer notFound.Close()
	client = New(animevostTestOptions(notFound.URL))
	client.http = notFound.Client()
	if _, err := client.Search(context.Background(), "наруто", 5); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("404 error = %v", err)
	}

	oversized := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := strings.Repeat("a", 1<<20)
		for i := 0; i <= maxBodyBytes/(1<<20); i++ {
			_, _ = w.Write([]byte(chunk))
		}
	}))
	defer oversized.Close()
	client = New(animevostTestOptions(oversized.URL))
	client.http = oversized.Client()
	if _, err := client.Search(context.Background(), "наруто", 5); err == nil || !strings.Contains(err.Error(), "слишком большой") {
		t.Fatalf("oversized error = %v", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	client = New(animevostTestOptions(slow.URL))
	client.http = slow.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if _, err := client.Search(ctx, "наруто", 5); err == nil {
		t.Fatal("timeout must fail")
	}

	if _, err := New(Options{}).Search(context.Background(), "наруто", 5); err == nil {
		t.Fatal("missing base_url must fail")
	}
	if _, err := New(animevostTestOptions(empty.URL)).Search(context.Background(), "   ", 5); err == nil {
		t.Fatal("empty query must fail")
	}
	if _, err := New(Options{}).Home(context.Background(), ""); err == nil {
		t.Fatal("Home without base_url must fail")
	}
}

func TestAnimeVostResolveBasesAndGetInfoURL(t *testing.T) {
	cases := []struct {
		base     string
		wantAPI  string
		wantSite string
	}{
		{"https://api.animevost.org", "https://api.animevost.org", "https://animevost.org"},
		{"https://animevost.org/", "https://api.animevost.org", "https://animevost.org"},
		{"http://127.0.0.1:18080", "http://127.0.0.1:18080", "http://127.0.0.1:18080"},
		{"", "", ""},
	}
	for _, tc := range cases {
		apiBase, siteBase := resolveBases(tc.base)
		if apiBase != tc.wantAPI || siteBase != tc.wantSite {
			t.Fatalf("resolveBases(%q) = %q, %q; want %q, %q", tc.base, apiBase, siteBase, tc.wantAPI, tc.wantSite)
		}
	}
	client := New(Options{ID: "animevost", BaseURL: "https://api.animevost.org"})
	if got := client.getInfoURL("4165"); got != "https://api.animevost.org/animevost/api/v0.2/GetInfo/4165" {
		t.Fatalf("getInfoURL = %q", got)
	}
	if client.ID() != "animevost" || len(client.Categories()) != 1 || client.Categories()[0] != "doramas" {
		t.Fatalf("provider metadata wrong: %q %v", client.ID(), client.Categories())
	}
	defaults := New(Options{BaseURL: "https://api.animevost.org"})
	if defaults.ID() != "animevost" || defaults.shelfTitle != "АнимеВост" {
		t.Fatalf("defaults wrong: id=%q shelf=%q", defaults.ID(), defaults.shelfTitle)
	}
}
