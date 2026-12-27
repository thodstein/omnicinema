package iptv

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

const playlistA = `#EXTM3U
#EXTINF:-1 tvg-id="channel1.ru" tvg-logo="https://logos.example/1.png" group-title="Новости",Первый канал
#EXTVLCOPT:http-user-agent=Test
https://stream.example/1.m3u8
#EXTINF:-1 tvg-id="channel2.ru" group-title="Кино",Киноканал
https://stream.example/2.m3u8
#EXTINF:-1 group-title="Кино",Дубль по имени
https://stream.example/dup.m3u8
`

const playlistB = `#EXTM3U
#EXTINF:-1 tvg-id="channel1.ru" group-title="Новости",Первый канал HD
https://backup.example/1.m3u8
#EXTINF:-1 group-title="Кино",дубль  по имени
https://backup.example/dup.m3u8
#EXTINF:-1 tvg-id="channel3.ru" group-title="Спорт",Спорт
rtmp://bad-scheme.example/live
#EXTINF:-1 tvg-id="channel4.ru" group-title="Спорт",Спорт 2
udp://239.0.0.1:1234
`

func TestParseM3UCatchupMetadata(t *testing.T) {
	input := `#EXTM3U
#EXTINF:-1 tvg-id="arch.ru" catchup="append" catchup-days="7" catchup-source="https://arch.example/ch?start={start}&end={end}" timeshift="3",Архивный канал
https://stream.example/arch.m3u8
#EXTINF:-1 tvg-id="plain.ru" catchup="disabled",Обычный канал
https://stream.example/plain.m3u8
#EXTINF:-1 tvg-id="days.ru" catchup-days="2" catchup-source="https://arch.example/days?start={utc}",Дни
https://stream.example/days.m3u8
`
	channels, err := ParseM3U(strings.NewReader(input), "test", 1)
	if err != nil || len(channels) != 3 {
		t.Fatalf("ParseM3U: %d %v", len(channels), err)
	}
	arch := channels[0]
	if arch.Catchup == nil || !arch.Catchup.Enabled || arch.Catchup.Type != "append" || arch.Catchup.Days != 7 ||
		arch.Catchup.TimeshiftHours != 3 || !strings.Contains(arch.Catchup.Source, "{start}") {
		t.Fatalf("catchup metadata not parsed: %+v", arch.Catchup)
	}
	if channels[1].Catchup != nil {
		t.Fatalf("catchup=disabled must disable archive: %+v", channels[1].Catchup)
	}
	if channels[2].Catchup == nil || !channels[2].Catchup.Enabled || channels[2].Catchup.Days != 2 || channels[2].Catchup.Source == "" {
		t.Fatalf("implicit catchup by source/days not enabled: %+v", channels[2].Catchup)
	}
}

func TestParseM3UDeduplicatesAndSkipsUnsupportedURLs(t *testing.T) {
	channels, err := ParseM3U(strings.NewReader("\uFEFF"+playlistA), "primary", 1)
	if err != nil {
		t.Fatalf("ParseM3U: %v", err)
	}
	if len(channels) != 3 {
		t.Fatalf("channels = %d, want 3: %+v", len(channels), channels)
	}
	first := channels[0]
	if first.Name != "Первый канал" || first.EPGID != "channel1.ru" || first.Group != "Новости" || first.Logo != "https://logos.example/1.png" || first.ID != "epg:channel1.ru" {
		t.Fatalf("unexpected first channel: %+v", first)
	}
	if len(first.Streams) != 1 || first.Streams[0].URL != "https://stream.example/1.m3u8" || first.Streams[0].Priority != 1 {
		t.Fatalf("unexpected streams: %+v", first.Streams)
	}
	if channels[2].ID != "name:дубль по имени" {
		t.Fatalf("channel without epg-id must be keyed by normalized name: %+v", channels[2])
	}

	other, err := ParseM3U(strings.NewReader(playlistB), "backup", 2)
	if err != nil {
		t.Fatalf("ParseM3U B: %v", err)
	}
	// rtmp is not a supported stream scheme and channel3 has no other URL; udp is supported.
	if len(other) != 3 {
		t.Fatalf("channels B = %d, want 3: %+v", len(other), other)
	}
	for _, ch := range other {
		if ch.ID == "epg:channel3.ru" {
			t.Fatalf("rtmp-only channel must be skipped: %+v", ch)
		}
	}
}

