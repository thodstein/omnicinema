package torrents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Фрагменты реальной выдачи megapeer.vip/browse.php?search=… (CP1251, 2027-01-02).
const directMegapeerRowsFixture = `<html><body><div id="logo"></div><table>
<tr class="table_fon">
<td>26 Сен 26</td><td colspan="2"><a href="/download/213748"><img src="/pic/d_small.gif" width="13px" height="13px" alt="D"/></a><a href="/torrent/213748/the-doors-live-at-the-matrix-1967-2008-flac" class="url">The Doors - Live at the Matrix 1967 (2008) FLAC</a></td>
<td align="right">694.43 MB</td><td align="center"><img src="/pic/seed.gif" width="5px" height="8px" alt="S"> <font color="#008000">1</font>&nbsp;<img src="/pic/leech.gif" width="5px" height="8px" alt="L"> <font color="#8b0000">1</font></td></tr>
<tr class="table_fon">
<td>6 Сен 26</td><td colspan="2"><a href="/download/212477"><img src="/pic/d_small.gif" width="13px" height="13px" alt="D"/></a><a href="/torrent/212477/bad-matrix-dangerous-game-2026-mp3" class="url">Bad Matrix - Dangerous Game (2026) MP3</a></td>
<td align="right">82.73 MB</td><td align="center"><img src="/pic/seed.gif" width="5px" height="8px" alt="S"> <font color="#008000">3</font>&nbsp;<img src="/pic/leech.gif" width="5px" height="8px" alt="L"> <font color="#8b0000">7</font></td></tr>
<tr class="table_fon">
<td>17 Июл 26</td><td colspan="2"><a href="/download/209938"><img src="/pic/d_small.gif" width="13px" height="13px" alt="D"/></a><a href="/torrent/209938/matrica-voskreshenie_the-matrix-resurrections-2021-hdrip" class="url">Матрица: Воскрешение / The Matrix Resurrections (2021) HDRip | D</a></td>
<td align="right">2.90 GB</td><td align="center"><img src="/pic/seed.gif" width="5px" height="8px" alt="S"> <font color="#008000">7</font>&nbsp;<img src="/pic/leech.gif" width="5px" height="8px" alt="L"> <font color="#8b0000">0</font></td></tr>
</table></body></html>`

const directMegapeerDetail1Fixture = `<html><body><h1>The Doors - Live at the Matrix 1967</h1><div id="download"><a href="magnet:?xt=urn:btih:da28ac50260b2d5da3eefcd5fdd039eecb09f414&amp;dn=the-doors-live-at-the-matrix-1967-2008-flac&amp;tr=udp://tracker.opentrackr.org:1337/announce"><img src="/pic/magnet.png"/></a></div></body></html>`

const directMegapeerDetail3Fixture = `<html><body><h1>Матрица: Воскрешение (2021) HDRip</h1><div id="download"><a href="magnet:?xt=urn:btih:2c9d5bf1c0e2b6a17f0d4f5e6a7b8c9d0e1f2a3b&amp;dn=matrica-voskreshenie&amp;tr=udp://tracker.opentrackr.org:1337/announce"></a></div></body></html>`

const directMegapeerFailRowFixture = `<html><body><div id="logo"></div><table><tr class="table_fon">
<td>1 Янв 27</td><td colspan="2"><a href="/torrent/9999/fail-item" class="url">Fail Item</a></td>
<td align="right">1.00 GB</td><td align="center"><img alt="S"> <font>5</font></td></tr></table></body></html>`

