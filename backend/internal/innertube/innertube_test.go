package innertube

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func searchFixture() map[string]any {
	return map[string]any{
		"contents": map[string]any{"twoColumnSearchResultsRenderer": map[string]any{"primaryContents": map[string]any{
			"sectionListRenderer": map[string]any{"contents": []map[string]any{
				{"itemSectionRenderer": map[string]any{"contents": []map[string]any{
					{"videoRenderer": map[string]any{
						"videoId":    "matrix12345",
						"title":      map[string]any{"runs": []map[string]any{{"text": "Матрица (1999)"}}},
						"ownerText":  map[string]any{"runs": []map[string]any{{"text": "Movie Channel"}}},
						"lengthText": map[string]any{"simpleText": "2:13:20"},
					}},
					{"videoRenderer": map[string]any{
						"videoId":            "short123456",
						"title":              map[string]any{"runs": []map[string]any{{"text": "Матрица (шортс)"}}},
						"navigationEndpoint": map[string]any{"reelWatchEndpoint": map[string]any{"videoId": "short123456"}},
						"lengthText":         map[string]any{"simpleText": "0:30"},
					}},
					{"videoRenderer": map[string]any{"videoId": ""}},
					{"videoRenderer": map[string]any{"videoId": "notitle01", "title": map[string]any{"runs": []map[string]any{{"text": "  "}}}}},
				}}},
			}},
		}}},
	}
}

func TestSearchRequestParsingAndEmptyResult(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/youtubei/v1/search" || r.URL.Query().Get("prettyPrint") != "false" {
			t.Errorf("unexpected request: %s", r.URL.String())
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" ||
			r.Header.Get("Origin") == "" || !strings.Contains(r.Header.Get("User-Agent"), "Chrome/131") {
			t.Errorf("unexpected headers: %s %q %q", r.Method, r.Header.Get("Content-Type"), r.Header.Get("User-Agent"))
		}
		var body struct {
			Query   string `json:"query"`
			Context struct {
				Client map[string]any `json:"client"`
			} `json:"context"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Query != "Матрица" || body.Context.Client["clientName"] != WebClientName || body.Context.Client["clientVersion"] != WebClientVersion {
			t.Errorf("unexpected body: %+v", body)
		}
		calls++
		if calls == 1 {
			_ = json.NewEncoder(w).Encode(searchFixture())
			return
		}
		// A valid response without any videos is an empty result, not an error.
		_, _ = w.Write([]byte(`{"contents":{"twoColumnSearchResultsRenderer":{"primaryContents":{"sectionListRenderer":{"contents":[]}}}}}`))
	}))
	defer server.Close()

	items, err := Search(context.Background(), server.Client(), server.URL, "Матрица")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %+v, want 2 (shorts flagged, empty ids/titles skipped)", items)
	}
	if items[0].VideoID != "matrix12345" || items[0].Title != "Матрица (1999)" || items[0].Uploader != "Movie Channel" ||
		items[0].Duration != 8000 || items[0].IsShort {
		t.Fatalf("unexpected first item: %+v", items[0])
	}
	if items[1].VideoID != "short123456" || !items[1].IsShort || items[1].Duration != 30 {
		t.Fatalf("unexpected short item: %+v", items[1])
	}

	empty, err := Search(context.Background(), server.Client(), server.URL, "Матрица")
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty result = %v, %v; want empty slice nil error", empty, err)
	}
}

func TestSearchErrors(t *testing.T) {
	if _, err := Search(context.Background(), http.DefaultClient, "", "q"); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("missing base_url err = %v", err)
	}
	errServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	defer errServer.Close()
	if _, err := Search(context.Background(), errServer.Client(), errServer.URL, "q"); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("HTTP error = %v", err)
	}
	errorPayload := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error":{"code":403,"message":"blocked"}}`))
	}))
	defer errorPayload.Close()
	if _, err := Search(context.Background(), errorPayload.Client(), errorPayload.URL, "q"); err == nil || !strings.Contains(err.Error(), "некорректный ответ") {
		t.Fatalf("error payload = %v", err)
	}
	badJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not json`))
	}))
	defer badJSON.Close()
	if _, err := Search(context.Background(), badJSON.Client(), badJSON.URL, "q"); err == nil {
		t.Fatal("malformed body must fail")
	}
	// The query stays in the POST body and never leaks into errors.
	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := closed.URL
	closed.Close()
	_, err := Search(context.Background(), http.DefaultClient, closedURL, "private search phrase")
	if err == nil || strings.Contains(err.Error(), "private search phrase") || strings.Contains(err.Error(), "private+search") {
		t.Fatalf("network error leaks query: %v", err)
	}
}

func TestParseDuration(t *testing.T) {
	cases := map[string]int{
		"1:02:03": 3723,
		"2:13:20": 8000,
		"12:34":   754,
		"0:30":    30,
		"":        0,
		"55":      0,
		"1:2:3:4": 0,
		"1:x":     0,
	}
	for raw, want := range cases {
		if got := ParseDuration(raw); got != want {
			t.Fatalf("ParseDuration(%q) = %d, want %d", raw, got, want)
		}
	}
}
