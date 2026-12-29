// Package kitsu implements the Kitsu JSON:API public metadata provider for the
// anime/dorama catalog segment. It supports a kids-safe mode: the provider
// requests the "kids" category and enforces a fail-closed age-rating allowlist
// (cards without a rating are dropped when the allowlist is configured).
package kitsu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

var htmlTagPattern = regexp.MustCompile(`(?s)<[^>]*>`)

// cleanSynopsis strips HTML markup/entities from the Kitsu synopsis.
func cleanSynopsis(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	stripped := htmlTagPattern.ReplaceAllString(raw, " ")
	return strings.Join(strings.Fields(html.UnescapeString(stripped)), " ")
}

const (
	providerID        = "kitsu"
	defaultCategory   = "doramas"
	defaultMediaType  = "dorama"
	defaultShelfTitle = "Аниме"
	defaultLimit      = 20
	maxLimit          = 20
	// homeLimit is capped at Kitsu's maximum page size of 20 (larger values
	// are rejected live with HTTP 400 "Limit exceeds maximum page size of 20").
	homeLimit     = 20
	kidsCategory  = "kids"
	acceptJSONAPI = "application/vnd.api+json"
	userAgent     = "OmniCinema-Hub/1.0"
	// maxBodyBytes bounds the decoded JSON:API response (4 MiB).
	maxBodyBytes = 4 << 20
)

// Options configures a Kitsu provider instance. Zero values fall back to the
// doramas defaults matching the manifest provider id "kitsu".
type Options struct {
	ID             string
	Category       string
	MediaType      string
	ShelfTitle     string
	AllowedRatings []string
}

// Client is a Kitsu JSON:API client implementing catalog.Provider and
// catalog.HomeProvider.
type Client struct {
	baseURL        string
	id             string
	category       string
	mediaType      string
	shelfTitle     string
	allowedRatings map[string]bool
	filterRatings  bool
	http           *http.Client
}

var (
	_ catalog.Provider     = (*Client)(nil)
	_ catalog.HomeProvider = (*Client)(nil)
)

// New creates a Kitsu client. baseURL comes from the manifest and is required;
// when it is empty Search and Home return "Kitsu: base_url не задан".
func New(baseURL string, opts Options, httpClient *http.Client) *Client {
	opts.ID = strings.TrimSpace(opts.ID)
	if opts.ID == "" {
		opts.ID = providerID
	}
	opts.Category = strings.TrimSpace(opts.Category)
	if opts.Category == "" {
		opts.Category = defaultCategory
	}
	opts.MediaType = strings.TrimSpace(opts.MediaType)
	if opts.MediaType == "" {
		opts.MediaType = defaultMediaType
	}
	opts.ShelfTitle = strings.TrimSpace(opts.ShelfTitle)
	if opts.ShelfTitle == "" {
		opts.ShelfTitle = defaultShelfTitle
	}
	allowed := make(map[string]bool, len(opts.AllowedRatings))
	for _, rating := range opts.AllowedRatings {
		if normalized := catalog.NormalizeRating(rating); normalized != "" {
			allowed[normalized] = true
		}
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{
		baseURL:        strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		id:             opts.ID,
		category:       opts.Category,
		mediaType:      opts.MediaType,
		shelfTitle:     opts.ShelfTitle,
		allowedRatings: allowed,
		filterRatings:  len(opts.AllowedRatings) > 0,
		http:           httpClient,
	}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string { return []string{c.category} }

// useKidsCategory reports whether requests should ask Kitsu for the "kids"
// category: either the provider serves the kids segment or an age-rating
// allowlist is configured.
func (c *Client) useKidsCategory() bool {
	return c.category == kidsCategory || c.filterRatings
}

type apiResponse struct {
	Data []anime `json:"data"`
}

type anime struct {
	ID         string `json:"id"`
	Attributes struct {
		CanonicalTitle string            `json:"canonicalTitle"`
		Titles         map[string]string `json:"titles"`
		AverageRating  string            `json:"averageRating"`
		AgeRating      string            `json:"ageRating"`
		StartDate      string            `json:"startDate"`
		Subtype        string            `json:"subtype"`
		Status         string            `json:"status"`
		Synopsis       string            `json:"synopsis"`
		PosterImage    struct {
			Medium   string `json:"medium"`
			Large    string `json:"large"`
			Original string `json:"original"`
		} `json:"posterImage"`
		CoverImage struct {
			Large string `json:"large"`
		} `json:"coverImage"`
	} `json:"attributes"`
}

// Search implements catalog.Provider via
// GET {base}/anime?filter[text]=…&page[limit]=… (plus the kids category filter
// when the provider is kids-scoped or rating-filtered).
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("Kitsu: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, errors.New("Kitsu: base_url не задан")
	}
	pageSize := limit
	if pageSize <= 0 || pageSize > maxLimit {
		pageSize = defaultLimit
	}

	params := url.Values{}
	params.Set("filter[text]", query)
	params.Set("page[limit]", strconv.Itoa(pageSize))
	if c.useKidsCategory() {
		params.Set("filter[categories]", kidsCategory)
	}
	payload, err := c.fetch(ctx, params)
	if err != nil {
		return nil, err
	}
	return c.toCards(payload.Data, pageSize), nil
}

// Home implements catalog.HomeProvider. For the kids-scoped provider (or when
// an age-rating allowlist is set) it requests the top-rated "kids" category;
// for the regular provider it requests the top-rated anime shelf.
func (c *Client) Home(ctx context.Context, category string) ([]catalog.Shelf, error) {
	category = strings.TrimSpace(category)
	if category != "" && category != c.category {
		return nil, nil
	}
	if c.baseURL == "" {
		return nil, errors.New("Kitsu: base_url не задан")
	}

	params := url.Values{}
	params.Set("sort", "-averageRating")
	params.Set("page[limit]", strconv.Itoa(homeLimit))
	if c.useKidsCategory() {
		params.Set("filter[categories]", kidsCategory)
	}
	payload, err := c.fetch(ctx, params)
	if err != nil {
		return nil, err
	}
	cards := c.toCards(payload.Data, homeLimit)
	if len(cards) == 0 {
		return nil, nil
	}
	return []catalog.Shelf{{ID: c.category, Title: c.shelfTitle, Items: cards}}, nil
}

func (c *Client) fetch(ctx context.Context, params url.Values) (*apiResponse, error) {
	target := c.baseURL + "/anime?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("Kitsu: не удалось создать запрос: %w", err)
	}
	req.Header.Set("Accept", acceptJSONAPI)
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Kitsu: запрос не выполнен: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, fmt.Errorf("Kitsu: HTTP %d: превышен лимит запросов", resp.StatusCode)
		}
		return nil, fmt.Errorf("Kitsu: ошибка HTTP %d", resp.StatusCode)
	}
	body, err := readLimitedBody(resp.Body, maxBodyBytes)
	if err != nil {
		return nil, fmt.Errorf("Kitsu: не удалось прочитать ответ: %w", err)
	}
	var payload apiResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("Kitsu: некорректный JSON в ответе: %w", err)
	}
	return &payload, nil
}

