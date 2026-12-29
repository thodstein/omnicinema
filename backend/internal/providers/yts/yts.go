// Package yts implements a key-free movie metadata provider backed by the
// public YTS JSON API (list_movies endpoint). The API base URL comes from the
// manifest (no hardcoded domains). The same adapter serves the standard
// movies category and the kids catalog when configured with an allowlist of
// age ratings and an optional genre.
package yts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

const (
	defaultLimit = 20
	maxLimit     = 50
	homeLimit    = 24
	userAgent    = "OmniCinema-Hub/1.0"
)

// Options configures a YTS provider instance. ID, Category and MediaType have
// sensible defaults ("yts", "movies", "movie"); AllowedRatings enables
// fail-closed age-rating filtering (used by the kids profile).
type Options struct {
	ID             string
	Category       string
	MediaType      string
	AllowedRatings []string
	Genre          string
	SortBy         string
	ShelfTitle     string
}

// Client is a YTS catalog provider.
type Client struct {
	baseURL        string
	http           *http.Client
	id             string
	category       string
	mediaType      string
	allowedRatings map[string]struct{}
	ratingFilter   bool
	genre          string
	sortBy         string
	shelfTitle     string
}

var (
	_ catalog.Provider     = (*Client)(nil)
	_ catalog.HomeProvider = (*Client)(nil)
)

