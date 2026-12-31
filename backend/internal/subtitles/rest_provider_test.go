package subtitles

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"
)

func TestOpenSubtitlesRESTMovieSearchAndRanking(t *testing.T) {
	var gotPaths []string
	var gotUA, gotXUA, gotAccept string
	var srvURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPaths = append(gotPaths, r.URL.Path)
		gotUA = r.Header.Get("User-Agent")
		gotXUA = r.Header.Get("X-User-Agent")
		gotAccept = r.Header.Get("Accept")
		if r.URL.Path == "/search/imdbid-tt1333093/sublanguageid-rus,eng" {
			// Legacy endpoint answers with a 302 before the final JSON payload.
			http.Redirect(w, r, srvURL+"/final/tt1333093", http.StatusFound)
			return
		}
		if r.URL.Path != "/final/tt1333093" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `[
			{"IDSubtitleFile":"111","SubFileName":"matrix.en.srt","SubLanguageID":"eng","LanguageName":"English","SubFormat":"srt","SubEncoding":"UTF-8","SubDownloadLink":"`+srvURL+`/dl/111.gz","MovieReleaseName":"The.Matrix.1999.BluRay","MovieName":"The Matrix","SeriesSeason":"","SeriesEpisode":"","SubSize":"50000"},
			{"IDSubtitleFile":"222","SubFileName":"matrix.ru.srt","SubLanguageID":"rus","LanguageName":"Russian","SubFormat":"srt","SubEncoding":"CP1251","SubDownloadLink":"`+srvURL+`/dl/222.gz","MovieReleaseName":"Матрица.BDRip","MovieName":"Матрица","SeriesSeason":"0","SeriesEpisode":"0","SubSize":"48000"},
			{"IDSubtitleFile":"222dup","SubFileName":"matrix.ru.srt","SubLanguageID":"rus","LanguageName":"Russian","SubFormat":"srt","SubEncoding":"CP1251","SubDownloadLink":"`+srvURL+`/dl/222b.gz","MovieReleaseName":"Матрица.BDRip","MovieName":"Матрица"},
			{"IDSubtitleFile":"333","SubFileName":"bad.srt","SubLanguageID":"rus","LanguageName":"Russian","SubDownloadLink":"ftp://example.com/evil.srt"},
			{"IDSubtitleFile":"444","SubFileName":"bad2.srt","SubLanguageID":"rus","SubDownloadLink":"javascript:alert(1)"},
			{"IDSubtitleFile":"555","SubFileName":"matrix.name.srt","SubLanguageID":"","LanguageName":"Russian","SubFormat":"srt","SubEncoding":"UTF-8","SubDownloadLink":"`+srvURL+`/dl/555.gz","MovieName":"The Matrix"}
		]`)
	}))
	defer server.Close()
	srvURL = server.URL

	provider, err := NewOpenSubtitlesREST(OpenSubtitlesRestOptions{ID: "opensubtitles_rest", BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if provider.ID() != "opensubtitles_rest" {
		t.Fatalf("ID = %q", provider.ID())
	}
	cands, err := provider.Search(context.Background(), Query{IMDBID: "TT1333093"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(gotPaths) != 2 || gotPaths[0] != "/search/imdbid-tt1333093/sublanguageid-rus,eng" || gotPaths[1] != "/final/tt1333093" {
		t.Fatalf("paths = %v", gotPaths)
	}
	if gotUA != "OmniCinema-Hub/1.0" || gotXUA != "OmniCinema Hub v1.0" || gotAccept != "application/json" {
		t.Fatalf("headers: ua=%q xua=%q accept=%q", gotUA, gotXUA, gotAccept)
	}
	if len(cands) != 3 {
		t.Fatalf("candidates = %d, want 3 (invalid URLs dropped, duplicate ru deduped): %+v", len(cands), cands)
	}
	// Russian candidates first; UTF-8 gets an encoding bonus over CP1251.
	// LanguageName fallback resolves the empty SubLanguageID entry to "ru".
	ruCount := 0
	for _, c := range cands {
		if c.Language == "ru" {
			ruCount++
		}
	}
	if ruCount != 2 {
		t.Fatalf("ru candidates = %d, want 2: %+v", ruCount, cands)
	}
	if cands[0].Language != "ru" || cands[0].Encoding != "UTF-8" || cands[0].Source != "opensubtitles_rest" ||
		cands[0].ID != "opensubtitles_rest:555" || cands[0].LanguageName != "Русский" || cands[0].LanguageRaw != "Russian" {
		t.Fatalf("unexpected top candidate: %+v", cands[0])
	}
	if cands[1].Language != "ru" || cands[1].Encoding != "CP1251" || cands[1].ID != "opensubtitles_rest:222" ||
		cands[1].ReleaseName != "Матрица.BDRip" || cands[1].ReleaseFormat != "srt" || cands[1].FileName != "matrix.ru.srt" ||
		cands[1].Season != 0 || cands[1].Episode != 0 {
		t.Fatalf("unexpected second candidate: %+v", cands[1])
	}
	if cands[2].Language != "en" || cands[2].LanguageName != "Английский" || cands[2].DownloadURL != srvURL+"/dl/111.gz" {
		t.Fatalf("unexpected english candidate: %+v", cands[2])
	}
	best, ok := PickBest(cands, "")
	if !ok || best.Language != "ru" {
		t.Fatalf("PickBest = %+v, %v", best, ok)
	}
}

func TestOpenSubtitlesRESTSeriesSearch(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = io.WriteString(w, `[{"IDSubtitleFile":"7","SubFileName":"S01E02.srt","SubLanguageID":"rus","LanguageName":"Russian","SubFormat":"srt","SubEncoding":"UTF-8","SubDownloadLink":"http://`+r.Host+`/dl/7.gz","MovieReleaseName":"Game.of.Thrones.S01E02","MovieName":"Game of Thrones","SeriesSeason":"1","SeriesEpisode":"2"}]`)
	}))
	defer server.Close()
	provider, err := NewOpenSubtitlesREST(OpenSubtitlesRestOptions{BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if provider.ID() != "opensubtitles_rest" {
		t.Fatalf("default id = %q", provider.ID())
	}
	cands, err := provider.Search(context.Background(), Query{IMDBID: "tt0944947", Season: 1, Episode: 2})
	if err != nil {
		t.Fatalf("series Search: %v", err)
	}
	wantPath := "/search/imdbid-tt0944947/season-1/episode-2/sublanguageid-rus,eng"
	if gotPath != wantPath {
		t.Fatalf("path = %q, want %q", gotPath, wantPath)
	}
	if len(cands) != 1 || cands[0].Season != 1 || cands[0].Episode != 2 || cands[0].Language != "ru" {
		t.Fatalf("unexpected series candidates: %+v", cands)
	}
}

func TestOpenSubtitlesRESTErrors(t *testing.T) {
	if _, err := NewOpenSubtitlesREST(OpenSubtitlesRestOptions{BaseURL: "http://127.0.0.1:1234"}); err == nil {
		t.Fatal("private base URL must be rejected")
	}
	if _, err := NewOpenSubtitlesREST(OpenSubtitlesRestOptions{BaseURL: "http://localhost:1234"}); err == nil {
		t.Fatal("localhost base URL must be rejected")
	}
	if _, err := NewOpenSubtitlesREST(OpenSubtitlesRestOptions{BaseURL: "ftp://example.com"}); err == nil {
		t.Fatal("non-http URL must be rejected")
	}
	if _, err := NewOpenSubtitlesREST(OpenSubtitlesRestOptions{BaseURL: "  "}); err == nil {
		t.Fatal("empty base URL must be rejected")
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "tt0000001"):
			w.WriteHeader(http.StatusInternalServerError)
		case strings.Contains(r.URL.Path, "tt0000002"):
			_, _ = io.WriteString(w, `[{"IDSubtitleFile":`)
		case strings.Contains(r.URL.Path, "tt0000003"):
			_, _ = io.WriteString(w, `[]`)
		case strings.Contains(r.URL.Path, "tt0000004"):
			_, _ = io.WriteString(w, `[{"IDSubtitleFile":"1","SubFileName":"`+strings.Repeat("x", 600)+`.srt","SubLanguageID":"rus","SubDownloadLink":"`+baseURL(r)+`/dl/x.gz"}]`)
		case strings.Contains(r.URL.Path, "tt0000006"):
			<-r.Context().Done()
		}
	}))
	defer server.Close()
	provider, err := NewOpenSubtitlesREST(OpenSubtitlesRestOptions{ID: "os_rest", BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true, MaxBodyBytes: 512})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Search(context.Background(), Query{}); err == nil || !strings.Contains(err.Error(), "imdb_id") {
		t.Fatalf("missing imdb error = %v", err)
	}
	if _, err := provider.Search(context.Background(), Query{IMDBID: "bad"}); err == nil || !strings.Contains(err.Error(), "imdb_id") {
		t.Fatalf("invalid imdb error = %v", err)
	}
	if _, err := provider.Search(context.Background(), Query{IMDBID: "tt0944947", Season: 1}); err == nil || !strings.Contains(err.Error(), "season") {
		t.Fatalf("season without episode error = %v", err)
	}
	if _, err := provider.Search(context.Background(), Query{IMDBID: "tt0944947", Episode: 1}); err == nil || !strings.Contains(err.Error(), "season") {
		t.Fatalf("episode without season error = %v", err)
	}
	if _, err := provider.Search(context.Background(), Query{IMDBID: "tt0000001"}); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("HTTP error = %v", err)
	}
	if _, err := provider.Search(context.Background(), Query{IMDBID: "tt0000002"}); err == nil || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("JSON error = %v", err)
	}
	if cands, err := provider.Search(context.Background(), Query{IMDBID: "tt0000003"}); err != nil || len(cands) != 0 {
		t.Fatalf("empty list = %+v, %v", cands, err)
	}
	// Payload exceeding MaxBodyBytes is rejected.
	if _, err := provider.Search(context.Background(), Query{IMDBID: "tt0000004"}); err == nil || !strings.Contains(err.Error(), "лимита") {
		t.Fatalf("oversized body error = %v", err)
	}
	// Timeout is enforced by the request context.
	slowProvider, err := NewOpenSubtitlesREST(OpenSubtitlesRestOptions{ID: "os_slow", BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := slowProvider.Search(ctx, Query{IMDBID: "tt0000006"}); err == nil {
		t.Fatal("expected timeout error")
	}
}

func gzipBytes(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDownloadSubtitleGzipSupport(t *testing.T) {
	rawSRT, err := charmap.Windows1251.NewEncoder().Bytes([]byte("1\r\n00:00:01,000 --> 00:00:02,000\r\nПривет, мир!\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	gzBody := gzipBytes(t, rawSRT)
	plainBody := []byte("1\n00:00:01,000 --> 00:00:02,000\nPlain body\n")
	largeGzip := gzipBytes(t, bytes.Repeat([]byte("A"), 4096))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sub.gz":
			_, _ = w.Write(gzBody)
		case "/plain.srt":
			_, _ = w.Write(plainBody)
		case "/large.gz":
			_, _ = w.Write(largeGzip)
		case "/broken.gz":
			_, _ = w.Write([]byte{0x1f, 0x8b, 0x00, 0x01, 0x02})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	// Gzip raw body (no Content-Encoding header) is unpacked and decodes to Russian.
	raw, err := DownloadSubtitle(context.Background(), server.Client(), server.URL+"/sub.gz", true, 0)
	if err != nil {
		t.Fatalf("gzip download: %v", err)
	}
	if bytes.Contains(raw, []byte{0x1f, 0x8b}) {
		t.Fatalf("gzip header was not stripped: %v", raw[:4])
	}
	if decoded := DecodeCharset(raw, "CP1251"); !strings.Contains(decoded, "Привет, мир!") {
		t.Fatalf("CP1251 gzip subtitle decode = %q", decoded)
	}
	// Plain body behaviour is unchanged.
	raw, err = DownloadSubtitle(context.Background(), server.Client(), server.URL+"/plain.srt", true, 0)
	if err != nil || !strings.Contains(string(raw), "Plain body") {
		t.Fatalf("plain download = %q, %v", raw, err)
	}
	// Decompressed payload larger than maxBytes is rejected (compressed fits).
	raw, err = DownloadSubtitle(context.Background(), server.Client(), server.URL+"/large.gz", true, 1024)
	if err == nil || !strings.Contains(err.Error(), "файл больше лимита") {
		t.Fatalf("decompressed overflow error = %v (data=%d)", err, len(raw))
	}
	// Invalid gzip stream is rejected.
	if _, err := DownloadSubtitle(context.Background(), server.Client(), server.URL+"/broken.gz", true, 0); err == nil || !strings.Contains(err.Error(), "gzip") {
		t.Fatalf("invalid gzip error = %v", err)
	}
}
