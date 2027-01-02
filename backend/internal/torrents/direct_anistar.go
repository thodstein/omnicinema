// Адаптировано из trinity-aml/jacred-go (GPL-3.0), cron/anistar/anistar.go:
// разбор CP1251-выдачи DLE (карточки news), блоков торрентов на странице
// раздачи (метка серии, сиды, размер, дата) и .torrent → magnet.
// Оригинал: https://github.com/trinity-aml/jacred-go (GPL-3.0).
package torrents

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"
)

const (
	directAnistarDefaultID   = "direct_anistar"
	directAnistarLabel       = "AniStar"
	directAnistarTracker     = "AniStar"
	directAnistarDetailLimit = 4
)

var (
	directAnistarNewsSplitRE = regexp.MustCompile(`(?i)<div class="news" itemscope`)
	directAnistarLinkTitleRE = regexp.MustCompile(`(?is)<div class="title_left">\s*<a href="([^"]+)"[^>]*>([\s\S]*?)</a>`)
	directAnistarTagsRE      = regexp.MustCompile(`(?is)<p class="tags">([\s\S]*?)</p>`)
	directAnistarTagAnchorRE = regexp.MustCompile(`(?is)<a[^>]*>([^<]+)</a>`)
	directAnistarBlockRE     = regexp.MustCompile(`(?is)<div id=["']torrent_([0-9]+)_info["']`)
	directAnistarTorrentRE   = regexp.MustCompile(`(?is)href="([^"]*engine/gettorrent\.php\?id=[0-9]+)"`)
	directAnistarLabelRE     = regexp.MustCompile(`(?is)<div class="info_d1">([\s\S]*?)</div>`)
	directAnistarSeedersRE   = regexp.MustCompile(`(?is)<div class="li_distribute">([0-9]+)</div>`)
	directAnistarSizeRE      = regexp.MustCompile(`(?is)<b>\s*Размер:\s*</b>\s*([^<]+)`)
	directAnistarDateRE      = regexp.MustCompile(`(?is)<b>\s*Дата:\s*</b>\s*([^<]+)`)
)

// directAnistarClient — гостевой поиск AniStar (CP1251).
type directAnistarClient struct {
	directBase
}

func newDirectAnistarClient(baseURL, id string, httpClient *http.Client) Searcher {
	if strings.TrimSpace(id) == "" {
		id = directAnistarDefaultID
	}
	return &directAnistarClient{directBase: newDirectBase(baseURL, id, directAnistarTracker, httpClient)}
}

type directAnistarPending struct {
	result    Result
	detailURL string
}

// Search implements Searcher. Запрос кодируется в Windows-1251 (UTF-8-запрос
// сайт не находит).
func (c *directAnistarClient) Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("%s: пустой поисковый запрос", directAnistarLabel)
	}
	if c.baseURL == "" {
		return nil, fmt.Errorf("%s: base_url не задан", directAnistarLabel)
	}
	encodedQuery, err := directEncodeWindows1251Query(query)
	if err != nil {
		return nil, fmt.Errorf("%s: кодирование запроса: %w", directAnistarLabel, err)
	}
	searchURL := c.baseURL + "/?do=search&subaction=search&story=" + encodedQuery
	body, err := directGet(ctx, c.http, directAnistarLabel, searchURL, map[string]string{
		"Accept":  "text/html,application/xhtml+xml",
		"Referer": c.baseURL + "/",
	})
	if err != nil {
		return nil, err
	}
	page := directDecodeWindows1251(body)
	pending := c.parseSearchNews(page)
	if len(pending) == 0 {
		return []Result{}, nil
	}
	if len(pending) > directAnistarDetailLimit {
		pending = pending[:directAnistarDetailLimit]
	}
	results := make([]Result, len(pending))
	ok := make([]bool, len(pending))
	detailErrs := make([]error, len(pending))
	directParallel(ctx, len(pending), directDetailConcurrency, func(ctx context.Context, i int) {
		res, fetchErr := c.fetchDetail(ctx, pending[i], searchURL)
		if fetchErr != nil {
			detailErrs[i] = fetchErr
			return
		}
		results[i] = res
		ok[i] = true
	})
	out := make([]Result, 0, len(pending))
	seen := make(map[string]bool, len(pending))
	errCount := 0
	for i := range pending {
		if !ok[i] {
			if detailErrs[i] != nil {
				errCount++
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
			return nil, fmt.Errorf("%s: %w", directAnistarLabel, ctx.Err())
		}
		if errCount > 0 {
			return nil, fmt.Errorf("%s: не удалось получить magnet-ссылки (ошибок: %d)", directAnistarLabel, errCount)
		}
	}
	return out, nil
}

