// Package poiskkino implements a metadata provider backed by the public
// PoiskKino API (Kinopoisk-compatible catalog, https://api.poiskkino.dev/v1.4).
// Endpoints come from the manifest; API keys come from environment-backed
// configuration and are never hardcoded. Multiple keys are rotated on
// 401/403/429/limit errors with a sticky successful key, and responses are
// cached in memory for 24 hours.
package poiskkino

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
	"sync"
	"time"
	"unicode/utf8"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/transport"
)

const (
	defaultID         = "poiskkino"
	defaultLimit      = 20
	maxLimit          = 50
	maxResponseBytes  = 8 << 20
	cacheTTL          = 24 * time.Hour
	maxCacheEntries   = 512
	maxOverviewRunes  = 1200
	maxGenres         = 8
	providerUserAgent = "OmniCinema-Hub/1.0"
)

// ErrNotFound is returned by GetByID when the PoiskKino API answers 404.
var ErrNotFound = errors.New("poiskkino: запись не найдена")

var (
	reIMDBID   = regexp.MustCompile(`^tt\d{5,12}$`)
	reHTMLTags = regexp.MustCompile(`<[^>]+>`)
)

// Options configures the PoiskKino provider. BaseURL and Keys normally come
// from the manifest and environment variables respectively.
type Options struct {
	ID         string
	BaseURL    string
	Keys       []string
	HTTPClient *http.Client
}

// Client is a catalog.Provider backed by the PoiskKino API.
type Client struct {
	id      string
	baseURL string
	http    *http.Client
	keys    []string
	now     func() time.Time

	keyMu  sync.Mutex
	sticky int

	cacheMu sync.Mutex
	cache   map[string]cacheEntry
}

type cacheEntry struct {
	cards   []catalog.MediaCard
	expires time.Time
}

var (
	_ catalog.Provider     = (*Client)(nil)
	_ catalog.HomeProvider = (*Client)(nil)
)

