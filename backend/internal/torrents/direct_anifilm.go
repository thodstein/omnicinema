// Адаптировано из trinity-aml/jacred-go (GPL-3.0), cron/anifilm/anifilm.go:
// разбор JSON-поиска (/releases/api:search), страницы релиза (список торрентов),
// API torrent-information (сиды/пиры/дата) и .torrent → magnet.
// Оригинал: https://github.com/trinity-aml/jacred-go (GPL-3.0).
package torrents

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

const (
	directAnifilmDefaultID   = "direct_anifilm"
	directAnifilmLabel       = "AniFilm"
	directAnifilmTracker     = "AniFilm"
	directAnifilmDetailLimit = 4
)

var (
	directAnifilmItemSplitRE = regexp.MustCompile(`(?i)<li class="search-fast__item">`)
	directAnifilmHrefRE      = regexp.MustCompile(`(?is)<a[^>]*class="search-fast__link"[^>]*href="([^"]+)"`)
	directAnifilmHrefAltRE   = regexp.MustCompile(`(?is)<a[^>]*href="([^"]+)"[^>]*class="search-fast__link"`)
	directAnifilmTitleRE     = regexp.MustCompile(`(?is)<span class="search-fast__title">([\s\S]*?)</span>`)
	directAnifilmInfoRE      = regexp.MustCompile(`(?is)<span class="search-fast__info">([\s\S]*?)</span>`)
	directAnifilmCategoryRE  = regexp.MustCompile(`(?is)<span class="table-list__label">Категория</span>\s*<span class="table-list__value">\s*(?:<a[^>]*>)?([^<]+)`)
	directAnifilmTorrentRE   = regexp.MustCompile(`(?is)<li class="release__torrents-item">`)
	directAnifilmQualityRE   = regexp.MustCompile(`(?is)^\s*<span>\s*([\s\S]*?)</span>`)
	directAnifilmDownloadRE  = regexp.MustCompile(`(?is)href="([^"]*releases/download-torrent/[0-9]+)"`)
	directAnifilmInfoURLRE   = regexp.MustCompile(`(?is)data-href="([^"]*releases/api:torrent-information:[0-9]+)"`)
	directAnifilmSeedersRE   = regexp.MustCompile(`(?is)torrent-statistic__item--seeders">\s*(?:<i[^>]*>[^<]*</i>)?\s*([0-9]+)`)
	directAnifilmLeechersRE  = regexp.MustCompile(`(?is)torrent-statistic__item--leechers">\s*(?:<i[^>]*>[^<]*</i>)?\s*([0-9]+)`)
	directAnifilmAddedRE     = regexp.MustCompile(`(?is)Добавлен:\s*([^<]+)`)
	directAnifilmResRE       = regexp.MustCompile(`(?i)(2160p|4k|1440p|1080p|720p|480p|360p)`)
)

// directAnifilmClient — прямой поиск AniFilm: JSON-саджест → страница релиза →
// .torrent (info-hash) + статистика торрента.
type directAnifilmClient struct {
	directBase
}

func newDirectAnifilmClient(baseURL, id string, httpClient *http.Client) Searcher {
	if strings.TrimSpace(id) == "" {
		id = directAnifilmDefaultID
	}
	return &directAnifilmClient{directBase: newDirectBase(baseURL, id, directAnifilmTracker, httpClient)}
}

type directAnifilmRelease struct {
	title      string
	detailURL  string
	category   string
	searchDate string
}

type directAnifilmTorrentItem struct {
	quality     string
	downloadURL string
	infoURL     string
	rank        int
}