func (c *directAnistarClient) parseSearchNews(page string) []directAnistarPending {
	chunks := directAnistarNewsSplitRE.Split(page, -1)
	out := make([]directAnistarPending, 0, len(chunks))
	seen := make(map[string]bool, len(chunks))
	for _, chunk := range chunks[1:] {
		m := directAnistarLinkTitleRE.FindStringSubmatch(chunk)
		if len(m) < 3 {
			continue
		}
		detailURL := directResolveSameHostURL(c.baseURL, m[1])
		title := directCleanText(m[2])
		if detailURL == "" || title == "" || seen[detailURL] {
			continue
		}
		category := ""
		if tags := directFirstGroup(directAnistarTagsRE, chunk, 1); tags != "" {
			if anchor := directAnistarTagAnchorRE.FindStringSubmatch(tags); len(anchor) >= 2 {
				category = directCleanText(anchor[1])
			}
		}
		if strings.EqualFold(category, "Новости сайта") {
			continue
		}
		seen[detailURL] = true
		out = append(out, directAnistarPending{
			result: Result{
				Title:    title,
				Tracker:  directAnistarTracker,
				Category: category,
			},
			detailURL: detailURL,
		})
	}
	return out
}

type directAnistarTorrent struct {
	downloadURL string
	label       string
	seeders     int
	sizeBytes   int64
	dateRaw     string
}

func (c *directAnistarClient) fetchDetail(ctx context.Context, item directAnistarPending, referer string) (Result, error) {
	body, err := directGet(ctx, c.http, directAnistarLabel, item.detailURL, map[string]string{
		"Accept":  "text/html,application/xhtml+xml",
		"Referer": referer,
	})
	if err != nil {
		return Result{}, err
	}
	page := directDecodeWindows1251(body)
	block, ok := c.pickTorrentBlock(page)
	if !ok {
		return Result{}, fmt.Errorf("%s: на странице раздачи не найден торрент", directAnistarLabel)
	}
	title := item.result.Title
	if block.label != "" {
		title += " / " + block.label
	}
	magnet, hash, length, err := directDownloadTorrent(ctx, c.http, directAnistarLabel, block.downloadURL, item.detailURL, title)
	if err != nil {
		return Result{}, err
	}
	res := item.result
	res.Title = title
	res.MagnetURI = magnet
	res.InfoHash = hash
	res.SizeBytes = length
	if res.SizeBytes <= 0 {
		res.SizeBytes = block.sizeBytes
	}
	res.Seeders = block.seeders
	res.PublishDate = directParseTrackerDate(block.dateRaw)
	return res, nil
}

func (c *directAnistarClient) pickTorrentBlock(page string) (directAnistarTorrent, bool) {
	matches := directAnistarBlockRE.FindAllStringSubmatchIndex(page, -1)
	for idx, loc := range matches {
		start := loc[0]
		end := len(page)
		if idx+1 < len(matches) {
			end = matches[idx+1][0]
		}
		block := page[start:end]
		downloadURL := directResolveSameHostURL(c.baseURL, html.UnescapeString(directFirstGroup(directAnistarTorrentRE, block, 1)))
		if downloadURL == "" {
			continue
		}
		return directAnistarTorrent{
			downloadURL: downloadURL,
			label:       directCleanText(directFirstGroup(directAnistarLabelRE, block, 1)),
			seeders:     directAtoi(directFirstGroup(directAnistarSeedersRE, block, 1)),
			sizeBytes:   directParseSizeBytes(directCleanText(directFirstGroup(directAnistarSizeRE, block, 1))),
			dateRaw:     directCleanText(directFirstGroup(directAnistarDateRE, block, 1)),
		}, true
	}
	return directAnistarTorrent{}, false
}
