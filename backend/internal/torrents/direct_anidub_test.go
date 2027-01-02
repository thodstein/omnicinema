package torrents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Фрагменты реальной выдачи tr.anidub.com/?do=search… и карточки раздачи (2027-01-02).
const directAnidubSearchFixture = `<html><body>
<div class="search_post">
            <div class="text">
                <h2><a href="https://tr.anidub.com/anime_movie/6714-naruto-uragannye-hroniki-film-poteryannaya-bashnya-gekijouban-naruto-shippuuden-the-lost-tower.html" >Наруто: Ураганные хроники - Потерянная башня / Gekijouban Naruto Shippuuden: The Lost Tower</a></h2>
                <div class="inf">
                    <span class="lcol">Категория: <a href="https://tr.anidub.com/anime_movie/">Аниме Фильмы</a></span>
                </div>
            </div>
</div>
<div class="search_post">
            <div class="text">
                <h2><a href="https://tr.anidub.com/anime_ova/10856-naruto-speshly-naruto-specials-02-iz-02.html" >Наруто (спэшлы) / Naruto Specials [02 из 02]</a></h2>
                <div class="inf">
                    <span class="lcol">Категория: <a href="https://tr.anidub.com/anime_ova/">Аниме OVA</a></span>
                </div>
            </div>
</div>
</body></html>`

const directAnidubFailSearchFixture = `<html><body>
<div class="search_post">
            <div class="text">
                <h2><a href="https://tr.anidub.com/fail.html" >Падающая раздача</a></h2>
                <div class="inf"><span class="lcol">Категория: <a href="https://tr.anidub.com/anime_tv/">Аниме ТВ</a></span></div>
            </div>
</div></body></html>`

const directAnidubDetailFixture = `<html><body>
<div id='torrent_2815_info'>                    <div class="torrent_h">
                        <a href="/engine/download.php?id=2815" class=" "><span class="">Скачать торрент!</span></a>
                    </div>
                    <div class="list down">
                        Раздают: <span class="li_distribute_m">0</span> <span class="sep"></span> Качают: <span class="li_swing_m">0</span> <span class="sep"></span> Размер: <span class="red">323.94 MB</span> <span class="sep"></span> Скачали: <span class="li_download_m">117</span>
                    </div>
                    <div class="list">Последняя активность: <span class="red">10 декабря 2026 11:00</span></div>
</div>
<div id='torrent_8945_info'>                    <div class="torrent_h">
                        <a href="/engine/download.php?id=8945" class=" "><span class="">Скачать торрент!</span></a>
                    </div>
                    <div class="list down">
                        Раздают: <span class="li_distribute_m">5</span> <span class="sep"></span> Качают: <span class="li_swing_m">3</span> <span class="sep"></span> Размер: <span class="red">758.31 MB</span> <span class="sep"></span> Скачали: <span class="li_download_m">42</span>
                    </div>
                    <div class="list">Последняя активность: <span class="red">27 ноября 2026 04:32</span></div>
</div>
</body></html>`

func TestDirectAnidubSearch(t *testing.T) {
	torrentData, wantHash := directTestTorrent(t, "anidub_test", 795000000)
	var gotStory, gotDo, gotDownloadID, gotReferer string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			query := r.URL.Query()
			gotStory = query.Get("story")
			gotDo = query.Get("do")
			switch gotStory {
			case "наруто":
				_, _ = w.Write([]byte(strings.ReplaceAll(directAnidubSearchFixture, "https://tr.anidub.com", server.URL)))
			case "empty":
				_, _ = w.Write([]byte(`<html><body><div class="dle-content"></div></body></html>`))
			case "allfail":
				_, _ = w.Write([]byte(strings.ReplaceAll(directAnidubFailSearchFixture, "https://tr.anidub.com", server.URL)))
			case "cf":
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(directTestCloudflareBody))
			case "err":
				w.WriteHeader(http.StatusInternalServerError)
			case "slow":
				<-r.Context().Done()
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		case "/anime_movie/6714-naruto-uragannye-hroniki-film-poteryannaya-bashnya-gekijouban-naruto-shippuuden-the-lost-tower.html":
			_, _ = w.Write([]byte(directAnidubDetailFixture))
		case "/anime_ova/10856-naruto-speshly-naruto-specials-02-iz-02.html":
			w.WriteHeader(http.StatusBadGateway)
		case "/fail.html":
			_, _ = w.Write([]byte(`<html><body>no torrents here</body></html>`))
		case "/engine/download.php":
			gotDownloadID = r.URL.Query().Get("id")
			gotReferer = r.Header.Get("Referer")
			if gotDownloadID != "8945" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write(torrentData)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	searcher, _ := NewDirectTracker("anidub", server.URL, "", server.Client())
	results, err := searcher.Search(context.Background(), "наруто")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotDo != "search" || gotStory != "наруто" {
		t.Fatalf("search query: do=%q story=%q", gotDo, gotStory)
	}
	if gotDownloadID != "8945" || !strings.Contains(gotReferer, "anime_movie/6714") {
		t.Fatalf("download id=%q referer=%q", gotDownloadID, gotReferer)
	}
	if len(results) != 1 {
		t.Fatalf("results = %d, want 1 (second detail fails): %+v", len(results), results)
	}
	first := results[0]
	if first.Title != "Наруто: Ураганные хроники - Потерянная башня / Gekijouban Naruto Shippuuden: The Lost Tower" ||
		first.InfoHash != wantHash || !strings.Contains(first.MagnetURI, "dn=anidub_test&tr=") ||
		first.SizeBytes != 795000000 || first.Seeders != 5 || first.Category != "Аниме Фильмы" ||
		first.PublishDate != "2026-11-27T04:32:00Z" || first.Tracker != "AniDUB" {
		t.Fatalf("unexpected result: %+v", first)
	}

	empty, err := searcher.Search(context.Background(), "empty")
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty result must be success: %+v, %v", empty, err)
	}
	if _, err := searcher.Search(context.Background(), "allfail"); err == nil || !strings.Contains(err.Error(), "magnet-ссылки") {
		t.Fatalf("all details failure error = %v", err)
	}
	if _, err := searcher.Search(context.Background(), "cf"); err == nil || !strings.Contains(err.Error(), "Cloudflare") {
		t.Fatalf("cloudflare error = %v", err)
	}
	if _, err := searcher.Search(context.Background(), "err"); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("HTTP 500 error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := searcher.Search(ctx, "slow"); err == nil {
		t.Fatal("timeout must fail")
	}
}
