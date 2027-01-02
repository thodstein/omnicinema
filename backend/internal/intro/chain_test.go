package intro

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/cache"
)

type requestRecorder struct {
	mu    sync.Mutex
	hits  int
	path  string
	query string
}

func (r *requestRecorder) record(req *http.Request) {
	r.mu.Lock()
	r.hits++
	r.path = req.URL.Path
	r.query = req.URL.RawQuery
	r.mu.Unlock()
}

func (r *requestRecorder) snapshot() (int, string, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hits, r.path, r.query
}

func newTestStore(t *testing.T) *cache.Store {
	t.Helper()
	store, err := cache.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func testClientFunc(server *httptest.Server) func(string) *http.Client {
	return func(string) *http.Client { return server.Client() }
}

func jsonServer(t *testing.T, status int, body string) (*httptest.Server, *requestRecorder) {
	t.Helper()
	rec := &requestRecorder{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server, rec
}

func aniskipFoundBody() string {
	return `{"found":true,"results":[
		{"interval":{"startTime":22.313,"endTime":200.0},"skipType":"op","episodeLength":1432.1},
		{"interval":{"startTime":1396.006,"endTime":1434.0},"skipType":"ed","episodeLength":1434.985}
	],"statusCode":200}`
}

func sponsorBlockBody(videoID string) string {
	return `[{"videoID":"otherVideo01","segments":[{"category":"sponsor","segment":[0,5]}]},` +
		`{"videoID":"` + videoID + `","segments":[` +
		`{"category":"sponsor","segment":[1.2345,10.5]},` +
		`{"category":"intro","segment":[0,0.6]},` +
		`{"category":"outro","segment":[100.0,110.25]}]}]`
}

func TestAniSkipFoundOpEdAndSegments(t *testing.T) {
	server, rec := jsonServer(t, http.StatusOK, aniskipFoundBody())
	svc := NewService(Config{
		Enabled:        true,
		AniSkipBaseURL: server.URL,
		AniSkipTimeout: 5 * time.Second,
	}, testClientFunc(server))

	markers, err := svc.MarkersFor(context.Background(), MarkerRequest{
		MALID:            21,
		Episode:          1,
		EpisodeLengthSec: 1420,
	})
	if err != nil {
		t.Fatalf("MarkersFor: %v", err)
	}
	hits, path, rawQuery := rec.snapshot()
	if hits != 1 {
		t.Fatalf("hits = %d, want 1", hits)
	}
	if path != "/v2/skip-times/21/1" {
		t.Fatalf("path = %q", path)
	}
	values, err := parseQuery(rawQuery)
	if err != nil {
		t.Fatalf("parse query: %v", err)
	}
	if values.Get("episodeLength") != "1420" {
		t.Fatalf("episodeLength = %q", values.Get("episodeLength"))
	}
	types := values["types[]"]
	if len(types) != 2 || types[0] != "op" || types[1] != "ed" {
		t.Fatalf("types[] = %#v", types)
	}
	if markers.Type != "tv" || markers.Provider != "aniskip" || markers.Cached {
		t.Fatalf("meta = %+v", markers)
	}
	if len(markers.Intro) != 1 || markers.Intro[0].StartMS != 22313 || markers.Intro[0].EndMS == nil || *markers.Intro[0].EndMS != 200000 || markers.Intro[0].Category != "" {
		t.Fatalf("intro = %+v", markers.Intro)
	}
	if len(markers.Credits) != 1 || markers.Credits[0].StartMS != 1396006 || markers.Credits[0].EndMS == nil || *markers.Credits[0].EndMS != 1434000 || markers.Credits[0].Category != "" {
		t.Fatalf("credits = %+v", markers.Credits)
	}
	if len(markers.Segments) != 2 {
		t.Fatalf("segments = %+v", markers.Segments)
	}
	if markers.Segments[0].Category != "intro" || markers.Segments[0].StartMS != 22313 {
		t.Fatalf("segment[0] = %+v", markers.Segments[0])
	}
	if markers.Segments[1].Category != "outro" || markers.Segments[1].StartMS != 1396006 {
		t.Fatalf("segment[1] = %+v", markers.Segments[1])
	}
}

func parseQuery(raw string) (url.Values, error) {
	return url.ParseQuery(raw)
}

func TestAniSkipNotFoundNotCachedAndMalformed(t *testing.T) {
	store := newTestStore(t)
	server, rec := jsonServer(t, http.StatusNotFound, `{"found":false,"results":[],"statusCode":404}`)
	svc := NewService(Config{
		Enabled:        true,
		AniSkipBaseURL: server.URL,
		AniSkipTimeout: 5 * time.Second,
		CacheTTL:       time.Hour,
	}, testClientFunc(server)).WithCacheStore(store)

	req := MarkerRequest{MALID: 21, Episode: 1, EpisodeLengthSec: 1420}
	for i := 0; i < 2; i++ {
		markers, err := svc.MarkersFor(context.Background(), req)
		if err != nil {
			t.Fatalf("404 call %d: %v", i, err)
		}
		if len(markers.Intro) != 0 || len(markers.Credits) != 0 || len(markers.Segments) != 0 || markers.Type != "tv" {
			t.Fatalf("404 call %d markers = %+v", i, markers)
		}
		if markers.Cached {
			t.Fatalf("404 call %d must not be cached", i)
		}
	}
	hits, _, _ := rec.snapshot()
	if hits != 2 {
		t.Fatalf("hits = %d, want 2 (empty must not be cached)", hits)
	}
	if _, found, err := store.Get(context.Background(), aniSkipCacheKey(21, 1, 1420)); err != nil || found {
		t.Fatalf("empty AniSkip result cached: found=%v err=%v", found, err)
	}

	for _, body := range []string{`{not json`, `[]`, `null`, ``, `{"found":true,"results":[{"interval":`} {
		badServer, _ := jsonServer(t, http.StatusOK, body)
		badSvc := NewService(Config{Enabled: true, AniSkipBaseURL: badServer.URL, AniSkipTimeout: 5 * time.Second}, testClientFunc(badServer))
		if _, err := badSvc.MarkersFor(context.Background(), req); err == nil {
			t.Fatalf("body %q: expected malformed response error", body)
		}
	}

	failServer, _ := jsonServer(t, http.StatusInternalServerError, `{}`)
	failSvc := NewService(Config{Enabled: true, AniSkipBaseURL: failServer.URL, AniSkipTimeout: 5 * time.Second}, testClientFunc(failServer))
	if _, err := failSvc.MarkersFor(context.Background(), req); err == nil {
		t.Fatal("expected HTTP 500 error")
	}
}

func TestAniSkipTimeoutRespectsProviderAndContextDeadline(t *testing.T) {
	slowServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slowServer.Close()

	req := MarkerRequest{MALID: 21, Episode: 1, EpisodeLengthSec: 1420}

	t.Run("provider timeout", func(t *testing.T) {
		svc := NewService(Config{
			Enabled:        true,
			AniSkipBaseURL: slowServer.URL,
			AniSkipTimeout: 50 * time.Millisecond,
		}, func(string) *http.Client { return &http.Client{} })
		started := time.Now()
		if _, err := svc.MarkersFor(context.Background(), req); err == nil {
			t.Fatal("expected timeout error")
		}
		if elapsed := time.Since(started); elapsed > time.Second {
			t.Fatalf("provider timeout took %v", elapsed)
		}
	})

	t.Run("parent context deadline", func(t *testing.T) {
		svc := NewService(Config{
			Enabled:        true,
			AniSkipBaseURL: slowServer.URL,
			AniSkipTimeout: 5 * time.Second,
		}, func(string) *http.Client { return &http.Client{} })
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		started := time.Now()
		if _, err := svc.MarkersFor(ctx, req); err == nil {
			t.Fatal("expected context deadline error")
		}
		if elapsed := time.Since(started); elapsed > time.Second {
			t.Fatalf("context deadline took %v", elapsed)
		}
	})
}

func TestSponsorBlockHashQueryFilterAndSegments(t *testing.T) {
	store := newTestStore(t)
	server, rec := jsonServer(t, http.StatusOK, sponsorBlockBody("dQw4w9WgXcQ"))
	svc := NewService(Config{
		Enabled:             true,
		SponsorBlockBaseURL: server.URL,
		SponsorBlockTimeout: 5 * time.Second,
		CacheTTL:            time.Hour,
	}, testClientFunc(server)).WithCacheStore(store)

	req := MarkerRequest{YouTubeID: "dQw4w9WgXcQ"}
	markers, err := svc.MarkersFor(context.Background(), req)
	if err != nil {
		t.Fatalf("MarkersFor: %v", err)
	}
	hits, path, rawQuery := rec.snapshot()
	if hits != 1 {
		t.Fatalf("hits = %d, want 1", hits)
	}
	if path != "/api/skipSegments/5f6b" {
		t.Fatalf("path = %q, want /api/skipSegments/5f6b", path)
	}
	values, err := parseQuery(rawQuery)
	if err != nil {
		t.Fatalf("parse query: %v", err)
	}
	var categories []string
	if err := json.Unmarshal([]byte(values["categories"][0]), &categories); err != nil {
		t.Fatalf("categories query %q: %v", values["categories"], err)
	}
	if !reflect.DeepEqual(categories, DefaultSponsorBlockCategories()) {
		t.Fatalf("categories = %#v", categories)
	}
	if markers.Type != "movie" || markers.Provider != "sponsorblock" || markers.Cached {
		t.Fatalf("meta = %+v", markers)
	}
	if len(markers.Intro) != 0 || len(markers.Credits) != 0 {
		t.Fatalf("SponsorBlock must not fill intro/credits: %+v", markers)
	}
	if len(markers.Segments) != 3 {
		t.Fatalf("segments = %+v", markers.Segments)
	}
	want := []struct {
		start, end int
		category   string
	}{
		{0, 600, "intro"},
		{1235, 10500, "sponsor"},
		{100000, 110250, "outro"},
	}
	for i, expected := range want {
		seg := markers.Segments[i]
		if seg.StartMS != expected.start || seg.EndMS == nil || *seg.EndMS != expected.end || seg.Category != expected.category {
			t.Fatalf("segment[%d] = %+v, want %+v", i, seg, expected)
		}
	}

	// Second call is served from the persistent cache.
	cached, err := svc.MarkersFor(context.Background(), req)
	if err != nil {
		t.Fatalf("cached MarkersFor: %v", err)
	}
	if !cached.Cached {
		t.Fatalf("second call must be cached: %+v", cached)
	}
	if !reflect.DeepEqual(cached.Segments, markers.Segments) {
		t.Fatalf("cached segments = %+v, want %+v", cached.Segments, markers.Segments)
	}
	hits, _, _ = rec.snapshot()
	if hits != 1 {
		t.Fatalf("hits after cached call = %d, want 1", hits)
	}
	key := sponsorBlockCacheKey("5f6b", DefaultSponsorBlockCategories())
	if !strings.HasPrefix(key, "intro:sb:v1:5f6b:") {
		t.Fatalf("cache key = %q", key)
	}
	if data, found, err := store.Get(context.Background(), key); err != nil || !found || len(data) == 0 {
		t.Fatalf("sponsorblock cache entry missing: found=%v err=%v", found, err)
	}
}

func TestSponsorBlockHashPrefix(t *testing.T) {
	cases := map[string]string{
		"dQw4w9WgXcQ": "5f6b",
		"aqz-KE-bpKQ": "671e",
	}
	for videoID, expected := range cases {
		if got := sponsorBlockHashPrefix(videoID); got != expected {
			t.Fatalf("hash prefix(%q) = %q, want %q", videoID, got, expected)
		}
	}
	if !ytPattern.MatchString("dQw4w9WgXcQ") || ytPattern.MatchString("short") || ytPattern.MatchString("dQw4w9WgXcQ!") {
		t.Fatal("youtube id validation pattern is wrong")
	}
}

func TestSponsorBlockCategoriesHelpersAndOverrides(t *testing.T) {
	defaults := DefaultSponsorBlockCategories()
	if !reflect.DeepEqual(defaults, []string{"sponsor", "selfpromo", "interaction", "intro", "outro"}) {
		t.Fatalf("defaults = %#v", defaults)
	}
	valid, unknown := NormalizeSponsorBlockCategories([]string{" Sponsor ", "bogus", "intro", "INTRO", "", "preview", "bogus"})
	if !reflect.DeepEqual(valid, []string{"sponsor", "intro", "preview"}) {
		t.Fatalf("valid = %#v", valid)
	}
	if !reflect.DeepEqual(unknown, []string{"bogus"}) {
		t.Fatalf("unknown = %#v", unknown)
	}

	server, rec := jsonServer(t, http.StatusOK, `[]`)
	svc := NewService(Config{
		Enabled:                true,
		SponsorBlockBaseURL:    server.URL,
		SponsorBlockTimeout:    5 * time.Second,
		SponsorBlockCategories: []string{"intro", "sponsor", "unknown"},
	}, testClientFunc(server))
	if got := svc.Config().SponsorBlockCategories; !reflect.DeepEqual(got, []string{"intro", "sponsor"}) {
		t.Fatalf("normalized config categories = %#v", got)
	}

	// Configured categories order is preserved in the query string.
	if _, err := svc.MarkersFor(context.Background(), MarkerRequest{YouTubeID: "dQw4w9WgXcQ"}); err != nil {
		t.Fatalf("MarkersFor configured categories: %v", err)
	}
	_, _, rawQuery := rec.snapshot()
	categories := decodeCategoriesQuery(t, rawQuery)
	if !reflect.DeepEqual(categories, []string{"intro", "sponsor"}) {
		t.Fatalf("configured query categories = %#v", categories)
	}

	// Request override replaces the configured list and drops unknown entries.
	if _, err := svc.MarkersFor(context.Background(), MarkerRequest{
		YouTubeID:  "dQw4w9WgXcQ",
		Categories: []string{"sponsor", "interaction", "nope"},
	}); err != nil {
		t.Fatalf("MarkersFor override: %v", err)
	}
	_, _, rawQuery = rec.snapshot()
	categories = decodeCategoriesQuery(t, rawQuery)
	if !reflect.DeepEqual(categories, []string{"sponsor", "interaction"}) {
		t.Fatalf("override query categories = %#v", categories)
	}

	// Override containing only unknown categories skips SponsorBlock entirely.
	hitsBefore, _, _ := rec.snapshot()
	markers, err := svc.MarkersFor(context.Background(), MarkerRequest{
		YouTubeID:  "dQw4w9WgXcQ",
		Categories: []string{"nope"},
	})
	if err != nil {
		t.Fatalf("MarkersFor bad override: %v", err)
	}
	hitsAfter, _, _ := rec.snapshot()
	if hitsAfter != hitsBefore {
		t.Fatalf("SponsorBlock called with invalid override: hits %d -> %d", hitsBefore, hitsAfter)
	}
	if len(markers.Segments) != 0 {
		t.Fatalf("bad override markers = %+v", markers)
	}

	// Unknown configured categories fall back to defaults.
	fallbackSvc := NewService(Config{
		Enabled:                true,
		SponsorBlockBaseURL:    server.URL,
		SponsorBlockCategories: []string{"nope"},
	}, testClientFunc(server))
	if got := fallbackSvc.Config().SponsorBlockCategories; !reflect.DeepEqual(got, DefaultSponsorBlockCategories()) {
		t.Fatalf("fallback categories = %#v", got)
	}
}

func decodeCategoriesQuery(t *testing.T, rawQuery string) []string {
	t.Helper()
	values, err := parseQuery(rawQuery)
	if err != nil {
		t.Fatalf("parse query: %v", err)
	}
	raw := values["categories"]
	if len(raw) != 1 {
		t.Fatalf("categories query = %#v", raw)
	}
	var categories []string
	if err := json.Unmarshal([]byte(raw[0]), &categories); err != nil {
		t.Fatalf("categories query %q: %v", raw[0], err)
	}
	return categories
}

func TestSponsorBlockNotFoundEmptyMalformedTimeout(t *testing.T) {
	t.Run("404 is empty and not cached", func(t *testing.T) {
		store := newTestStore(t)
		server, rec := jsonServer(t, http.StatusNotFound, `{"error":"not found"}`)
		svc := NewService(Config{
			Enabled:             true,
			SponsorBlockBaseURL: server.URL,
			SponsorBlockTimeout: 5 * time.Second,
			CacheTTL:            time.Hour,
		}, testClientFunc(server)).WithCacheStore(store)
		req := MarkerRequest{YouTubeID: "dQw4w9WgXcQ"}
		for i := 0; i < 2; i++ {
			markers, err := svc.MarkersFor(context.Background(), req)
			if err != nil {
				t.Fatalf("404 call %d: %v", i, err)
			}
			if len(markers.Segments) != 0 || markers.Cached {
				t.Fatalf("404 call %d markers = %+v", i, markers)
			}
		}
		hits, _, _ := rec.snapshot()
		if hits != 2 {
			t.Fatalf("hits = %d, want 2", hits)
		}
		if _, found, err := store.Get(context.Background(), sponsorBlockCacheKey("5f6b", DefaultSponsorBlockCategories())); err != nil || found {
			t.Fatalf("404 cached: found=%v err=%v", found, err)
		}
	})

	t.Run("non-matching videos and empty segments are not cached", func(t *testing.T) {
		store := newTestStore(t)
		server, rec := jsonServer(t, http.StatusOK, `[{"videoID":"otherVideo01","segments":[{"category":"sponsor","segment":[0,5]}]}]`)
		svc := NewService(Config{
			Enabled:             true,
			SponsorBlockBaseURL: server.URL,
			SponsorBlockTimeout: 5 * time.Second,
			CacheTTL:            time.Hour,
		}, testClientFunc(server)).WithCacheStore(store)
		req := MarkerRequest{YouTubeID: "dQw4w9WgXcQ"}
		for i := 0; i < 2; i++ {
			markers, err := svc.MarkersFor(context.Background(), req)
			if err != nil {
				t.Fatalf("call %d: %v", i, err)
			}
			if len(markers.Segments) != 0 {
				t.Fatalf("markers = %+v", markers)
			}
		}
		hits, _, _ := rec.snapshot()
		if hits != 2 {
			t.Fatalf("hits = %d, want 2", hits)
		}
	})

	t.Run("malformed responses are errors", func(t *testing.T) {
		for _, body := range []string{`{"error":"object"}`, `[{"videoID":`, `null`, ``, `[1,2,3]`} {
			server, _ := jsonServer(t, http.StatusOK, body)
			svc := NewService(Config{Enabled: true, SponsorBlockBaseURL: server.URL, SponsorBlockTimeout: 5 * time.Second}, testClientFunc(server))
			if _, err := svc.MarkersFor(context.Background(), MarkerRequest{YouTubeID: "dQw4w9WgXcQ"}); err == nil {
				t.Fatalf("body %q: expected error", body)
			}
		}
	})

	t.Run("timeout is an error", func(t *testing.T) {
		slowServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}))
		defer slowServer.Close()
		svc := NewService(Config{
			Enabled:             true,
			SponsorBlockBaseURL: slowServer.URL,
			SponsorBlockTimeout: 50 * time.Millisecond,
		}, func(string) *http.Client { return &http.Client{} })
		started := time.Now()
		if _, err := svc.MarkersFor(context.Background(), MarkerRequest{YouTubeID: "dQw4w9WgXcQ"}); err == nil {
			t.Fatal("expected SponsorBlock timeout error")
		}
		if elapsed := time.Since(started); elapsed > time.Second {
			t.Fatalf("timeout took %v", elapsed)
		}
	})
}

