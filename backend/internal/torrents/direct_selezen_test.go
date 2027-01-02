package torrents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Фрагменты реальной выдачи use.selezen.club/index.php?do=search… (2027-01-02).
const directSelezenSearchFixture = `<html><body>
<div class="card radius-10 overflow-hidden">
	<div class="row g-0">
		<div class="col-md-10">
			<div class="card-body">
            <a href="https://use.selezen.club/repack-ot-selezen/6121-meatgrinder-v-111-rc-2023-pc-repack-ot-selezen.html"><h4 class="card-title">MEATGRINDER [v 1.11 (RC)] (2023) PC | RePack от селезень</h4></a>
							 <div class="card-text cats"> <i class="bx bx-folder-open" aria-hidden="true"></i> <a href="https://use.selezen.club/repack-ot-selezen/">RePack от селезень</a></div>
                </div>
        </div>
                <div class="card-footer align-items-end">
                        <a href="https://use.selezen.club/repack-ot-selezen/6121-meatgrinder-v-111-rc-2023-pc-repack-ot-selezen.html" class="button48"><span class="bx bx-download"></span> 946.85 Mb</a>
                    <a href="https://use.selezen.club/repack-ot-selezen/6121-meatgrinder-v-111-rc-2023-pc-repack-ot-selezen.html" class="button48">Подробнее</a>
                </div>
	      </div>
    </div>
<div class="card radius-10 overflow-hidden">
	<div class="row g-0">
		<div class="col-md-10">
			<div class="card-body">
            <a href="https://use.selezen.club/relizy-ot-selezen/3463-matrica-voskreshenie_the-matrix-resurrections-2021-bdrip-1080p-ot-selezen-d-p-a.html"><h4 class="card-title">Матрица: Воскрешение / The Matrix Resurrections (2021) BDRip 1080p от селезень | D, P, A</h4></a>
							 <div class="card-text cats"> <i class="bx bx-folder-open" aria-hidden="true"></i> <a href="https://use.selezen.club/relizy-ot-selezen/">Релизы от селезень</a> / <a href="https://use.selezen.club/relizy-ot-selezen/boevik/">Боевик</a> / <a href="https://use.selezen.club/relizy-ot-selezen/fantastika/">Фантастика</a> / <a href="https://use.selezen.club/quality/bdrip1080p/">BDRip 1080p</a></div>
                </div>
        </div>
                <div class="card-footer align-items-end">
                        <a href="https://use.selezen.club/relizy-ot-selezen/3463-matrica-voskreshenie_the-matrix-resurrections-2021-bdrip-1080p-ot-selezen-d-p-a.html" class="button48"><span class="bx bx-download"></span> 15.82 Gb</a>
                    <a href="https://use.selezen.club/relizy-ot-selezen/3463-matrica-voskreshenie_the-matrix-resurrections-2021-bdrip-1080p-ot-selezen-d-p-a.html" class="button48">Подробнее</a>
                </div>
	      </div>
    </div>
</body></html>`

const directSelezenFailCardFixture = `<html><body>
<div class="card radius-10 overflow-hidden">
	<div class="card-body">
		<a href="https://use.selezen.club/fail-item.html"><h4 class="card-title">Fail Item (2026)</h4></a>
		<div class="card-text cats"><a href="https://use.selezen.club/relizy-ot-selezen/">Релизы от селезень</a></div>
	</div>
</div></body></html>`

const directSelezenDetailFixture = `<html><head><script type="application/ld+json">{"@context":"https://schema.org","@type":"Movie","datePublished":"2022-02-20T00:14:43+03:00"}</script></head><body>
<div class="card radius-5"><div class="card-body">
<div id="torrent_3427_info" class="torrent mb-2">
<div class="btn-group" role="group" aria-label="Button group">
<a href="/index.php?do=download&id=3427" class="btn btn-success" title="The.Matrix.Resurrections.2021.BDRip.1080p.seleZen.mkv.torrent"><i class="lni lni-download"></i> Скачать торрент <span class="badge bg-dark">15.82 Gb</span> </a>
<a href="magnet:?xt=urn:btih:5E5932376F34A7D6EEC8E68BEC84544C46028214&xl=16982871429&dn=The.Matrix.Resurrections.2021.BDRip.1080p.seleZen.mkv.torrent&tr=http%3A%2F%2Fbt.desol.one%3A2710%2Fannounce&tr=udp%3A%2F%2Fopentor.net%3A6969" class="btn btn-danger" title="Magnet link"><i class="lni lni-magnet"></i></a>
</div>  The.Matrix.Resurrections.2021.BDRip.1080p.seleZen.mkv.torrent
	<div class="cont">
			<b>Активность:</b> <b>Раздают:</b> <span class="li_distribute_m">96</span> <b>Качают:</b> <span class="li_swing_m">189</span> <b>Скачали:</b> <span class="li_download_m">122</span>
	<div id="mtAnnonce_3427" style="display:none;"><span class="li_distribute_m">14</span> <span class="li_swing_m">80</span></div>
	</div>
</div></div></div></body></html>`

