// Package omdb implements a metadata provider backed by the OMDb API
// (https://www.omdbapi.com). The base URL and optional source-page template come
// from the manifest; API keys come from environment-backed configuration and
// are never hardcoded. Multiple keys are rotated on HTTP 401/403/429 and
// "Request limit reached!" responses with a sticky successful key. Search
// results and per-title details are cached in memory for 24 hours.
package omdb

import (
	"context"
	"crypto/tls"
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
	defaultID         = "omdb"
	defaultLimit      = 10
	maxLimit          = 20
	maxResponseBytes  = 4 << 20
	cacheTTL          = 24 * time.Hour
	maxCacheEntries   = 512
	maxOverviewRunes  = 1200
	maxGenres         = 8
	maxDetailWorkers  = 4
	detailTimeout     = 1200 * time.Millisecond
	detailAttempts    = 2
	detailBudget      = 2200 * time.Millisecond
	providerUserAgent = "OmniCinema-Hub/1.0"
)

var (
	reIMDBID     = regexp.MustCompile(`^tt\d{5,12}$`)
	reYear       = regexp.MustCompile(`(?:19|20)\d{2}`)
	reHTMLTags   = regexp.MustCompile(`<[^>]+>`)
	reWhitespace = regexp.MustCompile(`\s+`)
)

// Options configures the OMDb provider. BaseURL and SourceURLTemplate come from
// the manifest; Keys come from OMDB_API_KEY / OMDB_API_KEY_FALLBACKS.
type Options struct {
	ID                string
	BaseURL           string
	Keys              []string
	SourceURLTemplate string
	HTTPClient        *http.Client
}

// Client is a catalog.Provider backed by the OMDb API.
type Client struct {
	id                string
	baseURL           string
	sourceURLTemplate string
	http              *http.Client
	keys              []string
	now               func() time.Time

	keyMu  sync.Mutex
	sticky int

	cacheMu sync.Mutex
	cards   map[string]cardsEntry
	details map[string]detailEntry
}

type cardsEntry struct {
	cards   []catalog.MediaCard
	expires time.Time
}

type detailEntry struct {
	detail  *detailResponse
	expires time.Time
}

var (
	_ catalog.Provider     = (*Client)(nil)
	_ catalog.HomeProvider = (*Client)(nil)
)

// New creates the OMDb provider. With empty Keys Search returns an explicit
// configuration error; the Hub does not register the provider in that case.
func New(opts Options) *Client {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = defaultID
	}
	httpClient := newHTTPClient(opts.HTTPClient)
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
		id:                id,
		baseURL:           strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/"),
		sourceURLTemplate: strings.TrimSpace(opts.SourceURLTemplate),
		http:              httpClient,
		keys:              keys,
		now:               time.Now,
		cards:             make(map[string]cardsEntry),
		details:           make(map[string]detailEntry),
	}
}

// newHTTPClient derives a client that prefers HTTP/1.1 for OMDb. Live probing
// (2026-12-31) showed OMDb's endpoint intermittently stalling concurrent
// HTTP/2 streams from Go (20s+ header timeouts), while HTTP/1.1 answers
// reliably. Any *http.Transport (including the split-tunnel DoH/proxy
// transports) is cloned so its dialer/proxy settings are preserved.
func newHTTPClient(base *http.Client) *http.Client {
	if base == nil {
		base = &http.Client{}
	}
	var tr *http.Transport
	switch typed := base.Transport.(type) {
	case nil:
		tr = http.DefaultTransport.(*http.Transport).Clone()
	case *http.Transport:
		tr = typed.Clone()
	default:
		return base
	}
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{}
	} else {
		tr.TLSClientConfig = tr.TLSClientConfig.Clone()
	}
	tr.TLSClientConfig.NextProtos = []string{"http/1.1"}
	tr.ForceAttemptHTTP2 = false
	clone := *base
	clone.Transport = tr
	return &clone
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider. OMDb serves movies and series; cards
// keep the original MPA/TV rating so the catalog kids allowlist stays
// fail-closed.
func (c *Client) Categories() []string { return []string{"movies", "series"} }

type searchResponse struct {
	Search   []searchItem `json:"Search"`
	Total    string       `json:"totalResults"`
	Response string       `json:"Response"`
	Error    string       `json:"Error"`
}

type searchItem struct {
	Title  string `json:"Title"`
	Year   string `json:"Year"`
	IMDBID string `json:"imdbID"`
	Type   string `json:"Type"`
	Poster string `json:"Poster"`
}

