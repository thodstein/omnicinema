package balancers

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

const (
	peerTubeGoodUUID    = "11111111-1111-1111-1111-111111111111"
	peerTubeSecondUUID  = "22222222-2222-2222-2222-222222222222"
	peerTubeOtherUUID   = "33333333-3333-3333-3333-333333333333"
	peerTubeGoodTitle   = "Documentary Film"
	peerTubeSearchHost  = "https://sepiasearch.example"
	peerTubeVideoOrigin = "https://peertube.example"
)

func peerTubeSearchItem(uuid, name, url string, duration int, extra map[string]any) map[string]any {
	item := map[string]any{
		"uuid": uuid, "name": name, "url": url, "duration": duration,
		"isLive": false, "nsfw": false,
	}
	for key, value := range extra {
		item[key] = value
	}
	return item
}

func peerTubeSearchJSON(videos ...map[string]any) string {
	data, err := json.Marshal(map[string]any{"total": len(videos), "data": videos})
	if err != nil {
		panic(err)
	}
	return string(data)
}

func peerTubeDetailJSON(uuid, name string, files, playlists []map[string]any, extra map[string]any) string {
	detail := map[string]any{
		"uuid": uuid, "name": name, "url": peerTubeVideoOrigin + "/videos/watch/" + uuid,
		"isLive": false, "nsfw": false, "files": files, "streamingPlaylists": playlists,
	}
	for key, value := range extra {
		detail[key] = value
	}
	data, err := json.Marshal(detail)
	if err != nil {
		panic(err)
	}
	return string(data)
}

func TestPeerTubeMovieResolve(t *testing.T) {
	var mu sync.Mutex
	var detailRequests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/search/videos":
			if r.URL.Query().Get("search") != peerTubeGoodTitle || r.URL.Query().Get("nsfw") != "false" {
				t.Errorf("search params = %q", r.URL.RawQuery)
			}
			if !strings.Contains(r.Header.Get("User-Agent"), "OmniCinema") {
				t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
			}
			_, _ = io.WriteString(w, peerTubeSearchJSON(
				peerTubeSearchItem(peerTubeGoodUUID, "Documentary Film (2020)", peerTubeVideoOrigin+"/videos/watch/"+peerTubeGoodUUID, 3600, nil),
				peerTubeSearchItem(peerTubeOtherUUID, "Documentary Film (2015)", peerTubeVideoOrigin+"/videos/watch/"+peerTubeOtherUUID, 3600, nil),
				peerTubeSearchItem(peerTubeOtherUUID, "Documentary Film (2020)", peerTubeVideoOrigin+"/videos/watch/"+peerTubeOtherUUID, 3600, map[string]any{"nsfw": true}),
				peerTubeSearchItem(peerTubeOtherUUID, "Documentary Film (2020)", peerTubeVideoOrigin+"/videos/watch/"+peerTubeOtherUUID, 3600, map[string]any{"isLive": true}),
				peerTubeSearchItem(peerTubeOtherUUID, "Documentary Film (2020)", peerTubeVideoOrigin+"/videos/watch/"+peerTubeOtherUUID, 45, nil),
				peerTubeSearchItem(peerTubeOtherUUID, "Another Film (2020)", peerTubeVideoOrigin+"/videos/watch/"+peerTubeOtherUUID, 3600, nil),
				peerTubeSearchItem("../bad", "Documentary Film (2020)", peerTubeVideoOrigin+"/videos/watch/../bad", 3600, nil),
			))
		case strings.HasPrefix(r.URL.Path, "/api/v1/videos/"):
			uuid := strings.TrimPrefix(r.URL.Path, "/api/v1/videos/")
			mu.Lock()
			detailRequests = append(detailRequests, uuid)
			mu.Unlock()
			if uuid != peerTubeGoodUUID {
				http.NotFound(w, r)
				return
			}
			_, _ = io.WriteString(w, peerTubeDetailJSON(peerTubeGoodUUID, "Documentary Film (2020)",
				[]map[string]any{
					{"fileUrl": "https://cdn.peertube.example/videos/1080.mp4", "resolution": map[string]any{"id": 1080, "label": "1080p"}, "size": 1000},
					{"fileUrl": "https://cdn.peertube.example/videos/720.mp4", "resolution": map[string]any{"id": 720, "label": "720p"}, "size": 500},
					{"fileUrl": "https://cdn.peertube.example/videos/audio.mp4", "resolution": map[string]any{"id": 0, "label": "Audio only"}, "size": 50},
				},
				[]map[string]any{
					{
						"playlistUrl": "https://cdn.peertube.example/hls/master.m3u8",
						"files": []map[string]any{
							{"resolution": map[string]any{"id": 1080, "label": "1080p"}},
						},
					},
				},
				nil,
			))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client, rt := newRewriteClient(t, server)
	adapter := NewPeerTube(peerTubeSearchHost, "peertube_adapter", client)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: peerTubeGoodTitle, Year: 2020, Category: "movies",
	})
	if err != nil {
		t.Fatalf("SearchRequest: %v", err)
	}
	if len(options) != 3 {
		t.Fatalf("options = %d, want 3 (hls + 2 mp4): %+v", len(options), options)
	}
	first := options[0]
	if first.SourceType != "hls" || first.Quality != "1080p" || first.ProviderName != "peertube" {
		t.Fatalf("unexpected HLS option: %+v", first)
	}
	if first.PlayURL != "https://cdn.peertube.example/hls/master.m3u8" {
		t.Fatalf("HLS URL = %q", first.PlayURL)
	}
	if !strings.Contains(first.SourceID, peerTubeGoodUUID) {
		t.Fatalf("HLS source id = %q", first.SourceID)
	}
	if len(first.Headers) != 0 {
		t.Fatalf("unexpected stream headers: %+v", first.Headers)
	}
	if options[1].SourceType != "mp4" || options[1].Quality != "1080p" || options[1].SizeBytes != 1000 {
		t.Fatalf("1080p mp4 = %+v", options[1])
	}
	if options[2].SourceType != "mp4" || options[2].Quality != "720p" || options[2].SizeBytes != 500 {
		t.Fatalf("720p mp4 = %+v", options[2])
	}
	for _, opt := range options {
		if strings.Contains(opt.PlayURL, "audio.mp4") {
			t.Fatalf("audio-only file leaked: %+v", opt)
		}
	}
	mu.Lock()
	details := append([]string(nil), detailRequests...)
	mu.Unlock()
	if len(details) != 1 || details[0] != peerTubeGoodUUID {
		t.Fatalf("detail requests = %v, want only %s", details, peerTubeGoodUUID)
	}
	for _, host := range rt.seenHosts() {
		if host == "127.0.0.1" || strings.Contains(host, "127.0.0.1") {
			t.Fatalf("unexpected private host request: %s", host)
		}
	}
}

