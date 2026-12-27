package iptv

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/cache"
	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

func gzipBytes(t *testing.T, text string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const xmltvFixture = `<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="channel1.ru"><display-name>Первый канал</display-name></channel>
  <programme start="20261227110000 +0000" stop="20261227130000 +0000" channel="channel1.ru">
    <title>Вести</title><desc>Новости дня</desc>
  </programme>
  <programme start="20261227130000 +0000" stop="20261227140000 +0000" channel="channel1.ru">
    <title>Кино вечера</title>
  </programme>
  <programme start="bad" stop="20261227140000 +0000" channel="channel1.ru">
    <title>Битая запись</title>
  </programme>
  <programme start="20261227120000 +0300" stop="20261227130000 +0300" channel="unknown.ru">
    <title>Неизвестный канал</title>
  </programme>
</tv>`

func TestParseXMLTVGzipAndPlain(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	for _, body := range [][]byte{[]byte(xmltvFixture), gzipBytes(t, xmltvFixture)} {
		epg, err := ParseXMLTV(bytes.NewReader(body))
		if err != nil {
			t.Fatalf("ParseXMLTV: %v", err)
		}
		programs := epg["channel1.ru"]
		if len(programs) != 2 {
			t.Fatalf("channel1 programmes = %d, want 2: %+v", len(programs), programs)
		}
		if programs[0].Title != "Вести" || programs[0].Desc != "Новости дня" || !programs[0].Start.Before(now) || !programs[0].Stop.After(now) {
			t.Fatalf("unexpected first programme: %+v", programs[0])
		}
		// +0300 timezone must be normalized: 12:00+03:00 == 09:00 UTC.
		if got := epg["unknown.ru"][0].Start.UTC().Hour(); got != 9 {
			t.Fatalf("timezone not applied: hour=%d", got)
		}
	}
	if _, err := ParseXMLTV(bytes.NewReader([]byte("<tv><programme"))); err == nil {
		t.Fatal("broken XMLTV must fail")
	}
}

func TestServiceEnrichesChannelsWithEPG(t *testing.T) {
	epgGz := gzipBytes(t, xmltvFixture)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/epg.xml.gz":
			_, _ = w.Write(epgGz)
		case "/a.m3u":
			_, _ = w.Write([]byte(playlistA))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	service := NewService([]manifest.IPTVPlaylist{
		{ID: "primary", Priority: 1, URL: server.URL + "/a.m3u", Enabled: true},
	}, func(string) *http.Client { return server.Client() }, time.Hour).WithEPGURLs([]string{server.URL + "/epg.xml.gz", "REPLACE_WITH_EPG"})
	service.now = func() time.Time { return time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC) }

	channels, err := service.Channels(context.Background())
	if err != nil {
		t.Fatalf("Channels: %v", err)
	}
	var first Channel
	for _, ch := range channels {
		if ch.ID == "epg:channel1.ru" {
			first = ch
		}
	}
	if first.CurrentProgram == nil || first.CurrentProgram.Title != "Вести" {
		t.Fatalf("current programme missing: %+v", first)
	}
	if first.NextProgram == nil || first.NextProgram.Title != "Кино вечера" {
		t.Fatalf("next programme missing: %+v", first.NextProgram)
	}
	for _, ch := range channels {
		if ch.ID == "epg:channel2.ru" && (ch.CurrentProgram != nil || ch.NextProgram != nil) {
			t.Fatalf("channel without EPG must have no programmes: %+v", ch)
		}
	}
}

func TestServiceEPGPersistentSQLiteCacheAcrossRestarts(t *testing.T) {
	store, err := cache.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	defer store.Close()
	epgGz := gzipBytes(t, xmltvFixture)
	var epgHits, playHits int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/epg.xml.gz":
			epgHits++
			_, _ = w.Write(epgGz)
		case "/a.m3u":
			playHits++
			_, _ = w.Write([]byte(playlistA))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	newSvc := func() *Service {
		svc := NewService([]manifest.IPTVPlaylist{
			{ID: "primary", Priority: 1, URL: server.URL + "/a.m3u", Enabled: true},
		}, func(string) *http.Client { return server.Client() }, time.Hour).
			WithEPGURLs([]string{server.URL + "/epg.xml.gz"}).
			WithCacheStore(store)
		svc.now = func() time.Time { return now }
		return svc
	}
	first := newSvc()
	channels, err := first.Channels(context.Background())
	if err != nil {
		t.Fatalf("first Channels: %v", err)
	}
	if epgHits != 1 || playHits != 1 {
		t.Fatalf("first fetch hits: epg=%d playlist=%d, want 1/1", epgHits, playHits)
	}
	findProg := func(list []Channel) string {
		for _, ch := range list {
			if ch.ID == "epg:channel1.ru" && ch.CurrentProgram != nil {
				return ch.CurrentProgram.Title
			}
		}
		return ""
	}
	if got := findProg(channels); got != "Вести" {
		t.Fatalf("current programme = %q, want Вести", got)
	}
	// A new service (modeling a Hub restart) uses the same SQLite store:
	// playlists are refetched, but EPG must come from SQLite without network.
	second := newSvc()
	channels2, err := second.Channels(context.Background())
	if err != nil {
		t.Fatalf("second Channels: %v", err)
	}
	if epgHits != 1 {
		t.Fatalf("EPG must be served from SQLite cache on restart, hits=%d", epgHits)
	}
	if playHits != 2 {
		t.Fatalf("playlists should be refetched by the fresh service, hits=%d", playHits)
	}
	if got := findProg(channels2); got != "Вести" {
		t.Fatalf("cached EPG not applied after restart: %q", got)
	}
	if channels2[0].NextProgram == nil && findProg(channels2) == "" {
		t.Fatalf("cached EPG lost next programme: %+v", channels2)
	}
}
