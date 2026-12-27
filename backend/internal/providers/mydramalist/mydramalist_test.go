package mydramalist

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const searchFixture = `<!DOCTYPE html>
<html>
<head><title>Search - MyDramaList</title></head>
<body>
<div id="mdl-35729" class="box">
  <a class="block" href="/35729-emergency-lands-of-love"><img class="img-responsive cover lazy" data-src="https://i.mydramalist.com/g0wylo_4s.jpg?v=1" alt="Crash Landing on You"/></a>
  <h6 class="text-primary title"><a href="/35729-emergency-lands-of-love">Crash Landing on You</a></h6>
  <span class="text-muted">Korean Drama -
2019, 16 episodes</span>
  <p><span class="rating">...</span> <span class="p-l-xs score">9.0</span></p>
</div>
<div id="mdl-99999" class="box">
  <a class="block" href="/99999-tom-and-jerry"><img class="img-responsive cover lazy" data-src="//i.mydramalist.com/tj_4s.jpg" src="data:image/gif;base64,R0lGOD" alt="Tom"/></a>
  <h6 class="text-primary title"><a href="/99999-tom-and-jerry">Tom &amp; Jerry</a></h6>
  <span class="text-muted">
    Taiwanese
    Drama -
    2020, 12 episodes
  </span>
  <p><span class="p-l-xs score">8.1</span></p>
</div>
<div class="box">
  <h6 class="text-primary title"><a href="/people/123-kim-soo-hyun">Kim Soo Hyun</a></h6>
  <span class="text-muted">Actor</span>
</div>
<div id="mdl-55555" class="box">
  <h6 class="text-primary title"><a href="/people/55555-article">Article About Someone</a></h6>
  <span class="text-muted">News</span>
</div>
<div id="mdl-33333" class="box">
  <h6 class="text-primary title"><a href="/33333-no-poster">No Poster &amp; Rating</a></h6>
  <span class="text-muted">Japanese Movie -
2022, 1 episode</span>
</div>
</body>
</html>`

const detailsSearchFixture = `<html><body>
<div id="mdl-35729" class="box">
  <a class="block" href="/35729-emergency-lands-of-love"><img class="cover" data-src="https://i.mydramalist.com/g0wylo_4s.jpg?v=1"/></a>
  <h6 class="text-primary title"><a href="/35729-emergency-lands-of-love">Crash Landing on You</a></h6>
  <span class="text-muted">Korean Drama - 2019, 16 episodes</span>
  <p><span class="p-l-xs score">9.0</span></p>
</div>
<div id="mdl-102" class="box">
  <h6 class="text-primary title"><a href="/102-second-show">Second Show</a></h6>
  <span class="text-muted">Korean Drama - 2020, 16 episodes</span>
</div>
<div id="mdl-103" class="box">
  <h6 class="text-primary title"><a href="/103-third-show">Third Show</a></h6>
  <span class="text-muted">Korean Drama - 2021, 16 episodes</span>
</div>
</body></html>`

const detailFixture = `<!DOCTYPE html>
<html>
<head>
  <title>Crash Landing on You (2019) - MyDramaList</title>
  <link rel="canonical" href="https://mydramalist.com/35729-emergency-lands-of-love"/>
</head>
<body>
  <h1 class="film-title">Crash Landing on You (2019)</h1>
  <ul>
    <li class="list-item p-a-0"><b class="inline">Native Title:</b> <a href="/search?q=%EC%82%AC%EB%9E%91">사랑의 불시착</a></li>
    <li class="list-item p-a-0"><b class="inline">Also Known As:</b> Crash Landing on You</li>
    <li class="list-item p-a-0"><b class="inline">Country:</b> South Korea</li>
    <li class="list-item p-a-0"><b class="inline">Type:</b> Drama</li>
    <li class="list-item p-a-0"><b class="inline">Episodes:</b> 16</li>
    <li class="list-item p-a-0"><b class="inline">Content Rating:</b> 15+ - 15+ - Teens 15 or older</li>
    <li class="list-item p-a-0"><b class="inline">Score:</b> 9.0</li>
  </ul>
  <div class="col-film-rating">9.0</div>
  <ul>
    <li class="list-item p-a-0 show-genres"><b>Genres:</b> <a href="/search?genres=romance">Romance</a></li>
  </ul>
  <div class="show-synopsis p"><span>A paragliding accident...</span></div>
</body>
</html>`