func TestPeerTubeFallsBackToOriginalTitle(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/search/videos":
			query := r.URL.Query().Get("search")
			mu.Lock()
			queries = append(queries, query)
			mu.Unlock()
			if query == "РњР°С‚СЂРёС†Р°" {
				_, _ = io.WriteString(w, peerTubeSearchJSON(
					peerTubeSearchItem(peerTubeOtherUUID, "Р”СЂСѓРіРѕР№ С„РёР»СЊРј (1999)", peerTubeVideoOrigin+"/videos/watch/"+peerTubeOtherUUID, 3600, nil),
				))
				return
			}
			if query == "Matrix" {
				_, _ = io.WriteString(w, peerTubeSearchJSON(
					peerTubeSearchItem(peerTubeGoodUUID, "Matrix (1999)", peerTubeVideoOrigin+"/videos/watch/"+peerTubeGoodUUID, 5000, nil),
				))
				return
			}
			_, _ = io.WriteString(w, peerTubeSearchJSON())
		case strings.HasPrefix(r.URL.Path, "/api/v1/videos/"):
			_, _ = io.WriteString(w, peerTubeDetailJSON(peerTubeGoodUUID, "Matrix (1999)",
				[]map[string]any{
					{"fileUrl": "https://cdn.peertube.example/matrix-720.mp4", "resolution": map[string]any{"id": 720, "label": "720p"}, "size": 321},
				}, nil, nil))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewPeerTube(peerTubeSearchHost, "peertube_adapter", client)
	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "РњР°С‚СЂРёС†Р°", OriginalTitle: "The Matrix", Year: 1999, Category: "movies",
	})
	if err == nil {
		t.Fatalf("expected no match for РњР°С‚СЂРёС†Р°/The Matrix queries, got %+v", options)
	}
	if !errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("expected ErrNoMatch, got %v", err)
	}
	mu.Lock()
	got := strings.Join(queries, ",")
	mu.Unlock()
	if got != "РњР°С‚СЂРёС†Р°,The Matrix" {
		t.Fatalf("queries = %q, want РњР°С‚СЂРёС†Р°,The Matrix", got)
	}

	// Exact matching original title resolves.
	mu.Lock()
	queries = nil
	mu.Unlock()
	options, err = adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Matrix", OriginalTitle: "", Year: 1999, Category: "movies",
	})
	if err != nil {
		t.Fatalf("Matrix resolve: %v", err)
	}
	if len(options) != 1 || options[0].Quality != "720p" || options[0].SizeBytes != 321 {
		t.Fatalf("unexpected Matrix options: %+v", options)
	}
}

