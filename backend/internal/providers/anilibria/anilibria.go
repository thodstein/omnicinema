// Package anilibria implements the AniLibria.TOP metadata provider (anime
// search and catalog shelves) used by the doramas/anime segment. All endpoint
// addresses come from the manifest (base_url); no external domains are
// hardcoded here.
package anilibria

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

var htmlTagPattern = regexp.MustCompile(`(?s)<[^>]*>`)

// cleanDescription strips HTML markup/entities from AniLibria descriptions.
func cleanDescription(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	stripped := htmlTagPattern.ReplaceAllString(raw, " ")
	return strings.Join(strings.Fields(html.UnescapeString(stripped)), " ")
}

func cleanGenres(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

const (
	anilibriaBodyLimit        = 4 << 20
	anilibriaDefaultLimit     = 20
	anilibriaMaxLimit         = 50
	anilibriaCatalogPageLimit = 24
)

// Options configures an AniLibria provider instance.
type Options struct {
	Category       string
	MediaType      string
	ShelfTitle     string
	AllowedRatings []string
	Genre          string
}

// Client implements catalog.Provider and catalog.HomeProvider for AniLibria.
type Client struct {
	baseURL        string
	base           *url.URL
	id             string
	category       string
	mediaType      string
	shelfTitle     string
	allowedRatings map[string]bool
	genre          string
	http           *http.Client
}

var (
	_ catalog.Provider     = (*Client)(nil)
	_ catalog.HomeProvider = (*Client)(nil)
)

// New creates an AniLibria provider. baseURL is the manifest base_url
// (e.g. https://anilibria.top) and is required for network calls.
func New(baseURL, id string, opts Options, httpClient *http.Client) *Client {
	if strings.TrimSpace(id) == "" {
		id = "anilibria"
	}
	if strings.TrimSpace(opts.Category) == "" {
		opts.Category = "doramas"
	}
	if strings.TrimSpace(opts.MediaType) == "" {
		opts.MediaType = "dorama"
	}
	if strings.TrimSpace(opts.ShelfTitle) == "" {
		opts.ShelfTitle = "Аниме"
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	var parsed *url.URL
	if baseURL != "" {
		if candidate, err := url.Parse(baseURL); err == nil {
			parsed = candidate
		}
	}
	allowed := make(map[string]bool, len(opts.AllowedRatings))
	for _, rating := range opts.AllowedRatings {
		normalized := strings.ToUpper(strings.TrimSpace(rating))
		if normalized != "" {
			allowed[normalized] = true
		}
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{
		baseURL:        baseURL,
		base:           parsed,
		id:             strings.TrimSpace(id),
		category:       strings.TrimSpace(opts.Category),
		mediaType:      strings.TrimSpace(opts.MediaType),
		shelfTitle:     strings.TrimSpace(opts.ShelfTitle),
		allowedRatings: allowed,
		genre:          strings.TrimSpace(opts.Genre),
		http:           httpClient,
	}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string {
	if c.category == "" {
		return nil
	}
	return []string{c.category}
}

type apiName struct {
	Main        string `json:"main"`
	English     string `json:"english"`
	Alternative string `json:"alternative"`
}

type apiAgeRating struct {
	Value   string `json:"value"`
	Label   string `json:"label"`
	IsAdult bool   `json:"is_adult"`
}

type apiRelease struct {
	ID          int             `json:"id"`
	Year        int             `json:"year"`
	Alias       string          `json:"alias"`
	Name        apiName         `json:"name"`
	AgeRating   apiAgeRating    `json:"age_rating"`
	Description flexText        `json:"description"`
	Genres      flexGenres      `json:"genres"`
	Poster      json.RawMessage `json:"poster"`
	Posters     json.RawMessage `json:"posters"`
}

// flexText tolerantly decodes text fields that AniLibria returns either as a
// JSON string or as an array of strings; unexpected shapes are ignored.
type flexText string

func (t *flexText) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*t = ""
		return nil
	}
	switch trimmed[0] {
	case '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			*t = flexText(s)
		}
	case '[':
		var list []string
		if err := json.Unmarshal(trimmed, &list); err == nil {
			*t = flexText(strings.Join(list, " "))
		}
	}
	return nil
}

// flexGenres accepts an array of genre names, an array of objects with a name
// or a single delimited string; malformed entries are skipped.
type flexGenres []string

func (g *flexGenres) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*g = nil
		return nil
	}
	switch trimmed[0] {
	case '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return nil
		}
		*g = splitGenreString(s)
	case '[':
		var raw []json.RawMessage
		if err := json.Unmarshal(trimmed, &raw); err != nil {
			return nil
		}
		out := make([]string, 0, len(raw))
		for _, entry := range raw {
			entry = bytes.TrimSpace(entry)
			if len(entry) == 0 {
				continue
			}
			switch entry[0] {
			case '"':
				var s string
				if json.Unmarshal(entry, &s) == nil {
					out = append(out, s)
				}
			case '{':
				var obj map[string]any
				if json.Unmarshal(entry, &obj) != nil {
					continue
				}
				for _, key := range []string{"name", "title", "description"} {
					if value, ok := obj[key].(string); ok && strings.TrimSpace(value) != "" {
						out = append(out, value)
						break
					}
				}
			}
		}
		*g = out
	}
	return nil
}