type detailResponse struct {
	Title      string `json:"Title"`
	Year       string `json:"Year"`
	Rated      string `json:"Rated"`
	Runtime    string `json:"Runtime"`
	Genre      string `json:"Genre"`
	Plot       string `json:"Plot"`
	Poster     string `json:"Poster"`
	IMDBRating string `json:"imdbRating"`
	IMDBID     string `json:"imdbID"`
	Type       string `json:"Type"`
	Response   string `json:"Response"`
	Error      string `json:"Error"`
}

// Search implements catalog.Provider via GET /?s=<query>. Each search hit is
// enriched via GET /?i=<imdbID> (plot, genres, rating, rated) with bounded
// concurrency; detail failures degrade to the basic search fields.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("omdb: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, errors.New("omdb: base_url не задан")
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	cacheKey := "search:" + strings.ToLower(query) + ":" + strconv.Itoa(limit)
	if cards, ok := c.cacheGetCards(cacheKey); ok {
		return cloneCards(cards), nil
	}
	params := url.Values{"s": {query}}
	body, err := c.doGet(ctx, params)
	if err != nil {
		return nil, err
	}
	var payload searchResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("omdb: некорректный JSON поиска: %w", err)
	}
	if strings.EqualFold(strings.TrimSpace(payload.Response), "False") {
		message := strings.TrimSpace(payload.Error)
		if isNonFatalSearchError(message) {
			c.cachePutCards(cacheKey, nil)
			return nil, nil
		}
		if message == "" {
			message = "пустой ответ"
		}
		return nil, fmt.Errorf("omdb: поиск: %s", message)
	}
	if len(payload.Search) == 0 {
		c.cachePutCards(cacheKey, nil)
		return nil, nil
	}
	if len(payload.Search) > limit {
		payload.Search = payload.Search[:limit]
	}
	details, complete := c.fetchDetails(ctx, payload.Search)
	cards := make([]catalog.MediaCard, 0, len(payload.Search))
	for i, item := range payload.Search {
		var detail *detailResponse
		if i < len(details) {
			detail = details[i]
		}
		card, ok := c.toCard(item, detail)
		if !ok {
			continue
		}
		cards = append(cards, card)
	}
	// Do not poison the 24h search cache with cards whose detail enrichment
	// failed because of a transient timeout; the next request will retry.
	if complete {
		c.cachePutCards(cacheKey, cards)
	}
	return cloneCards(cards), nil
}

// LookupByIMDBID fetches a single title via GET /?i=<imdbID>; used for exact
// lookups and live integration tests.
func (c *Client) LookupByIMDBID(ctx context.Context, imdbID string) (catalog.MediaCard, error) {
	imdbID = strings.TrimSpace(imdbID)
	if !reIMDBID.MatchString(imdbID) {
		return catalog.MediaCard{}, errors.New("omdb: некорректный imdb_id")
	}
	if c.baseURL == "" {
		return catalog.MediaCard{}, errors.New("omdb: base_url не задан")
	}
	detail, err := c.detail(ctx, imdbID)
	if err != nil {
		return catalog.MediaCard{}, err
	}
	if detail == nil {
		return catalog.MediaCard{}, errors.New("omdb: запись не найдена")
	}
	item := searchItem{
		Title:  detail.Title,
		Year:   detail.Year,
		IMDBID: firstNonEmpty(detail.IMDBID, imdbID),
		Type:   detail.Type,
		Poster: detail.Poster,
	}
	card, ok := c.toCard(item, detail)
	if !ok {
		return catalog.MediaCard{}, errors.New("omdb: некорректная карточка")
	}
	return card, nil
}

// Home implements catalog.HomeProvider. OMDb is a search provider without
// popularity shelves.
func (c *Client) Home(ctx context.Context, category string) ([]catalog.Shelf, error) {
	return nil, nil
}

func (c *Client) fetchDetails(ctx context.Context, items []searchItem) ([]*detailResponse, bool) {
	out := make([]*detailResponse, len(items))
	if len(items) == 0 {
		return out, true
	}
	// Detail enrichment is best-effort: the overall budget and per-attempt
	// timeouts keep a slow/unreliable OMDb connection from stalling the Hub's
	// 4.5s catalog search deadline. Cards without details keep basic fields.
	enrichCtx, cancel := context.WithTimeout(ctx, detailBudget)
	defer cancel()
	workers := maxDetailWorkers
	if workers > len(items) {
		workers = len(items)
	}
	indexes := make(chan int, len(items))
	for index := range items {
		indexes <- index
	}
	close(indexes)
	var mu sync.Mutex
	complete := true
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range indexes {
				if enrichCtx.Err() != nil {
					mu.Lock()
					complete = false
					mu.Unlock()
					continue
				}
				imdbID := strings.TrimSpace(items[index].IMDBID)
				if !reIMDBID.MatchString(imdbID) {
					continue
				}
				if detail, ok := c.cachedDetail(imdbID); ok {
					out[index] = detail
					continue
				}
				detail := c.detailWithRetry(enrichCtx, imdbID)
				if detail == nil {
					mu.Lock()
					complete = false
					mu.Unlock()
					continue
				}
				out[index] = detail
			}
		}()
	}
	wg.Wait()
	return out, complete
}