func TestServiceMergesMirrorsAndCaches(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/a.m3u":
			_, _ = w.Write([]byte(playlistA))
		case "/b.m3u":
			_, _ = w.Write([]byte(playlistB))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	playlists := []manifest.IPTVPlaylist{
		{ID: "primary", Name: "Primary", Priority: 1, Type: "m3u8", URL: server.URL + "/a.m3u", Enabled: true},
		{ID: "backup", Name: "Backup", Priority: 2, Type: "m3u8", URL: server.URL + "/b.m3u", Enabled: true},
		{ID: "disabled", Name: "Disabled", Priority: 3, URL: server.URL + "/disabled.m3u", Enabled: false},
		{ID: "placeholder", Name: "Placeholder", Priority: 4, URL: "REPLACE_WITH_PERSONAL_M3U8_URL", Enabled: true},
	}
	now := time.Date(2026, 12, 27, 3, 0, 0, 0, time.UTC)
	service := NewService(playlists, func(string) *http.Client { return server.Client() }, time.Hour)
	service.now = func() time.Time { return now }
	if service.ActivePlaylists() != 2 {
		t.Fatalf("active playlists = %d, want 2", service.ActivePlaylists())
	}

	channels, err := service.Channels(context.Background())
	if err != nil {
		t.Fatalf("Channels: %v", err)
	}
	byID := map[string]Channel{}
	for _, ch := range channels {
		byID[ch.ID] = ch
	}
	if len(channels) != 4 {
		t.Fatalf("channels = %d, want 4: %+v", len(channels), channels)
	}
	primary := byID["epg:channel1.ru"]
	if len(primary.Streams) != 2 {
		t.Fatalf("channel1 must have 2 mirrors: %+v", primary.Streams)
	}
	if primary.Streams[0].URL != "https://stream.example/1.m3u8" || primary.Streams[0].Priority != 1 || primary.Streams[1].URL != "https://backup.example/1.m3u8" || primary.Streams[1].Priority != 2 {
		t.Fatalf("mirrors must be ordered by playlist priority: %+v", primary.Streams)
	}
	if dedup := byID["name:дубль по имени"]; len(dedup.Streams) != 2 {
		t.Fatalf("channels without tvg-id must merge by normalized name: %+v", dedup)
	}
	if sport := byID["epg:channel4.ru"]; len(sport.Streams) != 1 || sport.Streams[0].URL != "udp://239.0.0.1:1234" {
		t.Fatalf("udp mirror missing: %+v", sport)
	}

	// Cached: second call must not hit the playlists again within the TTL.
	before := calls.Load()
	if _, err := service.Channels(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != before {
		t.Fatalf("channels must be cached for the TTL, calls %d -> %d", before, calls.Load())
	}
	now = now.Add(2 * time.Hour)
	if _, err := service.Channels(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() == before {
		t.Fatal("expired cache must refresh from playlists")
	}
}

func TestServicePartialFailureAndErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok.m3u" {
			_, _ = w.Write([]byte(playlistA))
			return
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()
	service := NewService([]manifest.IPTVPlaylist{
		{ID: "bad", Priority: 1, URL: server.URL + "/bad.m3u", Enabled: true},
		{ID: "ok", Priority: 2, URL: server.URL + "/ok.m3u", Enabled: true},
	}, func(string) *http.Client { return server.Client() }, time.Hour)
	channels, err := service.Channels(context.Background())
	if err != nil || len(channels) != 3 {
		t.Fatalf("partial failure must still return channels: %d, %v", len(channels), err)
	}

	empty := NewService(nil, nil, 0)
	if _, err := empty.Channels(context.Background()); err == nil || !strings.Contains(err.Error(), "IPTV") {
		t.Fatalf("no active playlists must fail, got %v", err)
	}
}

func TestServiceSetSourcesHotReloadInvalidatesCache(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/a.m3u":
			_, _ = w.Write([]byte(playlistA))
		case "/b.m3u":
			_, _ = w.Write([]byte(playlistB))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	service := NewService([]manifest.IPTVPlaylist{
		{ID: "primary", Priority: 1, URL: server.URL + "/a.m3u", Enabled: true},
	}, func(string) *http.Client { return server.Client() }, time.Hour)
	first, err := service.Channels(context.Background())
	if err != nil || len(first) != 3 {
		t.Fatalf("first channels: %d, %v", len(first), err)
	}
	before := calls.Load()
	service.SetSources([]manifest.IPTVPlaylist{
		{ID: "backup", Priority: 2, URL: server.URL + "/b.m3u", Enabled: true},
	}, nil, time.Hour)
	if service.ActivePlaylists() != 1 {
		t.Fatalf("active playlists after reload = %d, want 1", service.ActivePlaylists())
	}
	second, err := service.Channels(context.Background())
	if err != nil || len(second) != 3 {
		t.Fatalf("reloaded channels: %d, %v", len(second), err)
	}
	if calls.Load() == before {
		t.Fatal("SetSources must invalidate cached channels and refetch")
	}
	for _, ch := range second {
		if ch.ID == "epg:channel2.ru" {
			t.Fatalf("stale channel from old playlist after hot reload: %+v", second)
		}
	}
}
