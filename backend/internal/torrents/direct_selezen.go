// Адаптировано из trinity-aml/jacred-go (GPL-3.0), cron/selezen/selezen.go:
// разбор карточек поиска seleZen и torrent-блока карточки раздачи (magnet,
// сиды/пиры, размер, дата).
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
	directSelezenDefaultID = "direct_selezen"
	directSelezenLabel     = "seleZen"
	directSelezenTracker   = "seleZen"
)

var (
	directSelezenCardSplitRE = regexp.MustCompile(`(?i)<div class="card radius-10 overflow-hidden">`)
	directSelezenLinkTitleRE = regexp.MustCompile(`(?is)<a href="([^"]+)"[^>]*>\s*<h4 class="card-title">([\s\S]*?)</h4>`)
	directSelezenCatsRE      = regexp.MustCompile(`(?is)<div class="card-text cats">([\s\S]*?)</div>`)
	directSelezenCatAnchorRE = regexp.MustCompile(`(?is)<a[^>]*>([^<]+)</a>`)
	directSelezenBadgeSizeRE = regexp.MustCompile(`(?is)bx-download"></span>\s*([^<]+)</a>`)
	directSelezenMagnetRE    = regexp.MustCompile(`(?i)href="(magnet:\?[^"]+)"`)
	directSelezenSeedersRE   = regexp.MustCompile(`(?is)<span class="li_distribute_m">([0-9]+)</span>`)
	directSelezenDatePubRE   = regexp.MustCompile(`(?i)"datePublished"\s*:\s*"([^"]+)"`)
)

// directSelezenClient — гостевой поиск seleZen (UTF-8): /index.php?do=search…,
// magnet и сиды — на странице раздачи.
type directSelezenClient struct {
	directBase
}

func newDirectSelezenClient(baseURL, id string, httpClient *http.Client) Searcher {
	if strings.TrimSpace(id) == "" {
		id = directSelezenDefaultID
	}
	return &directSelezenClient{directBase: newDirectBase(baseURL, id, directSelezenTracker, httpClient)}
}

type directSelezenPending struct {
	result    Result
	detailURL string
}

// Search implements Searcher.
func (c *directSelezenClient) Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("%s: пустой поисковый запрос", directSelezenLabel)
	}
	if c.baseURL == "" {
		return nil, fmt.Errorf("%s: base_url не задан", directSelezenLabel)
	}
	searchURL := c.baseURL + "/index.php?do=search&subaction=search&story=" + url.QueryEscape(query)
	body, err := directGet(ctx, c.http, directSelezenLabel, searchURL, map[string]string{
		"Accept":  "text/html,application/xhtml+xml",
		"Referer": c.baseURL + "/",
	})
	if err != nil {
		return nil, err
	}
	page := directDecodePage(body)
	pending := c.parseSearchCards(page)
	if len(pending) == 0 {
		return []Result{}, nil
	}
	if len(pending) > directDetailLimit {
		pending = pending[:directDetailLimit]
	}
	results := make([]Result, len(pending))
	detailErrs := make([]error, len(pending))
	ok := make([]bool, len(pending))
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
			return nil, fmt.Errorf("%s: %w", directSelezenLabel, ctx.Err())
		}
		if errCount > 0 {
			return nil, fmt.Errorf("%s: не удалось получить magnet-ссылки (ошибок: %d)", directSelezenLabel, errCount)
		}
	}
	return out, nil
}

func (c *directSelezenClient) parseSearchCards(page string) []directSelezenPending {
	chunks := directSelezenCardSplitRE.Split(page, -1)
	pending := make([]directSelezenPending, 0, len(chunks))
	seen := make(map[string]bool, len(chunks))
	for _, card := range chunks[1:] {
		m := directSelezenLinkTitleRE.FindStringSubmatch(card)
		if len(m) < 3 {
			continue
		}
		detailURL := directResolveSameHostURL(c.baseURL, m[1])
		title := directCleanText(m[2])
		if detailURL == "" || title == "" || seen[detailURL] {
			continue
		}
		seen[detailURL] = true
		category := ""
		if cats := directFirstGroup(directSelezenCatsRE, card, 1); cats != "" {
			category = directSelezenCategory(cats)
		}
		size := directParseSizeBytes(directCleanText(directFirstGroup(directSelezenBadgeSizeRE, card, 1)))
		pending = append(pending, directSelezenPending{
			result: Result{
				Title:     title,
				SizeBytes: size,
				Tracker:   directSelezenTracker,
				Category:  category,
			},
			detailURL: detailURL,
		})
	}
	return pending
}

// directSelezenCategory выбирает первую жанровую категорию карточки: секции
// «Релизы от …»/«RePack от …» пропускаются.
func directSelezenCategory(catsHTML string) string {
	anchors := directSelezenCatAnchorRE.FindAllStringSubmatch(catsHTML, -1)
	first := ""
	for _, match := range anchors {
		if len(match) < 2 {
			continue
		}
		text := directCleanText(match[1])
		if text == "" {
			continue
		}
		if first == "" {
			first = text
		}
		lower := strings.ToLower(text)
		if strings.HasPrefix(lower, "релизы от") || strings.HasPrefix(lower, "repack от") {
			continue
		}
		return text
	}
	return first
}

func (c *directSelezenClient) fetchDetail(ctx context.Context, item directSelezenPending, referer string) (Result, error) {
	body, err := directGet(ctx, c.http, directSelezenLabel, item.detailURL, map[string]string{
		"Accept":  "text/html,application/xhtml+xml",
		"Referer": referer,
	})
	if err != nil {
		return Result{}, err
	}
	page := directDecodePage(body)
	magnet := html.UnescapeString(strings.TrimSpace(directFirstGroup(directSelezenMagnetRE, page, 1)))
	if magnet == "" {
		return Result{}, fmt.Errorf("%s: magnet-ссылка не найдена", directSelezenLabel)
	}
	hash := strings.ToLower(infoHashFromMagnet(magnet))
	if !validInfoHash(hash) || isZeroInfoHash(hash) {
		return Result{}, fmt.Errorf("%s: некорректный info-hash в magnet", directSelezenLabel)
	}
	res := item.result
	res.MagnetURI = magnet
	res.InfoHash = hash
	res.Seeders = directAtoi(directFirstGroup(directSelezenSeedersRE, page, 1))
	if exact := directMagnetXLLength(magnet); exact > 0 {
		res.SizeBytes = exact
	}
	res.PublishDate = directParseTrackerDate(directFirstGroup(directSelezenDatePubRE, page, 1))
	return res, nil
}
