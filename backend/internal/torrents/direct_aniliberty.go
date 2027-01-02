// Адаптировано из trinity-aml/jacred-go (GPL-3.0), cron/aniliberty/aniliberty.go:
// JSON-разбор раздач AniLiberty (/api/v1/anime/torrents) и метаданных релиза;
// поиск выполняется через /api/v1/app/search/releases и
// /api/v1/anime/torrents/release/{id}.
// Оригинал: https://github.com/trinity-aml/jacred-go (GPL-3.0).
package torrents

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const (
	directAnilibertyDefaultID     = "direct_aniliberty"
	directAnilibertyLabel         = "AniLiberty"
	directAnilibertyTracker       = "AniLiberty"
	directAnilibertyReleaseLimit  = 6
	directAnilibertyTorrentsLimit = 50
)

// directAnilibertyClient — прямой поиск по публичному API AniLiberty.
type directAnilibertyClient struct {
	directBase
}

func newDirectAnilibertyClient(baseURL, id string, httpClient *http.Client) Searcher {
	if strings.TrimSpace(id) == "" {
		id = directAnilibertyDefaultID
	}
	return &directAnilibertyClient{directBase: newDirectBase(baseURL, id, directAnilibertyTracker, httpClient)}
}

type directAnilibertyValue struct {
	Value string `json:"value"`
}

type directAnilibertyName struct {
	Main    string `json:"main"`
	English string `json:"english"`
}

type directAnilibertyRelease struct {
	ID     int                    `json:"id"`
	Type   *directAnilibertyValue `json:"type"`
	Year   int                    `json:"year"`
	Name   *directAnilibertyName  `json:"name"`
	Alias  string                 `json:"alias"`
	Season *directAnilibertyValue `json:"season"`
}

type directAnilibertyTorrent struct {
	ID        int64                    `json:"id"`
	Hash      string                   `json:"hash"`
	Size      int64                    `json:"size"`
	Type      *directAnilibertyValue   `json:"type"`
	Label     string                   `json:"label"`
	Magnet    string                   `json:"magnet"`
	Seeders   int                      `json:"seeders"`
	Leechers  int                      `json:"leechers"`
	Quality   *directAnilibertyValue   `json:"quality"`
	CreatedAt string                   `json:"created_at"`
	UpdatedAt string                   `json:"updated_at"`
	Release   *directAnilibertyRelease `json:"release"`
}

// Search implements Searcher: находит релизы по названию и забирает их
// раздачи (magnet, сиды, размер — в ответе API).
func (c *directAnilibertyClient) Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("%s: пустой поисковый запрос", directAnilibertyLabel)
	}
	if c.baseURL == "" {
		return nil, fmt.Errorf("%s: base_url не задан", directAnilibertyLabel)
	}
	headers := map[string]string{
		"Accept":  "application/json",
		"Referer": c.baseURL + "/",
	}
	searchURL := c.baseURL + "/api/v1/app/search/releases?query=" + url.QueryEscape(query)
	searchBody, err := directGet(ctx, c.http, directAnilibertyLabel, searchURL, headers)
	if err != nil {
		return nil, err
	}
	var releases []directAnilibertyRelease
	if err := json.Unmarshal(searchBody, &releases); err != nil {
		return nil, fmt.Errorf("%s: %w", directAnilibertyLabel, err)
	}
	if len(releases) == 0 {
		return []Result{}, nil
	}
	if len(releases) > directAnilibertyReleaseLimit {
		releases = releases[:directAnilibertyReleaseLimit]
	}
	perRelease := make([][]Result, len(releases))
	releaseErrs := make([]error, len(releases))
	directParallel(ctx, len(releases), directDetailConcurrency, func(ctx context.Context, i int) {
		items, fetchErr := c.fetchReleaseTorrents(ctx, releases[i], headers)
		if fetchErr != nil {
			releaseErrs[i] = fetchErr
			return
		}
		perRelease[i] = items
	})
	out := make([]Result, 0, len(releases)*2)
	seen := make(map[string]bool)
	errCount := 0
	for i := range releases {
		if releaseErrs[i] != nil {
			errCount++
			continue
		}
		for _, res := range perRelease[i] {
			if seen[res.InfoHash] {
				continue
			}
			seen[res.InfoHash] = true
			out = append(out, res)
			if len(out) >= directMaxResults {
				return out, nil
			}
		}
	}
	if len(out) == 0 && errCount > 0 {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s: %w", directAnilibertyLabel, ctx.Err())
		}
		return nil, fmt.Errorf("%s: не удалось получить раздачи релизов (ошибок: %d)", directAnilibertyLabel, errCount)
	}
	return out, nil
}