func TestChainMergesProvidersAndDeduplicates(t *testing.T) {
	primaryServer, primaryRec := jsonServer(t, http.StatusOK, `{
		"type":"tv",
		"intro":[{"start_ms":1000,"end_ms":5000}],
		"credits":[{"start_ms":60000,"end_ms":null}]
	}`)
	aniServer, aniRec := jsonServer(t, http.StatusOK, `{"found":true,"results":[
		{"interval":{"startTime":1.0,"endTime":5.0},"skipType":"op"},
		{"interval":{"startTime":60.0,"endTime":65.0},"skipType":"ed"}
	]}`)
	sbServer, sbRec := jsonServer(t, http.StatusOK, `[{"videoID":"dQw4w9WgXcQ","segments":[
		{"category":"intro","segment":[1,5]},
		{"category":"sponsor","segment":[2,4]}
	]}]`)

	svc := NewService(Config{
		Enabled:             true,
		Provider:            "theintrodb",
		BaseURL:             primaryServer.URL,
		Timeout:             5 * time.Second,
		AniSkipBaseURL:      aniServer.URL,
		AniSkipTimeout:      5 * time.Second,
		SponsorBlockBaseURL: sbServer.URL,
		SponsorBlockTimeout: 5 * time.Second,
	}, func(rawURL string) *http.Client {
		switch {
		case strings.Contains(rawURL, primaryServer.URL):
			return primaryServer.Client()
		case strings.Contains(rawURL, aniServer.URL):
			return aniServer.Client()
		default:
			return sbServer.Client()
		}
	})

	markers, err := svc.MarkersFor(context.Background(), MarkerRequest{
		IMDBID:           "tt0944947",
		TMDBID:           "1399",
		MALID:            21,
		Season:           1,
		Episode:          1,
		EpisodeLengthSec: 1420,
		YouTubeID:        "dQw4w9WgXcQ",
	})
	if err != nil {
		t.Fatalf("MarkersFor: %v", err)
	}
	if markers.Type != "tv" || markers.Provider != "theintrodb+aniskip+sponsorblock" || markers.Cached {
		t.Fatalf("meta = %+v", markers)
	}
	if len(markers.Intro) != 1 || markers.Intro[0].StartMS != 1000 || markers.Intro[0].EndMS == nil || *markers.Intro[0].EndMS != 5000 || markers.Intro[0].Category != "" {
		t.Fatalf("intro = %+v", markers.Intro)
	}
	if len(markers.Credits) != 2 {
		t.Fatalf("credits = %+v", markers.Credits)
	}
	if markers.Credits[0].StartMS != 60000 || markers.Credits[0].EndMS != nil || markers.Credits[1].StartMS != 60000 || markers.Credits[1].EndMS == nil || *markers.Credits[1].EndMS != 65000 {
		t.Fatalf("credits = %+v", markers.Credits)
	}
	if len(markers.Segments) != 4 {
		t.Fatalf("segments = %+v", markers.Segments)
	}
	wantSegments := []struct {
		start, end int
		category   string
	}{
		{1000, 5000, "intro"},
		{2000, 4000, "sponsor"},
		{60000, -1, "outro"},
		{60000, 65000, "outro"},
	}
	for i, expected := range wantSegments {
		seg := markers.Segments[i]
		end := -1
		if seg.EndMS != nil {
			end = *seg.EndMS
		}
		if seg.StartMS != expected.start || end != expected.end || seg.Category != expected.category {
			t.Fatalf("segment[%d] = %+v, want %+v", i, seg, expected)
		}
	}
	if hits, _, _ := primaryRec.snapshot(); hits != 1 {
		t.Fatalf("primary hits = %d", hits)
	}
	if hits, _, _ := aniRec.snapshot(); hits != 1 {
		t.Fatalf("aniskip hits = %d", hits)
	}
	if hits, _, _ := sbRec.snapshot(); hits != 1 {
		t.Fatalf("sponsorblock hits = %d", hits)
	}
}