func (c *Client) cachedDetail(imdbID string) (*detailResponse, bool) {
	detail, ok := c.cacheGetDetail(imdbID)
	if !ok || detail == nil {
		return nil, ok && detail == nil
	}
	return detail, true
}

func (c *Client) detailWithRetry(ctx context.Context, imdbID string) *detailResponse {
	for attempt := 0; attempt < detailAttempts; attempt++ {
		if ctx.Err() != nil {
			return nil
		}
		attemptCtx, cancel := context.WithTimeout(ctx, detailTimeout)
		detail, err := c.detail(attemptCtx, imdbID)
		cancel()
		if err == nil {
			return detail
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil
}

func (c *Client) detail(ctx context.Context, imdbID string) (*detailResponse, error) {
	if cached, ok := c.cacheGetDetail(imdbID); ok {
		return cached, nil
	}
	params := url.Values{"i": {imdbID}, "plot": {"short"}}
	body, err := c.doGet(ctx, params)
	if err != nil {
		return nil, err
	}
	var payload detailResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("omdb: некорректный JSON карточки: %w", err)
	}
	if strings.EqualFold(strings.TrimSpace(payload.Response), "False") {
		message := strings.TrimSpace(payload.Error)
		if message == "" || strings.Contains(strings.ToLower(message), "not found") || strings.Contains(strings.ToLower(message), "incorrect imdb") {
			c.cachePutDetail(imdbID, nil)
			return nil, nil
		}
		return nil, fmt.Errorf("omdb: карточка: %s", message)
	}
	c.cachePutDetail(imdbID, &payload)
	return &payload, nil
}

func (c *Client) doGet(ctx context.Context, params url.Values) ([]byte, error) {
	if len(c.keys) == 0 {
		return nil, errors.New("omdb: не задан API-ключ")
	}
	c.keyMu.Lock()
	start := c.sticky % len(c.keys)
	c.keyMu.Unlock()
	var lastErr error
	for attempt := 0; attempt < len(c.keys); attempt++ {
		index := (start + attempt) % len(c.keys)
		query := url.Values{}
		for key, values := range params {
			for _, value := range values {
				query.Add(key, value)
			}
		}
		query.Set("apikey", c.keys[index])
		endpoint := c.baseURL + "/?" + query.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, errors.New("omdb: некорректный запрос")
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", providerUserAgent)
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, fmt.Errorf("omdb: запрос не выполнен: %w", transport.SafeNetworkError(err, c.keys...))
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("omdb: чтение ответа: %w", readErr)
		}
		if isKeyError(resp.StatusCode, body) {
			lastErr = fmt.Errorf("omdb: HTTP %d (ключ #%d): %s", resp.StatusCode, index+1, truncateText(string(body), 120))
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("omdb: ошибка HTTP %d: %s", resp.StatusCode, truncateText(string(body), 160))
		}
		c.keyMu.Lock()
		c.sticky = index
		c.keyMu.Unlock()
		return body, nil
	}
	if lastErr != nil {
		return nil, fmt.Errorf("omdb: API-ключи исчерпаны: %w", lastErr)
	}
	return nil, errors.New("omdb: не удалось выполнить запрос")
}

