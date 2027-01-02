package subtitles

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"golang.org/x/text/encoding/charmap"
)

func TestSubf2mProviderSearchAndDownloadFlow(t *testing.T) {
	cp1251, err := charmap.Windows1251.NewEncoder().Bytes([]byte("1\n00:00:01,000 --> 00:00:02,000\nПривет, мир!\n"))
	if err != nil {
		t.Fatal(err)
	}
	zipBody := buildZip(t, map[string][]byte{"Inception.2010.RUS.srt": cp1251})
	var srvURL string
	var mu sync.Mutex
	var langReferer, detailReferer, downloadReferer string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/subtitles/searchbytitle":
			if r.URL.Query().Get("query") != "Inception" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `<!doctype html><html><body>
<div class="title"> <a href="/subtitles/inception">Inception  (2010) </a></div>
<div class="title"> <a href="/subtitles/inception-the-cobol-job">Inception - The Cobol Job  (2010) </a></div>
<div class="title"> <a href="/subtitles/other-film">Other Film  (2010) </a></div>
</body></html>`)
		case "/subtitles/inception/russian":
			langReferer = r.Header.Get("Referer")
			_, _ = io.WriteString(w, `<!doctype html><html><body>
<ul class='sublist larglist'>
<li class='item '>
  <div class='col-info'>
    <div class='topright'> <span class='rate good'></span></div>
    <div class=''><ul class='scrolllist'>
      <li>Inception.2010.1080p.BluRay.x264-FGT</li>
    </ul></div>
  </div>
  <div class='comment-col'><p>Coloured HI</p></div>
  <a class='download icon-download' href='/subtitles/inception/russian/1936756'></a>
</li>
<li class='item '>
  <div class='col-info'>
    <div class='topright'> <span class='rate not rated'></span></div>
    <div class=''><ul class='scrolllist'>
      <li>Inception.2010.Forced</li>
    </ul></div>
  </div>
  <a class='download icon-download' href='/subtitles/inception/russian/1936757'></a>
</li>
</ul></body></html>`)
		case "/subtitles/inception/russian/1936756":
			detailReferer = r.Header.Get("Referer")
			_, _ = io.WriteString(w, `<!doctype html><html><body>
<a href="/subtitles/inception/russian/1936756/download" rel="nofollow" onclick="DownloadSubtitle(this)" id="downloadButton" class="button neutral">Download</a>
</body></html>`)
		case "/subtitles/inception/russian/1936756/download":
			downloadReferer = r.Header.Get("Referer")
			http.Redirect(w, r, srvURL+"/cdn/inception.zip", http.StatusFound)
		case "/cdn/inception.zip":
			_, _ = w.Write(zipBody)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	srvURL = server.URL

	provider, err := NewSubf2mProvider(Subf2mOptions{ID: "subf2m", BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if provider.ID() != "subf2m" {
		t.Fatalf("ID = %q", provider.ID())
	}
	cands, err := provider.Search(context.Background(), Query{Title: "Inception", Year: 2010})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(cands) != 1 {
		t.Fatalf("candidates = %d, want 1 (forced skipped, other film not fetched): %+v", len(cands), cands)
	}
	c := cands[0]
	if c.ID != "subf2m:1936756:ru" || c.Source != "subf2m" || c.Language != "ru" || c.LanguageName != "Русский" ||
		c.ReleaseName != "Inception.2010.1080p.BluRay.x264-FGT" || c.Rating != "good" ||
		c.ReleaseFormat != "srt" || c.DownloadURL != server.URL+"/subtitles/inception/russian/1936756" {
		t.Fatalf("unexpected candidate: %+v", c)
	}
	if langReferer != server.URL {
		t.Fatalf("language page Referer = %q, want %q", langReferer, server.URL)
	}
	raw, err := provider.DownloadCandidate(context.Background(), c, false, 1<<20)
	if err != nil {
		t.Fatalf("DownloadCandidate: %v", err)
	}
	if !strings.Contains(string(raw), "Привет, мир!") {
		t.Fatalf("downloaded subtitle not decoded to UTF-8: %q", raw)
	}
	if detailReferer != server.URL || downloadReferer != server.URL+"/subtitles/inception/russian/1936756" {
		t.Fatalf("download referers: detail=%q download=%q", detailReferer, downloadReferer)
	}
}

func TestSubf2mProviderEpisodeFilterAndEmpty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/subtitles/searchbytitle":
			_, _ = io.WriteString(w, `<div class="title"><a href="/subtitles/chernobyl">Chernobyl - Season 1 (2019)</a></div>`)
		case "/subtitles/chernobyl/russian":
			_, _ = io.WriteString(w, `<ul class='sublist'>
<li class='item '><div class='col-info'><ul class='scrolllist'><li>Chernobyl.S01E01.1080p.WEB-DL</li></ul></div>
<a class='download' href='/subtitles/chernobyl/russian/101'></a></li>
<li class='item '><div class='col-info'><ul class='scrolllist'><li>Chernobyl.S01E02.1080p.WEB-DL</li></ul></div>
<a class='download' href='/subtitles/chernobyl/russian/102'></a></li>
</ul>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	provider, err := NewSubf2mProvider(Subf2mOptions{BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	cands, err := provider.Search(context.Background(), Query{Title: "Chernobyl", Year: 2019, Season: 1, Episode: 2})
	if err != nil {
		t.Fatalf("episode Search: %v", err)
	}
	if len(cands) != 1 || cands[0].ID != "subf2m:102:ru" || cands[0].Season != 1 || cands[0].Episode != 2 {
		t.Fatalf("episode candidates = %+v", cands)
	}

	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/subtitles/searchbytitle" {
			_, _ = io.WriteString(w, `<html><body><div class="nothing">Nothing found</div></body></html>`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer empty.Close()
	emptyProvider, err := NewSubf2mProvider(Subf2mOptions{BaseURL: empty.URL, HTTPClient: empty.Client(), AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	cands, err = emptyProvider.Search(context.Background(), Query{Title: "Nonexistent"})
	if err != nil || len(cands) != 0 {
		t.Fatalf("empty search = %+v, %v", cands, err)
	}
}

func TestSubf2mProviderErrorsAndSSRF(t *testing.T) {
	if _, err := NewSubf2mProvider(Subf2mOptions{BaseURL: "http://127.0.0.1:1234"}); err == nil {
		t.Fatal("private base URL must be rejected")
	}
	if _, err := NewSubf2mProvider(Subf2mOptions{BaseURL: "ftp://example.com"}); err == nil {
		t.Fatal("non-http base URL must be rejected")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/subtitles/searchbytitle":
			switch r.URL.Query().Get("query") {
			case "Broken":
				w.WriteHeader(http.StatusInternalServerError)
			case "External":
				_, _ = io.WriteString(w, `<div class="title"><a href="/subtitles/ext">External (2020)</a></div>`)
			case "NoButton":
				_, _ = io.WriteString(w, `<div class="title"><a href="/subtitles/nobtn">NoButton (2020)</a></div>`)
			case "Malformed":
				_, _ = io.WriteString(w, `<<<not html at all><div class=`)
			}
		case "/subtitles/ext/russian":
			_, _ = io.WriteString(w, `<li class='item'><ul class='scrolllist'><li>Ext.2020.1080p</li></ul><a class='download' href='https://evil.example/x'></a></li>`)
		case "/subtitles/nobtn/russian":
			_, _ = io.WriteString(w, `<li class='item'><ul class='scrolllist'><li>NoButton.2020.1080p</li></ul><a class='download' href='/subtitles/nobtn/russian/5'></a></li>`)
		case "/subtitles/nobtn/russian/5":
			_, _ = io.WriteString(w, `<html><body>no gate</body></html>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	provider, err := NewSubf2mProvider(Subf2mOptions{BaseURL: server.URL, HTTPClient: server.Client(), AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Search(context.Background(), Query{}); err == nil || !strings.Contains(err.Error(), "название") {
		t.Fatalf("missing title error = %v", err)
	}
	if _, err := provider.Search(context.Background(), Query{Title: "Broken"}); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("HTTP 500 error = %v", err)
	}
	cands, err := provider.Search(context.Background(), Query{Title: "External"})
	if err != nil || len(cands) != 0 {
		t.Fatalf("external download link must be dropped: %+v, %v", cands, err)
	}
	cands, err = provider.Search(context.Background(), Query{Title: "NoButton"})
	if err != nil || len(cands) != 1 {
		t.Fatalf("NoButton search = %+v, %v", cands, err)
	}
	// Malformed search HTML without recognizable title blocks yields an empty
	// result rather than an error.
	if cands, err := provider.Search(context.Background(), Query{Title: "Malformed"}); err != nil || len(cands) != 0 {
		t.Fatalf("malformed search HTML = %+v, %v", cands, err)
	}
	if _, err := provider.DownloadCandidate(context.Background(), cands[0], false, 1<<20); err == nil || !strings.Contains(err.Error(), "кнопка") {
		t.Fatalf("missing download button error = %v", err)
	}
	if _, err := provider.DownloadCandidate(context.Background(), Candidate{DownloadURL: "https://evil.example/subtitles/x"}, false, 1<<20); err == nil || !strings.Contains(err.Error(), "вне домена") {
		t.Fatalf("external page URL error = %v", err)
	}
}