// Search implements Searcher.
func (c *directAnifilmClient) Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("%s: пустой поисковый запрос", directAnifilmLabel)
	}
	if c.baseURL == "" {
		return nil, fmt.Errorf("%s: base_url не задан", directAnifilmLabel)
	}
	searchURL := c.baseURL + "/releases/api:search?title=" + url.QueryEscape(query)
	body, err := directGet(ctx, c.http, directAnifilmLabel, searchURL, map[string]string{
		"Accept":           "application/json",
		"Referer":          c.baseURL + "/",
		"X-Requested-With": "XMLHttpRequest",
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		HTML string `json:"html"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("%s: %w", directAnifilmLabel, err)
	}
	releases := c.parseSearchHTML(payload.HTML)
	if len(releases) == 0 {
		return []Result{}, nil
	}
	if len(releases) > directAnifilmDetailLimit {
		releases = releases[:directAnifilmDetailLimit]
	}
	results := make([]Result, len(releases))
	ok := make([]bool, len(releases))
	detailErrs := make([]error, len(releases))
	directParallel(ctx, len(releases), directDetailConcurrency, func(ctx context.Context, i int) {
		res, fetchErr := c.fetchDetail(ctx, releases[i], searchURL)
		if fetchErr != nil {
			detailErrs[i] = fetchErr
			return
		}
		results[i] = res
		ok[i] = true
	})
	out := make([]Result, 0, len(releases))
	seen := make(map[string]bool, len(releases))
	errCount := 0
	var firstErr error
	for i := range releases {
		if !ok[i] {
			if detailErrs[i] != nil {
				errCount++
				if firstErr == nil {
					firstErr = detailErrs[i]
				}
			}
			continue
		}
		if seen[results[i].InfoHash] {
			continue
		}
		seen[results[i].InfoHash] = true
		out = append(out, results[i])
		if len(out) >= directMaxResults {
			break
		}
	}
	if len(out) == 0 {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s: %w", directAnifilmLabel, ctx.Err())
		}
		if errCount > 0 {
			return nil, fmt.Errorf("%s: не удалось получить торренты релизов (ошибок: %d): %v", directAnifilmLabel, errCount, firstErr)
		}
	}
	return out, nil
}

func (c *directAnifilmClient) parseSearchHTML(fragment string) []directAnifilmRelease {
	chunks := directAnifilmItemSplitRE.Split(fragment, -1)
	out := make([]directAnifilmRelease, 0, len(chunks))
	seen := make(map[string]bool, len(chunks))
	for _, chunk := range chunks[1:] {
		href := directFirstGroup(directAnifilmHrefRE, chunk, 1)
		if href == "" {
			href = directFirstGroup(directAnifilmHrefAltRE, chunk, 1)
		}
		detailURL := directResolveSameHostURL(c.baseURL, html.UnescapeString(href))
		title := directCleanText(directFirstGroup(directAnifilmTitleRE, chunk, 1))
		if detailURL == "" || title == "" || seen[detailURL] {
			continue
		}
		seen[detailURL] = true
		release := directAnifilmRelease{title: title, detailURL: detailURL}
		infos := directAnifilmInfoRE.FindAllStringSubmatch(chunk, -1)
		if len(infos) >= 1 {
			original := directCleanText(infos[0][1])
			if original != "" && !strings.EqualFold(original, title) {
				release.title = title + " / " + original
			}
		}
		for _, info := range infos {
			text := directCleanText(info[1])
			if text == "" || !strings.Contains(text, ",") {
				continue
			}
			parts := strings.SplitN(text, ",", 2)
			if category := strings.TrimSpace(parts[0]); category != "" && release.category == "" {
				release.category = category
			}
			if date := strings.TrimSpace(parts[1]); date != "" && release.searchDate == "" {
				release.searchDate = directParseTrackerDate(date)
			}
		}
		out = append(out, release)
	}
	return out
}

func (c *directAnifilmClient) fetchDetail(ctx context.Context, release directAnifilmRelease, referer string) (Result, error) {
	body, err := directGet(ctx, c.http, directAnifilmLabel, release.detailURL, map[string]string{
		"Accept":  "text/html,application/xhtml+xml",
		"Referer": referer,
	})
	if err != nil {
		return Result{}, err
	}
	page := directDecodePage(body)
	torrent, ok := c.pickTorrent(page)
	if !ok {
		return Result{}, fmt.Errorf("%s: на странице релиза не найдены торренты", directAnifilmLabel)
	}
	category := directCleanText(directFirstGroup(directAnifilmCategoryRE, page, 1))
	if category == "" {
		category = release.category
	}
	title := release.title
	if torrent.quality != "" {
		title += " / " + torrent.quality
	}
	var (
		wg         sync.WaitGroup
		magnet     string
		hash       string
		length     int64
		torrentErr error
		seeders    int
		infoDate   string
		infoLoaded bool
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		magnet, hash, length, torrentErr = directDownloadTorrent(ctx, c.http, directAnifilmLabel, torrent.downloadURL, release.detailURL, title)
	}()
	go func() {
		defer wg.Done()
		if torrent.infoURL == "" {
			return
		}
		infoBody, infoErr := directGet(ctx, c.http, directAnifilmLabel, torrent.infoURL, map[string]string{
			"Accept":           "text/html, */*; q=0.1",
			"Referer":          release.detailURL,
			"X-Requested-With": "XMLHttpRequest",
		})
		if infoErr != nil {
			return
		}
		infoPage := directDecodePage(infoBody)
		seeders = directAtoi(directFirstGroup(directAnifilmSeedersRE, infoPage, 1))
		infoDate = directParseTrackerDate(directCleanText(directFirstGroup(directAnifilmAddedRE, infoPage, 1)))
		infoLoaded = true
	}()
	wg.Wait()
	if torrentErr == nil && (magnet == "" || hash == "") {
		torrentErr = fmt.Errorf("%s: пустой torrent-ответ", directAnifilmLabel)
	}
	if torrentErr != nil {
		return Result{}, torrentErr
	}
	publishDate := ""
	if infoLoaded && infoDate != "" {
		publishDate = infoDate
	}
	if publishDate == "" {
		publishDate = release.searchDate
	}
	return Result{
		Title:       title,
		MagnetURI:   magnet,
		InfoHash:    hash,
		SizeBytes:   length,
		Seeders:     seeders,
		Tracker:     directAnifilmTracker,
		Category:    category,
		PublishDate: publishDate,
	}, nil
}

func (c *directAnifilmClient) pickTorrent(page string) (directAnifilmTorrentItem, bool) {
	chunks := directAnifilmTorrentRE.Split(page, -1)
	best := directAnifilmTorrentItem{rank: -1}
	found := false
	for _, chunk := range chunks[1:] {
		quality := directCleanText(directFirstGroup(directAnifilmQualityRE, chunk, 1))
		downloadURL := directResolveSameHostURL(c.baseURL, html.UnescapeString(directFirstGroup(directAnifilmDownloadRE, chunk, 1)))
		if downloadURL == "" {
			continue
		}
		rank := directAnifilmResolutionRank(quality)
		if found && rank <= best.rank {
			continue
		}
		infoURL := directResolveSameHostURL(c.baseURL, html.UnescapeString(directFirstGroup(directAnifilmInfoURLRE, chunk, 1)))
		best = directAnifilmTorrentItem{
			quality:     quality,
			downloadURL: downloadURL,
			infoURL:     infoURL,
			rank:        rank,
		}
		found = true
	}
	return best, found
}

func directAnifilmResolutionRank(quality string) int {
	m := directAnifilmResRE.FindStringSubmatch(strings.ToLower(quality))
	if len(m) < 2 {
		return 0
	}
	switch m[1] {
	case "4k", "2160p":
		return 2160
	default:
		n, _ := strconv.Atoi(strings.TrimSuffix(m[1], "p"))
		return n
	}
}
