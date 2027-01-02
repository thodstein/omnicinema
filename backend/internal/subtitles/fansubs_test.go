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

	"golang.org/x/text/encoding/charmap"
)

const fansubsSearchFixture = `<html>
<head>
<meta http-equiv="Content-Type" content="text/html; charset=windows-1251">
<title>Search</title>
</head>
<body>
<table class="row1">
<tr>
<td>
<b>Archive:</b><br><br>
<li><a href="base.php?id=1505">Devil May Cry <small>(TV)</small></a>
<li><a href="base.php?id=7297">Devil May Cry (2025) <small>(TV)</small></a>
<br><br>
<b>Authors: Nothing found</b>
</td>
</tr>
</table>
</body>
</html>`

const fansubsDetailFixture = `<html>
<head>
<meta http-equiv="Content-Type" content="text/html; charset=windows-1251">
<title>Devil May Cry (2025)</title>
</head>
<body>
<table width="750" border="0" cellpadding="0" cellspacing="0">
<form method="post" action="base.php">
<input type="hidden" name="srt" value="13605">
<tr>
<td width="10" height="20" class="row3">&nbsp;</td>
<td width="100" class="row3"><input type="image" alt="Download" title="Download" src="gif/dl.gif" width="80" height="20" border="0"></td>
<td class="row3" width="290"><b>ONA 1-12</b></td>
<td width="100" align="center" class="row3"><a href="base.php?cntr=13605"><font color="#F4F4F4">ASS</font></a></td>
<td width="100" align="center" class="row3">22.05.26</td>
<td width="150" align="center" class="row3"><a href="base.php?note=13605" target="comment">Note</a></td>
</tr>
</form>
</table>
<table width="100%" border="0" cellpadding="0" cellspacing="0" class="row1">
  <tr>
    <td align="center" valign="middle"><a href="base.php?au=3440"><b>Katsura</b></a><br>[<a href="https://t.me/katsurasubs" target="web">TG</a>]</td>
    <td width="150" height="90" align="center" valign="middle" class="row2"><img src="gif/3440.jpg"></td>
  </tr>
</table>
<table width="750" border="0" cellpadding="0" cellspacing="0">
<form method="post" action="base.php">
<input type="hidden" name="srt" value="13606">
<tr>
<td width="10" height="20" class="row3">&nbsp;</td>
<td width="100" class="row3"><input type="image" alt="Download" title="Download" src="gif/dl.gif" width="80" height="40" border="0"></td>
<td class="row3" width="290"><b>ONA 13-16</b></td>
<td width="100" align="center" class="row3"><a href="base.php?cntr=13606"><font color="#F4F4F4">SRT</font></a></td>
<td width="100" align="center" class="row3">24.05.26</td>
<td width="150" align="center" class="row3">&nbsp;</td>
</tr>
</form>
</table>
<table width="100%" border="0" cellpadding="0" cellspacing="0" class="row1">
  <tr>
    <td align="center" align="middle"><a href="base.php?au=3441"><b>Aero</b></a><br>[<a href="https://example.invalid" target="web">YakuSub Studio</a>]</td>
  </tr>
</table>
</body>
</html>`

