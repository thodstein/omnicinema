package vkvideo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func vkTestOptions(serverURL string) Options {
	return Options{
		ID:                "vkvideo",
		BaseURL:           serverURL,
		AuthURL:           serverURL + "/auth",
		ClientID:          "6287487",
		Query:             "фильм",
		ShelfTitle:        "VK Видео",
		SourceURLTemplate: "https://vk.com/video{owner_id}_{video_id}",
	}
}

func vkWriteJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func TestVKVideoProviderSearchAndHome(t *testing.T) {
	var authCalls, searchCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth":
			authCalls.Add(1)
			if err := r.ParseForm(); err != nil || r.Form.Get("client_id") != "6287487" || r.Form.Get("scopes") == "" {
				t.Errorf("unexpected auth form: %v", r.Form)
			}
			vkWriteJSON(w, http.StatusOK, map[string]any{
				"type": "okay",
				"data": map[string]any{"access_token": "tok-1", "expires": time.Now().Add(time.Hour).Unix()},
			})
		case "/method/catalog.getVideoSearchWeb2":
			searchCalls.Add(1)
			if r.URL.Query().Get("v") != "5.264" || r.URL.Query().Get("client_id") != "6287487" {
				t.Errorf("unexpected api query: %s", r.URL.RawQuery)
			}
			if err := r.ParseForm(); err != nil || r.Form.Get("access_token") != "tok-1" || r.Form.Get("q") != "фильм" {
				t.Errorf("unexpected api form: %v", r.Form)
			}
			vkWriteJSON(w, http.StatusOK, map[string]any{
				"response": map[string]any{
					"catalog_videos": []map[string]any{
						{"video": map[string]any{
							"id": 456, "owner_id": -100, "title": "Матрица (1999) 4K", "description": "Описание фильма",
							"duration": 8000, "type": "video",
							"image": map[string]any{"url": "https://sun9.example/image.jpg", "width": 1672, "height": 941},
						}},
						{"video": map[string]any{
							"id": 457, "owner_id": -100, "title": "Короткий клип", "duration": 30, "type": "video",
						}},
						{"video": map[string]any{
							"id": 458, "owner_id": -100, "title": "Фильм трейлер", "duration": 3000, "type": "video",
						}},
						{"video": map[string]any{
							"id": 459, "owner_id": -100, "title": "Плейлист", "duration": 3000, "type": "clip",
						}},
						{"video": map[string]any{
							"id": 0, "owner_id": -100, "title": "Без id", "duration": 3000, "type": "video",
						}},
						{"video": map[string]any{
							"id": 460, "owner_id": -100, "title": "Второй фильм (2020)", "duration": 6000, "type": "video",
							"image": []map[string]any{
								{"url": "https://sun9.example/small.jpg", "width": 320, "height": 180},
								{"url": "https://sun9.example/big.jpg", "width": 1280, "height": 720},
							},
						}},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := New(vkTestOptions(server.URL))
	client.http = server.Client()
	cards, err := client.Search(context.Background(), "фильм", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if authCalls.Load() != 1 || searchCalls.Load() != 1 {
		t.Fatalf("auth=%d search=%d", authCalls.Load(), searchCalls.Load())
	}
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want 2: %+v", len(cards), cards)
	}
	card := cards[0]
	if card.ID != "vkvideo:-100_456" || card.Title != "Матрица" || card.Year != 1999 {
		t.Fatalf("unexpected card: %+v", card)
	}
	if card.MediaType != "movie" || card.Category != "movies" {
		t.Fatalf("unexpected classification: %+v", card)
	}
	if card.PosterURL != "https://sun9.example/image.jpg" || card.Overview != "Описание фильма" {
		t.Fatalf("unexpected poster/overview: %+v", card)
	}
	if card.SourceURL != "https://vk.com/video-100_456" {
		t.Fatalf("source url = %q", card.SourceURL)
	}
	if cards[1].ID != "vkvideo:-100_460" || cards[1].PosterURL != "https://sun9.example/big.jpg" {
		t.Fatalf("unexpected array-image card: %+v", cards[1])
	}

	// Cached token: second call must not re-authenticate.
	if _, err := client.Search(context.Background(), "фильм", 5); err != nil {
		t.Fatalf("second search: %v", err)
	}
	if authCalls.Load() != 1 {
		t.Fatalf("token must be cached, auth calls = %d", authCalls.Load())
	}

	shelves, err := client.Home(context.Background(), "")
	if err != nil || len(shelves) != 2 {
		t.Fatalf("Home = %+v, %v", shelves, err)
	}
	if shelves[0].ID != "vkvideo" || shelves[0].Title != "VK Видео" || shelves[1].ID != "all_sources" || shelves[1].Title != "Все источники" {
		t.Fatalf("unexpected shelves: %+v", shelves)
	}
}

func TestVKVideoProviderHomeFiltersByCategory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth":
			vkWriteJSON(w, http.StatusOK, map[string]any{
				"type": "okay",
				"data": map[string]any{"access_token": "tok-home", "expires": time.Now().Add(time.Hour).Unix()},
			})
		case "/method/catalog.getVideoSearchWeb2":
			vkWriteJSON(w, http.StatusOK, map[string]any{
				"response": map[string]any{
					"catalog_videos": []map[string]any{
						{"video": map[string]any{"id": 1, "owner_id": -100, "title": "Матрица (1999)", "duration": 8000, "type": "video"}},
						{"video": map[string]any{"id": 2, "owner_id": -100, "title": "Клип (2020)", "duration": 120, "type": "video"}},
						{"video": map[string]any{"id": 3, "owner_id": -100, "title": "Концерт (2020)", "duration": 3600, "type": "video"}},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := New(vkTestOptions(server.URL))
	client.http = server.Client()

	wantIDs := map[string]string{
		"movies":   "vkvideo:-100_1",
		"clips":    "vkvideo:-100_2",
		"concerts": "vkvideo:-100_3",
	}
	for category, wantID := range wantIDs {
		shelves, err := client.Home(context.Background(), category)
		if err != nil {
			t.Fatalf("Home(%q): %v", category, err)
		}
		if len(shelves) != 2 {
			t.Fatalf("Home(%q) shelves = %d, want 2: %+v", category, len(shelves), shelves)
		}
		for _, shelf := range shelves {
			if len(shelf.Items) != 1 {
				t.Fatalf("Home(%q) shelf %q items = %+v, want 1", category, shelf.ID, shelf.Items)
			}
			item := shelf.Items[0]
			if item.ID != wantID || item.Category != category {
				t.Fatalf("Home(%q) leaked card %+v (want %s)", category, item, wantID)
			}
		}
	}
}

func TestVKVideoTokenRetryAndErrors(t *testing.T) {
	var authCalls, apiCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth":
			authCalls.Add(1)
			vkWriteJSON(w, http.StatusOK, map[string]any{
				"type": "okay",
				"data": map[string]any{"access_token": "tok-" + string(rune('0'+authCalls.Load()))},
			})
		case "/method/catalog.getVideoSearchWeb2":
			call := apiCalls.Add(1)
			if call == 1 {
				vkWriteJSON(w, http.StatusOK, map[string]any{
					"error": map[string]any{"error_code": 1116, "error_msg": "token expired"},
				})
				return
			}
			vkWriteJSON(w, http.StatusOK, map[string]any{
				"response": map[string]any{
					"videos": []map[string]any{
						{"video": map[string]any{
							"id": 1, "owner_id": 42, "title": "Фильм (2021)", "duration": 6000, "type": "video",
							"first_frame": map[string]any{"url": "https://iv.okcdn.ru/preview.jpg"},
						}},
					},
				},
			})
		default:
			vkWriteJSON(w, http.StatusInternalServerError, map[string]any{"error": "boom"})
		}
	}))
	defer server.Close()
	client := New(vkTestOptions(server.URL))
	client.http = server.Client()
	cards, err := client.Search(context.Background(), "фильм", 5)
	if err != nil {
		t.Fatalf("Search retry: %v", err)
	}
	if len(cards) != 1 || cards[0].PosterURL != "https://iv.okcdn.ru/preview.jpg" {
		t.Fatalf("unexpected cards: %+v", cards)
	}
	if authCalls.Load() != 2 || apiCalls.Load() != 2 {
		t.Fatalf("auth=%d api=%d, want 2/2", authCalls.Load(), apiCalls.Load())
	}

	// Empty response yields an empty slice, not an error.
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth" {
			vkWriteJSON(w, http.StatusOK, map[string]any{"type": "okay", "data": map[string]any{"access_token": "t"}})
			return
		}
		vkWriteJSON(w, http.StatusOK, map[string]any{"response": map[string]any{"catalog_videos": []any{}}})
	}))
	defer empty.Close()
	emptyClient := New(vkTestOptions(empty.URL))
	emptyClient.http = empty.Client()
	cards, err = emptyClient.Search(context.Background(), "фильм", 5)
	if err != nil || len(cards) != 0 {
		t.Fatalf("empty result = %v, %v", cards, err)
	}

	// Auth failure is an error.
	badAuth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "denied", http.StatusForbidden)
	}))
	defer badAuth.Close()
	badClient := New(vkTestOptions(badAuth.URL))
	badClient.http = badAuth.Client()
	if _, err := badClient.Search(context.Background(), "фильм", 5); err == nil || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("auth error = %v", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	slowClient := New(vkTestOptions(slow.URL))
	slowClient.http = slow.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if _, err := slowClient.Search(ctx, "фильм", 5); err == nil {
		t.Fatal("timeout must fail")
	}

	if _, err := New(Options{BaseURL: server.URL}).Search(context.Background(), "фильм", 5); err == nil {
		t.Fatal("missing auth_url must fail")
	}
}
