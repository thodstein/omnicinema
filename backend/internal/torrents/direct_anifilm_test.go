package torrents

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Фрагменты реального ответа anifilm.pro/releases/api:search и страницы релиза (2027-01-02).
const directAnifilmSearchHTMLFixture = `<ul class="search-fast__items">
<li class="search-fast__item">
	<a class="search-fast__link" href="/releases/1177-vanitas-no-carte-2-season">
		<span class="search-fast__poster" style="background-image: url(/static/upload/releases/poster/thumb/x.jpg)"></span>
		<span class="search-fast__title">Мемуары Ванитаса (второй сезон)</span>
		<span class="search-fast__info">Vanitas no Carte 2 Season</span>
		<span class="search-fast__info">Сериал, 15 янв. 2022 г. г.</span>
	</a>
</li>
<li class="search-fast__item">
	<a class="search-fast__link" href="/releases/169-gekijouban-naruto-shippuuden-the-lost-tower">
		<span class="search-fast__title">Наруто Ураганные Хроники Фильм 4: Затерянная Башня</span>
		<span class="search-fast__info">Gekijouban Naruto Shippuuden: The Lost Tower</span>
		<span class="search-fast__info">Фильм, 31 июля 2010 г. г.</span>
	</a>
</li>
</ul>`

const directAnifilmReleaseFixture = `<html><body>
<h1 class="release__title-primary" itemprop="name">Мемуары Ванитаса (второй сезон)</h1>
<ul class="release__description table-list">
<li class="table-list__item">
    <span class="table-list__label">Категория</span>
    <span class="table-list__value"><a href="/releases/category/serials">Сериал</a></span>
</li>
</ul>
<div class="release__torrents">
	<div class="release__torrents-title">Список торрентов:</div>
	<ul class="release__torrents-items">
		<li class="release__torrents-item">
            <span>
              720p              WEBRip              .mkv              Ep. 1-12            </span>
			<div class="release__torrents-btn">
              <span class="btn btn--blue btn--small js-torrent-information" data-href="/releases/api:torrent-information:3696">тех. данные</span>
              <a rel="nofollow" class="btn btn--green btn--small" href="/releases/download-torrent/3696">скачать</a>
			</div>
		</li>
		<li class="release__torrents-item">
            <span>
              1080p              WEBRip              .mkv              Ep. 1-12            </span>
			<div class="release__torrents-btn">
              <span class="btn btn--blue btn--small js-torrent-information" data-href="/releases/api:torrent-information:3697">тех. данные</span>
              <a rel="nofollow" class="btn btn--green btn--small" href="/releases/download-torrent/3697">скачать</a>
			</div>
		</li>
	</ul>
</div>
</body></html>`

const directAnifilmTorrentInfoFixture = `<div class="torrent-information">
	<div class="torrent-information__statistic">
		<ul class="torrent-information__list torrent-statistic releases-home__torrent-statistic">
			<li class="torrent-statistic__item torrent-statistic__item--seeders">
				<i class="material-icons md-18">file_upload</i>2			</li>
			<li class="torrent-statistic__item torrent-statistic__item--leechers">
				<i class="material-icons md-18">file_download</i>1			</li>
			<li class="torrent-statistic__item torrent-statistic__item--completed">
				<i class="material-icons md-18">check</i>672</li>
		</ul>
	</div>
	<div class="torrent-information__information">
		Добавлен: 5 апреля 2022 г., 0:18			</div>
</div>`

func directTestJSONHTML(t *testing.T, htmlFragment string) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]string{"html": htmlFragment})
	if err != nil {
		t.Fatalf("marshal html payload: %v", err)
	}
	return data
}

