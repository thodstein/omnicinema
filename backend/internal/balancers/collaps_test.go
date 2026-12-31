package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func TestCollapsMovieAndSeries(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/list":
			if r.URL.Query().Get("token") != "collaps-token" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"name":"Bad Request","message":"Invalid api token"}`)
				return
			}
			if r.Header.Get("Origin") != "https://kinokrad.my" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			name := r.URL.Query().Get("name")
			if name == "Дюна" {
				_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
					{"id": 36036, "name": "Дюна", "origin_name": "Dune", "year": 2021, "iframe_url": serverURL(r) + "/embed/movie/36036", "imdb_id": "tt1160419"},
				}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
				{"id": 74701, "name": "Дюна: Пророчество", "origin_name": "Dune: Prophecy", "year": 2024, "iframe_url": serverURL(r) + "/embed/movie/74701"},
			}})
		case r.URL.Path == "/embed/movie/36036":
			if r.URL.Query().Get("token") != "collaps-token" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = io.WriteString(w, `<script>makePlayer({ source: { dash: "https://cdn.example/x.mpd", hls: "https://cdn.example/master.m3u8?a=1\u0026b=2", audio: {"names":["Рус. Дубляжный","JASKIER"]}, cc: [{"url":"https://sub.example/ru.vtt","name":"Рус"}] } });</script>`)
		case r.URL.Path == "/embed/movie/74701":
			_, _ = io.WriteString(w, `<script>makePlayer({ playlist: { seasons: [{"season":1,"episodes":[{"episode":"1","dash":"https://cdnr.example/s1e1.mpd","audio":{"names":["Дубляж"]}},{"episode":"2","hls":"https://cdnr.example/1080/s1e2.m3u8","audio":{"names":["Дубляж","LostFilm"]},"cc":[{"url":"https://sub.example/e2.vtt","name":"Рус"}]}]}] } });</script>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	adapter := NewCollaps(server.URL, server.URL, "https://kinokrad.my", "collaps-token", "collaps_adapter", server.Client())
	if adapter.ID() != "collaps_adapter" {
		t.Fatalf("id = %q", adapter.ID())
	}
	movie, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна", Year: 2021})
	if err != nil {
		t.Fatalf("movie SearchRequest: %v", err)
	}
	if len(movie) != 1 {
		t.Fatalf("movie options = %d: %+v", len(movie), movie)
	}
	opt := movie[0]
	if opt.ProviderName != "collaps_adapter" || opt.SourceType != "hls" || opt.PlayURL != "https://cdn.example/master.m3u8?a=1&b=2" || !opt.HasRUSubs {
		t.Fatalf("unexpected movie option: %+v", opt)
	}
	if opt.VoiceStudio == nil || *opt.VoiceStudio != "Рус. Дубляжный, JASKIER" {
		t.Fatalf("voice studio = %v", opt.VoiceStudio)
	}
	if !strings.HasPrefix(opt.SourceID, "collaps_adapter:collaps:36036:movie") {
		t.Fatalf("source id = %q", opt.SourceID)
	}

	series, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна: Пророчество", Season: 1, Episode: 2})
	if err != nil {
		t.Fatalf("series SearchRequest: %v", err)
	}
	if len(series) != 1 {
		t.Fatalf("series options = %d: %+v", len(series), series)
	}
	ep := series[0]
	if ep.Quality != "1080p" || ep.SourceType != "hls" || !ep.HasRUSubs || !strings.Contains(ep.Title, "сезон 1, серия 2") || !strings.Contains(ep.SourceID, ":s1:e2") {
		t.Fatalf("unexpected episode option: %+v", ep)
	}
	if ep.PlayURL != "https://cdnr.example/1080/s1e2.m3u8" || ep.VoiceStudio == nil || *ep.VoiceStudio != "Дубляж, LostFilm" {
		t.Fatalf("episode stream/voice wrong: %+v", ep)
	}
	// Missing episode must return an honest error.
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Дюна: Пророчество", Season: 1, Episode: 9}); err == nil {
		t.Fatal("missing episode must fail")
	}
}

func TestCollapsFallbackEmbedHostAndErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list":
			_, _ = io.WriteString(w, `{"results":[{"id": 10, "name": "Фильм", "year": 2020, "iframe_url": ""}]}`)
		case "/embed/movie/10":
			_, _ = io.WriteString(w, `<script>makePlayer({ source: { hls: "https://cdn.example/film/720p.m3u8", audio: {"names":["Дубляж"]} } });</script>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	adapter := NewCollaps(server.URL, server.URL, "https://origin.example", "tok", "collaps_adapter", server.Client())
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм"})
	if err != nil || len(options) != 1 || options[0].Quality != "720p" {
		t.Fatalf("fallback embed host failed: %+v, %v", options, err)
	}
	if _, err := NewCollaps(server.URL, server.URL, "", "", "collaps_adapter", server.Client()).Search(context.Background(), "Фильм"); err == nil || !strings.Contains(err.Error(), "COLLAPS_TOKEN") {
		t.Fatalf("missing token error = %v", err)
	}
}

func TestCollapsCandidateOrderAndIdentifierPaths(t *testing.T) {
	adapter := NewCollapsWithOptions(CollapsOptions{
		BaseURL:    "https://api.bhcesh.me",
		Mirrors:    []string{"https://apicollaps.cc"},
		EmbedHost:  "https://api.old.example",
		EmbedHosts: []string{"https://embed1.example", "https://embed2.example"},
		Origin:     "https://kinokrad.my",
		Token:      "tok",
	})
	item := collapsSearchItem{
		ID: 160, Name: "Матрица", Year: 1999,
		IframeURL:   "https://api.datavex.ws/embed/movie/160?x=1",
		IMDBID:      "tt0133093",
		KinopoiskID: "301",
	}
	candidates := adapter.embedCandidates(item, streams.ResolveRequest{Title: "Матрица", IMDBID: "tt0133093", KPID: 301})
	if len(candidates) != maxCollapsEmbedCandidates {
		t.Fatalf("candidates = %d, want cap %d: %v", len(candidates), maxCollapsEmbedCandidates, candidates)
	}
	// Foreign iframe_url host (not in base/mirror/embed pool): no token.
	if candidates[0] != "https://api.datavex.ws/embed/movie/160?x=1" {
		t.Fatalf("foreign iframe_url must be first without token: %q", candidates[0])
	}
	wantOrder := []string{
		"https://embed1.example/embed/movie/160?token=tok",
		"https://embed2.example/embed/movie/160?token=tok",
		"https://api.old.example/embed/movie/160?token=tok",
		"https://embed1.example/embed/imdb/0133093?token=tok",
		"https://embed2.example/embed/imdb/0133093?token=tok",
		"https://api.old.example/embed/imdb/0133093?token=tok",
		"https://embed1.example/embed/kp/301?token=tok",
		"https://embed2.example/embed/kp/301?token=tok",
		"https://api.old.example/embed/kp/301?token=tok",
	}
	for i, want := range wantOrder {
		if candidates[i+1] != want {
			t.Fatalf("candidate[%d] = %q, want %q (all=%v)", i+1, candidates[i+1], want, candidates)
		}
	}
	seen := map[string]bool{}
	for _, candidate := range candidates {
		if seen[candidate] {
			t.Fatalf("duplicate candidate %q in %v", candidate, candidates)
		}
		seen[candidate] = true
	}

	// Non-movie iframe path is combined with the canonical /embed/movie/{id}
	// path on every pool host.
	item2 := collapsSearchItem{ID: 42, IframeURL: "https://api.datavex.ws/embed/kp/42"}
	got2 := adapter.embedCandidates(item2, streams.ResolveRequest{})
	if len(got2) < 4 ||
		got2[1] != "https://embed1.example/embed/kp/42?token=tok" ||
		got2[2] != "https://embed1.example/embed/movie/42?token=tok" {
		t.Fatalf("unexpected iframe path candidates: %v", got2)
	}

	// Identifier-only request (no item id/iframe): IMDB digits keep leading
	// zeros and the tt prefix is stripped; kp_id feeds /embed/kp/{id}.
	small := NewCollapsWithOptions(CollapsOptions{
		BaseURL:    "https://api.bhcesh.me",
		EmbedHosts: []string{"https://embed1.example"},
		Token:      "tok",
	})
	got3 := small.embedCandidates(collapsSearchItem{}, streams.ResolveRequest{IMDBID: "tt0133093", KPID: 301})
	want3 := []string{
		"https://embed1.example/embed/imdb/0133093?token=tok",
		"https://embed1.example/embed/kp/301?token=tok",
	}
	if len(got3) != len(want3) {
		t.Fatalf("identifier candidates = %v, want %v", got3, want3)
	}
	for i := range want3 {
		if got3[i] != want3[i] {
			t.Fatalf("identifier candidate[%d] = %q, want %q", i, got3[i], want3[i])
		}
	}

	// An iframe_url on a configured pool/base host still receives the token.
	itemPool := collapsSearchItem{ID: 161, Name: "Матрица", Year: 1999, IframeURL: "https://embed1.example/embed/movie/161?x=1"}
	gotPool := adapter.embedCandidates(itemPool, streams.ResolveRequest{Title: "Матрица"})
	if len(gotPool) == 0 || gotPool[0] != "https://embed1.example/embed/movie/161?token=tok&x=1" {
		t.Fatalf("pool host iframe_url must keep token: %v", gotPool)
	}
	itemBase := collapsSearchItem{ID: 162, Name: "Матрица", Year: 1999, IframeURL: "https://apicollaps.cc/embed/movie/162"}
	gotBase := adapter.embedCandidates(itemBase, streams.ResolveRequest{Title: "Матрица"})
	if len(gotBase) == 0 || gotBase[0] != "https://apicollaps.cc/embed/movie/162?token=tok" {
		t.Fatalf("mirror host iframe_url must keep token: %v", gotBase)
	}

	// pick accepts normalized imdb (with/without tt) and kp_id matches.
	items := []collapsSearchItem{
		{ID: 1, Name: "Другое", IMDBID: "tt1111111", KinopoiskID: "100"},
		{ID: 2, Name: "Матрица", IMDBID: "0133093", KinopoiskID: "301"},
	}
	if picked, ok := pickCollapsItem(items, streams.ResolveRequest{IMDBID: "tt0133093"}); !ok || picked.ID != 2 {
		t.Fatalf("imdb pick = %+v, %v", picked, ok)
	}
	if picked, ok := pickCollapsItem(items, streams.ResolveRequest{KPID: 301}); !ok || picked.ID != 2 {
		t.Fatalf("kp pick = %+v, %v", picked, ok)
	}
}

func TestCollapsListMirrorFailoverAndCache(t *testing.T) {
	var mu sync.Mutex
	primaryHits, mirrorHits := 0, 0
	var mirrorURL string
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list":
			mu.Lock()
			mirrorHits++
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
				{"id": 10, "name": "Фильм", "year": 2020, "iframe_url": mirrorURL + "/embed/movie/10"},
			}})
		case "/embed/movie/10":
			_, _ = io.WriteString(w, `<script>makePlayer({ source: { hls: "https://cdn.example/film/720p.m3u8", audio: {"names":["Дубляж"]} } });</script>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mirror.Close()
	mirrorURL = mirror.URL
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		primaryHits++
		mu.Unlock()
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer primary.Close()

	adapter := NewCollapsWithOptions(CollapsOptions{
		BaseURL:    primary.URL,
		Mirrors:    []string{mirror.URL},
		EmbedHosts: []string{mirror.URL},
		Origin:     "https://kinokrad.my",
		Token:      "tok",
		HTTP:       mirror.Client(),
	})
	for i := 0; i < 2; i++ {
		options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм"})
		if err != nil || len(options) != 1 {
			t.Fatalf("SearchRequest #%d: %+v, %v", i, options, err)
		}
	}
	mu.Lock()
	gotPrimary, gotMirror := primaryHits, mirrorHits
	mu.Unlock()
	if gotPrimary != 1 {
		t.Fatalf("primary hits = %d, want 1 (working mirror cached)", gotPrimary)
	}
	if gotMirror != 2 {
		t.Fatalf("mirror hits = %d, want 2", gotMirror)
	}

	// A 200 non-JSON response also fails over to the next list domain.
	notJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "<html>blocked</html>")
	}))
	defer notJSON.Close()
	fallback := NewCollapsWithOptions(CollapsOptions{
		BaseURL:    notJSON.URL,
		Mirrors:    []string{mirror.URL},
		EmbedHosts: []string{mirror.URL},
		Token:      "tok",
		HTTP:       mirror.Client(),
	})
	if options, err := fallback.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм"}); err != nil || len(options) != 1 {
		t.Fatalf("non-JSON primary must fail over: %+v, %v", options, err)
	}
}

