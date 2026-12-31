package okru

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func okruTestOptions(serverURL string) Options {
	return Options{
		ID:                "okru",
		BaseURL:           serverURL,
		Query:             "фильм",
		ShelfTitle:        "OK.ru",
		SourceURLTemplate: "https://ok.ru/video/{video_id}",
	}
}

func okruPropsPage(props map[string]any) string {
	encoded, err := json.Marshal(props)
	if err != nil {
		panic(err)
	}
	return `<!doctype html><html><body><video-search-result data-props="` + html.EscapeString(string(encoded)) + `"></video-search-result></body></html>`
}

func okruCardsProps(list ...map[string]any) map[string]any {
	return map[string]any{"videos": map[string]any{"list": list}}
}

func TestOKRuProviderSearchAndHome(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/video/search" || r.URL.Query().Get("st.v.sq") != "фильм" {
			t.Errorf("unexpected request: %s", r.URL.String())
			http.NotFound(w, r)
			return
		}
		if !strings.Contains(r.Header.Get("User-Agent"), "Chrome") {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		_, _ = w.Write([]byte(okruPropsPage(okruCardsProps(
			map[string]any{
				"name":          "Матрица смотреть онлайн",
				"imageUrl":      "https://iv.okcdn.ru/card1.jpg",
				"openMovieLink": "/video/111?st._aid=VideoState_open_search",
				"movie": map[string]any{
					"id": "111", "provider": "UPLOADED_ODKL", "title": "Фильм Матрица (1999) смотреть онлайн",
					"description": "Описание из OK.ru", "duration": 5000000,
				},
			},
			map[string]any{
				"name":  "Внешнее видео",
				"movie": map[string]any{"id": "222", "provider": "YoutubeUser", "title": "External", "duration": 5000000},
			},
			map[string]any{
				"name":  "Короткий клип",
				"movie": map[string]any{"id": "333", "provider": "UPLOADED_ODKL", "title": "Клип (2020)", "duration": 45000},
			},
			map[string]any{
				"name":  "Трейлер",
				"movie": map[string]any{"id": "444", "provider": "UPLOADED_ODKL", "title": "Трейлер фильма", "duration": 5000000},
			},
			map[string]any{
				"name":  "Плохой id",
				"movie": map[string]any{"id": "../etc", "provider": "UPLOADED_ODKL", "title": "Bad", "duration": 5000000},
			},
		))))
	}))
	defer server.Close()

	client := New(okruTestOptions(server.URL))
	client.http = server.Client()
	cards, err := client.Search(context.Background(), "фильм", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 1 {
		t.Fatalf("cards = %d, want 1: %+v", len(cards), cards)
	}
	card := cards[0]
	if card.ID != "okru:111" || card.Title != "Фильм Матрица" || card.Year != 1999 {
		t.Fatalf("unexpected card: %+v", card)
	}
	if card.MediaType != "movie" || card.Category != "movies" {
		t.Fatalf("unexpected classification: %+v", card)
	}
	if card.PosterURL != "https://iv.okcdn.ru/card1.jpg" || card.Overview != "Описание из OK.ru" {
		t.Fatalf("unexpected poster/overview: %+v", card)
	}
	if card.SourceURL != "https://ok.ru/video/111" || card.AgeRating != "" {
		t.Fatalf("unexpected source/age: %+v", card)
	}

	shelves, err := client.Home(context.Background(), "")
	if err != nil || len(shelves) != 2 || shelves[0].ID != "okru" || shelves[0].Title != "OK.ru" || shelves[1].ID != "all_sources" {
		t.Fatalf("Home = %+v, %v", shelves, err)
	}
	if shelves, err := client.Home(context.Background(), "doramas"); err != nil || len(shelves) != 0 {
		t.Fatalf("unsupported category = %+v, %v", shelves, err)
	}
}