func isKeyError(status int, body []byte) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusTooManyRequests:
		return true
	}
	var probe struct {
		Response string `json:"Response"`
		Error    string `json:"Error"`
	}
	if json.Unmarshal(body, &probe) != nil {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(probe.Response), "False") {
		return false
	}
	message := strings.ToLower(strings.TrimSpace(probe.Error))
	for _, marker := range []string{"request limit", "limit reached", "invalid api key", "unauthorized", "too many requests"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

func isNonFatalSearchError(message string) bool {
	lower := strings.ToLower(strings.TrimSpace(message))
	if lower == "" {
		return true
	}
	for _, marker := range []string{"movie not found", "too many results", "series not found", "no results"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func (c *Client) toCard(item searchItem, detail *detailResponse) (catalog.MediaCard, bool) {
	imdbID := strings.TrimSpace(item.IMDBID)
	title := strings.TrimSpace(html.UnescapeString(item.Title))
	yearText := item.Year
	poster := strings.TrimSpace(item.Poster)
	typeText := item.Type
	rated, plot, genreText, ratingText := "", "", "", ""
	if detail != nil {
		if strings.TrimSpace(detail.IMDBID) != "" {
			imdbID = strings.TrimSpace(detail.IMDBID)
		}
		if value := strings.TrimSpace(html.UnescapeString(detail.Title)); value != "" {
			title = value
		}
		if value := strings.TrimSpace(detail.Year); value != "" {
			yearText = value
		}
		if value := strings.TrimSpace(detail.Poster); value != "" {
			poster = value
		}
		if value := strings.TrimSpace(detail.Type); value != "" {
			typeText = value
		}
		rated = detail.Rated
		plot = detail.Plot
		genreText = detail.Genre
		ratingText = detail.IMDBRating
	}
	if !reIMDBID.MatchString(imdbID) || title == "" {
		return catalog.MediaCard{}, false
	}
	mediaType, category := classifyType(typeText)
	card := catalog.MediaCard{
		ID:        "omdb:" + imdbID,
		MediaType: mediaType,
		Category:  category,
		Title:     title,
		Year:      parseYear(yearText),
		PosterURL: firstHTTPURL(poster),
		Overview:  cleanText(plot),
		Genres:    splitGenres(genreText),
		AgeRating: normalizeRated(rated),
	}
	imdb := imdbID
	card.IMDBID = &imdb
	if rating, err := strconv.ParseFloat(strings.TrimSpace(ratingText), 64); err == nil && rating > 0 {
		card.Rating = rating
		card.RatingSource = "imdb"
	}
	if c.sourceURLTemplate != "" {
		source := strings.ReplaceAll(c.sourceURLTemplate, "{imdb_id}", imdbID)
		if isHTTPURL(source) {
			card.SourceURL = source
		}
	}
	return card, true
}

func classifyType(raw string) (mediaType, category string) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "series", "episode":
		return "series", "series"
	default:
		return "movie", "movies"
	}
}

func parseYear(raw string) int {
	match := reYear.FindString(raw)
	if match == "" {
		return 0
	}
	year, err := strconv.Atoi(match)
	if err != nil || year < 1900 || year > 2100 {
		return 0
	}
	return year
}

func normalizeRated(raw string) string {
	value := strings.ToUpper(strings.TrimSpace(raw))
	switch value {
	case "", "N/A", "NOT RATED", "UNRATED", "APPROVED", "PASSED":
		return ""
	default:
		return value
	}
}

func splitGenres(raw string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, maxGenres)
	for _, part := range strings.Split(raw, ",") {
		name := strings.TrimSpace(part)
		if name == "" || strings.EqualFold(name, "N/A") {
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

func cleanText(raw string) string {
	text := html.UnescapeString(reHTMLTags.ReplaceAllString(raw, " "))
	text = strings.TrimSpace(reWhitespace.ReplaceAllString(text, " "))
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

func (c *Client) cacheGetCards(key string) ([]catalog.MediaCard, bool) {
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	entry, ok := c.cards[key]
	if !ok {
		return nil, false
	}
	if !c.now().Before(entry.expires) {
		delete(c.cards, key)
		return nil, false
	}
	return entry.cards, true
}

func (c *Client) cachePutCards(key string, cards []catalog.MediaCard) {
	copied := make([]catalog.MediaCard, len(cards))
	copy(copied, cards)
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	if len(c.cards) >= maxCacheEntries {
		now := c.now()
		for existing, entry := range c.cards {
			if !now.Before(entry.expires) {
				delete(c.cards, existing)
			}
		}
		for existing := range c.cards {
			if len(c.cards) < maxCacheEntries {
				break
			}
			delete(c.cards, existing)
		}
	}
	c.cards[key] = cardsEntry{cards: copied, expires: c.now().Add(cacheTTL)}
}

func (c *Client) cacheGetDetail(imdbID string) (*detailResponse, bool) {
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	entry, ok := c.details[imdbID]
	if !ok {
		return nil, false
	}
	if !c.now().Before(entry.expires) {
		delete(c.details, imdbID)
		return nil, false
	}
	if entry.detail == nil {
		return nil, true
	}
	copied := *entry.detail
	return &copied, true
}

func (c *Client) cachePutDetail(imdbID string, detail *detailResponse) {
	var copied *detailResponse
	if detail != nil {
		value := *detail
		copied = &value
	}
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	if len(c.details) >= maxCacheEntries {
		now := c.now()
		for existing, entry := range c.details {
			if !now.Before(entry.expires) {
				delete(c.details, existing)
			}
		}
		for existing := range c.details {
			if len(c.details) < maxCacheEntries {
				break
			}
			delete(c.details, existing)
		}
	}
	c.details[imdbID] = detailEntry{detail: copied, expires: c.now().Add(cacheTTL)}
}

func cloneCards(cards []catalog.MediaCard) []catalog.MediaCard {
	if cards == nil {
		return nil
	}
	out := make([]catalog.MediaCard, len(cards))
	copy(out, cards)
	return out
}
