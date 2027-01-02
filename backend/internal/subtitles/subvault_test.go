package subtitles

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const subvaultShowFixture = `{"shows":[{"id":"show1","name":"Breaking Bad","nbSeasons":5,"seasons":[1,2,3,4,5],"tvDbId":81189,"tmdbId":1396,"slug":"breaking-bad"}]}`

const subvaultSubtitlesFixture = `{"matchingSubtitles":[
 {"subtitleId":"sub-ru-1","version":"LOL","completed":true,"hearingImpaired":false,"corrected":true,"hd":false,"downloadUri":"/subtitles/download/sub-ru-1","language":"Russian","downloadCount":418,"source":"Addic7ed","qualities":["720p"]},
 {"subtitleId":"sub-ru-2","version":"DVDRip ORPHEUS","completed":true,"hearingImpaired":true,"corrected":true,"hd":false,"downloadUri":"/subtitles/download/sub-ru-2","language":"Russian","downloadCount":82,"source":"Addic7ed","qualities":[]},
 {"subtitleId":"incomplete","version":"X","completed":false,"downloadUri":"/subtitles/download/incomplete","language":"Russian","downloadCount":500},
 {"subtitleId":"evil","version":"X","completed":true,"downloadUri":"https://evil.example/x","language":"Russian","downloadCount":999},
 {"subtitleId":"","version":"empty","completed":true,"downloadUri":"/subtitles/download/empty","language":"Russian","downloadCount":1}
],"episode":{"season":1,"number":1,"title":"Pilot","show":"Breaking Bad"}}`