func TestOKRuProviderHomeFiltersByCategory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/video/search" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(okruPropsPage(okruCardsProps(
			map[string]any{"movie": map[string]any{"id": "1", "provider": "UPLOADED_ODKL", "title": "Фильм Матрица (1999)", "duration": 5000000}},
			map[string]any{"movie": map[string]any{"id": "2", "provider": "UPLOADED_ODKL", "title": "Клип (2020)", "duration": 120000}},
			map[string]any{"movie": map[string]any{"id": "3", "provider": "UPLOADED_ODKL", "title": "Концерт (2020)", "duration": 3600000}},
		))))
	}))
	defer server.Close()
	client := New(okruTestOptions(server.URL))
	client.http = server.Client()
	wantIDs := map[string]string{"movies": "okru:1", "clips": "okru:2", "concerts": "okru:3"}
	for category, wantID := range wantIDs {
		shelves, err := client.Home(context.Background(), category)
		if err != nil || len(shelves) != 2 {
			t.Fatalf("Home(%q) = %+v, %v", category, shelves, err)
		}
		for _, shelf := range shelves {
			if len(shelf.Items) != 1 || shelf.Items[0].ID != wantID || shelf.Items[0].Category != category {
				t.Fatalf("Home(%q) shelf %q leaked items: %+v", category, shelf.ID, shelf.Items)
			}
		}
	}
}

func TestOKRuProviderRenderedFallback(t *testing.T) {
	page := `<html><body><div class="video-card js-movie-card null" data-id="555">` +
		`<div class="video-card_img-w"><a href="/video/555"><img src="https://iv.okcdn.ru/rendered.jpg" alt="x"></a>` +
		`<div class="video-card_duration">2:10:00</div></div>` +
		`<h3 class="video_search_result_name" title="Матрица (1999)">Матрица</h3></div></body></html>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(page))
	}))
	defer server.Close()
	client := New(okruTestOptions(server.URL))
	client.http = server.Client()
	cards, err := client.Search(context.Background(), "фильм", 5)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cards) != 1 || cards[0].ID != "okru:555" || cards[0].Title != "Матрица" || cards[0].Year != 1999 {
		t.Fatalf("unexpected rendered cards: %+v", cards)
	}
	if cards[0].PosterURL != "https://iv.okcdn.ru/rendered.jpg" {
		t.Fatalf("rendered poster = %q", cards[0].PosterURL)
	}
}

func TestOKRuProviderVKIDInterstitial(t *testing.T) {
	var posts atomic.Int32
	var pageHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/video/search":
			hit := pageHits.Add(1)
			if hit == 1 {
				_, _ = w.Write([]byte(`<html><body><form action="/autologin" method="post"></form>` +
					`<script>let params = {"token":"abc","ts":"123"};</script>AnonymVKIDAutologin</body></html>`))
				return
			}
			_, _ = w.Write([]byte(okruPropsPage(okruCardsProps(map[string]any{
				"name": "После заглушки",
				"movie": map[string]any{
					"id": "777", "provider": "UPLOADED_ODKL", "title": "Фильм (2022)", "duration": 5000000,
				},
			}))))
		case "/autologin":
			if r.Method != http.MethodPost {
				t.Errorf("autologin method = %s", r.Method)
			}
			_ = r.ParseForm()
			if r.Form.Get("token") != "abc" {
				t.Errorf("autologin form = %v", r.Form)
			}
			http.SetCookie(w, &http.Cookie{Name: "anon", Value: "1", Path: "/"})
			posts.Add(1)
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := New(okruTestOptions(server.URL))
	client.http = server.Client()
	cards, err := client.Search(context.Background(), "фильм", 5)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if posts.Load() != 1 || pageHits.Load() != 2 {
		t.Fatalf("posts=%d pageHits=%d", posts.Load(), pageHits.Load())
	}
	if len(cards) != 1 || cards[0].ID != "okru:777" {
		t.Fatalf("unexpected cards: %+v", cards)
	}
}

func TestOKRuProviderErrorsAndTimeout(t *testing.T) {
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(okruPropsPage(okruCardsProps())))
	}))
	defer empty.Close()
	client := New(okruTestOptions(empty.URL))
	client.http = empty.Client()
	cards, err := client.Search(context.Background(), "фильм", 5)
	if err != nil || len(cards) != 0 {
		t.Fatalf("empty = %v, %v", cards, err)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer failing.Close()
	client = New(okruTestOptions(failing.URL))
	client.http = failing.Client()
	if _, err := client.Search(context.Background(), "фильм", 5); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("error = %v", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	client = New(okruTestOptions(slow.URL))
	client.http = slow.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if _, err := client.Search(ctx, "фильм", 5); err == nil {
		t.Fatal("timeout must fail")
	}

	if _, err := New(Options{}).Search(context.Background(), "фильм", 5); err == nil {
		t.Fatal("missing base_url must fail")
	}
	if _, err := New(okruTestOptions(empty.URL)).Search(context.Background(), " ", 5); err == nil {
		t.Fatal("empty query must fail")
	}
}
