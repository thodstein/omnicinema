package iptv

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/manifest"
)

func TestNormalizeChannelName(t *testing.T) {
	cases := map[string]string{
		"Первый канал HD":         "первый канал",
		"Первый канал (1080p)":    "первый канал",
		"Первый канал [FHD]":      "первый канал",
		"Первый FULL HD":          "первый",
		"Матч! Футбол 1 HD":       "матч футбол 1",
		"ТВ-3":                    "тв 3",
		"ТНТ HD+":                 "тнт",
		"Ёлка ТВ":                 "елка тв",
		"  Кино   HD 4K ":         "кино",
		"СТС Love":                "стс love",
		"Канал 4K":                "канал",
		"HD":                      "",
		"Первый.Канал":            "первый канал",
		"Наука 2.0 HD":            "наука 2 0",
		"Пятый канал (720p) [HD]": "пятый канал",
		"Россия 1 UHD":            "россия 1",
	}
	for input, want := range cases {
		if got := NormalizeChannelName(input); got != want {
			t.Errorf("NormalizeChannelName(%q) = %q, want %q", input, got, want)
		}
	}
}

func nameKeysIntersect(a, b string) bool {
	set := map[string]bool{}
	for _, key := range channelNameKeys(a) {
		set[key] = true
	}
	for _, key := range channelNameKeys(b) {
		if set[key] {
			return true
		}
	}
	return false
}

func TestChannelAliases(t *testing.T) {
	matching := [][2]string{
		{"Первый HD", "Первый канал"},
		{"НТВ", "NTV"},
		{"Россия 24", "Вести 24"},
		{"Россия К HD", "Культура"},
		{"Матч! ТВ", "Матч"},
		{"Первый канал", "Pervyy Kanal"},
		{"ТНТ", "TNT"},
		{"Наука 2.0", "Наука"},
		{"Пятый HD", "5 канал"},
		{"ТВЦ", "ТВ Центр"},
		{"2x2", "2х2"},
	}
	for _, pair := range matching {
		if !nameKeysIntersect(pair[0], pair[1]) {
			t.Errorf("expected aliases to match: %q <-> %q (keys %v / %v)", pair[0], pair[1], channelNameKeys(pair[0]), channelNameKeys(pair[1]))
		}
	}
	nonMatching := [][2]string{
		{"Первый канал", "Россия 1"},
		{"СТС", "ТНТ"},
		{"ТНТ", "TNT4"},
		{"Культура", "Россия 24"},
	}
	for _, pair := range nonMatching {
		if nameKeysIntersect(pair[0], pair[1]) {
			t.Errorf("unexpected alias match: %q <-> %q (keys %v / %v)", pair[0], pair[1], channelNameKeys(pair[0]), channelNameKeys(pair[1]))
		}
	}
}

func TestApplyEPGDataMatchesAliasesAndPrefersExactID(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	program := func(channelID, title string) []Program {
		return []Program{{
			ChannelID: channelID,
			Title:     title,
			Start:     now.Add(-30 * time.Minute),
			Stop:      now.Add(30 * time.Minute),
		}}
	}
	data := epgDataset{
		Names: map[string][]string{
			"e1": {"Первый"},
			"e2": {"NTV"},
			"e3": {"Россия 1"},
		},
		Programs: map[string][]Program{
			"e1": program("e1", "Первый эфир"),
			"e2": program("e2", "НТВ эфир"),
			"e3": program("e3", "Россия эфир"),
		},
	}
	channels := []Channel{
		{ID: "c1", Name: "Первый канал HD"},
		{ID: "c2", Name: "НТВ"},
		{ID: "c3", Name: "Первый", EPGID: "e3"}, // exact tvg-id must win over name match
		{ID: "c4", Name: "Pervyy Kanal"},
		{ID: "c5", Name: "Неизвестный"},
	}
	resolved := applyEPGData(channels, data, now)
	wantTitles := map[string]string{
		"c1": "Первый эфир",
		"c2": "НТВ эфир",
		"c3": "Россия эфир",
		"c4": "Первый эфир",
	}
	for _, ch := range channels {
		want, ok := wantTitles[ch.ID]
		if !ok {
			if ch.CurrentProgram != nil || len(resolved[ch.ID]) != 0 {
				t.Errorf("channel %s must not match EPG: %+v", ch.ID, ch.CurrentProgram)
			}
			continue
		}
		if ch.CurrentProgram == nil || ch.CurrentProgram.Title != want {
			t.Errorf("channel %s current = %+v, want %q", ch.ID, ch.CurrentProgram, want)
		}
		if len(resolved[ch.ID]) != 1 || resolved[ch.ID][0].Title != want {
			t.Errorf("resolved[%s] = %+v, want %q", ch.ID, resolved[ch.ID], want)
		}
	}
}