func TestDirectAnifilmSearch(t *testing.T) {
	torrentData, wantHash := directTestTorrent(t, "anifilm_test", 9000000000)
	var gotTitle, gotAccept, gotXHR, gotDownloadID string
	var infoCalled bool
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/releases/api:search":
			gotTitle = r.URL.Query().Get("title")
			gotAccept = r.Header.Get("Accept")
			gotXHR = r.Header.Get("X-Requested-With")
			switch gotTitle {
			case "ван":
				_, _ = w.Write(directTestJSONHTML(t, directAnifilmSearchHTMLFixture))
			case "infofail":
				htmlFragment := `<ul class="search-fast__items"><li class="search-fast__item"><a class="search-fast__link" href="/releases/infofail"><span class="search-fast__title">Инфо-сбой</span><span class="search-fast__info">Info Fail</span><span class="search-fast__info">Сериал, 15 янв. 2022 г. г.</span></a></li></ul>`
				_, _ = w.Write(directTestJSONHTML(t, htmlFragment))
			case "allfail":
				htmlFragment := `<ul class="search-fast__items"><li class="search-fast__item"><a class="search-fast__link" href="/releases/allfail"><span class="search-fast__title">Сбой загрузки</span><span class="search-fast__info">Download Fail</span><span class="search-fast__info">Фильм, 1 янв. 2020 г.</span></a></li></ul>`
				_, _ = w.Write(directTestJSONHTML(t, htmlFragment))
			case "empty":
				_, _ = w.Write([]byte(`{"html":""}`))
			case "badjson":
				_, _ = w.Write([]byte(`{"html":`))
			case "err":
				w.WriteHeader(http.StatusInternalServerError)
			case "cf":
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(directTestCloudflareBody))
			case "slow":
				<-r.Context().Done()
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		case r.URL.Path == "/releases/1177-vanitas-no-carte-2-season":
			_, _ = w.Write([]byte(directAnifilmReleaseFixture))
		case r.URL.Path == "/releases/169-gekijouban-naruto-shippuuden-the-lost-tower":
			w.WriteHeader(http.StatusInternalServerError)
		case r.URL.Path == "/releases/infofail":
			_, _ = w.Write([]byte(strings.NewReplacer(":3697", ":4001", "/3697", "/4001").Replace(directAnifilmReleaseFixture)))
		case r.URL.Path == "/releases/allfail":
			_, _ = w.Write([]byte(strings.NewReplacer(":3697", ":4002", "/3697", "/4002").Replace(directAnifilmReleaseFixture)))
		case r.URL.Path == "/releases/download-torrent/3697" || r.URL.Path == "/releases/download-torrent/4001":
			gotDownloadID = r.URL.Path
			_, _ = w.Write(torrentData)
		case r.URL.Path == "/releases/download-torrent/3696" || r.URL.Path == "/releases/download-torrent/4002":
			gotDownloadID = r.URL.Path
			w.WriteHeader(http.StatusInternalServerError)
		case r.URL.Path == "/releases/api:torrent-information:3697":
			infoCalled = true
			_, _ = w.Write([]byte(directAnifilmTorrentInfoFixture))
		case r.URL.Path == "/releases/api:torrent-information:4001":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	searcher, _ := NewDirectTracker("anifilm", server.URL, "", server.Client())
	results, err := searcher.Search(context.Background(), "ван")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotTitle != "ван" || !strings.Contains(gotAccept, "application/json") || gotXHR != "XMLHttpRequest" {
		t.Fatalf("search request: title=%q accept=%q xhr=%q", gotTitle, gotAccept, gotXHR)
	}
	if gotDownloadID != "/releases/download-torrent/3697" || !infoCalled {
		t.Fatalf("chosen torrent = %q, infoCalled=%v", gotDownloadID, infoCalled)
	}
	if len(results) != 1 {
		t.Fatalf("results = %d, want 1 (second release detail fails): %+v", len(results), results)
	}
	first := results[0]
	if first.Title != "Мемуары Ванитаса (второй сезон) / Vanitas no Carte 2 Season / 1080p WEBRip .mkv Ep. 1-12" {
		t.Fatalf("title = %q", first.Title)
	}
	if first.InfoHash != wantHash || !strings.Contains(first.MagnetURI, "dn=anifilm_test&tr=") ||
		first.SizeBytes != 9000000000 || first.Seeders != 2 || first.Category != "Сериал" ||
		first.PublishDate != "2022-04-05T00:18:00Z" || first.Tracker != "AniFilm" {
		t.Fatalf("unexpected result: %+v", first)
	}

	infoFail, err := searcher.Search(context.Background(), "infofail")
	if err != nil || len(infoFail) != 1 {
		t.Fatalf("info failure must not drop result: %+v, %v", infoFail, err)
	}
	if infoFail[0].Seeders != 0 || infoFail[0].PublishDate != "2022-01-15T00:00:00Z" ||
		infoFail[0].Category != "Сериал" || infoFail[0].Title != "Инфо-сбой / Info Fail / 1080p WEBRip .mkv Ep. 1-12" {
		t.Fatalf("unexpected info-fail result: %+v", infoFail[0])
	}

	if empty, err := searcher.Search(context.Background(), "empty"); err != nil || len(empty) != 0 {
		t.Fatalf("empty result must be success: %+v, %v", empty, err)
	}
	if _, err := searcher.Search(context.Background(), "allfail"); err == nil || !strings.Contains(err.Error(), "торренты релизов") {
		t.Fatalf("all torrent failures error = %v", err)
	}
	if _, err := searcher.Search(context.Background(), "badjson"); err == nil || !strings.Contains(err.Error(), "AniFilm") {
		t.Fatalf("malformed JSON error = %v", err)
	}
	if _, err := searcher.Search(context.Background(), "err"); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("HTTP 500 error = %v", err)
	}
	if _, err := searcher.Search(context.Background(), "cf"); err == nil || !strings.Contains(err.Error(), "Cloudflare") {
		t.Fatalf("cloudflare error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := searcher.Search(ctx, "slow"); err == nil {
		t.Fatal("timeout must fail")
	}
}

func TestDirectAnifilmResolutionRank(t *testing.T) {
	cases := map[string]int{
		"1080p WEBRip .mkv Ep. 1-12": 1080,
		"720p WEBRip":                720,
		"2160p BDRip":                2160,
		"4K HDR":                     2160,
		"480p DVD":                   480,
		"":                           0,
		"unknown":                    0,
	}
	for quality, want := range cases {
		if got := directAnifilmResolutionRank(quality); got != want {
			t.Fatalf("directAnifilmResolutionRank(%q) = %d, want %d", quality, got, want)
		}
	}
}
