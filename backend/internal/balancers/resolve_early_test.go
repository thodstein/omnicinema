package balancers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

func TestResolveCandidatesConcurrentlyReturnsFirstNonEmpty(t *testing.T) {
	canceled := make(chan struct{})
	started := make(chan struct{})
	startedAt := time.Now()
	options, errs := resolveCandidatesConcurrently(context.Background(), []int{1, 2}, func(ctx context.Context, candidate int) ([]streams.StreamOption, error) {
		if candidate == 1 {
			return []streams.StreamOption{{PlayURL: "https://cdn.example/fast.mp4"}}, nil
		}
		close(started)
		<-ctx.Done()
		close(canceled)
		return nil, ctx.Err()
	})
	if len(options) != 1 || options[0].PlayURL != "https://cdn.example/fast.mp4" || len(errs) != 0 {
		t.Fatalf("resolveCandidatesConcurrently = %+v, %v", options, errs)
	}
	if elapsed := time.Since(startedAt); elapsed > 500*time.Millisecond {
		t.Fatalf("early return took too long: %v", elapsed)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("slow candidate was never started")
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("slow candidate context was not cancelled after first non-empty result")
	}
}

func waitSlowStarted(ch <-chan struct{}) {
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
	}
}

func waitSlowCanceled(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("slow candidate request was not cancelled after first non-empty result")
	}
}

func TestIVIResolveCandidatesEarlyExit(t *testing.T) {
	slowStarted := make(chan struct{})
	slowCanceled := make(chan struct{})
	var startOnce, cancelOnce sync.Once
	signalStarted := func() { startOnce.Do(func() { close(slowStarted) }) }
	signalCanceled := func() { cancelOnce.Do(func() { close(slowCanceled) }) }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/light/" {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), `"contentid":2`) {
			signalStarted()
			<-r.Context().Done()
			signalCanceled()
			return
		}
		waitSlowStarted(slowStarted)
		writeJSON(w, http.StatusOK, map[string]any{
			"result": map[string]any{
				"id": 1,
				"files": []map[string]any{
					{"content_format": "h264_1080", "url": "https://cdn.ivi.example/1.mp4", "size_in_bytes": 100, "width": "1920", "height": "1080"},
				},
			},
		})
	}))
	defer server.Close()
	adapter := NewIVI(server.URL, "http://movie.opera.ivi.ru/", "ivi_adapter", server.Client())
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started := time.Now()
	options, err := adapter.resolveCandidates(ctx, []iviItem{{ID: 1, Kind: 1}, {ID: 2, Kind: 1}}, streams.ResolveRequest{Title: "Фильм"})
	if err != nil || len(options) == 0 {
		t.Fatalf("resolveCandidates = %+v, %v", options, err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("IVI resolveCandidates waited for slow candidate: %v", elapsed)
	}
	waitSlowCanceled(t, slowCanceled)
}