func TestPeerTubeRejectsPrivateOriginAndRedirects(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/search/videos":
			_, _ = io.WriteString(w, peerTubeSearchJSON(
				peerTubeSearchItem(peerTubeGoodUUID, "Documentary Film (2020)", "http://127.0.0.1:9/videos/watch/"+peerTubeGoodUUID, 3600, nil),
			))
		default:
			http.NotFound(w, r)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Host+r.URL.Path)
		mu.Unlock()
		handler(w, r)
	}))
	defer server.Close()
	client, rt := newRewriteClient(t, server)
	adapter := NewPeerTube(peerTubeSearchHost, "peertube_adapter", client)
	_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: peerTubeGoodTitle, Year: 2020, Category: "movies",
	})
	if err == nil {
		t.Fatal("private origin URL must be rejected")
	}
	for _, host := range rt.seenHosts() {
		if strings.Contains(host, "127.0.0.1") {
			t.Fatalf("adapter contacted private host %q", host)
		}
	}

	// Detail endpoint redirecting to a private host must be rejected by the
	// redirect-validating client before contacting the private target.
	redirectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/search/videos" {
			_, _ = io.WriteString(w, peerTubeSearchJSON(
				peerTubeSearchItem(peerTubeGoodUUID, "Documentary Film (2020)", peerTubeVideoOrigin+"/videos/watch/"+peerTubeGoodUUID, 3600, nil),
			))
			return
		}
		http.Redirect(w, r, "http://127.0.0.1:9/secret", http.StatusFound)
	}))
	defer redirectServer.Close()
	client2, rt2 := newRewriteClient(t, redirectServer)
	adapter2 := NewPeerTube(peerTubeSearchHost, "peertube_adapter", client2)
	if _, err := adapter2.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: peerTubeGoodTitle, Year: 2020, Category: "movies",
	}); err == nil {
		t.Fatal("redirect to private host must fail resolution")
	}
	for _, host := range rt2.seenHosts() {
		if strings.Contains(host, "127.0.0.1") {
			t.Fatalf("redirect target was contacted: %q", host)
		}
	}
}