func TestServiceEPGAliasEndToEnd(t *testing.T) {
	epgXML := `<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="e1"><display-name>Первый</display-name></channel>
  <channel id="e2"><display-name>NTV</display-name></channel>
  <channel id="e3"><display-name>Россия 1</display-name></channel>
  <programme start="20261227113000 +0000" stop="20261227123000 +0000" channel="e1">
    <title>Вести</title><desc>Новости дня</desc>
  </programme>
  <programme start="20261227113000 +0000" stop="20261227123000 +0000" channel="e2">
    <title>Сегодня</title><desc>Новости НТВ</desc>
  </programme>
  <programme start="20261227123000 +0000" stop="20261227133000 +0000" channel="e3">
    <title>Вести недели</title>
  </programme>
</tv>`
	playlist := `#EXTM3U
#EXTINF:-1 group-title="Новости",Первый канал HD
https://stream.example/1.m3u8
#EXTINF:-1 group-title="Новости",НТВ HD
https://stream.example/2.m3u8
`
	var epgHits int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/epg.xml":
			epgHits++
			_, _ = w.Write([]byte(epgXML))
		case "/list.m3u":
			_, _ = w.Write([]byte(playlist))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	service := NewService([]manifest.IPTVPlaylist{{ID: "primary", Priority: 1, URL: server.URL + "/list.m3u", Enabled: true}},
		func(string) *http.Client { return server.Client() }, time.Hour).
		WithEPGURLs([]string{server.URL + "/epg.xml"})
	service.now = func() time.Time { return time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC) }

	channels, err := service.Channels(context.Background())
	if err != nil {
		t.Fatalf("Channels: %v", err)
	}
	byName := map[string]Channel{}
	for _, ch := range channels {
		byName[ch.Name] = ch
	}
	first := byName["Первый канал HD"]
	if first.CurrentProgram == nil || first.CurrentProgram.Title != "Вести" {
		t.Fatalf("alias match by display-name failed: %+v", first)
	}
	ntv := byName["НТВ HD"]
	if ntv.CurrentProgram == nil || ntv.CurrentProgram.Title != "Сегодня" {
		t.Fatalf("transliteration alias match failed: %+v", ntv)
	}
	if epgHits != 1 {
		t.Fatalf("epg hits = %d", epgHits)
	}
}

func searchFixture() (epgXML string, playlist string) {
	epgXML = `<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="e1"><display-name>Первый</display-name></channel>
  <channel id="e2"><display-name>NTV</display-name></channel>
  <programme start="20261227100000 +0000" stop="20261227110000 +0000" channel="e1">
    <title>Вести</title><desc>Новости дня</desc>
  </programme>
  <programme start="20261227180000 +0000" stop="20261227190000 +0000" channel="e1">
    <title>Ёлка</title><desc>Праздничный концерт</desc>
  </programme>
  <programme start="20261227103000 +0000" stop="20261227113000 +0000" channel="e2">
    <title>Новости сегодня</title>
  </programme>
  <programme start="20261227200000 +0000" stop="20261227210000 +0000" channel="e2">
    <title>Вечерний сериал</title><desc>Ёжик в тумане</desc>
  </programme>
</tv>`
	playlist = `#EXTM3U
#EXTINF:-1 group-title="Новости",Первый HD
https://stream.example/1.m3u8
#EXTINF:-1 group-title="Новости",НТВ
https://stream.example/2.m3u8
`
	return epgXML, playlist
}

