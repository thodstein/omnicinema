// Package anilist implements the AniList GraphQL public metadata provider for
// the anime/dorama catalog segment. AniList requires no API key; requests are
// POSTed as GraphQL queries and adult titles are excluded and filtered out.
package anilist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

var htmlTagPattern = regexp.MustCompile(`(?s)<[^>]*>`)

// cleanDescription strips HTML markup/entities from AniList descriptions.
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
	providerID        = "anilist"
	defaultCategory   = "doramas"
	defaultMediaType  = "dorama"
	defaultShelfTitle = "Аниме"
	defaultLimit      = 20
	maxLimit          = 50
	homeLimit         = 20
	userAgent         = "OmniCinema-Hub/1.0"
	// maxBodyBytes bounds the GraphQL response body (4 MiB).
	maxBodyBytes = 4 << 20

	mediaSelection = `id idMal title { romaji english native } seasonYear averageScore episodes format status coverImage { large } siteUrl isAdult description genres`
	searchQuery    = `query ($search: String, $perPage: Int) { Page(page: 1, perPage: $perPage) { media(search: $search, type: ANIME, isAdult: false) { ` + mediaSelection + ` } } }`
	homeQuery      = `query ($perPage: Int) { Page(page: 1, perPage: $perPage) { media(type: ANIME, isAdult: false, sort: [POPULARITY_DESC]) { ` + mediaSelection + ` } } }`
)

// Options configures an AniList provider instance. Zero values fall back to
// the doramas defaults matching the manifest provider id "anilist".
type Options struct {
	ID         string
	Category   string
	MediaType  string
	ShelfTitle string
}

// Client is an AniList GraphQL client implementing catalog.Provider and
// catalog.HomeProvider.
type Client struct {
	baseURL    string
	id         string
	category   string
	mediaType  string
	shelfTitle string
	http       *http.Client
}

var (
	_ catalog.Provider     = (*Client)(nil)
	_ catalog.HomeProvider = (*Client)(nil)
)

// New creates an AniList client. baseURL comes from the manifest and is
// required; when it is empty Search and Home return "AniList: base_url не задан".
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
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{
		baseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		id:         opts.ID,
		category:   opts.Category,
		mediaType:  opts.MediaType,
		shelfTitle: opts.ShelfTitle,
		http:       httpClient,
	}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string { return []string{c.category} }

type gqlRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

type gqlResponse struct {
	Data struct {
		Page struct {
			Media []media `json:"media"`
		} `json:"Page"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

type media struct {
	ID    int `json:"id"`
	Title struct {
		Romaji  string `json:"romaji"`
		English string `json:"english"`
		Native  string `json:"native"`
	} `json:"title"`
	SeasonYear   int `json:"seasonYear"`
	AverageScore int `json:"averageScore"`
	CoverImage   struct {
		Large string `json:"large"`
	} `json:"coverImage"`
	SiteURL     string   `json:"siteUrl"`
	IsAdult     bool     `json:"isAdult"`
	Description string   `json:"description"`
	Genres      []string `json:"genres"`
}

// Search implements catalog.Provider via a GraphQL media search restricted to
// non-adult ANIME titles.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("AniList: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, errors.New("AniList: base_url не задан")
	}
	perPage := limit
	if perPage <= 0 {
		perPage = defaultLimit
	} else if perPage > maxLimit {
		perPage = maxLimit
	}

	payload, err := c.query(ctx, searchQuery, map[string]any{
		"search":  query,
		"perPage": perPage,
	})
	if err != nil {
		return nil, err
	}
	return c.toCards(payload.Data.Page.Media, perPage), nil
}

// Home implements catalog.HomeProvider with a popularity-ordered shelf of
// non-adult ANIME titles.
func (c *Client) Home(ctx context.Context, category string) ([]catalog.Shelf, error) {
	category = strings.TrimSpace(category)
	if category != "" && category != c.category {
		return nil, nil
	}
	if c.baseURL == "" {
		return nil, errors.New("AniList: base_url не задан")
	}

	payload, err := c.query(ctx, homeQuery, map[string]any{"perPage": homeLimit})
	if err != nil {
		return nil, err
	}
	cards := c.toCards(payload.Data.Page.Media, homeLimit)
	if len(cards) == 0 {
		return nil, nil
	}
	return []catalog.Shelf{{ID: c.category, Title: c.shelfTitle, Items: cards}}, nil
}

func (c *Client) query(ctx context.Context, queryText string, variables map[string]any) (*gqlResponse, error) {
	body, err := json.Marshal(gqlRequest{Query: queryText, Variables: variables})
	if err != nil {
		return nil, fmt.Errorf("AniList: не удалось сформировать запрос: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("AniList: не удалось создать запрос: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("AniList: запрос не выполнен: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, fmt.Errorf("AniList: HTTP %d: превышен лимит запросов", resp.StatusCode)
		}
		return nil, fmt.Errorf("AniList: ошибка HTTP %d", resp.StatusCode)
	}
	raw, err := readLimitedBody(resp.Body, maxBodyBytes)
	if err != nil {
		return nil, fmt.Errorf("AniList: не удалось прочитать ответ: %w", err)
	}
	var payload gqlResponse
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("AniList: некорректный JSON в ответе: %w", err)
	}
	if len(payload.Errors) > 0 {
		messages := make([]string, 0, len(payload.Errors))
		for _, item := range payload.Errors {
			if message := strings.TrimSpace(item.Message); message != "" {
				messages = append(messages, message)
			}
		}
		if len(messages) == 0 {
			messages = append(messages, "неизвестная ошибка GraphQL")
		}
		return nil, fmt.Errorf("AniList: ошибка GraphQL: %s", strings.Join(messages, "; "))
	}
	return &payload, nil
}

func (c *Client) toCards(items []media, limit int) []catalog.MediaCard {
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

func (c *Client) toCard(item media) (catalog.MediaCard, bool) {
	if item.IsAdult || item.ID <= 0 {
		return catalog.MediaCard{}, false
	}
	title := firstNonEmpty(item.Title.English, item.Title.Romaji, item.Title.Native)
	if title == "" {
		return catalog.MediaCard{}, false
	}
	year := item.SeasonYear
	if year < 0 {
		year = 0
	}
	rating := 0.0
	if item.AverageScore > 0 && item.AverageScore <= 100 {
		rating = float64(item.AverageScore) / 10
	}
	card := catalog.MediaCard{
		ID:            "anilist:" + strconv.Itoa(item.ID),
		MediaType:     c.mediaType,
		Category:      c.category,
		Title:         title,
		OriginalTitle: firstNonEmpty(item.Title.Native, item.Title.Romaji),
		Year:          year,
		Rating:        rating,
		RatingSource:  "anilist",
		PosterURL:     httpURL(item.CoverImage.Large),
		SourceURL:     httpURL(item.SiteURL),
		Overview:      cleanDescription(item.Description),
		Genres:        cleanGenres(item.Genres),
		// AgeRating stays empty: AniList has no age-rating field and this
		// provider is not used for the kids profile.
	}
	return card, true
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

func httpURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return trimmed
	}
	return ""
}
