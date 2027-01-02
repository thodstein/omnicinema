// Package wikimedia implements the Wikimedia Commons video metadata provider
// (public domain / CC-licensed documentaries and clips). Card ids are
// "wikimedia:<page title>" (for example "wikimedia:File:Example.webm").
// Search uses the Commons MediaWiki API generator=search and home shelves use
// generator=categorymembers over manifest-configured collections. Transient
// "cirrussearch-too-busy-error" / 429 / 5xx responses are retried once.
package wikimedia

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/transport"
	"github.com/thodstein/omnicinema/backend/internal/videocards"
)

const (
	defaultID         = "wikimedia"
	defaultShelfTitle = "Викисклад"
	category          = "movies"
	mediaType         = "movie"
	userAgent         = "OmniCinema/0.4 (https://github.com/thodstein/omnicinema)"
	maxBodyBytes      = 8 << 20
	homeLimit         = videocards.HomeLimit
	thumbWidth        = "800"
)

var (
	transientCodes = map[string]bool{
		"cirrussearch-too-busy-error":          true,
		"ratelimited":                          true,
		"internal_api_error_DBQueryError":      true,
		"internal_api_error_DBConnectionError": true,
	}
	reFileExt  = regexp.MustCompile(`(?i)\.(webm|ogv|ogm|ogg|mp4|m4v|mov|mpg|mpeg|avi)\s*$`)
	reHTMLTags = regexp.MustCompile(`(?is)<[^>]*>`)
)

// Options configures the Wikimedia Commons metadata provider. base_url,
// query, shelf_title, source_url_template and collections come from the
// manifest entry (base_url is the Commons host, e.g. https://commons.wikimedia.org).
type Options struct {
	ID                string
	BaseURL           string
	Query             string
	ShelfTitle        string
	SourceURLTemplate string
	Collections       []string
	HTTPClient        *http.Client
}

// Provider is a catalog.Provider backed by the Wikimedia Commons API.
type Provider struct {
	id          string
	apiURL      string
	wikiBase    string
	shelfTitle  string
	sourceTmpl  string
	collections []string
	http        *http.Client
	retryDelay  time.Duration
}

var (
	_ catalog.Provider     = (*Provider)(nil)
	_ catalog.HomeProvider = (*Provider)(nil)
)

// New creates the Wikimedia Commons metadata provider.
func New(opts Options) *Provider {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = defaultID
	}
	shelfTitle := strings.TrimSpace(opts.ShelfTitle)
	if shelfTitle == "" {
		shelfTitle = defaultShelfTitle
	}
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	apiURL, wikiBase := apiEndpoints(base)
	collections := make([]string, 0, len(opts.Collections))
	for _, collection := range opts.Collections {
		if trimmed := strings.TrimSpace(collection); trimmed != "" {
			collections = append(collections, trimmed)
		}
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 20 * time.Second}
	}
	return &Provider{
		id:          id,
		apiURL:      apiURL,
		wikiBase:    wikiBase,
		shelfTitle:  shelfTitle,
		sourceTmpl:  strings.TrimSpace(opts.SourceURLTemplate),
		collections: collections,
		http:        httpClient,
		retryDelay:  350 * time.Millisecond,
	}
}

func apiEndpoints(base string) (apiURL, wikiBase string) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return "", ""
	}
	lower := strings.ToLower(base)
	if strings.HasSuffix(lower, "/w/api.php") {
		return base, base[:len(base)-len("/w/api.php")]
	}
	return base + "/w/api.php", base
}

// ID implements catalog.Provider.
func (p *Provider) ID() string { return p.id }

// Categories implements catalog.Provider. Wikimedia Commons is UGC and never
// registered for the kids profile.
func (p *Provider) Categories() []string { return []string{category} }

type apiPage struct {
	PageID    int            `json:"pageid"`
	Title     string         `json:"title"`
	Index     int            `json:"index"`
	VideoInfo []apiVideoInfo `json:"videoinfo"`
}

type apiVideoInfo struct {
	URL            string              `json:"url"`
	DescriptionURL string              `json:"descriptionurl"`
	ThumbURL       string              `json:"thumburl"`
	ExtMetadata    map[string]extField `json:"extmetadata"`
}

type extField struct {
	Value json.RawMessage `json:"value"`
}