func newSearchService(t *testing.T) (*Service, *httptest.Server) {
	t.Helper()
	epgXML, playlist := searchFixture()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/epg.xml":
			_, _ = w.Write([]byte(epgXML))
		case "/list.m3u":
			_, _ = w.Write([]byte(playlist))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	service := NewService([]manifest.IPTVPlaylist{{ID: "primary", Priority: 1, URL: server.URL + "/list.m3u", Enabled: true}},
		func(string) *http.Client { return server.Client() }, time.Hour).
		WithEPGURLs([]string{server.URL + "/epg.xml"})
	service.now = func() time.Time { return time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC) }
	return service, server
}

func TestSearchPrograms(t *testing.T) {
	service, _ := newSearchService(t)

	hits, err := service.SearchPrograms(context.Background(), "новости", 30)
	if err != nil {
		t.Fatalf("SearchPrograms: %v", err)
	}
	if len(hits) != 2 {
		t.Fatalf("hits = %d, want 2: %+v", len(hits), hits)
	}
	if hits[0].Title != "Вести" || hits[0].Description != "Новости дня" || hits[0].ChannelName != "Первый HD" {
		t.Fatalf("first hit = %+v", hits[0])
	}
	if hits[1].Title != "Новости сегодня" || hits[1].ChannelName != "НТВ" {
		t.Fatalf("second hit = %+v", hits[1])
	}
	if !hits[0].Start.Before(hits[1].Start) {
		t.Fatalf("hits must be sorted by start ascending: %v / %v", hits[0].Start, hits[1].Start)
	}
	if hits[0].ChannelID == "" || hits[0].Stop.IsZero() {
		t.Fatalf("hit fields incomplete: %+v", hits[0])
	}

	// Case-insensitive + ё→е normalization.
	yo, err := service.SearchPrograms(context.Background(), "ЕЛКА", 10)
	if err != nil || len(yo) != 1 || yo[0].Title != "Ёлка" {
		t.Fatalf("ё-normalization search = %+v, err=%v", yo, err)
	}
	yozh, err := service.SearchPrograms(context.Background(), "ежик", 10)
	if err != nil || len(yozh) != 1 || yozh[0].Title != "Вечерний сериал" {
		t.Fatalf("description search = %+v, err=%v", yozh, err)
	}

	limited, err := service.SearchPrograms(context.Background(), "новости", 1)
	if err != nil || len(limited) != 1 || limited[0].Title != "Вести" {
		t.Fatalf("limit=1 = %+v, err=%v", limited, err)
	}

	empty, err := service.SearchPrograms(context.Background(), "нет такого", 10)
	if err != nil || len(empty) != 0 || empty == nil {
		t.Fatalf("no-match search = %#v, err=%v", empty, err)
	}

	blank, err := service.SearchPrograms(context.Background(), "   ", 10)
	if err != nil || len(blank) != 0 || blank == nil {
		t.Fatalf("blank query = %#v, err=%v", blank, err)
	}
}

func TestSearchProgramsEmptyQueryWithoutSources(t *testing.T) {
	service := NewService(nil, nil, 0)
	hits, err := service.SearchPrograms(context.Background(), "", 10)
	if err != nil || len(hits) != 0 || hits == nil {
		t.Fatalf("empty query must return empty slice without error: %#v, %v", hits, err)
	}
	if _, err := service.SearchPrograms(context.Background(), "новости", 10); err == nil || !strings.Contains(err.Error(), "IPTV") {
		t.Fatalf("non-empty query without sources must fail, got %v", err)
	}
}

