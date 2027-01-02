package torrents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Фрагменты реальной выдачи anistar.org/?do=search… (CP1251) и карточки раздачи (2027-01-02).
const directAnistarSearchFixture = `<html><body>
<div class="news" itemscope itemtype="http://schema.org/Movie">
		<div class="news_header">
		<div class="title_left"><a href="https://anistar.org/10701-hokage.html" >"Хокагэ"</a>
		<p class="tags">Категория: <a href="https://anistar.org/news/">Новости сайта</a></p>
		</div>
		</div>
</div>
<div class="news" itemscope itemtype="http://schema.org/Movie">
		<div class="news_header">
		<div class="title_left"><a href="https://anistar.org/9190-d-znachit-didzhey-2-sezon-d4dj-all-mix.html" >Д — значит диджей 2 сезон / D4DJ: All Mix</a>
		<p class="tags">Категория: <a href="https://anistar.org/anime/">Аниме</a>, <a href="https://anistar.org/anime/music/">Музыкальное</a></p>
		</div>
		</div>
</div>
</body></html>`

const directAnistarFailSearchFixture = `<html><body>
<div class="news" itemscope itemtype="http://schema.org/Movie">
		<div class="news_header">
		<div class="title_left"><a href="https://anistar.org/fail.html" >Падающая раздача</a>
		<p class="tags">Категория: <a href="https://anistar.org/anime/">Аниме</a></p>
		</div>
		</div>
</div></body></html>`

const directAnistarDetailFixture = `<html><body>
<div id="torrent_33302_info" class="torrent">
	<div class="title">
		<a  href="/engine/gettorrent.php?id=33302">
		<div class="info_d"><div class="info_d1">Серия 12 END (426.6 Mb)</div></div>
		</a>
	</div>
	<div class="cont">
		<div class="bord_a1"><b>Раздают: </b> <div class="li_distribute">4</div></div>
		<div class="bord_a1"><b>Качают: </b><div class="li_swing">2</div></div>
		<div class="bord_a1"><b>Размер: </b> 426.6 Mb</div>
		<div class="bord_a1"><b>Дата: </b> 26-03-2023</div>
	</div>
</div>
<div id="torrent_33205_info" class="torrent">
	<div class="title">
		<a href="/engine/gettorrent.php?id=33205">
		<div class="info_d"><div class="info_d1">Серия 11 (417.38 Mb)</div></div>
		</a>
	</div>
	<div class="cont">
		<div class="bord_a1"><b>Раздают: </b> <div class="li_distribute">9</div></div>
		<div class="bord_a1"><b>Размер: </b> 417.38 Mb</div>
		<div class="bord_a1"><b>Дата: </b> 19-03-2023</div>
	</div>
</div>
</body></html>`

func TestDirectAnistarSearch(t *testing.T) {
	torrentData, wantHash := directTestTorrent(t, "anistar_test", 447000000)
	var gotRawQuery, gotDownloadID string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			gotRawQuery = r.URL.RawQuery
			switch {
			case r.URL.RawQuery == "do=search&subaction=search&story=%ED%E0%F0%F3%F2%EE":
				body := strings.ReplaceAll(directAnistarSearchFixture, "https://anistar.org", server.URL)
				_, _ = w.Write(directTestEncodeCP1251(t, body))
			case r.URL.RawQuery == "do=search&subaction=search&story=empty":
				_, _ = w.Write(directTestEncodeCP1251(t, `<html><body><div class="news-list-empty"></div></body></html>`))
			case r.URL.RawQuery == "do=search&subaction=search&story=newsonly":
				newsOnly := `<html><body><div class="news" itemscope><div class="title_left"><a href="/x.html">Новость</a><p class="tags">Категория: <a href="/news/">Новости сайта</a></p></div></div></body></html>`
				_, _ = w.Write(directTestEncodeCP1251(t, newsOnly))
			case r.URL.RawQuery == "do=search&subaction=search&story=allfail":
				body := strings.ReplaceAll(directAnistarFailSearchFixture, "https://anistar.org", server.URL)
				_, _ = w.Write(directTestEncodeCP1251(t, body))
			case r.URL.RawQuery == "do=search&subaction=search&story=cf":
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(directTestCloudflareBody))
			case r.URL.RawQuery == "do=search&subaction=search&story=err":
				w.WriteHeader(http.StatusInternalServerError)
			case r.URL.RawQuery == "do=search&subaction=search&story=slow":
				<-r.Context().Done()
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		case "/9190-d-znachit-didzhey-2-sezon-d4dj-all-mix.html":
			_, _ = w.Write(directTestEncodeCP1251(t, directAnistarDetailFixture))
		case "/fail.html":
			_, _ = w.Write(directTestEncodeCP1251(t, `<html><body>no torrents</body></html>`))
		case "/engine/gettorrent.php":
			gotDownloadID = r.URL.Query().Get("id")
			if gotDownloadID != "33302" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write(torrentData)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	searcher, _ := NewDirectTracker("anistar", server.URL, "", server.Client())
	results, err := searcher.Search(context.Background(), "наруто")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotRawQuery != "do=search&subaction=search&story=%ED%E0%F0%F3%F2%EE" {
		t.Fatalf("raw query = %q", gotRawQuery)
	}
	if gotDownloadID != "33302" {
		t.Fatalf("download id = %q, want 33302 (first torrent block)", gotDownloadID)
	}
	if len(results) != 1 {
		t.Fatalf("results = %d, want 1: %+v", len(results), results)
	}
	first := results[0]
	if first.Title != "Д — значит диджей 2 сезон / D4DJ: All Mix / Серия 12 END (426.6 Mb)" ||
		first.InfoHash != wantHash || !strings.Contains(first.MagnetURI, "dn=anistar_test&tr=") ||
		first.SizeBytes != 447000000 || first.Seeders != 4 || first.Category != "Аниме" ||
		first.PublishDate != "2023-03-26T00:00:00Z" || first.Tracker != "AniStar" {
		t.Fatalf("unexpected result: %+v", first)
	}

	if empty, err := searcher.Search(context.Background(), "empty"); err != nil || len(empty) != 0 {
		t.Fatalf("empty result must be success: %+v, %v", empty, err)
	}
	if newsOnly, err := searcher.Search(context.Background(), "newsonly"); err != nil || len(newsOnly) != 0 {
		t.Fatalf("news-only response must be skipped: %+v, %v", newsOnly, err)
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