func detailPage(nativeTitle, rating string) string {
	return `<!DOCTYPE html><html><head>` +
		`<link rel="canonical" href="https://mydramalist.com/102-second-show"/></head><body>` +
		`<h1 class="film-title">Second Show (2020)</h1>` +
		`<ul><li class="list-item p-a-0"><b class="inline">Native Title:</b> <a href="/x">` + nativeTitle + `</a></li>` +
		`<li class="list-item p-a-0"><b class="inline">Content Rating:</b> ` + rating + `</li></ul>` +
		`<div class="col-film-rating">8.5</div></body></html>`
}

func TestProviderMetadataAndSearchParsing(t *testing.T) {
	manifestClient := New("https://mydramalist.com", nil)
	if manifestClient.baseURL != "https://mydramalist.com" || manifestClient.origin != "https://mydramalist.com" {
		t.Fatalf("unexpected client: %+v", manifestClient)
	}
	if !manifestClient.details {
		t.Fatal("detail enrichment must be enabled by default")
	}
	empty := New("", nil)
	if _, err := empty.Search(context.Background(), "drama", 5); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("empty baseURL error = %v", err)
	}
	if manifestClient.ID() != "mydramalist_adapter" {
		t.Fatalf("ID = %q", manifestClient.ID())
	}

	var detailHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			detailHits.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		q := r.URL.Query()
		if q.Get("adv") != "titles" || q.Get("q") != "crash landing" || q.Get("page") != "1" {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		if ua := r.Header.Get("User-Agent"); !strings.Contains(ua, "Mozilla/5.0") {
			t.Errorf("non-browser User-Agent: %q", ua)
		}
		if accept := r.Header.Get("Accept"); !strings.Contains(accept, "text/html") || !strings.Contains(accept, "application/xhtml+xml") {
			t.Errorf("unexpected Accept: %q", accept)
		}
		if lang := r.Header.Get("Accept-Language"); !strings.Contains(lang, "en-US") {
			t.Errorf("unexpected Accept-Language: %q", lang)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(searchFixture))
	}))
	defer server.Close()

	client := New(server.URL+"/", server.Client()).WithDetails(false)
	cats := client.Categories()
	if len(cats) != 1 || cats[0] != "doramas" {
		t.Fatalf("Categories = %v", cats)
	}

	cards, err := client.Search(context.Background(), "  crash landing  ", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 3 {
		t.Fatalf("cards = %d, want 3 (people/non-card blocks filtered): %+v", len(cards), cards)
	}
	want := []struct {
		id     string
		title  string
		year   int
		poster string
	}{
		{"mdl:35729", "Crash Landing on You", 2019, "https://i.mydramalist.com/g0wylo_4s.jpg?v=1"},
		{"mdl:99999", "Tom & Jerry", 2020, "https://i.mydramalist.com/tj_4s.jpg"},
		{"mdl:33333", "No Poster & Rating", 2022, ""},
	}
	for i, expected := range want {
		card := cards[i]
		if card.ID != expected.id || card.Title != expected.title || card.Year != expected.year || card.PosterURL != expected.poster {
			t.Fatalf("card[%d] unexpected: %+v", i, card)
		}
		if card.MediaType != "dorama" || card.Category != "doramas" {
			t.Fatalf("card[%d] mapping: %+v", i, card)
		}
		if card.OriginalTitle != "" || card.AgeRating != "" || card.BackdropURL != "" {
			t.Fatalf("card[%d] optional fields must stay empty without details: %+v", i, card)
		}
		if card.RatingTMDB != 0 || card.RatingKP != 0 {
			t.Fatalf("card[%d] MDL score must not be copied into rating fields: %+v", i, card)
		}
		if card.TMDBID != nil || card.KPID != nil || card.IMDBID != nil {
			t.Fatalf("card[%d] external ids must be nil: %+v", i, card)
		}
	}

	limited, err := client.Search(context.Background(), "crash landing", 2)
	if err != nil || len(limited) != 2 || limited[0].ID != "mdl:35729" || limited[1].ID != "mdl:99999" {
		t.Fatalf("limit=2 failed: %+v, %v", limited, err)
	}
	one, err := client.Search(context.Background(), "crash landing", 1)
	if err != nil || len(one) != 1 || one[0].ID != "mdl:35729" {
		t.Fatalf("limit=1 failed: %+v, %v", one, err)
	}
	if detailHits.Load() != 0 {
		t.Fatalf("detail enrichment disabled but %d detail requests were made", detailHits.Load())
	}
}

