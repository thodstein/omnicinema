// Адаптировано из trinity-aml/jacred-go (GPL-3.0), cron/megapeer/megapeer.go:
// разбор CP1251-выдачи MegaPeer (строки table_fon, дата/название/размер/сиды)
// и извлечение magnet-ссылки с карточки раздачи.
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
	directMegapeerDefaultID = "direct_megapeer"
	directMegapeerLabel     = "MegaPeer"
	directMegapeerTracker   = "MegaPeer"
	directMegapeerMarker    = `id="logo"`
)

var (
	directMegapeerRowRE     = regexp.MustCompile(`(?i)class="table_fon"`)
	directMegapeerDateRE    = regexp.MustCompile(`(?is)<td>\s*([0-9]{1,2}\s+[^< ]+\s+[0-9]{2,4})\s*</td>\s*<td[^>]*>`)
	directMegapeerTorrentRE = regexp.MustCompile(`(?is)href="/(torrent/[^"]+)"`)
	directMegapeerTitleRE   = regexp.MustCompile(`(?is)class="url"[^>]*>([^<]+)</a>`)
	directMegapeerSizeRE    = regexp.MustCompile(`(?is)<td align="right">\s*([^<\n\r]+?)\s*</td>`)
	directMegapeerSeedersRE = regexp.MustCompile(`(?is)alt="S"[^>]*>\s*<font[^>]*>([0-9]+)</font>`)
	directMegapeerMagnetRE  = regexp.MustCompile(`(?i)href="(magnet:\?[^"]+)"`)
)

// directMegapeerClient — гостевой поиск MegaPeer (CP1251): выдача
// /browse.php?search=<cp1251-запрос>, magnet берётся с карточки /torrent/<id>.
type directMegapeerClient struct {
	directBase
}

func newDirectMegapeerClient(baseURL, id string, httpClient *http.Client) Searcher {
	if strings.TrimSpace(id) == "" {
		id = directMegapeerDefaultID
	}
	return &directMegapeerClient{directBase: newDirectBase(baseURL, id, directMegapeerTracker, httpClient)}
}

type directMegapeerPending struct {
	result    Result
	detailURL string
}

// Search implements Searcher. Поисковый запрос кодируется в Windows-1251:
// сайт отвечает 404 на UTF-8-кириллицу.
func (c *directMegapeerClient) Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("%s: пустой поисковый запрос", directMegapeerLabel)
	}
	if c.baseURL == "" {
		return nil, fmt.Errorf("%s: base_url не задан", directMegapeerLabel)
	}
	encodedQuery, err := directEncodeWindows1251Query(query)
	if err != nil {
		return nil, fmt.Errorf("%s: кодирование запроса: %w", directMegapeerLabel, err)
	}
	searchURL := c.baseURL + "/browse.php?search=" + encodedQuery
	body, err := directGet(ctx, c.http, directMegapeerLabel, searchURL, map[string]string{
		"Accept":  "text/html,application/xhtml+xml",
		"Referer": c.baseURL + "/",
	})
	if err != nil {
		return nil, err
	}
	page := directDecodeWindows1251(body)
	if !strings.Contains(page, directMegapeerMarker) {
		return nil, fmt.Errorf("%s: неожиданный формат страницы (нет маркера MegaPeer)", directMegapeerLabel)
	}
	pending := parseDirectMegapeerRows(page)
	if len(pending) == 0 {
		return []Result{}, nil
	}
	if len(pending) > directDetailLimit {
		pending = pending[:directDetailLimit]
	}
	results := make([]Result, len(pending))
	magnets := make([]string, len(pending))
	detailErrs := make([]error, len(pending))
	directParallel(ctx, len(pending), directDetailConcurrency, func(ctx context.Context, i int) {
		magnet, fetchErr := c.fetchMagnet(ctx, pending[i].detailURL, searchURL)
		if fetchErr != nil {
			detailErrs[i] = fetchErr
			return
		}
		magnets[i] = magnet
		hash := strings.ToLower(infoHashFromMagnet(magnet))
		res := pending[i].result
		res.MagnetURI = magnet
		res.InfoHash = hash
		results[i] = res
	})
	out := make([]Result, 0, len(pending))
	errCount := 0
	seen := make(map[string]bool, len(pending))
	for i := range pending {
		if magnets[i] == "" {
			if detailErrs[i] != nil {
				errCount++
			}
			continue
		}
		hash := strings.ToLower(infoHashFromMagnet(magnets[i]))
		if hash == "" || !validInfoHash(hash) || isZeroInfoHash(hash) || seen[hash] {
			continue
		}
		seen[hash] = true
		out = append(out, results[i])
		if len(out) >= directMaxResults {
			break
		}
	}
	if len(out) == 0 {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s: %w", directMegapeerLabel, ctx.Err())
		}
		if errCount > 0 {
			return nil, fmt.Errorf("%s: не удалось получить magnet-ссылки (ошибок: %d)", directMegapeerLabel, errCount)
		}
	}
	return out, nil
}

func parseDirectMegapeerRows(page string) []directMegapeerPending {
	chunks := directMegapeerRowRE.Split(page, -1)
	pending := make([]directMegapeerPending, 0, len(chunks))
	seen := make(map[string]bool, len(chunks))
	for _, row := range chunks[1:] {
		title := directCleanText(directFirstGroup(directMegapeerTitleRE, row, 1))
		path := directFirstGroup(directMegapeerTorrentRE, row, 1)
		if title == "" || path == "" {
			continue
		}
		path = strings.TrimLeft(strings.TrimSpace(path), "/")
		if !strings.HasPrefix(path, "torrent/") {
			continue
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		result := Result{
			Title:       title,
			SizeBytes:   directParseSizeBytes(directCleanText(directFirstGroup(directMegapeerSizeRE, row, 1))),
			Seeders:     directAtoi(directFirstGroup(directMegapeerSeedersRE, row, 1)),
			Tracker:     directMegapeerTracker,
			Category:    "",
			PublishDate: directParseTrackerDate(directCleanText(directFirstGroup(directMegapeerDateRE, row, 1))),
		}
		pending = append(pending, directMegapeerPending{result: result, detailURL: "/" + path})
	}
	return pending
}

func (c *directMegapeerClient) fetchMagnet(ctx context.Context, detailPath, referer string) (string, error) {
	detailURL := c.baseURL + detailPath
	body, err := directGet(ctx, c.http, directMegapeerLabel, detailURL, map[string]string{
		"Accept":  "text/html,application/xhtml+xml",
		"Referer": referer,
	})
	if err != nil {
		return "", err
	}
	page := directDecodeWindows1251(body)
	magnet := html.UnescapeString(strings.TrimSpace(directFirstGroup(directMegapeerMagnetRE, page, 1)))
	if magnet == "" {
		return "", fmt.Errorf("%s: magnet-ссылка не найдена", directMegapeerLabel)
	}
	hash := strings.ToLower(infoHashFromMagnet(magnet))
	if !validInfoHash(hash) || isZeroInfoHash(hash) {
		return "", fmt.Errorf("%s: некорректный info-hash в magnet", directMegapeerLabel)
	}
	return magnet, nil
}