func toCP1251(t *testing.T, text string) []byte {
	t.Helper()
	data, err := charmap.Windows1251.NewEncoder().Bytes([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestFansubsProviderSearchAndDownload(t *testing.T) {
	searchBody := toCP1251(t, fansubsSearchFixture)
	detailBody := toCP1251(t, fansubsDetailFixture)
	assBody := toCP1251(t, "[Script Info]\nTitle: Devil May Cry 08\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,Привет, мир!\n")
	zipBody := buildZip(t, map[string][]byte{"Devil May Cry - 08.ass": assBody})
	var mu sync.Mutex
	var searchBodies []string
	var detailIDs []string
	var downloadBodies []string
	var srvURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/search.php":
			raw, _ := io.ReadAll(r.Body)
			searchBodies = append(searchBodies, string(raw))
			w.Header().Set("Content-Type", "text/html; charset=windows-1251")
			_, _ = w.Write(searchBody)
		case r.Method == http.MethodGet && r.URL.Path == "/base.php":
			detailIDs = append(detailIDs, r.URL.Query().Get("id"))
			if r.URL.Query().Get("id") != "7297" {
				_, _ = io.WriteString(w, `<html><body><title>Old</title><input type="hidden" name="srt" value="999"></body></html>`)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=windows-1251")
			_, _ = w.Write(detailBody)
		case r.Method == http.MethodPost && r.URL.Path == "/base.php":
			raw, _ := io.ReadAll(r.Body)
			downloadBodies = append(downloadBodies, string(raw))
			_, _ = w.Write(zipBody)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	srvURL = server.URL

	provider, err := NewFansubsProvider(FansubsOptions{ID: "fansubs", BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if provider.ID() != "fansubs" {
		t.Fatalf("ID = %q", provider.ID())
	}
	cands, err := provider.Search(context.Background(), Query{Title: "Devil May Cry", Year: 2025, Season: 1, Episode: 8})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(searchBodies) != 1 || searchBodies[0] != "query=Devil+May+Cry" {
		t.Fatalf("search body = %q", searchBodies)
	}
	if len(detailIDs) != 1 || detailIDs[0] != "7297" {
		t.Fatalf("detail requests = %v, want ranked 7297 first", detailIDs)
	}
	if len(cands) != 1 {
		t.Fatalf("candidates = %d, want 1 (ONA 13-16 misses episode 8): %+v", len(cands), cands)
	}
	c := cands[0]
	if c.ID != "fansubs:13605" || c.Source != "fansubs" || c.Language != "ru" || c.LanguageName != "Русский" ||
		c.ReleaseFormat != "ass" || c.Season != 1 || c.Episode != 8 || c.FileName != "fansubs.13605.ass" ||
		c.DownloadURL != srvURL+"/base.php?srt=13605" {
		t.Fatalf("unexpected candidate: %+v", c)
	}
	if !strings.Contains(c.ReleaseName, "Devil May Cry (2025)") || !strings.Contains(c.ReleaseName, "ONA 1-12") ||
		!strings.Contains(c.ReleaseName, "Katsura") {
		t.Fatalf("release name missing parts: %q", c.ReleaseName)
	}
	raw, err := provider.DownloadCandidate(context.Background(), c, false, 1<<20)
	if err != nil {
		t.Fatalf("DownloadCandidate: %v", err)
	}
	if len(downloadBodies) != 1 || downloadBodies[0] != "srt=13605&x=0&y=0" {
		t.Fatalf("download body = %q", downloadBodies)
	}
	if !strings.Contains(string(raw), "Привет, мир!") {
		t.Fatalf("downloaded ASS not decoded to UTF-8: %q", raw)
	}
}

func TestFansubsCyrillicQueryEncodingRateLimitAndErrors(t *testing.T) {
	searchBody := toCP1251(t, `<html><body><a href="base.php?id=368">Унесённые призраками (2001) <small>(Фильм)</small></a></body></html>`)
	detailBody := toCP1251(t, `<html><head><title>Spirited Away</title></head><body>
<form method="post" action="base.php"><input type="hidden" name="srt" value="759">
<tr><td><input type="image"></td><td><b>Фильм</b></td><td>SRT</td><td>01.01.10</td></tr></form>
<table class="row1"><a href="base.php?au=1"><b>CaH4e3</b></a></table></body></html>`)
	rateLimited := toCP1251(t, `<html><body>Повторите запрос через 5 секунд</body></html>`)
	var mu sync.Mutex
	var calls int
	var firstBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/search.php":
			raw, _ := io.ReadAll(r.Body)
			calls++
			if calls == 1 {
				firstBody = string(raw)
				_, _ = w.Write(rateLimited)
				return
			}
			_, _ = w.Write(searchBody)
		case r.Method == http.MethodGet && r.URL.Path == "/base.php":
			_, _ = w.Write(detailBody)
		case r.Method == http.MethodPost && r.URL.Path == "/base.php":
			_, _ = w.Write([]byte("Rar!\x1a\x07\x00fake-rar"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	provider, err := NewFansubsProvider(FansubsOptions{
		BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true, RetryDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	cands, err := provider.Search(context.Background(), Query{Title: "Унесённые призраками"})
	if err != nil {
		t.Fatalf("Search with rate-limit retry: %v", err)
	}
	if calls != 2 {
		t.Fatalf("search calls = %d, want 2 (rate-limited retry)", calls)
	}
	if !strings.HasPrefix(firstBody, "query=%D3%ED%E5%F1%B8%ED%ED%FB%E5+%EF%F0%E8%E7%F0%E0%EA%E0%EC%E8") {
		t.Fatalf("CP1251 query encoding mismatch: %q", firstBody)
	}
	if len(cands) != 1 || cands[0].ID != "fansubs:759" || cands[0].ReleaseFormat != "srt" {
		t.Fatalf("candidates = %+v", cands)
	}
	if _, err := provider.DownloadCandidate(context.Background(), cands[0], false, 1<<20); err == nil || !strings.Contains(err.Error(), "RAR") {
		t.Fatalf("RAR download error = %v", err)
	}

	// Non-Russian requested language returns empty without HTTP calls.
	before := calls
	if got, err := provider.Search(context.Background(), Query{Title: "Spirited Away", Language: "en"}); err != nil || len(got) != 0 {
		t.Fatalf("non-ru search = %+v, %v", got, err)
	}
	if calls != before {
		t.Fatalf("non-ru search must not issue requests")
	}

	// 403 from VPN/non-RU IP is surfaced with a clear RU-IP hint.
	forbidden := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer forbidden.Close()
	forbiddenProvider, err := NewFansubsProvider(FansubsOptions{BaseURL: forbidden.URL, HTTPClient: forbidden.Client(), AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := forbiddenProvider.Search(context.Background(), Query{Title: "Devil May Cry"}); err == nil || !strings.Contains(err.Error(), "RU-IP") {
		t.Fatalf("403 error = %v", err)
	}

	// 500 error and malformed HTML handling.
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("q") {
		default:
			if r.Method == http.MethodPost {
				_, _ = io.WriteString(w, `<<<<broken html`)
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer broken.Close()
	brokenProvider, err := NewFansubsProvider(FansubsOptions{BaseURL: broken.URL, HTTPClient: broken.Client(), AllowPrivate: true, RetryDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if cands, err := brokenProvider.Search(context.Background(), Query{Title: "Broken Page"}); err != nil || len(cands) != 0 {
		t.Fatalf("malformed fansubs search = %+v, %v", cands, err)
	}
	server500 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server500.Close()
	provider500, err := NewFansubsProvider(FansubsOptions{BaseURL: server500.URL, HTTPClient: server500.Client(), AllowPrivate: true, RetryDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider500.Search(context.Background(), Query{Title: "Error"}); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("fansubs 500 error = %v", err)
	}

	if _, err := NewFansubsProvider(FansubsOptions{BaseURL: "http://localhost:8080"}); err == nil {
		t.Fatal("private base URL must be rejected")
	}
	emptyProvider, err := NewFansubsProvider(FansubsOptions{BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := emptyProvider.Search(context.Background(), Query{}); err == nil || !strings.Contains(err.Error(), "название") {
		t.Fatalf("missing title error = %v", err)
	}
}

func TestFansubsProviderDownloadHTMLAndZIPBomb(t *testing.T) {
	zipBody := buildZip(t, map[string][]byte{"sub.ass": []byte("1\nass body\n")})
	var mu sync.Mutex
	var response []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_, _ = w.Write(response)
	}))
	defer server.Close()
	provider, err := NewFansubsProvider(FansubsOptions{BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	candidate := Candidate{ID: "fansubs:1", Source: "fansubs", DownloadURL: server.URL + "/base.php?srt=1"}

	mu.Lock()
	response = []byte("<!doctype html><html><body>error</body></html>")
	mu.Unlock()
	if _, err := provider.DownloadCandidate(context.Background(), candidate, false, 1<<20); err == nil || !strings.Contains(err.Error(), "HTML") {
		t.Fatalf("HTML error = %v", err)
	}

	mu.Lock()
	response = zipBody
	mu.Unlock()
	raw, err := provider.DownloadCandidate(context.Background(), candidate, false, 1<<20)
	if err != nil || !strings.Contains(string(raw), "ass body") {
		t.Fatalf("ZIP download = %q, %v", raw, err)
	}

	// Empty/failed body.
	mu.Lock()
	response = []byte{}
	mu.Unlock()
	if _, err := provider.DownloadCandidate(context.Background(), candidate, false, 1<<20); err == nil || !strings.Contains(err.Error(), "пуст") {
		t.Fatalf("empty body error = %v", err)
	}
}