// Search implements catalog.Provider via generator=search over the File
// namespace restricted to videos.
func (p *Provider) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("wikimedia: пустой поисковый запрос")
	}
	if p.apiURL == "" {
		return nil, errors.New("wikimedia: base_url не задан в манифесте")
	}
	limit = videocards.NormalizeLimit(limit)
	params := url.Values{}
	params.Set("action", "query")
	params.Set("format", "json")
	params.Set("formatversion", "2")
	params.Set("generator", "search")
	params.Set("gsrsearch", "filetype:video "+query)
	params.Set("gsrnamespace", "6")
	params.Set("gsrlimit", strconv.Itoa(limit))
	params.Set("prop", "videoinfo")
	params.Set("viprop", "url|derivatives|extmetadata")
	params.Set("viurlwidth", thumbWidth)
	pages, err := p.queryPages(ctx, params)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(pages, func(i, j int) bool {
		a, b := pages[i].Index, pages[j].Index
		if a == 0 || b == 0 {
			return false
		}
		return a < b
	})
	return p.cardsFromPages(pages, limit), nil
}

// Home implements catalog.HomeProvider using generator=categorymembers for
// the manifest-configured collections. Without collections the shelf is
// skipped.
func (p *Provider) Home(ctx context.Context, categoryFilter string) ([]catalog.Shelf, error) {
	if categoryFilter != "" && categoryFilter != category {
		return nil, nil
	}
	if p.apiURL == "" {
		return nil, errors.New("wikimedia: base_url не задан в манифесте")
	}
	if len(p.collections) == 0 {
		return nil, nil
	}
	cards := make([]catalog.MediaCard, 0, homeLimit)
	seen := make(map[string]bool, homeLimit)
	var firstErr error
	successes := 0
	for _, collection := range p.collections {
		if len(cards) >= homeLimit {
			break
		}
		gcmTitle := strings.TrimSpace(collection)
		if gcmTitle == "" {
			continue
		}
		if !strings.HasPrefix(strings.ToLower(gcmTitle), "category:") {
			gcmTitle = "Category:" + gcmTitle
		}
		params := url.Values{}
		params.Set("action", "query")
		params.Set("format", "json")
		params.Set("formatversion", "2")
		params.Set("generator", "categorymembers")
		params.Set("gcmtitle", gcmTitle)
		params.Set("gcmtype", "file")
		params.Set("gcmlimit", strconv.Itoa(homeLimit))
		params.Set("prop", "videoinfo")
		params.Set("viprop", "url|derivatives|extmetadata")
		params.Set("viurlwidth", thumbWidth)
		pages, err := p.queryPages(ctx, params)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		successes++
		for _, card := range p.cardsFromPages(pages, homeLimit) {
			if len(cards) >= homeLimit {
				break
			}
			if seen[card.ID] {
				continue
			}
			seen[card.ID] = true
			cards = append(cards, card)
		}
	}
	if len(cards) == 0 {
		if successes == 0 && firstErr != nil {
			return nil, firstErr
		}
		return nil, nil
	}
	return []catalog.Shelf{{ID: p.id, Title: p.shelfTitle, Items: cards}}, nil
}

func (p *Provider) queryPages(ctx context.Context, params url.Values) ([]apiPage, error) {
	endpoint := p.apiURL + "?" + params.Encode()
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			if err := sleepContext(ctx, p.retryDelay); err != nil {
				return nil, lastErr
			}
		}
		pages, retryable, err := p.queryOnce(ctx, endpoint)
		if err == nil {
			return pages, nil
		}
		lastErr = err
		if !retryable || ctx.Err() != nil {
			break
		}
	}
	if lastErr == nil {
		lastErr = errors.New("wikimedia: запрос не выполнен")
	}
	return nil, lastErr
}

func (p *Provider) queryOnce(ctx context.Context, endpoint string) ([]apiPage, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, false, errors.New("wikimedia: некорректный запрос")
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := p.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, false, fmt.Errorf("wikimedia: запрос прерван: %w", transport.SafeNetworkError(err))
		}
		return nil, true, fmt.Errorf("wikimedia: запрос: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		return nil, retryable, fmt.Errorf("wikimedia: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, false, fmt.Errorf("wikimedia: чтение ответа: %w", err)
	}
	if len(body) > maxBodyBytes {
		return nil, false, errors.New("wikimedia: ответ слишком большой")
	}
	return decodePages(body)
}