func TestChainSkipsIntroDBWithoutIdentifiers(t *testing.T) {
	primaryServer, primaryRec := jsonServer(t, http.StatusOK, `{"type":"movie","intro":[],"credits":[]}`)
	aniServer, aniRec := jsonServer(t, http.StatusOK, aniskipFoundBody())
	sbServer, sbRec := jsonServer(t, http.StatusOK, sponsorBlockBody("dQw4w9WgXcQ"))

	svc := NewService(Config{
		Enabled:             true,
		Provider:            "theintrodb",
		BaseURL:             primaryServer.URL,
		Timeout:             5 * time.Second,
		AniSkipBaseURL:      aniServer.URL,
		AniSkipTimeout:      5 * time.Second,
		SponsorBlockBaseURL: sbServer.URL,
		SponsorBlockTimeout: 5 * time.Second,
	}, func(rawURL string) *http.Client {
		switch {
		case strings.Contains(rawURL, primaryServer.URL):
			return primaryServer.Client()
		case strings.Contains(rawURL, aniServer.URL):
			return aniServer.Client()
		default:
			return sbServer.Client()
		}
	})

	markers, err := svc.MarkersFor(context.Background(), MarkerRequest{
		MALID:            21,
		Episode:          1,
		EpisodeLengthSec: 1420,
		YouTubeID:        "dQw4w9WgXcQ",
	})
	if err != nil {
		t.Fatalf("MarkersFor: %v", err)
	}
	if hits, _, _ := primaryRec.snapshot(); hits != 0 {
		t.Fatalf("TheIntroDB must be skipped without imdb/tmdb, hits = %d", hits)
	}
	if hits, _, _ := aniRec.snapshot(); hits != 1 {
		t.Fatalf("aniskip hits = %d", hits)
	}
	if hits, _, _ := sbRec.snapshot(); hits != 1 {
		t.Fatalf("sponsorblock hits = %d", hits)
	}
	if markers.Type != "tv" || markers.Provider != "aniskip+sponsorblock" {
		t.Fatalf("meta = %+v", markers)
	}
	if len(markers.Intro) != 1 || len(markers.Credits) != 1 || len(markers.Segments) != 5 {
		t.Fatalf("markers = %+v", markers)
	}
}