func TestPeerTubeNoMatchAndErrors(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		wantErr bool
		noMatch bool
	}{
		{name: "empty", status: http.StatusOK, body: peerTubeSearchJSON(), noMatch: true},
		{name: "unrelated", status: http.StatusOK, noMatch: true, body: peerTubeSearchJSON(
			peerTubeSearchItem(peerTubeOtherUUID, "Another Film (2020)", peerTubeVideoOrigin+"/videos/watch/"+peerTubeOtherUUID, 3600, nil),
		)},
		{name: "wrong-year", status: http.StatusOK, noMatch: true, body: peerTubeSearchJSON(
			peerTubeSearchItem(peerTubeOtherUUID, "Documentary Film (2015)", peerTubeVideoOrigin+"/videos/watch/"+peerTubeOtherUUID, 3600, nil),
		)},
		{name: "nsfw", status: http.StatusOK, noMatch: true, body: peerTubeSearchJSON(
			peerTubeSearchItem(peerTubeOtherUUID, "Documentary Film (2020)", peerTubeVideoOrigin+"/videos/watch/"+peerTubeOtherUUID, 3600, map[string]any{"nsfw": true}),
		)},
		{name: "short", status: http.StatusOK, noMatch: true, body: peerTubeSearchJSON(
			peerTubeSearchItem(peerTubeOtherUUID, "Documentary Film (2020)", peerTubeVideoOrigin+"/videos/watch/"+peerTubeOtherUUID, 30, nil),
		)},
		{name: "http-500", status: http.StatusInternalServerError, body: `{}`, wantErr: true},
		{name: "bad-json", status: http.StatusOK, body: `{not-json`, wantErr: true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			adapter := NewPeerTube(server.URL, "peertube_adapter", server.Client())
			_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
				Title: peerTubeGoodTitle, Year: 2020, Category: "movies",
			})
			if tc.noMatch {
				if !errors.Is(err, streams.ErrNoMatch) {
					t.Fatalf("error = %v, want ErrNoMatch", err)
				}
				return
			}
			if err == nil || errors.Is(err, streams.ErrNoMatch) {
				t.Fatalf("error = %v, want non-ErrNoMatch error", err)
			}
		})
	}

	// Matched candidate whose detail endpoint fails returns an error.
	detailFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/search/videos" {
			_, _ = io.WriteString(w, peerTubeSearchJSON(
				peerTubeSearchItem(peerTubeGoodUUID, "Documentary Film (2020)", peerTubeVideoOrigin+"/videos/watch/"+peerTubeGoodUUID, 3600, nil),
			))
			return
		}
		http.NotFound(w, r)
	}))
	defer detailFail.Close()
	client, _ := newRewriteClient(t, detailFail)
	adapter := NewPeerTube(peerTubeSearchHost, "peertube_adapter", client)
	if _, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: peerTubeGoodTitle, Year: 2020, Category: "movies",
	}); err == nil || errors.Is(err, streams.ErrNoMatch) {
		t.Fatalf("detail failure error = %v, want non-ErrNoMatch error", err)
	}
}

func TestPeerTubeNSFWDetailAndLiveSkipped(t *testing.T) {
	for name, extra := range map[string]map[string]any{
		"nsfw": {"nsfw": true},
		"live": {"isLive": true},
	} {
		extra := extra
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/search/videos" {
					_, _ = io.WriteString(w, peerTubeSearchJSON(
						peerTubeSearchItem(peerTubeGoodUUID, "Documentary Film (2020)", peerTubeVideoOrigin+"/videos/watch/"+peerTubeGoodUUID, 3600, nil),
					))
					return
				}
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, peerTubeDetailJSON(peerTubeGoodUUID, "Documentary Film (2020)",
					[]map[string]any{
						{"fileUrl": "https://cdn.peertube.example/x.mp4", "resolution": map[string]any{"id": 720, "label": "720p"}, "size": 1},
					}, nil, extra))
			}))
			defer server.Close()
			client, _ := newRewriteClient(t, server)
			adapter := NewPeerTube(peerTubeSearchHost, "peertube_adapter", client)
			_, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
				Title: peerTubeGoodTitle, Year: 2020, Category: "movies",
			})
			if !errors.Is(err, streams.ErrNoMatch) {
				t.Fatalf("error = %v, want ErrNoMatch", err)
			}
		})
	}
}

func TestPeerTubeTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	adapter := NewPeerTube(server.URL, "peertube_adapter", server.Client())
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := adapter.SearchRequest(ctx, streams.ResolveRequest{Title: peerTubeGoodTitle}); err == nil {
		t.Fatal("timeout must return an error")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}
}

func TestPeerTubeAppliesToAndCategories(t *testing.T) {
	adapter := NewPeerTube(peerTubeSearchHost, "peertube_adapter", nil)
	if adapter.ID() != "peertube_adapter" {
		t.Fatalf("ID = %q", adapter.ID())
	}
	for _, category := range []string{"movies", "series", "concerts", "clips"} {
		if !adapter.AppliesTo(streams.ResolveRequest{Category: category, ProfileType: "standard"}) {
			t.Errorf("default AppliesTo(%q) = false, want true", category)
		}
	}
	adapter.SetCategories([]string{"movies", "series", "concerts", "clips"})
	cases := []struct {
		name string
		req  streams.ResolveRequest
		want bool
	}{
		{"movies", streams.ResolveRequest{Category: "movies", ProfileType: "standard"}, true},
		{"series", streams.ResolveRequest{Category: "series", ProfileType: "standard"}, true},
		{"concerts", streams.ResolveRequest{Category: "concerts", ProfileType: "standard"}, true},
		{"clips", streams.ResolveRequest{Category: "clips", ProfileType: "standard"}, true},
		{"kids profile", streams.ResolveRequest{Category: "movies", ProfileType: "kids"}, false},
		{"all category", streams.ResolveRequest{ProfileType: "standard"}, true},
	}
	for _, tc := range cases {
		if got := adapter.AppliesTo(tc.req); got != tc.want {
			t.Errorf("%s: AppliesTo = %v, want %v", tc.name, got, tc.want)
		}
	}
	adapter.SetCategories([]string{"movies", "concerts"})
	if adapter.AppliesTo(streams.ResolveRequest{Category: "series"}) {
		t.Fatal("manifest categories must still restrict PeerTube")
	}
	if _, err := NewPeerTube("", "peertube_adapter", nil).SearchRequest(context.Background(), streams.ResolveRequest{Title: "x"}); err == nil {
		t.Fatal("empty base_url must fail")
	}
	if _, err := adapter.Search(context.Background(), "   "); err == nil {
		t.Fatal("empty query must fail")
	}
}