func TestCollapsEmbedRetries422AndClassifiesHostErrors(t *testing.T) {
	list := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/list" {
			_, _ = io.WriteString(w, `{"results":[{"id": 10, "name": "Фильм", "year": 2020, "iframe_url": ""}]}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer list.Close()
	var host1Mu sync.Mutex
	host1Hits := 0
	host1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host1Mu.Lock()
		host1Hits++
		host1Mu.Unlock()
		w.WriteHeader(http.StatusUnprocessableEntity)
	}))
	defer host1.Close()
	host2Hits := 0
	host2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host2Hits++
		_, _ = io.WriteString(w, `<script>makePlayer({ source: { hls: "https://cdn.example/film/1080p.m3u8", audio: {"names":["Дубляж"]} } });</script>`)
	}))
	defer host2.Close()

	adapter := NewCollapsWithOptions(CollapsOptions{
		BaseURL:    list.URL,
		EmbedHosts: []string{host1.URL, host2.URL},
		Origin:     "https://kinokrad.my",
		Token:      "tok",
		HTTP:       host2.Client(),
	})
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм"})
	if err != nil || len(options) != 1 || options[0].Quality != "1080p" {
		t.Fatalf("422 fallback failed: %+v, %v", options, err)
	}
	host1Mu.Lock()
	if host1Hits == 0 {
		t.Fatal("first host must have been tried")
	}
	host1Mu.Unlock()
	if host2Hits == 0 {
		t.Fatal("second host must have been tried after 422")
	}

	for _, status := range []int{422, 406, 403, 502} {
		failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/list" {
				_, _ = io.WriteString(w, `{"results":[{"id": 10, "name": "Фильм", "year": 2020, "iframe_url": ""}]}`)
				return
			}
			w.WriteHeader(status)
		}))
		adapter := NewCollapsWithOptions(CollapsOptions{
			BaseURL:    failing.URL,
			EmbedHosts: []string{failing.URL},
			Token:      "tok",
			HTTP:       failing.Client(),
		})
		_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм"})
		if err == nil {
			failing.Close()
			t.Fatalf("HTTP %d on every embed host must fail", status)
		}
		if errors.Is(err, streams.ErrNoMatch) {
			failing.Close()
			t.Fatalf("HTTP %d is a host error, not ErrNoMatch: %v", status, err)
		}
		if !strings.Contains(err.Error(), strconv.Itoa(status)) {
			failing.Close()
			t.Fatalf("HTTP %d error must carry the status code: %v", status, err)
		}
		failing.Close()
	}
}

func TestCollapsEmbedAndStreamHeadersMatch(t *testing.T) {
	var mu sync.Mutex
	records := map[string]http.Header{}
	var serverURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		records[r.URL.Path] = r.Header.Clone()
		mu.Unlock()
		switch r.URL.Path {
		case "/list":
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
				{"id": 7, "name": "Фильм", "year": 2020, "iframe_url": serverURL + "/embed/movie/7"},
			}})
		case "/embed/movie/7":
			_, _ = io.WriteString(w, `<script>makePlayer({ source: { hls: "https://cdn.example/1080/film.m3u8", audio: {"names":["Дубляж"]} } });</script>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	serverURL = server.URL

	adapter := NewCollapsWithOptions(CollapsOptions{
		BaseURL:    server.URL,
		EmbedHosts: []string{server.URL},
		Origin:     "https://kinokrad.my",
		Token:      "tok",
		HTTP:       server.Client(),
	})
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм"})
	if err != nil || len(options) != 1 {
		t.Fatalf("SearchRequest: %+v, %v", options, err)
	}
	headers := options[0].Headers
	if headers["User-Agent"] != collapsBrowserUA {
		t.Fatalf("stream UA = %q", headers["User-Agent"])
	}
	if headers["Origin"] != "https://kinokrad.my" || headers["Referer"] != "https://kinokrad.my/" {
		t.Fatalf("stream Origin/Referer = %q/%q", headers["Origin"], headers["Referer"])
	}
	if headers["sec-ch-ua"] == "" || headers["sec-fetch-mode"] != "cors" || headers["sec-fetch-site"] != "cross-site" {
		t.Fatalf("stream sec-ch/sec-fetch headers missing: %+v", headers)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, path := range []string{"/list", "/embed/movie/7"} {
		recorded := records[path]
		if recorded == nil {
			t.Fatalf("no request recorded for %s", path)
		}
		if recorded.Get("User-Agent") != headers["User-Agent"] {
			t.Fatalf("%s UA %q != stream UA %q", path, recorded.Get("User-Agent"), headers["User-Agent"])
		}
		if recorded.Get("Origin") != "https://kinokrad.my" || recorded.Get("Referer") != "https://kinokrad.my/" {
			t.Fatalf("%s Origin/Referer wrong: %q/%q", path, recorded.Get("Origin"), recorded.Get("Referer"))
		}
		if recorded.Get("sec-ch-ua") == "" || recorded.Get("sec-fetch-mode") != "cors" || recorded.Get("sec-fetch-dest") != "empty" {
			t.Fatalf("%s sec-ch/sec-fetch headers wrong: %+v", path, recorded)
		}
	}
	if records["/embed/movie/7"].Get("sec-fetch-site") != "same-origin" {
		t.Fatalf("embed sec-fetch-site = %q", records["/embed/movie/7"].Get("sec-fetch-site"))
	}
}

func TestCollapsSeriesDashaAndMasterPlaylistQuality(t *testing.T) {
	var mu sync.Mutex
	masterHeaders := http.Header{}
	var serverURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list":
			name := r.URL.Query().Get("name")
			if name == "Сериал" {
				_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
					{"id": 50, "name": "Сериал", "year": 2024, "iframe_url": serverURL + "/embed/movie/50"},
				}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
				{"id": 60, "name": "ФильмHD", "year": 2024, "iframe_url": serverURL + "/embed/movie/60"},
			}})
		case "/embed/movie/50":
			_, _ = io.WriteString(w, `<script>makePlayer({ playlist: { seasons: [{"season":1,"episodes":[{"episode":"1","dasha":"https://cdn.example/1080/s1e1.mpd","audio":{"names":["Дубляж"]},"cc":[{"url":"https://sub.example/s1.vtt","name":"Рус"}]}]}] } });</script>`)
		case "/embed/movie/60":
			_, _ = io.WriteString(w, `<script>makePlayer({ source: { hls: "`+serverURL+`/master.m3u8", audio: {"names":["Дубляж"]} } });</script>`)
		case "/master.m3u8":
			mu.Lock()
			masterHeaders = r.Header.Clone()
			mu.Unlock()
			_, _ = io.WriteString(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=1280x720\n720.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=4000000,RESOLUTION=1920x1080\n1080.m3u8\n")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	serverURL = server.URL

	adapter := NewCollapsWithOptions(CollapsOptions{
		BaseURL:    server.URL,
		EmbedHosts: []string{server.URL},
		Origin:     "https://kinokrad.my",
		Token:      "tok",
		HTTP:       server.Client(),
	})
	series, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Сериал", Season: 1, Episode: 1})
	if err != nil || len(series) != 1 {
		t.Fatalf("dasha series: %+v, %v", series, err)
	}
	if series[0].PlayURL != "https://cdn.example/1080/s1e1.mpd" || series[0].SourceType != "dash" || series[0].Quality != "1080p" || !series[0].HasRUSubs {
		t.Fatalf("unexpected dasha episode option: %+v", series[0])
	}

	movie, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "ФильмHD"})
	if err != nil || len(movie) != 1 {
		t.Fatalf("master probe movie: %+v, %v", movie, err)
	}
	if movie[0].Quality != "1080p" {
		t.Fatalf("master playlist quality = %q, want 1080p", movie[0].Quality)
	}
	mu.Lock()
	recorded := masterHeaders
	mu.Unlock()
	if recorded.Get("User-Agent") != collapsBrowserUA || recorded.Get("Origin") != "https://kinokrad.my" || recorded.Get("Referer") != "https://kinokrad.my/" {
		t.Fatalf("master probe headers wrong: %+v", recorded)
	}

	cases := map[string]string{
		"#EXTM3U\n#EXT-X-STREAM-INF:RESOLUTION=1280x720\n720.m3u8\n":                               "720p",
		"#EXTM3U\n#EXT-X-STREAM-INF:RESOLUTION=640x480\n480.m3u8\n":                                "SD",
		"#EXTM3U\n#EXT-X-STREAM-INF:RESOLUTION=1920x1080\n":                                        "1080p",
		"#EXTM3U\n#EXT-X-STREAM-INF:RESOLUTION=3840x2160\n":                                        "4K",
		"#EXTM3U\n#EXT-X-STREAM-INF:RESOLUTION=1280x720\n#EXT-X-STREAM-INF:RESOLUTION=1920x1080\n": "1080p",
		"<html>error</html>": "",
	}
	for body, want := range cases {
		if got := parseMasterPlaylistQuality([]byte(body)); got != want {
			t.Errorf("parseMasterPlaylistQuality(%q) = %q, want %q", body, got, want)
		}
	}
}