func decodePages(body []byte) ([]apiPage, bool, error) {
	body = bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF})
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, false, errors.New("wikimedia: пустой ответ API")
	}
	var payload struct {
		Error *struct {
			Code string `json:"code"`
			Info string `json:"info"`
		} `json:"error"`
		Query struct {
			Pages []apiPage `json:"pages"`
		} `json:"query"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, false, fmt.Errorf("wikimedia: некорректный JSON: %w", err)
	}
	if payload.Error != nil {
		code := strings.TrimSpace(payload.Error.Code)
		if transientCodes[code] {
			return nil, true, fmt.Errorf("wikimedia: API временно недоступен (%s)", code)
		}
		if code == "" {
			code = "unknown"
		}
		return nil, false, fmt.Errorf("wikimedia: ошибка API (%s)", code)
	}
	return payload.Query.Pages, false, nil
}

func (p *Provider) cardsFromPages(pages []apiPage, limit int) []catalog.MediaCard {
	cards := make([]catalog.MediaCard, 0, limit)
	seen := make(map[string]bool, len(pages))
	for _, page := range pages {
		if len(cards) >= limit {
			break
		}
		title := strings.TrimSpace(page.Title)
		if title == "" || len(page.VideoInfo) == 0 {
			continue
		}
		info := page.VideoInfo[0]
		id := "wikimedia:" + title
		if seen[id] {
			continue
		}
		displayTitle, originalTitle := pageTitles(title, info.ExtMetadata)
		if displayTitle == "" {
			continue
		}
		thumb := strings.TrimSpace(info.ThumbURL)
		if !videocards.IsHTTPURL(thumb) {
			thumb = ""
		}
		year := 0
		if rawDate := extText(info.ExtMetadata, "DateTimeOriginal", "DateTime"); rawDate != "" {
			year = videocards.ExtractYear(rawDate)
		}
		if year == 0 {
			year = videocards.ExtractYear(displayTitle)
		}
		seen[id] = true
		cards = append(cards, catalog.MediaCard{
			ID:            id,
			MediaType:     mediaType,
			Category:      category,
			Title:         displayTitle,
			OriginalTitle: originalTitle,
			Year:          year,
			PosterURL:     thumb,
			BackdropURL:   thumb,
			Overview:      videocards.CleanOverview(extText(info.ExtMetadata, "ImageDescription")),
			SourceURL:     p.pageSourceURL(title, info.DescriptionURL),
		})
	}
	return cards
}

func (p *Provider) pageSourceURL(title, descriptionURL string) string {
	if candidate := strings.TrimSpace(descriptionURL); videocards.IsHTTPURL(candidate) {
		return candidate
	}
	slug := wikiTitleSlug(title)
	if p.sourceTmpl != "" {
		candidate := videocards.RenderTemplate(p.sourceTmpl, map[string]string{"video_id": slug})
		if videocards.IsHTTPURL(candidate) {
			return candidate
		}
	}
	if p.wikiBase != "" {
		return p.wikiBase + "/wiki/" + slug
	}
	return ""
}

func wikiTitleSlug(title string) string {
	slug := strings.ReplaceAll(strings.TrimSpace(title), " ", "_")
	return url.PathEscape(slug)
}

func pageTitles(pageTitle string, meta map[string]extField) (display, original string) {
	raw := strings.TrimSpace(pageTitle)
	raw = strings.TrimPrefix(raw, "File:")
	raw = strings.TrimPrefix(raw, "Файл:")
	base := strings.ReplaceAll(raw, "_", " ")
	base = strings.TrimSpace(reFileExt.ReplaceAllString(base, ""))
	base = strings.Join(strings.Fields(base), " ")
	display = cleanMetaText(extText(meta, "ObjectName"))
	if display == "" {
		display = base
	}
	if base != "" && base != display {
		original = base
	}
	return display, original
}

func cleanMetaText(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	stripped := reHTMLTags.ReplaceAllString(raw, " ")
	return strings.Join(strings.Fields(html.UnescapeString(stripped)), " ")
}

func extText(meta map[string]extField, keys ...string) string {
	for _, key := range keys {
		field, ok := meta[key]
		if !ok {
			continue
		}
		raw := strings.TrimSpace(string(field.Value))
		if raw == "" || raw == "null" {
			continue
		}
		if raw[0] == '"' {
			var value string
			if json.Unmarshal(field.Value, &value) != nil {
				continue
			}
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				return trimmed
			}
			continue
		}
		value := strings.Trim(raw, `"`)
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return nil
		}
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