func TestSearchProgramsLimitClampAndDefault(t *testing.T) {
	var programmes strings.Builder
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 130; i++ {
		start := base.Add(time.Duration(i) * time.Minute)
		stop := start.Add(time.Minute)
		fmt.Fprintf(&programmes, `<programme start="%s" stop="%s" channel="e1"><title>Фильм %03d</title></programme>`+"\n",
			start.Format("20060102150405 -0700"), stop.Format("20060102150405 -0700"), i)
	}
	epgXML := `<?xml version="1.0" encoding="UTF-8"?><tv><channel id="e1"><display-name>Тест</display-name></channel>` + programmes.String() + `</tv>`
	playlist := "#EXTM3U\n#EXTINF:-1 group-title=\"Кино\",Тест\nhttps://stream.example/t.m3u8\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/epg.xml":
			_, _ = w.Write([]byte(epgXML))
		case "/list.m3u":
			_, _ = w.Write([]byte(playlist))
		}
	}))
	defer server.Close()
	service := NewService([]manifest.IPTVPlaylist{{ID: "primary", Priority: 1, URL: server.URL + "/list.m3u", Enabled: true}},
		func(string) *http.Client { return server.Client() }, time.Hour).
		WithEPGURLs([]string{server.URL + "/epg.xml"})

	// Default limit when limit <= 0.
	hits, err := service.SearchPrograms(context.Background(), "фильм", 0)
	if err != nil || len(hits) != 30 {
		t.Fatalf("default limit: hits=%d err=%v", len(hits), err)
	}
	if hits[0].Title != "Фильм 000" || hits[29].Title != "Фильм 029" {
		t.Fatalf("default limit ordering: first=%q last=%q", hits[0].Title, hits[29].Title)
	}
	// Clamp above 100.
	hits, err = service.SearchPrograms(context.Background(), "фильм", 500)
	if err != nil || len(hits) != 100 {
		t.Fatalf("clamped limit: hits=%d err=%v", len(hits), err)
	}
	if !hits[0].Start.Before(hits[99].Start) {
		t.Fatalf("hits not sorted: %v ... %v", hits[0].Start, hits[99].Start)
	}
	hits, err = service.SearchPrograms(context.Background(), "фильм", -5)
	if err != nil || len(hits) != 30 {
		t.Fatalf("negative limit default: hits=%d err=%v", len(hits), err)
	}
}

func TestSearchProgramsXtreamSourceTag(t *testing.T) {
	epgXML := `<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="e1"><display-name>Первый</display-name></channel>
  <programme start="20261227100000 +0000" stop="20261227110000 +0000" channel="e1">
    <title>Вести</title><desc>Новости дня</desc>
  </programme>
</tv>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/epg.xml":
			_, _ = w.Write([]byte(epgXML))
		case "/player_api.php":
			switch r.URL.Query().Get("action") {
			case "":
				_, _ = w.Write([]byte(`{"user_info":{"auth":1,"status":"Active"}}`))
			case "get_live_categories":
				_, _ = w.Write([]byte(`[]`))
			default:
				_, _ = w.Write([]byte(`[{"stream_id":1,"name":"Первый HD","stream_icon":"","category_id":"1","epg_channel_id":"","tv_archive":0}]`))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	service := NewService(nil, func(string) *http.Client { return server.Client() }, time.Hour).
		WithEPGURLs([]string{server.URL + "/epg.xml"})
	service.SetXtreamSources([]manifest.IPTVXtreamSource{{ID: "src1", BaseURL: server.URL, UsernameEnv: "U", PasswordEnv: "P", Enabled: true}},
		func(string) string { return "x" })
	service.now = func() time.Time { return time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC) }

	hits, err := service.SearchPrograms(context.Background(), "вести", 10)
	if err != nil || len(hits) != 1 {
		t.Fatalf("hits=%+v err=%v", hits, err)
	}
	if hits[0].ChannelID != "xtream:src1:1" || hits[0].Source != "xtream:src1" || hits[0].ChannelName != "Первый HD" {
		t.Fatalf("unexpected xtream hit: %+v", hits[0])
	}
}

func TestDecodeEPGCacheLegacyAndWrapped(t *testing.T) {
	legacy := []byte(`{"e1":[{"title":"Вести","description":"Новости","start":"2026-12-27T10:00:00Z","stop":"2026-12-27T11:00:00Z"}]}`)
	programs, names, ok := decodeEPGCache(legacy)
	if !ok || len(programs["e1"]) != 1 || programs["e1"][0].Title != "Вести" || len(names) != 0 {
		t.Fatalf("legacy decode = %+v %+v ok=%v", programs, names, ok)
	}
	wrapped := []byte(`{"programs":{"e1":[{"title":"Вести","start":"2026-12-27T10:00:00Z","stop":"2026-12-27T11:00:00Z"}]},"names":{"e1":["Первый"]}}`)
	programs, names, ok = decodeEPGCache(wrapped)
	if !ok || len(programs["e1"]) != 1 || len(names["e1"]) != 1 || names["e1"][0] != "Первый" {
		t.Fatalf("wrapped decode = %+v %+v ok=%v", programs, names, ok)
	}
	if _, _, ok := decodeEPGCache([]byte(`not json`)); ok {
		t.Fatal("garbage cache must not decode")
	}
}