func TestCollapsRedactsTokenInErrors(t *testing.T) {
	const token = "collaps-tok-1"
	adapter := NewCollapsWithOptions(CollapsOptions{
		BaseURL: "http://127.0.0.1:1",
		Token:   token,
		HTTP:    &http.Client{},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := adapter.SearchRequest(ctx, streams.ResolveRequest{Title: "Фильм"})
	if err == nil {
		t.Fatal("unreachable list endpoint must fail")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("token leaked into error: %v", err)
	}
}

func serverURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func fakeHTTPResponse(r *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    r,
	}
}

func TestCollapsRejectsPrivateStreamURLsFromEmbed(t *testing.T) {
	for _, streamURL := range []string{
		"http://127.0.0.1:8090/x.m3u8",
		"http://169.254.169.254/latest/meta-data/x.m3u8",
		"http://192.168.1.10/lan.m3u8",
	} {
		streamURL := streamURL
		var localHits int
		var requestsMu sync.Mutex
		transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			requestsMu.Lock()
			host := strings.ToLower(r.URL.Hostname())
			if host == "127.0.0.1" || host == "169.254.169.254" || host == "192.168.1.10" {
				localHits++
			}
			requestsMu.Unlock()
			switch {
			case r.URL.Path == "/list":
				if r.URL.Query().Get("name") == "Сериал" {
					return fakeHTTPResponse(r, http.StatusOK, `{"results":[{"id": 11, "name": "Сериал", "year": 2024, "iframe_url": "https://embed.example/embed/movie/11"}]}`), nil
				}
				return fakeHTTPResponse(r, http.StatusOK, `{"results":[{"id": 10, "name": "Фильм", "year": 2024, "iframe_url": "https://embed.example/embed/movie/10"}]}`), nil
			case r.URL.Path == "/embed/movie/10":
				return fakeHTTPResponse(r, http.StatusOK, `<script>makePlayer({ source: { hls: "`+streamURL+`", audio: {"names":["Дубляж"]} } });</script>`), nil
			case r.URL.Path == "/embed/movie/11":
				return fakeHTTPResponse(r, http.StatusOK, `<script>makePlayer({ playlist: { seasons: [{"season":1,"episodes":[{"episode":"1","dasha":"`+streamURL+`","audio":{"names":["Дубляж"]}}]}] } });</script>`), nil
			default:
				return fakeHTTPResponse(r, http.StatusNotFound, "not found"), nil
			}
		})
		adapter := NewCollapsWithOptions(CollapsOptions{
			BaseURL:    "https://api.bhcesh.me",
			EmbedHosts: []string{"https://embed.example"},
			Origin:     "https://kinokrad.my",
			Token:      "tok",
			HTTP:       &http.Client{Transport: transport},
		})
		if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм"}); err == nil || !strings.Contains(err.Error(), "некорректный URL потока") {
			t.Fatalf("movie embed stream %q must be rejected, err=%v", streamURL, err)
		}
		if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Сериал", Season: 1, Episode: 1}); err == nil || !strings.Contains(err.Error(), "некорректный URL потока") {
			t.Fatalf("series embed stream %q must be rejected, err=%v", streamURL, err)
		}
		requestsMu.Lock()
		hits := localHits
		requestsMu.Unlock()
		if hits != 0 {
			t.Fatalf("stream URL %q was contacted %d times (SSRF)", streamURL, hits)
		}
	}
}