func TestDirectMegapeerSearch(t *testing.T) {
	var gotRawQuery, gotPath, gotReferer string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/browse.php":
			gotRawQuery = r.URL.RawQuery
			gotPath = r.URL.Path
			_, _ = w.Write(directTestEncodeCP1251(t, directMegapeerRowsFixture))
		case "/torrent/213748/the-doors-live-at-the-matrix-1967-2008-flac":
			gotReferer = r.Header.Get("Referer")
			_, _ = w.Write(directTestEncodeCP1251(t, directMegapeerDetail1Fixture))
		case "/torrent/212477/bad-matrix-dangerous-game-2026-mp3":
			w.WriteHeader(http.StatusInternalServerError)
		case "/torrent/209938/matrica-voskreshenie_the-matrix-resurrections-2021-hdrip":
			_, _ = w.Write(directTestEncodeCP1251(t, directMegapeerDetail3Fixture))
		case "/torrent/9999/fail-item":
			w.WriteHeader(http.StatusBadGateway)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	searcher, _ := NewDirectTracker("megapeer", server.URL, "direct_megapeer", server.Client())
	results, err := searcher.Search(context.Background(), "матрица")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotPath != "/browse.php" || gotRawQuery != "search=%EC%E0%F2%F0%E8%F6%E0" {
		t.Fatalf("request = %q?%q", gotPath, gotRawQuery)
	}
	if !strings.HasPrefix(gotReferer, server.URL) {
		t.Fatalf("detail referer = %q", gotReferer)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2: %+v", len(results), results)
	}
	first := results[0]
	if first.Title != "The Doors - Live at the Matrix 1967 (2008) FLAC" ||
		first.InfoHash != "da28ac50260b2d5da3eefcd5fdd039eecb09f414" ||
		!strings.Contains(first.MagnetURI, "&dn=the-doors-live-at-the-matrix-1967-2008-flac&tr=") ||
		first.SizeBytes != 728162631 || first.Seeders != 1 || first.Tracker != "MegaPeer" ||
		first.PublishDate != "2026-09-26T00:00:00Z" {
		t.Fatalf("unexpected first result: %+v", first)
	}
	second := results[1]
	if second.Title != "Матрица: Воскрешение / The Matrix Resurrections (2021) HDRip | D" ||
		second.InfoHash != "2c9d5bf1c0e2b6a17f0d4f5e6a7b8c9d0e1f2a3b" ||
		second.SizeBytes != 3113851289 || second.Seeders != 7 || second.PublishDate != "2026-07-17T00:00:00Z" {
		t.Fatalf("unexpected second result: %+v", second)
	}
}

func TestDirectMegapeerEmptyMarkerAndErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/browse.php" && r.URL.Query().Get("search") == "empty":
			_, _ = w.Write(directTestEncodeCP1251(t, `<html><body><div id="logo"></div><table></table></body></html>`))
		case r.URL.Path == "/browse.php" && r.URL.Query().Get("search") == "nomarker":
			_, _ = w.Write([]byte(`<html><body>captcha page</body></html>`))
		case r.URL.Path == "/browse.php" && r.URL.Query().Get("search") == "cf":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(directTestCloudflareBody))
		case r.URL.Path == "/browse.php" && r.URL.Query().Get("search") == "err":
			w.WriteHeader(http.StatusInternalServerError)
		case r.URL.Path == "/browse.php" && r.URL.Query().Get("search") == "allfail":
			_, _ = w.Write(directTestEncodeCP1251(t, directMegapeerFailRowFixture))
		case r.URL.Path == "/browse.php" && r.URL.Query().Get("search") == "slow":
			<-r.Context().Done()
		case r.URL.Path == "/torrent/9999/fail-item":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	searcher, _ := NewDirectTracker("megapeer", server.URL, "", server.Client())

	empty, err := searcher.Search(context.Background(), "empty")
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty result must be success: %+v, %v", empty, err)
	}
	if _, err := searcher.Search(context.Background(), "nomarker"); err == nil || !strings.Contains(err.Error(), "маркер") {
		t.Fatalf("missing marker error = %v", err)
	}
	if _, err := searcher.Search(context.Background(), "cf"); err == nil || !strings.Contains(err.Error(), "Cloudflare") {
		t.Fatalf("cloudflare error = %v", err)
	}
	if _, err := searcher.Search(context.Background(), "err"); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("HTTP 500 error = %v", err)
	}
	if _, err := searcher.Search(context.Background(), "allfail"); err == nil || !strings.Contains(err.Error(), "magnet-ссылки") {
		t.Fatalf("all details failure error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := searcher.Search(ctx, "slow"); err == nil {
		t.Fatal("timeout must fail")
	}
}
