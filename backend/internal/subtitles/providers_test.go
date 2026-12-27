package subtitles

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestStremioProviderMovieSeriesAndRanking(t *testing.T) {
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/subtitles/movie/tt0133093.json":
			_, _ = io.WriteString(w, `{"subtitles":[
				{"id":"1","url":"`+baseURL(r)+`/dl/eng.srt","lang":"eng","SubEncoding":"CP1252","subtitleFileName":"Matrix.ENG.srt","movieReleaseName":"Matrix 1999","releaseFormat":"BluRay"},
				{"id":"2","url":"`+baseURL(r)+`/dl/rus.srt","lang":"rus","SubEncoding":"CP1251","subtitleFileName":"Matrix.RUS.srt","movieReleaseName":"Матрица"},
				{"id":"3","url":"javascript:alert(1)","lang":"rus","subtitleFileName":"bad.srt"},
				{"id":"4","url":"`+baseURL(r)+`/dl/eng2.srt","lang":"eng","SubEncoding":"UTF-8","subtitleFileName":"Matrix.ENG.UTF8.srt","movieReleaseName":"Matrix 1999 UTF8"}
			]}`)
		case "/subtitles/series/tt0944947:1:1.json":
			_, _ = io.WriteString(w, `{"subtitles":[{"id":"s1","url":"`+baseURL(r)+`/dl/ep.srt","lang":"rus","subtitleFileName":"S01E01.srt"}]}`)
		case "/dl/eng.srt":
			downloads.Add(1)
			_, _ = io.WriteString(w, "1\n00:00:01,000 --> 00:00:02,000\nHello\n")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	provider, err := NewStremioProvider(StremioOptions{ID: "opensubtitles_v3", BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if provider.ID() != "opensubtitles_v3" {
		t.Fatalf("ID = %q", provider.ID())
	}
	cands, err := provider.Search(context.Background(), Query{IMDBID: "tt0133093"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cands) != 3 {
		t.Fatalf("candidates = %d, want 3 (invalid URL dropped, duplicate eng deduped): %+v", len(cands), cands)
	}
	if cands[0].Language != "ru" || cands[0].LanguageName != "Русский" || cands[0].Encoding != "CP1251" {
		t.Fatalf("Russian candidate must rank first: %+v", cands[0])
	}
	if cands[1].Language != "en" || cands[1].Encoding != "UTF-8" || !strings.HasPrefix(cands[1].DownloadURL, server.URL) {
		t.Fatalf("English UTF-8 candidate must rank second: %+v", cands[1])
	}
	best, ok := PickBest(cands, "")
	if !ok || best.Language != "ru" {
		t.Fatalf("PickBest = %+v, %v", best, ok)
	}
	// Series path works.
	series, err := provider.Search(context.Background(), Query{IMDBID: "tt0944947", Season: 1, Episode: 1})
	if err != nil || len(series) != 1 || series[0].FileName != "S01E01.srt" {
		t.Fatalf("series search: %+v, %v", series, err)
	}
	raw, err := DownloadSubtitle(context.Background(), server.Client(), server.URL+"/dl/eng.srt", true, 0)
	if err != nil || !strings.Contains(string(raw), "Hello") {
		t.Fatalf("DownloadSubtitle: %q, %v", raw, err)
	}
	if downloads.Load() != 1 {
		t.Fatalf("download calls = %d", downloads.Load())
	}
}

func TestStremioProviderErrorsAndSSRF(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/subtitles/movie/tt0000001.json":
			w.WriteHeader(http.StatusInternalServerError)
		case "/subtitles/movie/tt0000002.json":
			_, _ = io.WriteString(w, `{broken`)
		case "/subtitles/movie/tt0000003.json":
			_, _ = io.WriteString(w, `{"subtitles":[]}`)
		}
	}))
	defer server.Close()
	provider, err := NewStremioProvider(StremioOptions{ID: "addon", BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Search(context.Background(), Query{}); err == nil || !strings.Contains(err.Error(), "imdb_id") {
		t.Fatalf("missing imdb error = %v", err)
	}
	if _, err := provider.Search(context.Background(), Query{IMDBID: "tt0133093", Season: 1}); err == nil || !strings.Contains(err.Error(), "season") {
		t.Fatalf("series validation error = %v", err)
	}
	if _, err := provider.Search(context.Background(), Query{IMDBID: "tt0000001"}); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("HTTP error = %v", err)
	}
	if _, err := provider.Search(context.Background(), Query{IMDBID: "tt0000002"}); err == nil || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("JSON error = %v", err)
	}
	if cands, err := provider.Search(context.Background(), Query{IMDBID: "tt0000003"}); err != nil || len(cands) != 0 {
		t.Fatalf("empty list = %+v, %v", cands, err)
	}

	// Production (AllowPrivate=false) rejects private base URLs and download URLs.
	if _, err := NewStremioProvider(StremioOptions{BaseURL: "http://127.0.0.1:1234"}); err == nil {
		t.Fatal("private base URL must be rejected")
	}
	if _, err := NewStremioProvider(StremioOptions{BaseURL: "http://localhost:1234"}); err == nil {
		t.Fatal("localhost base URL must be rejected")
	}
	if _, err := NewStremioProvider(StremioOptions{BaseURL: "ftp://example.com"}); err == nil {
		t.Fatal("non-http URL must be rejected")
	}
	for _, bad := range []string{"http://127.0.0.1/x", "http://169.254.169.254/latest", "http://[::1]/x", "http://intranet/x", "file:///etc/passwd", "https://user:pass@example.com/x"} {
		if _, err := DownloadSubtitle(context.Background(), server.Client(), bad, false, 0); err == nil {
			t.Errorf("unsafe URL %q must be rejected", bad)
		}
	}
}

func TestLanguageLabels(t *testing.T) {
	if LanguageLabel("ru") != "Русский" || LanguageLabel("eng") != "Английский" || NormalizeLanguage("pob") != "pt" {
		t.Fatal("language helpers mismatch")
	}
}

func baseURL(r *http.Request) string {
	return "http://" + r.Host
}