func TestChainPrimaryFailureFallbackAndError(t *testing.T) {
	t.Run("aux success masks primary failure", func(t *testing.T) {
		primaryServer, _ := jsonServer(t, http.StatusBadGateway, `{}`)
		aniServer, aniRec := jsonServer(t, http.StatusOK, aniskipFoundBody())
		svc := NewService(Config{
			Enabled:        true,
			BaseURL:        primaryServer.URL,
			Timeout:        5 * time.Second,
			AniSkipBaseURL: aniServer.URL,
			AniSkipTimeout: 5 * time.Second,
		}, func(rawURL string) *http.Client {
			if strings.Contains(rawURL, primaryServer.URL) {
				return primaryServer.Client()
			}
			return aniServer.Client()
		})
		markers, err := svc.MarkersFor(context.Background(), MarkerRequest{
			IMDBID:           "tt0944947",
			MALID:            21,
			Season:           1,
			Episode:          1,
			EpisodeLengthSec: 1420,
		})
		if err != nil {
			t.Fatalf("MarkersFor: %v", err)
		}
		if markers.Provider != "aniskip" || len(markers.Intro) != 1 || len(markers.Credits) != 1 {
			t.Fatalf("markers = %+v", markers)
		}
		if hits, _, _ := aniRec.snapshot(); hits != 1 {
			t.Fatalf("aniskip hits = %d", hits)
		}
	})

	t.Run("primary failure with empty aux still returns error", func(t *testing.T) {
		primaryServer, _ := jsonServer(t, http.StatusBadGateway, `{}`)
		aniServer, _ := jsonServer(t, http.StatusNotFound, `{"found":false,"results":[]}`)
		svc := NewService(Config{
			Enabled:        true,
			BaseURL:        primaryServer.URL,
			Timeout:        5 * time.Second,
			AniSkipBaseURL: aniServer.URL,
			AniSkipTimeout: 5 * time.Second,
		}, func(rawURL string) *http.Client {
			if strings.Contains(rawURL, primaryServer.URL) {
				return primaryServer.Client()
			}
			return aniServer.Client()
		})
		if _, err := svc.MarkersFor(context.Background(), MarkerRequest{
			IMDBID:           "tt0944947",
			MALID:            21,
			Season:           1,
			Episode:          1,
			EpisodeLengthSec: 1420,
		}); err == nil {
			t.Fatal("expected primary error when aux yields no segments")
		}
	})

	t.Run("primary empty success masks aux failure", func(t *testing.T) {
		primaryServer, _ := jsonServer(t, http.StatusNotFound, `{}`)
		aniServer, _ := jsonServer(t, http.StatusInternalServerError, `{}`)
		svc := NewService(Config{
			Enabled:        true,
			BaseURL:        primaryServer.URL,
			Timeout:        5 * time.Second,
			AniSkipBaseURL: aniServer.URL,
			AniSkipTimeout: 5 * time.Second,
		}, func(rawURL string) *http.Client {
			if strings.Contains(rawURL, primaryServer.URL) {
				return primaryServer.Client()
			}
			return aniServer.Client()
		})
		markers, err := svc.MarkersFor(context.Background(), MarkerRequest{
			IMDBID:           "tt0944947",
			MALID:            21,
			Season:           1,
			Episode:          1,
			EpisodeLengthSec: 1420,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if markers.Provider != "theintrodb" || len(markers.Intro) != 0 || len(markers.Credits) != 0 {
			t.Fatalf("markers = %+v", markers)
		}
	})

	t.Run("aux-only failure returns error", func(t *testing.T) {
		aniServer, _ := jsonServer(t, http.StatusInternalServerError, `{}`)
		svc := NewService(Config{Enabled: true, AniSkipBaseURL: aniServer.URL, AniSkipTimeout: 5 * time.Second}, testClientFunc(aniServer))
		if _, err := svc.MarkersFor(context.Background(), MarkerRequest{MALID: 21, Episode: 1}); err == nil {
			t.Fatal("expected aux-only error")
		}
	})
}

func TestChainCachingAcrossProviders(t *testing.T) {
	store := newTestStore(t)
	primaryBody := `{"type":"tv","intro":[{"start_ms":1000,"end_ms":5000}],"credits":[{"start_ms":60000,"end_ms":null}]}`
	primaryServer, primaryRec := jsonServer(t, http.StatusOK, primaryBody)
	aniServer, aniRec := jsonServer(t, http.StatusOK, aniskipFoundBody())
	sbServer, sbRec := jsonServer(t, http.StatusOK, sponsorBlockBody("dQw4w9WgXcQ"))
	clientFn := func(rawURL string) *http.Client {
		switch {
		case strings.Contains(rawURL, primaryServer.URL):
			return primaryServer.Client()
		case strings.Contains(rawURL, aniServer.URL):
			return aniServer.Client()
		default:
			return sbServer.Client()
		}
	}
	cfg := Config{
		Enabled:             true,
		Provider:            "theintrodb",
		BaseURL:             primaryServer.URL,
		Timeout:             5 * time.Second,
		CacheTTL:            time.Hour,
		AniSkipBaseURL:      aniServer.URL,
		AniSkipTimeout:      5 * time.Second,
		SponsorBlockBaseURL: sbServer.URL,
		SponsorBlockTimeout: 5 * time.Second,
	}
	req := MarkerRequest{
		IMDBID:           "tt0944947",
		MALID:            21,
		Season:           1,
		Episode:          1,
		EpisodeLengthSec: 1420,
		YouTubeID:        "dQw4w9WgXcQ",
	}
	svc := NewService(cfg, clientFn).WithCacheStore(store)
	first, err := svc.MarkersFor(context.Background(), req)
	if err != nil {
		t.Fatalf("first MarkersFor: %v", err)
	}
	if first.Cached || first.Provider != "theintrodb+aniskip+sponsorblock" {
		t.Fatalf("first = %+v", first)
	}
	second, err := svc.MarkersFor(context.Background(), req)
	if err != nil {
		t.Fatalf("second MarkersFor: %v", err)
	}
	if !second.Cached || second.Provider != first.Provider || len(second.Segments) != len(first.Segments) {
		t.Fatalf("second = %+v, first = %+v", second, first)
	}
	// A fresh service on the same SQLite store is served from the cache too.
	restarted := NewService(cfg, clientFn).WithCacheStore(store)
	third, err := restarted.MarkersFor(context.Background(), req)
	if err != nil {
		t.Fatalf("restarted MarkersFor: %v", err)
	}
	if !third.Cached || len(third.Intro) != len(first.Intro) || len(third.Credits) != len(first.Credits) || len(third.Segments) != len(first.Segments) {
		t.Fatalf("restarted = %+v", third)
	}
	for name, rec := range map[string]*requestRecorder{"primary": primaryRec, "aniskip": aniRec, "sponsorblock": sbRec} {
		if hits, _, _ := rec.snapshot(); hits != 1 {
			t.Fatalf("%s hits = %d, want 1", name, hits)
		}
	}
	for _, key := range []string{
		"intro:v1:theintrodb:imdb:tt0944947:s1e1",
		"intro:aniskip:v1:21:1:1420",
		sponsorBlockCacheKey("5f6b", DefaultSponsorBlockCategories()),
	} {
		if _, found, err := store.Get(context.Background(), key); err != nil || !found {
			t.Fatalf("cache key %q missing: found=%v err=%v", key, found, err)
		}
	}
}

func TestChainCacheTTLExpiry(t *testing.T) {
	store := newTestStore(t)
	var clockMu sync.Mutex
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	store.WithClock(func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	})
	server, rec := jsonServer(t, http.StatusOK, aniskipFoundBody())
	svc := NewService(Config{
		Enabled:        true,
		AniSkipBaseURL: server.URL,
		AniSkipTimeout: 5 * time.Second,
		CacheTTL:       time.Hour,
	}, testClientFunc(server)).WithCacheStore(store)
	req := MarkerRequest{MALID: 21, Episode: 1, EpisodeLengthSec: 1420}
	first, err := svc.MarkersFor(context.Background(), req)
	if err != nil || first.Cached {
		t.Fatalf("first = %+v, err = %v", first, err)
	}
	cached, err := svc.MarkersFor(context.Background(), req)
	if err != nil || !cached.Cached {
		t.Fatalf("cached = %+v, err = %v", cached, err)
	}
	clockMu.Lock()
	now = now.Add(2 * time.Hour)
	clockMu.Unlock()
	expired, err := svc.MarkersFor(context.Background(), req)
	if err != nil || expired.Cached {
		t.Fatalf("expired = %+v, err = %v", expired, err)
	}
	if hits, _, _ := rec.snapshot(); hits != 2 {
		t.Fatalf("hits = %d, want 2 after TTL expiry", hits)
	}
}

func TestChainEmptyResultsAreNotCached(t *testing.T) {
	store := newTestStore(t)
	primaryServer, primaryRec := jsonServer(t, http.StatusNotFound, `{}`)
	aniServer, aniRec := jsonServer(t, http.StatusNotFound, `{"found":false,"results":[]}`)
	sbServer, sbRec := jsonServer(t, http.StatusNotFound, `{}`)
	svc := NewService(Config{
		Enabled:             true,
		BaseURL:             primaryServer.URL,
		Timeout:             5 * time.Second,
		CacheTTL:            time.Hour,
		AniSkipBaseURL:      aniServer.URL,
		AniSkipTimeout:      5 * time.Second,
		SponsorBlockBaseURL: sbServer.URL,
		SponsorBlockTimeout: 5 * time.Second,
	}, func(rawURL string) *http.Client {
		switch {
		case strings.Contains(rawURL, primaryServer.URL):
			return primaryServer.Client()
		case strings.Contains(rawURL, aniServer.URL):
			return aniServer.Client()
		default:
			return sbServer.Client()
		}
	}).WithCacheStore(store)
	req := MarkerRequest{
		IMDBID:           "tt0944947",
		MALID:            21,
		Season:           1,
		Episode:          1,
		EpisodeLengthSec: 1420,
		YouTubeID:        "dQw4w9WgXcQ",
	}
	for i := 0; i < 2; i++ {
		markers, err := svc.MarkersFor(context.Background(), req)
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if markers.Cached || len(markers.Intro) != 0 || len(markers.Credits) != 0 || len(markers.Segments) != 0 {
			t.Fatalf("call %d markers = %+v", i, markers)
		}
		if markers.Type != "tv" {
			t.Fatalf("call %d type = %q", i, markers.Type)
		}
	}
	for name, rec := range map[string]*requestRecorder{"primary": primaryRec, "aniskip": aniRec, "sponsorblock": sbRec} {
		if hits, _, _ := rec.snapshot(); hits != 2 {
			t.Fatalf("%s hits = %d, want 2 (empty results not cached)", name, hits)
		}
	}
}

func TestBreakerOpensAfterThreeFailuresAndRecovers(t *testing.T) {
	var clockMu sync.Mutex
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	var status atomic.Int32
	status.Store(http.StatusInternalServerError)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if status.Load() == http.StatusOK {
			_, _ = w.Write([]byte(aniskipFoundBody()))
			return
		}
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	svc := NewService(Config{
		Enabled:        true,
		AniSkipBaseURL: server.URL,
		AniSkipTimeout: 5 * time.Second,
	}, testClientFunc(server)).WithClock(func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	})
	req := MarkerRequest{MALID: 21, Episode: 1, EpisodeLengthSec: 1420}

	for i := 0; i < 3; i++ {
		if _, err := svc.MarkersFor(context.Background(), req); err == nil {
			t.Fatalf("failure %d: expected error", i)
		}
	}
	if hits.Load() != 3 {
		t.Fatalf("hits = %d, want 3", hits.Load())
	}

	// During cooldown the provider is skipped and no segments are returned.
	markers, err := svc.MarkersFor(context.Background(), req)
	if err != nil {
		t.Fatalf("cooldown call: %v", err)
	}
	if hits.Load() != 3 {
		t.Fatalf("provider called during cooldown: hits = %d", hits.Load())
	}
	if len(markers.Intro) != 0 || len(markers.Segments) != 0 || markers.Type != "tv" {
		t.Fatalf("cooldown markers = %+v", markers)
	}

	// Still inside the 30 minute window.
	clockMu.Lock()
	now = now.Add(29 * time.Minute)
	clockMu.Unlock()
	if _, err := svc.MarkersFor(context.Background(), req); err != nil {
		t.Fatalf("inside cooldown call: %v", err)
	}
	if hits.Load() != 3 {
		t.Fatalf("provider called inside cooldown: hits = %d", hits.Load())
	}

	// Cooldown expired: half-open probe succeeds and resets the breaker.
	clockMu.Lock()
	now = now.Add(2 * time.Minute)
	clockMu.Unlock()
	status.Store(http.StatusOK)
	recovered, err := svc.MarkersFor(context.Background(), req)
	if err != nil {
		t.Fatalf("probe after cooldown: %v", err)
	}
	if hits.Load() != 4 {
		t.Fatalf("hits after cooldown = %d, want 4", hits.Load())
	}
	if len(recovered.Intro) != 1 || len(recovered.Credits) != 1 {
		t.Fatalf("recovered = %+v", recovered)
	}

	// Success reset the failure counter: one failure does not open the circuit.
	status.Store(http.StatusInternalServerError)
	if _, err := svc.MarkersFor(context.Background(), req); err == nil {
		t.Fatal("expected error after single failure")
	}
	if _, err := svc.MarkersFor(context.Background(), req); err == nil {
		t.Fatal("expected error on second failure")
	}
	if hits.Load() != 6 {
		t.Fatalf("hits = %d, want 6 (breaker must stay closed after one failure)", hits.Load())
	}
}

