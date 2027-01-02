// Адаптировано из trinity-aml/jacred-go (GPL-3.0), cron/rutor/rutor.go:
// HTML-разбор строк выдачи (дата, magnet, название, размер, сиды/пиры) и
// нормализация русских дат «09 Июл 26».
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
	directRutorDefaultID = "direct_rutor"
	directRutorLabel     = "Rutor"
	directRutorTracker   = "Rutor"
)

var (
	directRutorRowRE     = regexp.MustCompile(`(?i)<tr class="(?:gai|tum)">`)
	directRutorDateRE    = regexp.MustCompile(`(?is)<td>\s*([^<]+?)\s*</td>\s*<td[^>]*>\s*<a class="downgif"`)
	directRutorTitleRE   = regexp.MustCompile(`(?is)<a href="/torrent/[^"]+"\s*>([^<]+)</a>`)
	directRutorMagnetRE  = regexp.MustCompile(`(?i)href="(magnet:\?xt=[^"]+)"`)
	directRutorSizeRE    = regexp.MustCompile(`(?is)<td align="right">\s*([^<]+?)\s*</td>`)
	directRutorSeedersRE = regexp.MustCompile(`(?is)<span class="green">[^<]*<img[^>]*>&nbsp;([0-9]+)</span>`)
)

// directRutorClient ищет раздачи через гостевую поисковую выдачу rutor
// (/search/0/0/000/0/<query>): magnet-ссылки присутствуют прямо в строках.
type directRutorClient struct {
	directBase
}

func newDirectRutorClient(baseURL, id string, httpClient *http.Client) Searcher {
	if strings.TrimSpace(id) == "" {
		id = directRutorDefaultID
	}
	return &directRutorClient{directBase: newDirectBase(baseURL, id, directRutorTracker, httpClient)}
}

// Search implements Searcher. Пустая выдача — успешный пустой результат.
func (c *directRutorClient) Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("%s: пустой поисковый запрос", directRutorLabel)
	}
	if c.baseURL == "" {
		return nil, fmt.Errorf("%s: base_url не задан", directRutorLabel)
	}
	searchURL := c.baseURL + "/search/0/0/000/0/" + url.PathEscape(query)
	body, err := directGet(ctx, c.http, directRutorLabel, searchURL, map[string]string{
		"Accept":  "text/html,application/xhtml+xml",
		"Referer": c.baseURL + "/",
	})
	if err != nil {
		return nil, err
	}
	page := directDecodePage(body)
	chunks := directRutorRowRE.Split(page, -1)
	out := make([]Result, 0, len(chunks))
	seen := make(map[string]bool, len(chunks))
	for _, row := range chunks[1:] {
		if !strings.Contains(strings.ToLower(row), "magnet:?xt=urn:") {
			continue
		}
		title := directCleanText(directFirstGroup(directRutorTitleRE, row, 1))
		magnet := html.UnescapeString(strings.TrimSpace(directFirstGroup(directRutorMagnetRE, row, 1)))
		if title == "" || magnet == "" {
			continue
		}
		hash := strings.ToLower(infoHashFromMagnet(magnet))
		if hash == "" || !validInfoHash(hash) || isZeroInfoHash(hash) {
			continue
		}
		if seen[hash] {
			continue
		}
		seen[hash] = true
		sizeRaw := directCleanText(directFirstGroup(directRutorSizeRE, row, 1))
		dateRaw := directCleanText(directFirstGroup(directRutorDateRE, row, 1))
		seeders := directAtoi(directFirstGroup(directRutorSeedersRE, row, 1))
		out = append(out, Result{
			Title:       title,
			MagnetURI:   magnet,
			InfoHash:    hash,
			SizeBytes:   directParseSizeBytes(sizeRaw),
			Seeders:     seeders,
			Tracker:     directRutorTracker,
			Category:    "",
			PublishDate: directParseTrackerDate(dateRaw),
		})
		if len(out) >= directMaxResults {
			break
		}
	}
	return out, nil
}
