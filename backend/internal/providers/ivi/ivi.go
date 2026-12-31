// Package ivi implements a key-free metadata provider backed by the public IVI
// mobile API (https://api.ivi.ru). The base URL comes from the manifest.
// Search returns films (kind=1) and series compilations (kind=2) with ratings,
// posters, age restrictions and genre names (resolved through the IVI genre
// dictionary and cached together with responses).
package ivi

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
	defaultID         = "ivi"
	defaultLimit      = 20
	maxLimit          = 50
	maxResponseBytes  = 8 << 20
	cacheTTL          = time.Hour
	maxCacheEntries   = 256
	maxOverviewRunes  = 1200
	maxGenres         = 8
	providerUserAgent = "OmniCinema-Hub/1.0"
	appVersion        = "870"
)

var (
	reHTMLTags   = regexp.MustCompile(`<[^>]+>`)
	reWhitespace = regexp.MustCompile(`\s+`)
)

// Options configures the IVI provider. BaseURL comes from the manifest.
type Options struct {
	ID         string
	BaseURL    string
	HTTPClient *http.Client
}

// Client is a catalog.Provider backed by the IVI mobile API.
type Client struct {
	id      string
	baseURL string
	http    *http.Client
	now     func() time.Time

	cacheMu sync.Mutex
	cache   map[string]cacheEntry

	genresMu      sync.Mutex
	genres        map[int]string
	genresExpires time.Time
}

type cacheEntry struct {
	cards   []catalog.MediaCard
	expires time.Time
}

var (
	_ catalog.Provider     = (*Client)(nil)
	_ catalog.HomeProvider = (*Client)(nil)
)

// New creates the IVI metadata provider.
func New(opts Options) *Client {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = defaultID
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{
		id:      id,
		baseURL: strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/"),
		http:    httpClient,
		now:     time.Now,
		cache:   make(map[string]cacheEntry),
	}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider. IVI serves movies and series; the
// provider is not advertised for Kids, and every card carries the IVI restrict
// label (6+/12+/16+/18+) so the catalog allowlist stays fail-closed.
func (c *Client) Categories() []string { return []string{"movies", "series"} }

type searchResponse struct {
	Result []item `json:"result"`
}

type poster struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

type flexFloat float64

func (v *flexFloat) UnmarshalJSON(data []byte) error {
	raw := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if raw == "" || raw == "null" {
		*v = 0
		return nil
	}
	number, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		*v = 0
		return nil
	}
	*v = flexFloat(number)
	return nil
}

type item struct {
	ID                 int       `json:"id"`
	Kind               int       `json:"kind"`
	ObjectType         string    `json:"object_type"`
	Title              string    `json:"title"`
	OrigTitle          string    `json:"orig_title"`
	InternationalTitle string    `json:"international_title"`
	Year               int       `json:"year"`
	Years              []int     `json:"years"`
	KPID               int       `json:"kp_id"`
	KPRating           flexFloat `json:"kp_rating"`
	IMDBRating         flexFloat `json:"imdb_rating"`
	IVIRating          flexFloat `json:"ivi_rating_10"`
	Restrict           int       `json:"restrict"`
	Description        string    `json:"description"`
	Synopsis           string    `json:"synopsis"`
	ShortDescription   string    `json:"short_description"`
	Posters            []poster  `json:"posters"`
	Genres             []int     `json:"genres"`
	DrmOnly            bool      `json:"drm_only"`
	ContentPaidTypes   []string  `json:"content_paid_types"`
}

type categoryEntry struct {
	ID     int    `json:"id"`
	Title  string `json:"title"`
	Genres []struct {
		ID    int    `json:"id"`
		Title string `json:"title"`
	} `json:"genres"`
}