func TestBreakerConcurrentFailuresOpenCircuit(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	svc := NewService(Config{
		Enabled:        true,
		AniSkipBaseURL: server.URL,
		AniSkipTimeout: 5 * time.Second,
		CacheTTL:       time.Second,
	}, testClientFunc(server))
	req := MarkerRequest{MALID: 21, Episode: 1, EpisodeLengthSec: 1420}
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = svc.MarkersFor(context.Background(), req)
		}()
	}
	wg.Wait()
	if hits.Load() < 3 {
		t.Fatalf("hits = %d, want at least 3 failures", hits.Load())
	}
	before := hits.Load()
	if _, err := svc.MarkersFor(context.Background(), req); err != nil {
		t.Fatalf("post-failure call: %v", err)
	}
	if hits.Load() != before {
		t.Fatalf("breaker did not open after concurrent failures: hits %d -> %d", before, hits.Load())
	}
}

func TestBreakersAreIndependentPerProvider(t *testing.T) {
	aniServer, aniRec := jsonServer(t, http.StatusInternalServerError, `{}`)
	sbServer, sbRec := jsonServer(t, http.StatusOK, sponsorBlockBody("dQw4w9WgXcQ"))
	svc := NewService(Config{
		Enabled:             true,
		AniSkipBaseURL:      aniServer.URL,
		AniSkipTimeout:      5 * time.Second,
		SponsorBlockBaseURL: sbServer.URL,
		SponsorBlockTimeout: 5 * time.Second,
	}, func(rawURL string) *http.Client {
		if strings.Contains(rawURL, aniServer.URL) {
			return aniServer.Client()
		}
		return sbServer.Client()
	})
	req := MarkerRequest{
		MALID:            21,
		Episode:          1,
		EpisodeLengthSec: 1420,
		YouTubeID:        "dQw4w9WgXcQ",
	}
	for i := 0; i < 4; i++ {
		markers, err := svc.MarkersFor(context.Background(), req)
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if markers.Provider != "sponsorblock" || len(markers.Segments) != 3 {
			t.Fatalf("call %d markers = %+v", i, markers)
		}
	}
	if hits, _, _ := aniRec.snapshot(); hits != 3 {
		t.Fatalf("AniSkip hits = %d, want 3 (fourth request skipped by breaker)", hits)
	}
	if hits, _, _ := sbRec.snapshot(); hits != 4 {
		t.Fatalf("SponsorBlock hits = %d, want 4 (independent breaker)", hits)
	}
}