func splitGenreString(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' })
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// Search implements catalog.Provider via GET /api/v1/app/search/releases.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	if c.baseURL == "" {
		return nil, fmt.Errorf("AniLibria: base_url не задан")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("AniLibria: пустой поисковый запрос")
	}
	if limit <= 0 {
		limit = anilibriaDefaultLimit
	}
	if limit > anilibriaMaxLimit {
		limit = anilibriaMaxLimit
	}
	params := url.Values{}
	params.Set("query", query)
	releases, err := c.fetchReleases(ctx, c.baseURL+"/api/v1/app/search/releases?"+params.Encode())
	if err != nil {
		return nil, err
	}
	cards := make([]catalog.MediaCard, 0, len(releases))
	for _, release := range releases {
		card, ok := c.releaseToCard(release)
		if !ok {
			continue
		}
		cards = append(cards, card)
		if len(cards) >= limit {
			break
		}
	}
	return cards, nil
}

// Home implements catalog.HomeProvider via GET /api/v1/anime/catalog/releases.
func (c *Client) Home(ctx context.Context, category string) ([]catalog.Shelf, error) {
	category = strings.TrimSpace(category)
	if category != "" && category != c.category {
		return nil, nil
	}
	if c.baseURL == "" {
		return nil, fmt.Errorf("AniLibria: base_url не задан")
	}
	params := url.Values{}
	params.Set("page", "1")
	params.Set("limit", strconv.Itoa(anilibriaCatalogPageLimit))
	if c.genre != "" {
		params.Set("f[genres]", c.genre)
	}
	releases, err := c.fetchReleases(ctx, c.baseURL+"/api/v1/anime/catalog/releases?"+params.Encode())
	if err != nil {
		return nil, err
	}
	cards := make([]catalog.MediaCard, 0, len(releases))
	for _, release := range releases {
		card, ok := c.releaseToCard(release)
		if !ok {
			continue
		}
		cards = append(cards, card)
		if len(cards) >= anilibriaCatalogPageLimit {
			break
		}
	}
	if len(cards) == 0 {
		return nil, nil
	}
	return []catalog.Shelf{{ID: c.category, Title: c.shelfTitle, Items: cards}}, nil
}

func (c *Client) fetchReleases(ctx context.Context, endpoint string) ([]apiRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("AniLibria: запрос: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("AniLibria: запрос: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, anilibriaStatusError(resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, anilibriaBodyLimit))
	if err != nil {
		return nil, fmt.Errorf("AniLibria: чтение ответа: %w", err)
	}
	return decodeReleases(body)
}

func anilibriaStatusError(status int) error {
	switch {
	case status == http.StatusTooManyRequests:
		return fmt.Errorf("AniLibria: превышен лимит запросов (HTTP 429)")
	case status == http.StatusNotFound:
		return fmt.Errorf("AniLibria: не найдено (HTTP 404)")
	case status >= 500:
		return fmt.Errorf("AniLibria: сервер недоступен (HTTP %d)", status)
	default:
		return fmt.Errorf("AniLibria: HTTP %d", status)
	}
}