func TestPeerTubeSeriesCategoryResolve(t *testing.T) {
	const seriesUUID = "44444444-4444-4444-4444-444444444444"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/search/videos":
			_, _ = io.WriteString(w, peerTubeSearchJSON(
				peerTubeSearchItem(seriesUUID, "Documentary Show 1 сезон 1 серия", peerTubeVideoOrigin+"/videos/watch/"+seriesUUID, 3600, nil),
				peerTubeSearchItem(peerTubeOtherUUID, "Documentary Show 1 сезон 2 серия", peerTubeVideoOrigin+"/videos/watch/"+peerTubeOtherUUID, 120, nil),
			))
		case strings.HasPrefix(r.URL.Path, "/api/v1/videos/"):
			_, _ = io.WriteString(w, peerTubeDetailJSON(seriesUUID, "Documentary Show 1 сезон 1 серия",
				[]map[string]any{
					{"fileUrl": "https://cdn.peertube.example/series-720.mp4", "resolution": map[string]any{"id": 720, "label": "720p"}, "size": 700},
				}, nil, nil))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, _ := newRewriteClient(t, server)
	adapter := NewPeerTube(peerTubeSearchHost, "peertube_adapter", client)
	adapter.SetCategories([]string{"movies", "series", "concerts", "clips"})

	options, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		Title: "Documentary Show", Category: "series", Season: 1, Episode: 1,
	})
	if err != nil {
		t.Fatalf("series search resolve: %v", err)
	}
	if len(options) != 1 || options[0].PlayURL != "https://cdn.peertube.example/series-720.mp4" || !strings.Contains(options[0].Title, "сезон 1, серия 1") {
		t.Fatalf("unexpected series options: %+v", options)
	}

	exact, err := adapter.SearchRequest(context.Background(), streams.ResolveRequest{
		MediaID: "peertube:peertube.example:" + seriesUUID, Category: "series", Season: 1, Episode: 2,
	})
	if err != nil || len(exact) != 1 || !strings.Contains(exact[0].Title, "сезон 1, серия 2") {
		t.Fatalf("exact series resolve = %+v, %v", exact, err)
	}
}

func TestPeerTubeSepiaSearchClientCapsTLS12(t *testing.T) {
	baseTransport := &http.Transport{}
	client := sepiasearchHTTPClient(&http.Client{Transport: baseTransport})
	tr, ok := client.Transport.(*http.Transport)
	if !ok || tr == baseTransport || tr.TLSClientConfig == nil {
		t.Fatalf("unexpected transport: %T", client.Transport)
	}
	if tr.TLSClientConfig.MaxVersion != tls.VersionTLS12 || tr.TLSClientConfig.MinVersion != tls.VersionTLS12 ||
		!tr.DisableKeepAlives || tr.ForceAttemptHTTP2 {
		t.Fatalf("unexpected TLS/keepalive config: %+v keepalive=%v h2=%v", tr.TLSClientConfig, tr.DisableKeepAlives, tr.ForceAttemptHTTP2)
	}
	if baseTransport.TLSClientConfig != nil || baseTransport.ForceAttemptHTTP2 || baseTransport.DisableKeepAlives {
		t.Fatal("base transport must not be mutated")
	}
	// Custom test transports are passed through untouched.
	custom := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("stub") })}
	if sepiasearchHTTPClient(custom) != custom {
		t.Fatal("custom transport must be preserved")
	}
}