func TestChainConcurrentAccess(t *testing.T) {
	store := newTestStore(t)
	primaryBody := `{"type":"tv","intro":[{"start_ms":1000,"end_ms":5000}],"credits":[{"start_ms":60000,"end_ms":null}]}`
	primaryServer, _ := jsonServer(t, http.StatusOK, primaryBody)
	aniServer, _ := jsonServer(t, http.StatusOK, aniskipFoundBody())
	sbServer, _ := jsonServer(t, http.StatusOK, sponsorBlockBody("dQw4w9WgXcQ"))
	cfg := Config{
		Enabled:             true,
		BaseURL:             primaryServer.URL,
		Timeout:             5 * time.Second,
		CacheTTL:            time.Hour,
		AniSkipBaseURL:      aniServer.URL,
		AniSkipTimeout:      5 * time.Second,
		SponsorBlockBaseURL: sbServer.URL,
		SponsorBlockTimeout: 5 * time.Second,
	}
	svc := NewService(cfg, func(rawURL string) *http.Client {
		switch {
		case strings.Contains(rawURL, primaryServer.URL):
			return primaryServer.Client()
		case strings.Contains(rawURL, aniServer.URL):
			return aniServer.Client()
		default:
			return sbServer.Client()
		}
	}).WithCacheStore(store)
	req := MarkerRequest{
		IMDBID:           "tt0944947",
		MALID:            21,
		Season:           1,
		Episode:          1,
		EpisodeLengthSec: 1420,
		YouTubeID:        "dQw4w9WgXcQ",
	}
	const workers = 12
	var wg sync.WaitGroup
	errs := make([]error, workers)
	results := make([]Markers, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 3; j++ {
				markers, err := svc.MarkersFor(context.Background(), req)
				if err != nil {
					errs[idx] = err
					return
				}
				results[idx] = markers
			}
		}(i)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			_ = svc.Enabled()
			_ = svc.Config()
			svc.SetConfig(cfg)
		}
	}()
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d error: %v", i, err)
		}
	}
	for i, markers := range results {
		if !strings.Contains(markers.Provider, "theintrodb") || len(markers.Intro) != 2 || len(markers.Credits) != 2 || len(markers.Segments) != 7 {
			t.Fatalf("worker %d result = %+v", i, markers)
		}
	}
}