// Search implements catalog.Provider via GET /mobileapi/search/v7/.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("ivi: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, errors.New("ivi: base_url не задан")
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

	genresCh := make(chan map[int]string, 1)
	go func() { genresCh <- c.genreTitles(ctx) }()

	params := url.Values{
		"query":       {query},
		"app_version": {appVersion},
		"from":        {"0"},
		"to":          {strconv.Itoa(limit)},
	}
	endpoint := c.baseURL + "/mobileapi/search/v7/?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		<-genresCh
		return nil, errors.New("ivi: некорректный запрос поиска")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", providerUserAgent)
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	resp, err := c.http.Do(req)
	if err != nil {
		<-genresCh
		return nil, fmt.Errorf("ivi: запрос не выполнен: %w", transport.SafeNetworkError(err))
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	_ = resp.Body.Close()
	genres := <-genresCh
	if readErr != nil {
		return nil, fmt.Errorf("ivi: чтение ответа: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ivi: ошибка HTTP %d", resp.StatusCode)
	}
	var payload searchResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("ivi: некорректный JSON: %w", err)
	}
	cards := make([]catalog.MediaCard, 0, len(payload.Result))
	for _, entry := range payload.Result {
		card, ok := toCard(entry, genres)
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

// Home implements catalog.HomeProvider. IVI is a search metadata provider; it
// does not contribute home shelves.
func (c *Client) Home(ctx context.Context, category string) ([]catalog.Shelf, error) {
	return nil, nil
}

func (c *Client) genreTitles(ctx context.Context) map[int]string {
	c.genresMu.Lock()
	defer c.genresMu.Unlock()
	if len(c.genres) > 0 && c.now().Before(c.genresExpires) {
		return c.genres
	}
	endpoint := c.baseURL + "/mobileapi/categories/v3/?app_version=" + appVersion
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", providerUserAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	_ = resp.Body.Close()
	if readErr != nil || resp.StatusCode != http.StatusOK {
		return nil
	}
	var categories []categoryEntry
	if err := json.Unmarshal(body, &categories); err != nil {
		return nil
	}
	titles := make(map[int]string)
	for _, category := range categories {
		for _, genre := range category.Genres {
			title := strings.TrimSpace(genre.Title)
			if genre.ID > 0 && title != "" {
				titles[genre.ID] = title
			}
		}
	}
	if len(titles) == 0 {
		return nil
	}
	c.genres = titles
	c.genresExpires = c.now().Add(cacheTTL)
	return titles
}

func toCard(entry item, genres map[int]string) (catalog.MediaCard, bool) {
	if entry.ID <= 0 {
		return catalog.MediaCard{}, false
	}
	title := strings.TrimSpace(html.UnescapeString(entry.Title))
	if title == "" {
		return catalog.MediaCard{}, false
	}
	mediaType, category := classify(entry)
	year := entry.Year
	if year <= 0 {
		for _, candidate := range entry.Years {
			if candidate > 0 && (year == 0 || candidate < year) {
				year = candidate
			}
		}
	}
	originalTitle := strings.TrimSpace(html.UnescapeString(firstNonEmpty(entry.OrigTitle, entry.InternationalTitle)))
	if strings.EqualFold(originalTitle, title) {
		originalTitle = ""
	}
	posterURL, backdropURL := pickPosters(entry.Posters)
	overview := cleanText(firstNonEmpty(entry.ShortDescription, entry.Synopsis, entry.Description))
	card := catalog.MediaCard{
		ID:            "ivi:" + strconv.Itoa(entry.ID),
		MediaType:     mediaType,
		Category:      category,
		Title:         title,
		OriginalTitle: originalTitle,
		Year:          year,
		PosterURL:     posterURL,
		BackdropURL:   backdropURL,
		Overview:      overview,
		Genres:        mapGenres(entry.Genres, genres),
		AgeRating:     ageRating(entry.Restrict),
	}
	if entry.KPID > 0 {
		kp := entry.KPID
		card.KPID = &kp
	}
	if kp := float64(entry.KPRating); kp > 0 {
		card.RatingKP = kp
	}
	iviRating := float64(entry.IVIRating)
	kpRating := float64(entry.KPRating)
	imdbRating := float64(entry.IMDBRating)
	switch {
	case iviRating > 0:
		card.Rating = iviRating
		card.RatingSource = "ivi"
	case kpRating > 0:
		card.Rating = kpRating
		card.RatingSource = "kp"
	case imdbRating > 0:
		card.Rating = imdbRating
		card.RatingSource = "imdb"
	}
	return card, true
}

func classify(entry item) (mediaType, category string) {
	if entry.Kind == 2 || strings.EqualFold(strings.TrimSpace(entry.ObjectType), "compilation") {
		return "series", "series"
	}
	return "movie", "movies"
}

func pickPosters(posters []poster) (string, string) {
	posterURL := ""
	backdropURL := ""
	for _, entry := range posters {
		candidate := strings.TrimSpace(entry.URL)
		if !isHTTPURL(candidate) {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(entry.Type)) {
		case "poster-vertical":
			if posterURL == "" {
				posterURL = candidate
			}
		case "poster-horizontal":
			if backdropURL == "" {
				backdropURL = candidate
			}
		}
		if posterURL == "" {
			posterURL = candidate
		}
	}
	return posterURL, backdropURL
}

func mapGenres(ids []int, genres map[int]string) []string {
	if len(ids) == 0 || len(genres) == 0 {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, maxGenres)
	for _, id := range ids {
		name := strings.TrimSpace(genres[id])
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

func ageRating(restrict int) string {
	if restrict <= 0 {
		return ""
	}
	return strconv.Itoa(restrict) + "+"
}

func cleanText(raw string) string {
	text := html.UnescapeString(reHTMLTags.ReplaceAllString(raw, " "))
	text = strings.TrimSpace(reWhitespace.ReplaceAllString(text, " "))
	if text == "" {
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

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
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