func TestVKVideoResolveCandidatesEarlyExit(t *testing.T) {
	slowStarted := make(chan struct{})
	slowCanceled := make(chan struct{})
	var startOnce, cancelOnce sync.Once
	signalStarted := func() { startOnce.Do(func() { close(slowStarted) }) }
	signalCanceled := func() { cancelOnce.Do(func() { close(slowCanceled) }) }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth":
			writeJSON(w, http.StatusOK, map[string]any{
				"type": "okay", "data": map[string]any{"access_token": "tok", "expires": time.Now().Add(time.Hour).Unix()},
			})
		case "/method/video.get":
			_ = r.ParseForm()
			if strings.HasSuffix(r.Form.Get("videos"), "_2") {
				signalStarted()
				<-r.Context().Done()
				signalCanceled()
				return
			}
			waitSlowStarted(slowStarted)
			writeJSON(w, http.StatusOK, map[string]any{
				"response": map[string]any{"items": []map[string]any{{
					"id": 1, "owner_id": 100, "title": "Матрица (1999)", "duration": 8000,
					"type": "video", "height": 1080,
					"files": map[string]any{"mp4_1080": "https://cdn.vk.example/1.mp4"},
				}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	adapter := NewVKVideo(server.URL, server.URL+"/auth", "6287487", "vkvideo_adapter", server.Client())
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started := time.Now()
	options, err := adapter.resolveCandidates(ctx, []vkVideo{
		{ID: 1, OwnerID: 100, Title: "Матрица (1999)", Duration: 8000, Type: "video"},
		{ID: 2, OwnerID: 100, Title: "Матрица (1999)", Duration: 8000, Type: "video"},
	}, streams.ResolveRequest{Title: "Матрица", Category: "movies"})
	if err != nil || len(options) == 0 {
		t.Fatalf("resolveCandidates = %+v, %v", options, err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("VKVideo resolveCandidates waited for slow candidate: %v", elapsed)
	}
	waitSlowCanceled(t, slowCanceled)
}

func TestPeerTubeResolveCandidatesEarlyExit(t *testing.T) {
	const (
		fastUUID = "11111111-1111-1111-1111-111111111111"
		slowUUID = "22222222-2222-2222-2222-222222222222"
	)
	slowStarted := make(chan struct{})
	slowCanceled := make(chan struct{})
	var startOnce, cancelOnce sync.Once
	signalStarted := func() { startOnce.Do(func() { close(slowStarted) }) }
	signalCanceled := func() { cancelOnce.Do(func() { close(slowCanceled) }) }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/videos/" + fastUUID:
			waitSlowStarted(slowStarted)
			_, _ = io.WriteString(w, peerTubeDetailJSON(fastUUID, "Documentary Film",
				[]map[string]any{
					{"fileUrl": "https://cdn.peertube.example/fast.mp4", "resolution": map[string]any{"id": 1080, "label": "1080p"}, "size": 100},
				}, nil, nil))
		case "/api/v1/videos/" + slowUUID:
			signalStarted()
			<-r.Context().Done()
			signalCanceled()
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	adapter := NewPeerTube(server.URL, "peertube_adapter", server.Client())
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started := time.Now()
	options, err := adapter.resolveCandidates(ctx, []peerTubeSearchVideo{
		{UUID: fastUUID, Name: "Documentary Film", URL: server.URL + "/videos/watch/" + fastUUID, Duration: 3600},
		{UUID: slowUUID, Name: "Documentary Film", URL: server.URL + "/videos/watch/" + slowUUID, Duration: 3600},
	}, streams.ResolveRequest{Title: "Documentary Film", Category: "movies"})
	if err != nil || len(options) == 0 {
		t.Fatalf("resolveCandidates = %+v, %v", options, err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("PeerTube resolveCandidates waited for slow candidate: %v", elapsed)
	}
	waitSlowCanceled(t, slowCanceled)
}

func TestYouTubeResolveCandidatesEarlyExit(t *testing.T) {
	slowStarted := make(chan struct{})
	slowCanceled := make(chan struct{})
	var startOnce, cancelOnce sync.Once
	signalStarted := func() { startOnce.Do(func() { close(slowStarted) }) }
	signalCanceled := func() { cancelOnce.Do(func() { close(slowCanceled) }) }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/youtubei/v1/player" {
			http.NotFound(w, r)
			return
		}
		var payload struct {
			VideoID string `json:"videoId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if payload.VideoID == "slowVideo02" {
			signalStarted()
			<-r.Context().Done()
			signalCanceled()
			return
		}
		waitSlowStarted(slowStarted)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"playabilityStatus": map[string]any{"status": "OK"},
			"videoDetails":      map[string]any{"title": "Матрица (1999)"},
			"streamingData": map[string]any{
				"formats": []map[string]any{
					{"itag": 18, "url": "https://rr1---sn.googlevideo.com/videoplayback?itag=18", "mimeType": `video/mp4; codecs="avc1"`, "height": 360},
				},
			},
		})
	}))
	defer server.Close()
	adapter := NewYouTube(server.URL, []string{server.URL}, "youtube_adapter", server.Client(), server.Client())
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started := time.Now()
	options, err := adapter.resolveCandidates(ctx, []youtubeCandidate{
		{ID: "fastVideo01"},
		{ID: "slowVideo02"},
	}, streams.ResolveRequest{Title: "Матрица", Category: "movies"})
	if err != nil || len(options) == 0 {
		t.Fatalf("resolveCandidates = %+v, %v", options, err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("YouTube resolveCandidates waited for slow candidate: %v", elapsed)
	}
	waitSlowCanceled(t, slowCanceled)
}