func TestMarkersForValidation(t *testing.T) {
	server, rec := jsonServer(t, http.StatusNotFound, `{}`)
	svc := NewService(Config{
		Enabled:             true,
		BaseURL:             server.URL,
		Timeout:             5 * time.Second,
		AniSkipBaseURL:      server.URL,
		AniSkipTimeout:      5 * time.Second,
		SponsorBlockBaseURL: server.URL,
		SponsorBlockTimeout: 5 * time.Second,
	}, testClientFunc(server))

	cases := []struct {
		name string
		req  MarkerRequest
	}{
		{"empty", MarkerRequest{}},
		{"bad imdb", MarkerRequest{IMDBID: "1234"}},
		{"bad tmdb", MarkerRequest{TMDBID: "abc"}},
		{"negative tmdb", MarkerRequest{TMDBID: "-1"}},
		{"huge tmdb", MarkerRequest{TMDBID: "10000001"}},
		{"season without episode", MarkerRequest{IMDBID: "tt0133093", Season: 1}},
		{"episode without season", MarkerRequest{IMDBID: "tt0133093", Episode: 1}},
		{"season out of range", MarkerRequest{IMDBID: "tt0133093", Season: 1001, Episode: 1}},
		{"episode out of range", MarkerRequest{IMDBID: "tt0133093", Season: 1, Episode: 10001}},
		{"negative length", MarkerRequest{MALID: 21, Episode: 1, EpisodeLengthSec: -1}},
		{"huge length", MarkerRequest{MALID: 21, Episode: 1, EpisodeLengthSec: 24*3600 + 1}},
		{"bad youtube only", MarkerRequest{YouTubeID: "short"}},
	}
	for _, tc := range cases {
		if _, err := svc.MarkersFor(context.Background(), tc.req); !errors.Is(err, ErrInvalidQuery) {
			t.Fatalf("%s: err = %v, want ErrInvalidQuery", tc.name, err)
		}
	}
	if hits, _, _ := rec.snapshot(); hits != 0 {
		t.Fatalf("invalid queries hit providers: %d", hits)
	}

	// TMDB id as string works and are canonicalized.
	markers, err := svc.MarkersFor(context.Background(), MarkerRequest{TMDBID: " 603 "})
	if err != nil {
		t.Fatalf("tmdb string: %v", err)
	}
	if markers.Type != "movie" {
		t.Fatalf("tmdb movie type = %q", markers.Type)
	}
	_, _, rawQuery := rec.snapshot()
	values, _ := parseQuery(rawQuery)
	if got := values["tmdb_id"]; len(got) != 1 || got[0] != "603" {
		t.Fatalf("tmdb query = %#v (raw %q)", got, rawQuery)
	}

	// Legacy Markers accepts both string and int tmdb ids.
	if _, err := svc.Markers(context.Background(), "", "603", 0, 0); err != nil {
		t.Fatalf("Markers string tmdb: %v", err)
	}
	if _, err := svc.Markers(context.Background(), "", 603, 0, 0); err != nil {
		t.Fatalf("Markers int tmdb: %v", err)
	}

	disabled := NewService(Config{Enabled: false, BaseURL: server.URL}, testClientFunc(server))
	if disabled.Enabled() {
		t.Fatal("disabled service must report Enabled=false")
	}
	if _, err := disabled.MarkersFor(context.Background(), MarkerRequest{IMDBID: "tt0133093"}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("disabled MarkersFor err = %v, want ErrDisabled", err)
	}
	placeholder := NewService(Config{
		Enabled:  true,
		Provider: "theintrodb",
		BaseURL:  "http://REPLACE_WITH_INTRODB",
	}, testClientFunc(server))
	if placeholder.Enabled() {
		t.Fatal("placeholder base URL must keep service disabled")
	}
}

