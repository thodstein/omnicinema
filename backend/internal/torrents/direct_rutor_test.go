package torrents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Фрагмент реальной выдачи rutor.is/search/0/0/000/0/… (2027-01-02).
const directRutorSearchFixture = `<html><body><table>
<tr class="gai"><td>09&nbsp;Июл&nbsp;26</td><td ><a class="downgif" href="//d.rutor.info/download/1098254"><img src="//cdnbunny.org/i/d.gif" alt="D" /></a><a href="magnet:?xt=urn:btih:f99edb3d16451a80283463eda2a9e8ea1fccacc9&dn=rutor.info&tr=udp://opentor.net:6969&tr=http://retracker.local/announce"><img src="//cdnbunny.org/i/m.png" alt="M" /></a>
<a href="/torrent/1098254/matrica-kvadrologija_the-matrix-quadrology_1999-2021_uhd-bdremux-2160p-4k-hdr-dolby-vision-profile-8-d">Матрица. Квадрология / The Matrix. Quadrology / 1999-2021 / UHD BDRemux 2160p | 4K | HDR | Dolby Vision Profile 8 | D </a></td> <td align="right">5<img src="//cdnbunny.org/i/com.gif" alt="C" /></td>
<td align="right">265.94&nbsp;GB</td><td align="center"><span class="green"><img src="//cdnbunny.org/t/arrowup.gif" alt="S" />&nbsp;19</span>&nbsp;<img src="//cdnbunny.org/t/arrowdown.gif" alt="L" /><span class="red">&nbsp;9</span></td></tr>
<tr class="tum"><td>16&nbsp;Май&nbsp;26</td><td ><a class="downgif" href="//d.rutor.info/download/1085666"><img src="//cdnbunny.org/i/d.gif" alt="D" /></a><a href="magnet:?xt=urn:btih:ae0cf422fa0bc9669ad605ea564999a8fbe5aa4b&dn=rutor.info&tr=udp://opentor.net:6969&tr=http://retracker.local/announce"><img src="//cdnbunny.org/i/m.png" alt="M" /></a>
<a href="/torrent/1085666/matrica-voskreshenie_the-matrix-resurrections-2021-web-dl-1080p-d-lokalizovannaja-versija">Матрица: Воскрешение / The Matrix Resurrections (2021) WEB-DL 1080p | D | Локализованная версия </a></td> <td align="right">1<img src="//cdnbunny.org/i/com.gif" alt="C" /></td>
<td align="right">8.28&nbsp;GB</td><td align="center"><span class="green"><img src="//cdnbunny.org/t/arrowup.gif" alt="S" />&nbsp;4</span>&nbsp;<img src="//cdnbunny.org/t/arrowdown.gif" alt="L" /><span class="red">&nbsp;0</span></td></tr>
<tr class="gai"><td>без магнита</td><td ><a class="downgif" href="//d.rutor.info/download/1"></a></td></tr>
</table></body></html>`

func TestDirectRutorSearch(t *testing.T) {
	var gotPath, gotUA, gotAccept string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/search/0/0/000/0/%D0%BC%D0%B0%D1%82%D1%80%D0%B8%D1%86%D0%B0":
			gotPath = r.URL.EscapedPath()
			gotUA = r.Header.Get("User-Agent")
			gotAccept = r.Header.Get("Accept")
			_, _ = w.Write([]byte(directRutorSearchFixture))
		case "/search/0/0/000/0/empty":
			_, _ = w.Write([]byte(`<html><body><table></table></body></html>`))
		case "/search/0/0/000/0/cf":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(directTestCloudflareBody))
		case "/search/0/0/000/0/err":
			w.WriteHeader(http.StatusInternalServerError)
		case "/search/0/0/000/0/huge":
			_, _ = w.Write([]byte(strings.Repeat("a", maxTorrentResponseBytes+10)))
		case "/search/0/0/000/0/slow":
			<-r.Context().Done()
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	searcher, ok := NewDirectTracker("rutor", server.URL+"/", "direct_rutor", server.Client())
	if !ok {
		t.Fatal("rutor must be registered")
	}
	results, err := searcher.Search(context.Background(), "  матрица  ")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotPath == "" || gotPath != "/search/0/0/000/0/%D0%BC%D0%B0%D1%82%D1%80%D0%B8%D1%86%D0%B0" {
		t.Fatalf("path = %q", gotPath)
	}
	if !strings.Contains(gotUA, "Mozilla/5.0") || !strings.Contains(gotAccept, "text/html") {
		t.Fatalf("headers: ua=%q accept=%q", gotUA, gotAccept)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2: %+v", len(results), results)
	}
	first := results[0]
	if first.Title != "Матрица. Квадрология / The Matrix. Quadrology / 1999-2021 / UHD BDRemux 2160p | 4K | HDR | Dolby Vision Profile 8 | D" {
		t.Fatalf("first title = %q", first.Title)
	}
	if first.InfoHash != "f99edb3d16451a80283463eda2a9e8ea1fccacc9" ||
		!strings.HasPrefix(first.MagnetURI, "magnet:?xt=urn:btih:f99edb3d16451a80283463eda2a9e8ea1fccacc9&dn=rutor.info") {
		t.Fatalf("first magnet/hash = %q / %q", first.MagnetURI, first.InfoHash)
	}
	if first.Seeders != 19 || first.SizeBytes != 285550900674 || first.Tracker != "Rutor" ||
		first.Category != "" || first.PublishDate != "2026-07-09T00:00:00Z" {
		t.Fatalf("unexpected first result: %+v", first)
	}
	second := results[1]
	if second.InfoHash != "ae0cf422fa0bc9669ad605ea564999a8fbe5aa4b" || second.Seeders != 4 ||
		second.SizeBytes != 8890582302 || second.PublishDate != "2026-05-16T00:00:00Z" {
		t.Fatalf("unexpected second result: %+v", second)
	}

	empty, err := searcher.Search(context.Background(), "empty")
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty result must be success: %+v, %v", empty, err)
	}
	if _, err := searcher.Search(context.Background(), "cf"); err == nil || !strings.Contains(err.Error(), "HTTP 403") || !strings.Contains(err.Error(), "Cloudflare") {
		t.Fatalf("cloudflare error = %v", err)
	}
	if _, err := searcher.Search(context.Background(), "err"); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("HTTP 500 error = %v", err)
	}
	if _, err := searcher.Search(context.Background(), "huge"); err == nil || !strings.Contains(err.Error(), "лимит") {
		t.Fatalf("oversized error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := searcher.Search(ctx, "slow"); err == nil {
		t.Fatal("timeout must fail")
	}
	canceled, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if _, err := searcher.Search(canceled, "slow"); err == nil {
		t.Fatal("canceled context must fail")
	}
}