func TestDirectSelezenSearch(t *testing.T) {
	var gotStory, gotDo, gotSubaction string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.php":
			query := r.URL.Query()
			gotStory = query.Get("story")
			gotDo = query.Get("do")
			gotSubaction = query.Get("subaction")
			switch gotStory {
			case "матрица":
				_, _ = w.Write([]byte(strings.ReplaceAll(directSelezenSearchFixture, "https://use.selezen.club", server.URL)))
			case "empty":
				_, _ = w.Write([]byte(`<html><body><h1 class="title">Поиск по сайту</h1></body></html>`))
			case "cf":
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(directTestCloudflareBody))
			case "err":
				w.WriteHeader(http.StatusInternalServerError)
			case "allfail":
				w.Write([]byte(strings.ReplaceAll(directSelezenFailCardFixture, "https://use.selezen.club", server.URL)))
			case "slow":
				<-r.Context().Done()
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		case "/relizy-ot-selezen/3463-matrica-voskreshenie_the-matrix-resurrections-2021-bdrip-1080p-ot-selezen-d-p-a.html":
			_, _ = w.Write([]byte(directSelezenDetailFixture))
		case "/repack-ot-selezen/6121-meatgrinder-v-111-rc-2023-pc-repack-ot-selezen.html", "/fail-item.html":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	searcher, _ := NewDirectTracker("selezen", server.URL+"/", "", server.Client())
	results, err := searcher.Search(context.Background(), "матрица")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotDo != "search" || gotSubaction != "search" || gotStory != "матрица" {
		t.Fatalf("search query = do=%q subaction=%q story=%q", gotDo, gotSubaction, gotStory)
	}
	if len(results) != 1 {
		t.Fatalf("results = %d, want 1 (first detail fails): %+v", len(results), results)
	}
	first := results[0]
	if first.Title != "Матрица: Воскрешение / The Matrix Resurrections (2021) BDRip 1080p от селезень | D, P, A" {
		t.Fatalf("title = %q", first.Title)
	}
	if first.InfoHash != "5e5932376f34a7d6eec8e68bec84544c46028214" ||
		!strings.HasPrefix(first.MagnetURI, "magnet:?xt=urn:btih:5E5932376F34A7D6EEC8E68BEC84544C46028214&xl=16982871429") {
		t.Fatalf("magnet/hash = %q / %q", first.MagnetURI, first.InfoHash)
	}
	if first.SizeBytes != 16982871429 || first.Seeders != 96 || first.Tracker != "seleZen" ||
		first.Category != "Боевик" || first.PublishDate != "2022-02-19T21:14:43Z" {
		t.Fatalf("unexpected result: %+v", first)
	}

	empty, err := searcher.Search(context.Background(), "empty")
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty result must be success: %+v, %v", empty, err)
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

func TestDirectSelezenCategory(t *testing.T) {
	cats := `<i class="bx bx-folder-open"></i> <a href="/x/">Релизы от селезень</a> / <a href="/y/">Боевик</a> / <a href="/z/">Фантастика</a>`
	if got := directSelezenCategory(cats); got != "Боевик" {
		t.Fatalf("category = %q, want Боевик", got)
	}
	if got := directSelezenCategory(`<a href="/x/">RePack от селезень</a>`); got != "RePack от селезень" {
		t.Fatalf("fallback category = %q", got)
	}
	if got := directSelezenCategory(""); got != "" {
		t.Fatalf("empty category = %q", got)
	}
}