func TestCollapsMasterProbeRejectsRedirectToPrivateHost(t *testing.T) {
	var localHits int
	var mu sync.Mutex
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		host := strings.ToLower(r.URL.Hostname())
		if host == "127.0.0.1" {
			mu.Lock()
			localHits++
			mu.Unlock()
			return fakeHTTPResponse(r, http.StatusOK, "#EXTM3U\n#EXT-X-STREAM-INF:RESOLUTION=3840x2160\n4k.m3u8\n"), nil
		}
		switch r.URL.Path {
		case "/list":
			return fakeHTTPResponse(r, http.StatusOK, `{"results":[{"id": 10, "name": "Фильм", "year": 2024, "iframe_url": "https://embed.example/embed/movie/10"}]}`), nil
		case "/embed/movie/10":
			return fakeHTTPResponse(r, http.StatusOK, `<script>makePlayer({ source: { hls: "https://cdn.example/master.m3u8", audio: {"names":["Дубляж"]} } });</script>`), nil
		}
		if host == "cdn.example" && r.URL.Path == "/master.m3u8" {
			resp := fakeHTTPResponse(r, http.StatusFound, "")
			resp.Header.Set("Location", "http://127.0.0.1:9/private.m3u8")
			return resp, nil
		}
		return fakeHTTPResponse(r, http.StatusNotFound, "not found"), nil
	})
	adapter := NewCollapsWithOptions(CollapsOptions{
		BaseURL:    "https://api.bhcesh.me",
		EmbedHosts: []string{"https://embed.example"},
		Origin:     "https://kinokrad.my",
		Token:      "tok",
		HTTP:       &http.Client{Transport: transport},
	})
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{Title: "Фильм"})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 1 || options[0].PlayURL != "https://cdn.example/master.m3u8" {
		t.Fatalf("unexpected options: %+v", options)
	}
	if options[0].Quality != "SD" {
		t.Fatalf("redirected master probe must not change quality, got %q", options[0].Quality)
	}
	mu.Lock()
	hits := localHits
	mu.Unlock()
	if hits != 0 {
		t.Fatalf("redirect target was contacted %d times", hits)
	}
}