func (c *directAnilibertyClient) fetchReleaseTorrents(ctx context.Context, release directAnilibertyRelease, headers map[string]string) ([]Result, error) {
	if release.ID <= 0 {
		return nil, fmt.Errorf("%s: некорректный id релиза", directAnilibertyLabel)
	}
	apiURL := c.baseURL + "/api/v1/anime/torrents/release/" + strconv.Itoa(release.ID)
	body, err := directGet(ctx, c.http, directAnilibertyLabel, apiURL, headers)
	if err != nil {
		return nil, err
	}
	var torrents []directAnilibertyTorrent
	if err := json.Unmarshal(body, &torrents); err != nil {
		return nil, fmt.Errorf("%s: %w", directAnilibertyLabel, err)
	}
	out := make([]Result, 0, len(torrents))
	for _, item := range torrents {
		res, ok := directAnilibertyResult(release, item)
		if !ok {
			continue
		}
		out = append(out, res)
		if len(out) >= directAnilibertyTorrentsLimit {
			break
		}
	}
	return out, nil
}

func directAnilibertyResult(release directAnilibertyRelease, item directAnilibertyTorrent) (Result, bool) {
	hash := strings.ToLower(strings.TrimSpace(item.Hash))
	magnet := strings.TrimSpace(item.Magnet)
	magnetHash := strings.ToLower(infoHashFromMagnet(magnet))
	if validInfoHash(magnetHash) && !isZeroInfoHash(magnetHash) {
		if hash == "" {
			hash = magnetHash
		}
	} else {
		magnet = ""
	}
	if !validInfoHash(hash) || isZeroInfoHash(hash) {
		return Result{}, false
	}
	if magnet == "" {
		magnet = magnetFromHash(hash)
	}
	title := directCleanText(item.Label)
	if title == "" {
		title = directAnilibertyFallbackTitle(release, item)
	}
	if title == "" {
		return Result{}, false
	}
	category := directAnilibertyCategory(directAnilibertyReleaseType(release, item))
	size := item.Size
	if size <= 0 {
		size = directMagnetXLLength(magnet)
	}
	if size < 0 {
		size = 0
	}
	seeders := item.Seeders
	if seeders < 0 {
		seeders = 0
	}
	publishDate := directParseTrackerDate(item.CreatedAt)
	if publishDate == "" {
		publishDate = directParseTrackerDate(item.UpdatedAt)
	}
	return Result{
		Title:       title,
		MagnetURI:   magnet,
		InfoHash:    hash,
		SizeBytes:   size,
		Seeders:     seeders,
		Tracker:     directAnilibertyTracker,
		Category:    category,
		PublishDate: publishDate,
	}, true
}

func directAnilibertyFallbackTitle(release directAnilibertyRelease, item directAnilibertyTorrent) string {
	name := ""
	if item.Release != nil && item.Release.Name != nil {
		name = strings.TrimSpace(item.Release.Name.Main)
		if name == "" {
			name = strings.TrimSpace(item.Release.Name.English)
		}
	}
	if name == "" && release.Name != nil {
		name = strings.TrimSpace(release.Name.Main)
		if name == "" {
			name = strings.TrimSpace(release.Name.English)
		}
	}
	if name == "" {
		return ""
	}
	parts := []string{name}
	if item.Type != nil && strings.TrimSpace(item.Type.Value) != "" {
		parts = append(parts, strings.TrimSpace(item.Type.Value))
	}
	if item.Quality != nil && strings.TrimSpace(item.Quality.Value) != "" {
		parts = append(parts, strings.TrimSpace(item.Quality.Value))
	}
	return strings.Join(parts, " ")
}

func directAnilibertyReleaseType(release directAnilibertyRelease, item directAnilibertyTorrent) string {
	if item.Release != nil && item.Release.Type != nil && strings.TrimSpace(item.Release.Type.Value) != "" {
		return item.Release.Type.Value
	}
	if release.Type != nil {
		return release.Type.Value
	}
	return ""
}

func directAnilibertyCategory(releaseType string) string {
	switch strings.ToUpper(strings.TrimSpace(releaseType)) {
	case "MOVIE":
		return "Movies"
	case "TV", "WEB":
		return "TV"
	case "DORAMA":
		return "Dorama"
	case "OVA", "ONA", "SPECIAL":
		return "Anime"
	default:
		return ""
	}
}