// New creates a YTS provider. baseURL is required and must come from the
// manifest; requests fail with "YTS: base_url не задан" when it is empty.
func New(baseURL string, opts Options, httpClient *http.Client) *Client {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = "yts"
	}
	category := strings.TrimSpace(opts.Category)
	if category == "" {
		category = "movies"
	}
	mediaType := strings.TrimSpace(opts.MediaType)
	if mediaType == "" {
		mediaType = "movie"
	}
	shelfTitle := strings.TrimSpace(opts.ShelfTitle)
	if shelfTitle == "" {
		if category == "kids" {
			shelfTitle = "Детям YTS"
		} else {
			shelfTitle = "Фильмы YTS"
		}
	}
	ratingFilter := len(opts.AllowedRatings) > 0
	var allowed map[string]struct{}
	if ratingFilter {
		allowed = make(map[string]struct{}, len(opts.AllowedRatings))
		for _, rating := range opts.AllowedRatings {
			if normalized := normalizeRating(rating); normalized != "" {
				allowed[normalized] = struct{}{}
			}
		}
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{
		baseURL:        strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		http:           httpClient,
		id:             id,
		category:       category,
		mediaType:      mediaType,
		allowedRatings: allowed,
		ratingFilter:   ratingFilter,
		genre:          strings.TrimSpace(opts.Genre),
		sortBy:         strings.TrimSpace(opts.SortBy),
		shelfTitle:     shelfTitle,
	}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string { return []string{c.category} }

type listResponse struct {
	Status        string `json:"status"`
	StatusMessage string `json:"status_message"`
	Data          struct {
		MovieCount int     `json:"movie_count"`
		Movies     []movie `json:"movies"`
	} `json:"data"`
}

type movie struct {
	ID               int       `json:"id"`
	IMDBCode         string    `json:"imdb_code"`
	Title            string    `json:"title"`
	Year             int       `json:"year"`
	Rating           float64   `json:"rating"`
	MPARating        string    `json:"mpa_rating"`
	Synopsis         string    `json:"synopsis"`
	Genres           []string  `json:"genres"`
	SmallCoverImage  string    `json:"small_cover_image"`
	MediumCoverImage string    `json:"medium_cover_image"`
	LargeCoverImage  string    `json:"large_cover_image"`
	Torrents         []torrent `json:"torrents"`
}

type torrent struct {
	Hash      string `json:"hash"`
	Quality   string `json:"quality"`
	Type      string `json:"type"`
	Seeds     int    `json:"seeds"`
	Peers     int    `json:"peers"`
	SizeBytes int64  `json:"size_bytes"`
}

// Search implements catalog.Provider via GET /list_movies.json?query_term=….
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("YTS: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, errors.New("YTS: base_url не задан")
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	params := url.Values{}
	params.Set("query_term", query)
	params.Set("limit", strconv.Itoa(limit))
	params.Set("page", "1")
	if c.sortBy != "" {
		params.Set("sort_by", c.sortBy)
	}
	payload, err := c.fetch(ctx, params)
	if err != nil {
		return nil, err
	}
	cards := make([]catalog.MediaCard, 0, len(payload.Data.Movies))
	for _, item := range payload.Data.Movies {
		card, ok := c.toCard(item)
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

// Home implements catalog.HomeProvider: one shelf of top-rated movies for the
// provider category (optionally narrowed by genre and age ratings).
func (c *Client) Home(ctx context.Context, category string) ([]catalog.Shelf, error) {
	category = strings.TrimSpace(category)
	if category != "" && category != c.category {
		return nil, nil
	}
	if c.baseURL == "" {
		return nil, errors.New("YTS: base_url не задан")
	}
	params := url.Values{}
	params.Set("limit", strconv.Itoa(homeLimit))
	params.Set("page", "1")
	params.Set("sort_by", "rating")
	if c.genre != "" {
		params.Set("genre", c.genre)
	}
	payload, err := c.fetch(ctx, params)
	if err != nil {
		return nil, err
	}
	cards := make([]catalog.MediaCard, 0, len(payload.Data.Movies))
	for _, item := range payload.Data.Movies {
		card, ok := c.toCard(item)
		if !ok {
			continue
		}
		cards = append(cards, card)
		if len(cards) >= homeLimit {
			break
		}
	}
	if len(cards) == 0 {
		return nil, nil
	}
	return []catalog.Shelf{{ID: c.category, Title: c.shelfTitle, Items: cards}}, nil
}

func (c *Client) fetch(ctx context.Context, params url.Values) (*listResponse, error) {
	endpoint := c.baseURL + "/list_movies.json?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("YTS: не удалось создать запрос: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("YTS: запрос: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, errors.New("YTS: HTTP 429: превышен лимит запросов")
		}
		return nil, fmt.Errorf("YTS: ошибка HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("YTS: чтение ответа: %w", err)
	}
	var payload listResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("YTS: некорректный JSON: %w", err)
	}
	if payload.Status != "" && !strings.EqualFold(payload.Status, "ok") {
		if message := strings.TrimSpace(payload.StatusMessage); message != "" {
			return nil, fmt.Errorf("YTS: статус ответа %q: %s", payload.Status, message)
		}
		return nil, fmt.Errorf("YTS: статус ответа %q", payload.Status)
	}
	return &payload, nil
}

func (c *Client) toCard(item movie) (catalog.MediaCard, bool) {
	if item.ID <= 0 {
		return catalog.MediaCard{}, false
	}
	title := strings.TrimSpace(item.Title)
	if title == "" {
		return catalog.MediaCard{}, false
	}
	ageRating := normalizeRating(item.MPARating)
	if c.ratingFilter {
		if ageRating == "" {
			return catalog.MediaCard{}, false
		}
		if _, ok := c.allowedRatings[ageRating]; !ok {
			return catalog.MediaCard{}, false
		}
	}
	card := catalog.MediaCard{
		ID:            "yts:" + strconv.Itoa(item.ID),
		MediaType:     c.mediaType,
		Category:      c.category,
		Title:         title,
		OriginalTitle: title,
		Year:          item.Year,
		Rating:        item.Rating,
		RatingSource:  "yts",
		PosterURL:     pickPoster(item),
		AgeRating:     ageRating,
		Overview:      strings.TrimSpace(item.Synopsis),
		Genres:        cleanGenres(item.Genres),
	}
	if imdb := strings.TrimSpace(item.IMDBCode); imdb != "" {
		card.IMDBID = &imdb
	}
	return card, true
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

func normalizeRating(raw string) string {
	return strings.ToUpper(strings.TrimSpace(raw))
}

func pickPoster(item movie) string {
	for _, candidate := range []string{item.MediumCoverImage, item.LargeCoverImage, item.SmallCoverImage} {
		if isHTTPURL(candidate) {
			return strings.TrimSpace(candidate)
		}
	}
	return ""
}

func isHTTPURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}