func TestSearchEncodesCyrillicQuery(t *testing.T) {
	var mu sync.Mutex
	rawQuery := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		rawQuery = r.URL.RawQuery
		mu.Unlock()
		if r.URL.Path != "/search" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("q") != "плохой парень" || r.URL.Query().Get("adv") != "titles" {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(searchFixture))
	}))
	defer server.Close()

	client := New(server.URL, server.Client()).WithDetails(false)
	cards, err := client.Search(context.Background(), "плохой парень", 1)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 1 {
		t.Fatalf("cards = %d, want 1", len(cards))
	}
	mu.Lock()
	raw := rawQuery
	mu.Unlock()
	if !strings.Contains(raw, "q=%D0%BF") || strings.Contains(raw, "плохой") {
		t.Fatalf("query must be URL-encoded: %s", raw)
	}
}

func TestSearchNoResults(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><body><div class="box">There were no results matching the query.</div></body></html>`))
	}))
	defer server.Close()

	cards, err := New(server.URL, server.Client()).Search(context.Background(), "qwerty", 5)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if cards == nil || len(cards) != 0 {
		t.Fatalf("no results must return empty non-nil slice, got %#v", cards)
	}
}

func TestSearchEmptyQuery(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	_, err := New(server.URL, server.Client()).Search(context.Background(), "   ", 5)
	if err == nil || !strings.Contains(err.Error(), "MyDramaList") || !strings.Contains(err.Error(), "пустой поисковый запрос") {
		t.Fatalf("empty query error = %v", err)
	}
	if hits.Load() != 0 {
		t.Fatal("empty query must not hit the network")
	}
}

func TestSearchErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"server error", http.StatusInternalServerError, "boom", "HTTP 500"},
		{"forbidden", http.StatusForbidden, "denied", "403"},
		{"rate limited", http.StatusTooManyRequests, "slow down", "429"},
		{"cloudflare challenge", http.StatusOK, `<html><head><title>Just a moment...</title></head><body>Checking your browser</body></html>`, "Cloudflare"},
		{"unparseable page", http.StatusOK, `<html><body><p>Unexpected layout</p></body></html>`, "не удалось разобрать"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()

			cards, err := New(server.URL, server.Client()).WithDetails(false).Search(context.Background(), "anything", 5)
			if err == nil {
				t.Fatalf("expected error, got cards %+v", cards)
			}
			if !strings.Contains(err.Error(), "MyDramaList") {
				t.Fatalf("error must mention MyDramaList: %v", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q must contain %q", err.Error(), tc.want)
			}
		})
	}
}

func TestSearchRejectsOversizedBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("a"), maxBodyBytes+1))
	}))
	defer server.Close()

	_, err := New(server.URL, server.Client()).WithDetails(false).Search(context.Background(), "anything", 5)
	if err == nil || !strings.Contains(err.Error(), "MyDramaList") || !strings.Contains(err.Error(), "лимит") {
		t.Fatalf("oversized body error = %v", err)
	}
}

func TestSearchRespectsContext(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := New(server.URL, server.Client()).WithDetails(false).Search(ctx, "anything", 5)
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if !strings.Contains(err.Error(), "MyDramaList") || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout error = %v", err)
	}
}

func TestSearchEnrichesTopResultsWithDetails(t *testing.T) {
	var mu sync.Mutex
	detailRequests := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(detailsSearchFixture))
			return
		}
		mu.Lock()
		detailRequests[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/35729-emergency-lands-of-love":
			_, _ = w.Write([]byte(detailFixture))
		case "/102-second-show":
			_, _ = w.Write([]byte(detailPage("두 번째 제목", "18+ - Adults Only")))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()

	client := New(server.URL, server.Client())
	cards, err := client.Search(context.Background(), "crash landing", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 3 {
		t.Fatalf("cards = %d, want 3", len(cards))
	}
	if cards[0].OriginalTitle != "사랑의 불시착" || cards[0].AgeRating != "15+" {
		t.Fatalf("card[0] detail enrichment failed: %+v", cards[0])
	}
	if cards[1].OriginalTitle != "두 번째 제목" || cards[1].AgeRating != "18+" {
		t.Fatalf("card[1] detail enrichment failed: %+v", cards[1])
	}
	if cards[2].OriginalTitle != "" || cards[2].AgeRating != "" {
		t.Fatalf("card[2] must not be enriched (top-%d only): %+v", detailTopN, cards[2])
	}
	if cards[0].Title != "Crash Landing on You" || cards[0].RatingTMDB != 0 {
		t.Fatalf("detail enrichment must not overwrite title or rating: %+v", cards[0])
	}

	mu.Lock()
	firstRequests := make(map[string]int, len(detailRequests))
	for path, count := range detailRequests {
		firstRequests[path] = count
	}
	detailRequests = map[string]int{}
	mu.Unlock()
	if len(firstRequests) != detailTopN ||
		firstRequests["/35729-emergency-lands-of-love"] != 1 ||
		firstRequests["/102-second-show"] != 1 {
		t.Fatalf("detail requests = %v, want exactly top %d", firstRequests, detailTopN)
	}

	limited, err := client.Search(context.Background(), "crash landing", 1)
	if err != nil || len(limited) != 1 {
		t.Fatalf("limited Search = %+v, %v", limited, err)
	}
	if limited[0].OriginalTitle != "사랑의 불시착" || limited[0].AgeRating != "15+" {
		t.Fatalf("limited card enrichment failed: %+v", limited[0])
	}
	mu.Lock()
	limitedRequests := make(map[string]int, len(detailRequests))
	for path, count := range detailRequests {
		limitedRequests[path] = count
	}
	mu.Unlock()
	if len(limitedRequests) != 1 || limitedRequests["/35729-emergency-lands-of-love"] != 1 {
		t.Fatalf("limit must be applied before details: %v", limitedRequests)
	}
}

func TestSearchIgnoresDetailFailures(t *testing.T) {
	const searchHTML = `<html><body>
<div id="mdl-201" class="box"><h6 class="title"><a href="/201-first">First</a></h6><span class="text-muted">Korean Drama - 2020, 16 episodes</span></div>
<div id="mdl-202" class="box"><h6 class="title"><a href="/202-second">Second</a></h6><span class="text-muted">Korean Drama - 2021, 16 episodes</span></div>
</body></html>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			_, _ = w.Write([]byte(searchHTML))
		case "/201-first":
			w.WriteHeader(http.StatusInternalServerError)
		case "/202-second":
			_, _ = w.Write([]byte(detailPage("원제", "16+ - Teens 16 or older")))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	cards, err := New(server.URL, server.Client()).Search(context.Background(), "anything", 10)
	if err != nil {
		t.Fatalf("detail failure must not fail Search: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2", len(cards))
	}
	if cards[0].Title != "First" || cards[0].OriginalTitle != "" || cards[0].AgeRating != "" {
		t.Fatalf("failed detail must leave card without enrichment: %+v", cards[0])
	}
	if cards[1].OriginalTitle != "원제" || cards[1].AgeRating != "16+" {
		t.Fatalf("successful detail must still enrich card: %+v", cards[1])
	}
}