func TestSubvaultProviderSearchRetryAndDownload(t *testing.T) {
	const srtBody = "1\r\n00:00:01,000 --> 00:00:02,000\r\nHello from Subvault\r\n"
	var mu sync.Mutex
	subtitleCalls := 0
	downloadCalls := 0
	var lookupPaths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		escaped := r.URL.EscapedPath()
		switch {
		case strings.HasPrefix(escaped, "/shows/"):
			lookupPaths = append(lookupPaths, escaped)
			_, _ = io.WriteString(w, subvaultShowFixture)
		case escaped == "/subtitles/get/show1/1/1/Russian":
			subtitleCalls++
			if subtitleCalls == 1 {
				w.WriteHeader(http.StatusLocked)
				return
			}
			_, _ = io.WriteString(w, subvaultSubtitlesFixture)
		case escaped == "/subtitles/download/sub-ru-1":
			downloadCalls++
			if downloadCalls == 1 {
				w.WriteHeader(http.StatusLocked)
				return
			}
			_, _ = io.WriteString(w, srtBody)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	provider, err := NewSubvaultProvider(SubvaultOptions{
		ID: "subvault", BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true, LockedRetryDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if provider.ID() != "subvault" {
		t.Fatalf("ID = %q", provider.ID())
	}
	cands, err := provider.Search(context.Background(), Query{Title: "Breaking Bad", Season: 1, Episode: 1})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(lookupPaths) != 1 || lookupPaths[0] != "/shows/search/Breaking%20Bad" {
		t.Fatalf("show lookup paths = %v", lookupPaths)
	}
	if subtitleCalls != 2 {
		t.Fatalf("subtitle GET calls = %d, want 2 (423 retry)", subtitleCalls)
	}
	if len(cands) != 2 {
		t.Fatalf("candidates = %d, want 2: %+v", len(cands), cands)
	}
	c := cands[0]
	if c.ID != "subvault:sub-ru-1:ru" || c.Source != "subvault" || c.Language != "ru" ||
		c.LanguageRaw != "Russian" || c.LanguageName != "Русский" || c.DownloadCount != 418 ||
		c.ReleaseName != "Breaking.Bad.S01E01.LOL" || c.FileName != "subvault.sub-ru-1.srt" ||
		c.ReleaseFormat != "srt" || c.Encoding != "UTF-8" || c.Season != 1 || c.Episode != 1 ||
		c.DownloadURL != server.URL+"/subtitles/download/sub-ru-1" {
		t.Fatalf("unexpected candidate: %+v", c)
	}
	if cands[1].ID != "subvault:sub-ru-2:ru" || cands[1].ReleaseName != "Breaking.Bad.S01E01.DVDRip.ORPHEUS" {
		t.Fatalf("unexpected second candidate: %+v", cands[1])
	}
	raw, err := provider.DownloadCandidate(context.Background(), c, false, 1<<20)
	if err != nil {
		t.Fatalf("DownloadCandidate: %v", err)
	}
	if string(raw) != srtBody || downloadCalls != 2 {
		t.Fatalf("download mismatch calls=%d body=%q", downloadCalls, raw)
	}
}

func TestSubvaultProviderTVDBLookupLanguageAndEdgeCases(t *testing.T) {
	const englishFixture = `{"matchingSubtitles":[{"subtitleId":"en-1","version":"0tv","completed":true,"downloadUri":"/subtitles/download/en-1","language":"English","downloadCount":12}],
 "episode":{"season":1,"number":2,"title":"Cat's in the Bag...","show":"Breaking Bad"}}`
	var mu sync.Mutex
	var requestedPaths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		escaped := r.URL.EscapedPath()
		requestedPaths = append(requestedPaths, escaped)
		switch escaped {
		case "/shows/external/tvdb/81189":
			_, _ = io.WriteString(w, subvaultShowFixture)
		case "/subtitles/get/show1/1/2/English":
			_, _ = io.WriteString(w, englishFixture)
		case "/subtitles/get/show1/1/3/English":
			_, _ = io.WriteString(w, `{"matchingSubtitles":[{"subtitleId":"bad","version":"x","completed":true,"downloadUri":"/subtitles/download/bad"}],"episode":{"season":2,"number":3,"title":"Other","show":"Breaking Bad"}}`)
		case "/subtitles/get/show1/1/4/English":
			_, _ = io.WriteString(w, `{"matchingSubtitles":[{"subtitleId":"na","version":"x","completed":true,"downloadUri":"/subtitles/download/na"}],"episode":{"season":1,"number":4,"title":"N/A","show":"Breaking Bad"}}`)
		case "/subtitles/get/show1/1/5/English":
			_, _ = io.WriteString(w, `{"matchingSubtitles":`)
		case "/shows/external/tvdb/404":
			w.WriteHeader(http.StatusNotFound)
		case "/shows/external/tvdb/500":
			w.WriteHeader(http.StatusInternalServerError)
		case "/shows/external/tvdb/777":
			_, _ = io.WriteString(w, `{broken`)
		case "/shows/external/tvdb/888":
			_, _ = io.WriteString(w, `{"shows":[]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	provider, err := NewSubvaultProvider(SubvaultOptions{
		BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true, LockedRetryDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	cands, err := provider.Search(context.Background(), Query{TVDBID: 81189, Season: 1, Episode: 2, Language: "en"})
	if err != nil || len(cands) != 1 || cands[0].ID != "subvault:en-1:en" || cands[0].Language != "en" ||
		cands[0].ReleaseName != "Breaking.Bad.S01E02.0tv" {
		t.Fatalf("TVDB en search = %+v, %v (paths=%v)", cands, err, requestedPaths)
	}
	for _, path := range requestedPaths {
		if !strings.HasPrefix(path, "/shows/external/tvdb/81189") && !strings.HasPrefix(path, "/subtitles/get/show1/1/2/English") {
			t.Fatalf("unexpected path %q", path)
		}
	}

	// Episode season/number mismatch is rejected.
	if cands, err := provider.Search(context.Background(), Query{TVDBID: 81189, Season: 1, Episode: 3, Language: "en"}); err != nil || len(cands) != 0 {
		t.Fatalf("mismatched episode must be rejected: %+v, %v", cands, err)
	}
	// N/A episode title means the API did not confirm the episode.
	if cands, err := provider.Search(context.Background(), Query{TVDBID: 81189, Season: 1, Episode: 4, Language: "en"}); err != nil || len(cands) != 0 {
		t.Fatalf("N/A episode must be rejected: %+v, %v", cands, err)
	}
	// Malformed subtitle JSON is an error, not an empty result.
	if _, err := provider.Search(context.Background(), Query{TVDBID: 81189, Season: 1, Episode: 5, Language: "en"}); err == nil || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("malformed subtitles JSON error = %v", err)
	}
	// 404 show -> empty, not error.
	if cands, err := provider.Search(context.Background(), Query{TVDBID: 404, Season: 1, Episode: 1, Language: "en"}); err != nil || len(cands) != 0 {
		t.Fatalf("404 show = %+v, %v", cands, err)
	}
	// 500 show -> error.
	if _, err := provider.Search(context.Background(), Query{TVDBID: 500, Season: 1, Episode: 1, Language: "en"}); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("500 show error = %v", err)
	}
	// Malformed JSON -> error.
	if _, err := provider.Search(context.Background(), Query{TVDBID: 777, Season: 1, Episode: 1, Language: "en"}); err == nil || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("malformed JSON error = %v", err)
	}
	// Empty show list -> empty.
	if cands, err := provider.Search(context.Background(), Query{TVDBID: 888, Season: 1, Episode: 1, Language: "en"}); err != nil || len(cands) != 0 {
		t.Fatalf("empty shows = %+v, %v", cands, err)
	}
	// Episodes only: missing season/episode, unsupported language, missing id.
	if cands, err := provider.Search(context.Background(), Query{Title: "Breaking Bad"}); err != nil || len(cands) != 0 {
		t.Fatalf("movie query must be empty: %+v, %v", cands, err)
	}
	if cands, err := provider.Search(context.Background(), Query{TVDBID: 81189, Season: 1, Episode: 1, Language: "xx"}); err != nil || len(cands) != 0 {
		t.Fatalf("unsupported language = %+v, %v", cands, err)
	}
	if cands, err := provider.Search(context.Background(), Query{Season: 1, Episode: 1}); err != nil || len(cands) != 0 {
		t.Fatalf("missing show = %+v, %v", cands, err)
	}

	// Download validation: same-origin only, size limit enforced.
	if _, err := provider.DownloadCandidate(context.Background(), Candidate{DownloadURL: "https://evil.example/subtitles/download/x"}, false, 1<<20); err == nil || !strings.Contains(err.Error(), "вне домена") {
		t.Fatalf("external download error = %v", err)
	}
	if _, err := NewSubvaultProvider(SubvaultOptions{BaseURL: "http://127.0.0.1:1234"}); err == nil {
		t.Fatal("private base URL must be rejected")
	}
}

func TestSubvaultProviderPersistent423ReturnsEmpty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusLocked)
	}))
	defer server.Close()
	provider, err := NewSubvaultProvider(SubvaultOptions{
		BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true, LockedRetryDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	cands, err := provider.Search(context.Background(), Query{TVDBID: 81189, Season: 1, Episode: 1, Language: "en"})
	if err != nil || len(cands) != 0 {
		t.Fatalf("persistent 423 = %+v, %v", cands, err)
	}
}
