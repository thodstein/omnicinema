// Адаптировано из trinity-aml/jacred-go (GPL-3.0), cron/anidub/anidub.go:
// разбор поисковой выдачи DLE (search_post), карточки раздачи (блоки торрентов
// с размером/сидами/активностью) и .torrent → magnet.
// Оригинал: https://github.com/trinity-aml/jacred-go (GPL-3.0).
package torrents

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const (
	directAnidubDefaultID   = "direct_anidub"
	directAnidubLabel       = "AniDUB"
	directAnidubTracker     = "AniDUB"
	directAnidubDetailLimit = 4
)

var (
	directAnidubSearchPostRE = regexp.MustCompile(`(?i)<div class="search_post">`)
	directAnidubLinkTitleRE  = regexp.MustCompile(`(?is)<h2>\s*<a href="([^"]+)"[^>]*>([\s\S]*?)</a>\s*</h2>`)
	directAnidubCategoryRE   = regexp.MustCompile(`(?is)<span class="lcol">Категория:\s*<a[^>]*>([^<]+)</a>`)
	directAnidubBlockRE      = regexp.MustCompile(`(?is)<div id=['"]torrent_([0-9]+)_info['"]>`)
	directAnidubDownloadRE   = regexp.MustCompile(`(?is)href="([^"]*engine/download\.php\?id=[0-9]+)"`)
	directAnidubSizeRE       = regexp.MustCompile(`(?is)Размер:\s*<span[^>]*>([^<]+)</span>`)
	directAnidubSeedersRE    = regexp.MustCompile(`(?is)Раздают:\s*<span[^>]*>([0-9]+)</span>`)
	directAnidubActivityRE   = regexp.MustCompile(`(?is)Последняя активность:\s*<span[^>]*>([^<]+)</span>`)
)

// directAnidubClient — гостевой поиск AniDUB (DLE, UTF-8).
type directAnidubClient struct {
	directBase
}

func newDirectAnidubClient(baseURL, id string, httpClient *http.Client) Searcher {
	if strings.TrimSpace(id) == "" {
		id = directAnidubDefaultID
	}
	return &directAnidubClient{directBase: newDirectBase(baseURL, id, directAnidubTracker, httpClient)}
}

type directAnidubPending struct {
	result    Result
	detailURL string
}

// Search implements Searcher.
func (c *directAnidubClient) Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("%s: пустой поисковый запрос", directAnidubLabel)
	}
	if c.baseURL == "" {
		return nil, fmt.Errorf("%s: base_url не задан", directAnidubLabel)
	}
	searchURL := c.baseURL + "/?do=search&subaction=search&story=" + url.QueryEscape(query)
	body, err := directGet(ctx, c.http, directAnidubLabel, searchURL, map[string]string{
		"Accept":  "text/html,application/xhtml+xml",
		"Referer": c.baseURL + "/",
	})
	if err != nil {
		return nil, err
	}
	page := directDecodePage(body)
	pending := c.parseSearchPosts(page)
	if len(pending) == 0 {
		return []Result{}, nil
	}
	if len(pending) > directAnidubDetailLimit {
		pending = pending[:directAnidubDetailLimit]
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
			return nil, fmt.Errorf("%s: %w", directAnidubLabel, ctx.Err())
		}
		if errCount > 0 {
			return nil, fmt.Errorf("%s: не удалось получить magnet-ссылки (ошибок: %d)", directAnidubLabel, errCount)
		}
	}
	return out, nil
}

func (c *directAnidubClient) parseSearchPosts(page string) []directAnidubPending {
	chunks := directAnidubSearchPostRE.Split(page, -1)
	out := make([]directAnidubPending, 0, len(chunks))
	seen := make(map[string]bool, len(chunks))
	for _, chunk := range chunks[1:] {
		m := directAnidubLinkTitleRE.FindStringSubmatch(chunk)
		if len(m) < 3 {
			continue
		}
		detailURL := directResolveSameHostURL(c.baseURL, m[1])
		title := directCleanText(m[2])
		if detailURL == "" || title == "" {
			continue
		}
		lowerURL := strings.ToLower(detailURL)
		if !strings.Contains(lowerURL, ".html") || strings.Contains(lowerURL, "/user/") ||
			strings.Contains(lowerURL, "/tags/") || strings.Contains(lowerURL, "/forum/") {
			continue
		}
		if seen[detailURL] {
			continue
		}
		seen[detailURL] = true
		category := directCleanText(directFirstGroup(directAnidubCategoryRE, chunk, 1))
		out = append(out, directAnidubPending{
			result: Result{
				Title:    title,
				Tracker:  directAnidubTracker,
				Category: category,
			},
			detailURL: detailURL,
		})
	}
	return out
}

type directAnidubTorrent struct {
	downloadURL string
	sizeBytes   int64
	seeders     int
	activity    string
}

func (c *directAnidubClient) fetchDetail(ctx context.Context, item directAnidubPending, referer string) (Result, error) {
	body, err := directGet(ctx, c.http, directAnidubLabel, item.detailURL, map[string]string{
		"Accept":  "text/html,application/xhtml+xml",
		"Referer": referer,
	})
	if err != nil {
		return Result{}, err
	}
	page := directDecodePage(body)
	block, ok := c.pickTorrentBlock(page)
	if !ok {
		return Result{}, fmt.Errorf("%s: на странице раздачи не найден торрент", directAnidubLabel)
	}
	magnet, hash, length, err := directDownloadTorrent(ctx, c.http, directAnidubLabel, block.downloadURL, item.detailURL, item.result.Title)
	if err != nil {
		return Result{}, err
	}
	res := item.result
	res.MagnetURI = magnet
	res.InfoHash = hash
	res.SizeBytes = length
	if res.SizeBytes <= 0 {
		res.SizeBytes = block.sizeBytes
	}
	res.Seeders = block.seeders
	res.PublishDate = directParseTrackerDate(block.activity)
	return res, nil
}

func (c *directAnidubClient) pickTorrentBlock(page string) (directAnidubTorrent, bool) {
	matches := directAnidubBlockRE.FindAllStringSubmatchIndex(page, -1)
	best := directAnidubTorrent{}
	found := false
	for idx, loc := range matches {
		start := loc[0]
		end := len(page)
		if idx+1 < len(matches) {
			end = matches[idx+1][0]
		}
		block := page[start:end]
		downloadURL := directResolveSameHostURL(c.baseURL, html.UnescapeString(directFirstGroup(directAnidubDownloadRE, block, 1)))
		if downloadURL == "" {
			continue
		}
		candidate := directAnidubTorrent{
			downloadURL: downloadURL,
			sizeBytes:   directParseSizeBytes(directCleanText(directFirstGroup(directAnidubSizeRE, block, 1))),
			seeders:     directAtoi(directFirstGroup(directAnidubSeedersRE, block, 1)),
			activity:    directCleanText(directFirstGroup(directAnidubActivityRE, block, 1)),
		}
		if !found || candidate.sizeBytes > best.sizeBytes {
			best = candidate
			found = true
		}
	}
	return best, found
}