func TestParseDetailPage(t *testing.T) {
	info, err := parseDetailPage([]byte(detailFixture))
	if err != nil {
		t.Fatalf("parseDetailPage: %v", err)
	}
	if info.NativeTitle != "사랑의 불시착" || info.AgeRating != "15+" {
		t.Fatalf("parseDetailPage = %+v", info)
	}

	empty, err := parseDetailPage([]byte(`<html><body><h1 class="film-title">Unknown (2024)</h1></body></html>`))
	if err != nil {
		t.Fatalf("parseDetailPage without labels: %v", err)
	}
	if empty.NativeTitle != "" || empty.AgeRating != "" {
		t.Fatalf("missing labels must yield empty info: %+v", empty)
	}
}

func TestFetchDetailsErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"missing id returns 500", http.StatusInternalServerError, "error", "HTTP 500"},
		{"forbidden", http.StatusForbidden, "nope", "403"},
		{"cloudflare challenge", http.StatusOK, `<html><head><title>Just a moment...</title></head></html>`, "Cloudflare"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()

			client := New(server.URL, server.Client())
			if _, err := client.fetchDetails(context.Background(), "/99999-missing"); err == nil ||
				!strings.Contains(err.Error(), "MyDramaList") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("fetchDetails error = %v, want %q", err, tc.want)
			}
			if _, err := client.fetchDetails(context.Background(), "  "); err == nil || !strings.Contains(err.Error(), "MyDramaList") {
				t.Fatalf("empty detail path error = %v", err)
			}
		})
	}
}