func (c *Client) toCards(items []anime, limit int) []catalog.MediaCard {
	cards := make([]catalog.MediaCard, 0, len(items))
	for _, item := range items {
		card, ok := c.toCard(item)
		if !ok {
			continue
		}
		cards = append(cards, card)
		if limit > 0 && len(cards) >= limit {
			break
		}
	}
	return cards
}

func (c *Client) toCard(item anime) (catalog.MediaCard, bool) {
	id := strings.TrimSpace(item.ID)
	if id == "" {
		return catalog.MediaCard{}, false
	}
	ageRating := strings.TrimSpace(item.Attributes.AgeRating)
	if c.filterRatings && !c.allowedRatings[catalog.NormalizeRating(ageRating)] {
		// Fail-closed: unknown or non-allowlisted ratings are dropped.
		return catalog.MediaCard{}, false
	}
	titles := item.Attributes.Titles
	title := firstNonEmpty(item.Attributes.CanonicalTitle, titles["en"], titles["ja_jp"])
	if title == "" {
		return catalog.MediaCard{}, false
	}
	rating := 0.0
	if parsed, err := strconv.ParseFloat(strings.TrimSpace(item.Attributes.AverageRating), 64); err == nil && parsed > 0 && parsed <= 100 {
		rating = parsed / 10
	}
	return catalog.MediaCard{
		ID:            "kitsu:" + id,
		MediaType:     c.mediaType,
		Category:      c.category,
		Title:         title,
		OriginalTitle: firstNonEmpty(titles["en"], titles["ja_jp"]),
		Year:          parseYear(item.Attributes.StartDate),
		Rating:        rating,
		RatingSource:  "kitsu",
		PosterURL: firstHTTPURL(
			item.Attributes.PosterImage.Large,
			item.Attributes.PosterImage.Medium,
			item.Attributes.PosterImage.Original,
		),
		Overview:  cleanSynopsis(item.Attributes.Synopsis),
		AgeRating: ageRating,
	}, true
}

func readLimitedBody(r io.Reader, maxBytes int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("ответ превышает лимит %d байт", maxBytes)
	}
	return body, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func firstHTTPURL(values ...string) string {
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			return trimmed
		}
	}
	return ""
}

func parseYear(date string) int {
	date = strings.TrimSpace(date)
	if len(date) < 4 {
		return 0
	}
	year, err := strconv.Atoi(date[:4])
	if err != nil || year <= 0 {
		return 0
	}
	return year
}