func TestTypeAndProviderFallbackSemantics(t *testing.T) {
	// Minimal server helper that returns different bodies per path.
	mux := http.NewServeMux()
	mux.HandleFunc("/media", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("/v2/skip-times/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"found":false,"results":[]}`))
	})
	mux.HandleFunc("/api/skipSegments/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	svc := NewService(Config{
		Enabled:             true,
		BaseURL:             server.URL,
		Timeout:             5 * time.Second,
		AniSkipBaseURL:      server.URL,
		AniSkipTimeout:      5 * time.Second,
		SponsorBlockBaseURL: server.URL,
		SponsorBlockTimeout: 5 * time.Second,
	}, testClientFunc(server))

	movie, err := svc.MarkersFor(context.Background(), MarkerRequest{IMDBID: "tt0133093"})
	if err != nil {
		t.Fatalf("movie: %v", err)
	}
	if movie.Type != "movie" || movie.Provider != "theintrodb" || movie.Intro == nil || movie.Credits == nil {
		t.Fatalf("movie = %+v", movie)
	}
	if len(movie.Intro) != 0 || len(movie.Credits) != 0 || len(movie.Segments) != 0 {
		t.Fatalf("movie segments = %+v", movie)
	}
	episode, err := svc.MarkersFor(context.Background(), MarkerRequest{IMDBID: "tt0944947", Season: 1, Episode: 1})
	if err != nil {
		t.Fatalf("episode: %v", err)
	}
	if episode.Type != "tv" || episode.Provider != "theintrodb" {
		t.Fatalf("episode = %+v", episode)
	}
	jsonBytes, err := json.Marshal(episode)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(jsonBytes), `"intro":[]`) || !strings.Contains(string(jsonBytes), `"credits":[]`) {
		t.Fatalf("JSON must keep empty intro/credits arrays: %s", jsonBytes)
	}
}