// New creates the provider. When opts.Keys is empty Search returns an explicit
// configuration error; the Hub simply does not register the provider in that
// case.
func New(opts Options) *Client {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = defaultID
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	keys := make([]string, 0, len(opts.Keys))
	seen := map[string]bool{}
	for _, raw := range opts.Keys {
		key := strings.TrimSpace(raw)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		keys = append(keys, key)
	}
	return &Client{
		id:      id,
		baseURL: strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/"),
		http:    httpClient,
		keys:    keys,
		now:     time.Now,
		cache:   make(map[string]cacheEntry),
	}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider. PoiskKino covers movies and series;
// the provider is not advertised for Kids (age filtering stays fail-closed in
// the catalog service, and cards without ageRating are rejected there).
func (c *Client) Categories() []string { return []string{"movies", "series"} }

type searchResponse struct {
	Docs  []doc `json:"docs"`
	Total int   `json:"total"`
	Limit int   `json:"limit"`
	Page  int   `json:"page"`
	Pages int   `json:"pages"`
}

type doc struct {
	ID               int    `json:"id"`
	Name             string `json:"name"`
	AlternativeName  string `json:"alternativeName"`
	EnName           string `json:"enName"`
	Type             string `json:"type"`
	Year             int    `json:"year"`
	Description      string `json:"description"`
	ShortDescription string `json:"shortDescription"`
	IsSeries         bool   `json:"isSeries"`
	AgeRating        int    `json:"ageRating"`
	RatingMpaa       string `json:"ratingMpaa"`
	Rating           struct {
		KP   float64 `json:"kp"`
		IMDB float64 `json:"imdb"`
		TMDB float64 `json:"tmdb"`
	} `json:"rating"`
	ExternalID struct {
		IMDB string `json:"imdb"`
		TMDB int    `json:"tmdb"`
		KPHD string `json:"kpHD"`
	} `json:"externalId"`
	Poster struct {
		URL        string `json:"url"`
		PreviewURL string `json:"previewUrl"`
	} `json:"poster"`
	Backdrop struct {
		URL        string `json:"url"`
		PreviewURL string `json:"previewUrl"`
	} `json:"backdrop"`
	Genres []struct {
		Name string `json:"name"`
	} `json:"genres"`
	Names []struct {
		Name     string  `json:"name"`
		Language *string `json:"language"`
		Type     string  `json:"type"`
	} `json:"names"`
	ReleaseYears []struct {
		Start *int `json:"start"`
		End   *int `json:"end"`
	} `json:"releaseYears"`
}

// Search implements catalog.Provider via GET /movie/search?query=….
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("poiskkino: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, errors.New("poiskkino: base_url не задан")
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	cacheKey := "search:" + strings.ToLower(query) + ":" + strconv.Itoa(limit)
	if cards, ok := c.cacheGet(cacheKey); ok {
		return cloneCards(cards), nil
	}
	params := url.Values{
		"query": {query},
		"limit": {strconv.Itoa(limit)},
		"page":  {"1"},
	}
	var payload searchResponse
	if err := c.doJSON(ctx, "/movie/search", params, &payload); err != nil {
		return nil, err
	}
	cards := make([]catalog.MediaCard, 0, len(payload.Docs))
	for _, item := range payload.Docs {
		card, ok := c.toCard(item)
		if !ok {
			continue
		}
		cards = append(cards, card)
		if len(cards) >= limit {
			break
		}
	}
	c.cachePut(cacheKey, cards)
	return cloneCards(cards), nil
}

// GetByID fetches a single title via GET /movie/{id}. It is used for exact
// lookups by Kinopoisk/PoiskKino id and by live integration tests.
func (c *Client) GetByID(ctx context.Context, id int) (catalog.MediaCard, error) {
	if id <= 0 {
		return catalog.MediaCard{}, errors.New("poiskkino: некорректный id")
	}
	if c.baseURL == "" {
		return catalog.MediaCard{}, errors.New("poiskkino: base_url не задан")
	}
	cacheKey := "id:" + strconv.Itoa(id)
	if cards, ok := c.cacheGet(cacheKey); ok && len(cards) > 0 {
		return cards[0], nil
	}
	var item doc
	if err := c.doJSON(ctx, "/movie/"+strconv.Itoa(id), nil, &item); err != nil {
		return catalog.MediaCard{}, err
	}
	card, ok := c.toCard(item)
	if !ok {
		return catalog.MediaCard{}, fmt.Errorf("poiskkino: некорректная карточка id=%d", id)
	}
	c.cachePut(cacheKey, []catalog.MediaCard{card})
	return card, nil
}

// Home implements catalog.HomeProvider. PoiskKino is a search provider; it does
// not contribute home shelves.
func (c *Client) Home(ctx context.Context, category string) ([]catalog.Shelf, error) {
	return nil, nil
}

func (c *Client) doJSON(ctx context.Context, path string, params url.Values, dest any) error {
	if len(c.keys) == 0 {
		return errors.New("poiskkino: не задан API-ключ")
	}
	endpoint := c.baseURL + path
	if len(params) > 0 {
		endpoint += "?" + params.Encode()
	}
	c.keyMu.Lock()
	start := c.sticky % len(c.keys)
	c.keyMu.Unlock()
	var lastErr error
	for attempt := 0; attempt < len(c.keys); attempt++ {
		index := (start + attempt) % len(c.keys)
		key := c.keys[index]
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return errors.New("poiskkino: некорректный запрос")
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", providerUserAgent)
		req.Header.Set("X-API-KEY", key)
		resp, err := c.http.Do(req)
		if err != nil {
			return fmt.Errorf("poiskkino: запрос не выполнен: %w", transport.SafeNetworkError(err, key))
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
		_ = resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("poiskkino: чтение ответа: %w", readErr)
		}
		if isKeyFailure(resp.StatusCode, body) {
			lastErr = fmt.Errorf("poiskkino: HTTP %d (ключ #%d): %s", resp.StatusCode, index+1, truncateText(string(body), 120))
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}
		if resp.StatusCode == http.StatusNotFound {
			return ErrNotFound
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("poiskkino: ошибка HTTP %d: %s", resp.StatusCode, truncateText(string(body), 160))
		}
		if err := json.Unmarshal(body, dest); err != nil {
			return fmt.Errorf("poiskkino: некорректный JSON: %w", err)
		}
		c.keyMu.Lock()
		c.sticky = index
		c.keyMu.Unlock()
		return nil
	}
	if lastErr != nil {
		return fmt.Errorf("poiskkino: API-ключи исчерпаны: %w", lastErr)
	}
	return errors.New("poiskkino: не удалось выполнить запрос")
}

func isKeyFailure(status int, body []byte) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusTooManyRequests:
		return true
	}
	text := strings.ToLower(string(body))
	for _, marker := range []string{
		"request limit", "daily request limit", "too many requests",
		"превышен лимит", "unauthorized", "invalid token", "некорректный токен",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func (c *Client) toCard(item doc) (catalog.MediaCard, bool) {
	if item.ID <= 0 {
		return catalog.MediaCard{}, false
	}
	title := strings.TrimSpace(html.UnescapeString(item.Name))
	if title == "" {
		title = strings.TrimSpace(html.UnescapeString(item.AlternativeName))
	}
	if title == "" {
		return catalog.MediaCard{}, false
	}
	mediaType, category := classifyDoc(item)
	year := item.Year
	if year <= 0 {
		for _, span := range item.ReleaseYears {
			if span.Start != nil && *span.Start > 0 && (year == 0 || *span.Start < year) {
				year = *span.Start
			}
		}
	}
	originalTitle := strings.TrimSpace(html.UnescapeString(firstNonEmpty(item.AlternativeName, item.EnName)))
	if originalTitle == "" {
		originalTitle = originalFromNames(item.Names)
	}
	if strings.EqualFold(originalTitle, title) {
		originalTitle = ""
	}
	card := catalog.MediaCard{
		ID:            "poiskkino:" + strconv.Itoa(item.ID),
		MediaType:     mediaType,
		Category:      category,
		Title:         title,
		OriginalTitle: originalTitle,
		Year:          year,
		PosterURL:     firstHTTPURL(item.Poster.URL, item.Poster.PreviewURL),
		BackdropURL:   firstHTTPURL(item.Backdrop.URL, item.Backdrop.PreviewURL),
		Overview:      cleanText(firstNonEmpty(item.Description, item.ShortDescription)),
		Genres:        docGenres(item.Genres),
		AgeRating:     ageRating(item.AgeRating),
	}
	if item.Rating.KP > 0 {
		card.Rating = item.Rating.KP
		card.RatingKP = item.Rating.KP
		card.RatingSource = "kp"
	} else if item.Rating.IMDB > 0 {
		card.Rating = item.Rating.IMDB
		card.RatingSource = "imdb"
	}
	if imdb := strings.TrimSpace(item.ExternalID.IMDB); reIMDBID.MatchString(imdb) {
		value := imdb
		card.IMDBID = &value
	}
	if item.ExternalID.TMDB > 0 {
		value := item.ExternalID.TMDB
		card.TMDBID = &value
	}
	// PoiskKino ids are Kinopoisk ids.
	kp := item.ID
	card.KPID = &kp
	return card, true
}

func classifyDoc(item doc) (mediaType, category string) {
	switch strings.ToLower(strings.TrimSpace(item.Type)) {
	case "tv-series", "animated-series", "anime":
		return "series", "series"
	case "movie", "cartoon":
		return "movie", "movies"
	}
	if item.IsSeries {
		return "series", "series"
	}
	return "movie", "movies"
}

func originalFromNames(names []struct {
	Name     string  `json:"name"`
	Language *string `json:"language"`
	Type     string  `json:"type"`
}) string {
	for _, candidate := range names {
		language := ""
		if candidate.Language != nil {
			language = strings.ToUpper(strings.TrimSpace(*candidate.Language))
		}
		if language == "EN" && strings.TrimSpace(candidate.Name) != "" {
			return strings.TrimSpace(html.UnescapeString(candidate.Name))
		}
	}
	for _, candidate := range names {
		if strings.Contains(strings.ToLower(candidate.Type), "original") && strings.TrimSpace(candidate.Name) != "" {
			return strings.TrimSpace(html.UnescapeString(candidate.Name))
		}
	}
	return ""
}

func docGenres(values []struct {
	Name string `json:"name"`
}) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		name := strings.TrimSpace(value.Name)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, name)
		if len(out) >= maxGenres {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func ageRating(value int) string {
	if value <= 0 {
		return ""
	}
	return strconv.Itoa(value) + "+"
}

func cleanText(raw string) string {
	text := html.UnescapeString(reHTMLTags.ReplaceAllString(raw, " "))
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || strings.EqualFold(text, "N/A") {
		return ""
	}
	if utf8.RuneCountInString(text) <= maxOverviewRunes {
		return text
	}
	runes := []rune(text)
	cut := string(runes[:maxOverviewRunes-1])
	if lastSpace := strings.LastIndex(cut, " "); lastSpace > maxOverviewRunes/2 {
		cut = cut[:lastSpace]
	}
	return strings.TrimSpace(cut) + "…"
}

func truncateText(raw string, limit int) string {
	trimmed := strings.Join(strings.Fields(raw), " ")
	if len(trimmed) <= limit {
		return trimmed
	}
	return trimmed[:limit] + "…"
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
		if candidate := strings.TrimSpace(value); isHTTPURL(candidate) {
			return candidate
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

func (c *Client) cacheGet(key string) ([]catalog.MediaCard, bool) {
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	entry, ok := c.cache[key]
	if !ok {
		return nil, false
	}
	if !c.now().Before(entry.expires) {
		delete(c.cache, key)
		return nil, false
	}
	return entry.cards, true
}

func (c *Client) cachePut(key string, cards []catalog.MediaCard) {
	copied := make([]catalog.MediaCard, len(cards))
	copy(copied, cards)
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	if len(c.cache) >= maxCacheEntries {
		now := c.now()
		for existing, entry := range c.cache {
			if !now.Before(entry.expires) {
				delete(c.cache, existing)
			}
		}
		for existing := range c.cache {
			if len(c.cache) < maxCacheEntries {
				break
			}
			delete(c.cache, existing)
		}
	}
	c.cache[key] = cacheEntry{cards: copied, expires: c.now().Add(cacheTTL)}
}

func cloneCards(cards []catalog.MediaCard) []catalog.MediaCard {
	if cards == nil {
		return nil
	}
	out := make([]catalog.MediaCard, len(cards))
	copy(out, cards)
	return out
}