// decodeReleases accepts both the search array response and catalog/site
// envelopes ({"data": [...]}, {"content": [...]}, {"items": [...]}).
func decodeReleases(body []byte) ([]apiRelease, error) {
	body = bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF})
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return nil, fmt.Errorf("AniLibria: пустой ответ")
	}
	switch body[0] {
	case '[':
		var list []apiRelease
		if err := json.Unmarshal(body, &list); err != nil {
			return nil, fmt.Errorf("AniLibria: разбор ответа: %w", err)
		}
		return list, nil
	case '{':
		var envelope struct {
			Data    []apiRelease `json:"data"`
			Content []apiRelease `json:"content"`
			Items   []apiRelease `json:"items"`
			Results []apiRelease `json:"results"`
		}
		if err := json.Unmarshal(body, &envelope); err != nil {
			return nil, fmt.Errorf("AniLibria: разбор ответа: %w", err)
		}
		switch {
		case envelope.Data != nil:
			return envelope.Data, nil
		case envelope.Content != nil:
			return envelope.Content, nil
		case envelope.Items != nil:
			return envelope.Items, nil
		case envelope.Results != nil:
			return envelope.Results, nil
		default:
			return nil, nil
		}
	default:
		return nil, fmt.Errorf("AniLibria: неожиданный формат ответа")
	}
}

func (c *Client) releaseToCard(release apiRelease) (catalog.MediaCard, bool) {
	if release.ID <= 0 {
		return catalog.MediaCard{}, false
	}
	title := firstNonEmpty(release.Name.Main, release.Name.English, release.Alias)
	if title == "" {
		return catalog.MediaCard{}, false
	}
	ageRating := strings.TrimSpace(release.AgeRating.Label)
	if release.AgeRating.IsAdult {
		// Adult releases must never slip through a kids white-list under a
		// softer label.
		ageRating = "18+"
	}
	if len(c.allowedRatings) > 0 {
		normalized := strings.ToUpper(ageRating)
		if normalized == "" || !c.allowedRatings[normalized] {
			return catalog.MediaCard{}, false
		}
	}
	card := catalog.MediaCard{
		ID:            "anilibria:" + strconv.Itoa(release.ID),
		MediaType:     c.mediaType,
		Category:      c.category,
		Title:         title,
		OriginalTitle: strings.TrimSpace(release.Name.English),
		Year:          release.Year,
		AgeRating:     ageRating,
		PosterURL:     c.posterURL(release),
		Overview:      cleanDescription(string(release.Description)),
		Genres:        cleanGenres([]string(release.Genres)),
	}
	if alias := strings.TrimSpace(release.Alias); alias != "" {
		card.SourceURL = c.baseURL + "/anime/releases/release/" + url.PathEscape(alias)
	}
	return card, true
}

func (c *Client) posterURL(release apiRelease) string {
	candidates := make([]string, 0, 8)
	collectPosterCandidates(release.Posters, &candidates)
	collectPosterCandidates(release.Poster, &candidates)
	for _, candidate := range candidates {
		if resolved := c.absoluteHTTPURL(candidate); resolved != "" {
			return resolved
		}
	}
	return ""
}

func collectPosterCandidates(raw json.RawMessage, out *[]string) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return
	}
	var value any
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return
	}
	collectPosterValue(value, out)
}

func collectPosterValue(value any, out *[]string) {
	switch typed := value.(type) {
	case string:
		if trimmed := strings.TrimSpace(typed); trimmed != "" {
			*out = append(*out, trimmed)
		}
	case map[string]any:
		for _, key := range []string{"original", "medium", "large", "src", "preview", "url", "image", "thumbnail", "optimized", "poster"} {
			if child, ok := typed[key]; ok {
				collectPosterValue(child, out)
			}
		}
	case []any:
		for _, child := range typed {
			collectPosterValue(child, out)
		}
	}
}

func (c *Client) absoluteHTTPURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return raw
	}
	if strings.HasPrefix(raw, "//") {
		scheme := "https"
		if c.base != nil && c.base.Scheme != "" {
			scheme = c.base.Scheme
		}
		raw = scheme + ":" + raw
	}
	if c.base == nil {
		return ""
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	resolved := c.base.ResolveReference(ref)
	if resolved.Host == "" || (resolved.Scheme != "http" && resolved.Scheme != "https") {
		return ""
	}
	return resolved.String()
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
