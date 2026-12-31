// Package tmdb implements the TMDB metadata provider (search + home shelves).
package tmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/transport"
	"golang.org/x/sync/errgroup"
)

const (
	defaultBaseURL   = "https://api.themoviedb.org/3"
	defaultLanguage  = "ru-RU"
	defaultImageBase = "https://image.tmdb.org/t/p/w500"
	backdropBase     = "https://image.tmdb.org/t/p/w1280"

	tmdbKidsID     = "tmdb_kids"
	kidsShelfID    = "kids"
	kidsShelfTitle = "Детям"
	// kidsDetailLimit bounds certification detail requests per search; content
	// is fail-closed, so a candidate without an allowlisted rating is dropped.
	kidsDetailLimit = 12
	// kidsHomeCandidateLimit inspects more discover candidates per media type
	// to compensate for TV discover having no server-side rating filter.
	kidsHomeCandidateLimit = 20
	kidsDetailConcurrency  = 4
)

// defaultKidsCertifications mirrors the kids profile white-list from the
// manifest. It is used when NewKids is called with an empty allowlist.
var defaultKidsCertifications = []string{"0+", "6+", "G", "PG", "TV-Y", "TV-Y7", "TV-G"}

// Client is a TMDB API client. The asia mode serves the doramas segment
// (provider id `tmdb_asia`, countries KR/JP/CN/TW/TH) using the same API key.
type Client struct {
	baseURL        string
	apiKey         string
	language       string
	http           *http.Client
	id             string
	category       string
	countries      []string
	certifications []string
	genres         []int
}

// New creates a TMDB client. baseURL, language and http.Client are optional.
func New(baseURL, apiKey, language string, httpClient *http.Client) *Client {
	client := newClient(baseURL, apiKey, language, httpClient)
	client.id = "tmdb"
	client.category = "movies"
	return client
}

// NewAsia creates the TMDB Asia (doramas) client.
func NewAsia(baseURL, apiKey, language string, countries []string, httpClient *http.Client) *Client {
	client := newClient(baseURL, apiKey, language, httpClient)
	client.id = "tmdb_asia"
	client.category = "doramas"
	client.countries = append([]string(nil), countries...)
	return client
}

// NewKids creates the TMDB kids client (provider id `tmdb_kids`). It filters
// search and home results by the configured certification allowlist and
// genre ids. Empty certifications fall back to the default kids allowlist;
// empty genres disable genre filtering.
func NewKids(baseURL, apiKey, language string, certifications []string, genres []int, httpClient *http.Client) *Client {
	client := newClient(baseURL, apiKey, language, httpClient)
	client.id = tmdbKidsID
	client.category = "kids"
	client.certifications = normalizeCertifications(certifications)
	client.genres = normalizeGenres(genres)
	return client
}

func newClient(baseURL, apiKey, language string, httpClient *http.Client) *Client {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultBaseURL
	}
	if strings.TrimSpace(language) == "" {
		language = defaultLanguage
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{
		baseURL:  strings.TrimRight(baseURL, "/"),
		apiKey:   strings.TrimSpace(apiKey),
		language: language,
		http:     httpClient,
	}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string {
	switch c.id {
	case "tmdb_asia":
		return []string{"doramas"}
	case tmdbKidsID:
		return []string{"kids"}
	default:
		return []string{"movies", "series"}
	}
}

type tmdbItem struct {
	ID            int      `json:"id"`
	MediaType     string   `json:"media_type"`
	Title         string   `json:"title"`
	Name          string   `json:"name"`
	OriginalTitle string   `json:"original_title"`
	OriginalName  string   `json:"original_name"`
	ReleaseDate   string   `json:"release_date"`
	FirstAirDate  string   `json:"first_air_date"`
	VoteAverage   float64  `json:"vote_average"`
	PosterPath    string   `json:"poster_path"`
	BackdropPath  string   `json:"backdrop_path"`
	Adult         bool     `json:"adult"`
	OriginCountry []string `json:"origin_country"`
	GenreIDs      []int    `json:"genre_ids"`
	Overview      string   `json:"overview"`
}

// tmdbGenresRU maps TMDB genre ids to Russian names (TZ localization).
var tmdbGenresRU = map[int]string{
	28:    "Боевик",
	12:    "Приключения",
	16:    "Мультфильм",
	35:    "Комедия",
	80:    "Криминал",
	99:    "Документальный",
	18:    "Драма",
	10751: "Семейный",
	14:    "Фэнтези",
	36:    "История",
	27:    "Ужасы",
	10402: "Музыка",
	9648:  "Детектив",
	10749: "Мелодрама",
	878:   "Фантастика",
	10770: "ТВ-фильм",
	53:    "Триллер",
	10752: "Военный",
	37:    "Вестерн",
	10759: "Боевик и приключения",
	10762: "Детский",
	10763: "Новости",
	10764: "Реалити",
	10765: "Фантастика и фэнтези",
	10766: "Мыльная опера",
	10767: "Ток-шоу",
	10768: "Война и политика",
}

// genreNames converts TMDB genre ids into Russian genre names, skipping
// unknown ids and duplicates while preserving the source order.
func genreNames(ids []int) []string {
	if len(ids) == 0 {
		return nil
	}
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		name, ok := tmdbGenresRU[id]
		if !ok || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

type tmdbResponse struct {
	Results []tmdbItem `json:"results"`
}

func (c *Client) fetch(ctx context.Context, endpoint string, params url.Values, defaultType string) ([]tmdbItem, error) {
	var payload tmdbResponse
	if err := c.getJSON(ctx, endpoint, params, &payload); err != nil {
		return nil, err
	}
	items := make([]tmdbItem, 0, len(payload.Results))
	for _, item := range payload.Results {
		if item.MediaType == "" {
			item.MediaType = defaultType
		}
		if item.MediaType == "movie" || item.MediaType == "tv" {
			items = append(items, item)
		}
	}
	return items, nil
}

func (c *Client) getJSON(ctx context.Context, endpoint string, params url.Values, out any) error {
	if c.apiKey == "" {
		return fmt.Errorf("TMDB_API_KEY не задан")
	}
	if params == nil {
		params = url.Values{}
	}
	params.Set("api_key", c.apiKey)
	params.Set("language", c.language)
	params.Set("include_adult", "false")
	fullURL := c.baseURL + endpoint + "?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return fmt.Errorf("TMDB %s: %w", endpoint, transport.SafeNetworkError(err, c.apiKey))
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		// The request URL carries ?api_key=..., so never return the raw
		// *url.Error (it would leak the key into logs via err.Error()).
		return fmt.Errorf("TMDB %s: %w", endpoint, transport.SafeNetworkError(err, c.apiKey))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("TMDB %s: HTTP %d", endpoint, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); err != nil {
		return fmt.Errorf("TMDB %s: %w", endpoint, err)
	}
	return nil
}

// Search implements catalog.Provider via /search/multi (general) or
// /search/tv restricted to the configured Asian countries (doramas).
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	if c.id == tmdbKidsID {
		return c.searchKids(ctx, query, limit)
	}
	params := url.Values{}
	params.Set("query", query)
	params.Set("page", "1")
	if c.id == "tmdb_asia" {
		items, err := c.fetch(ctx, "/search/tv", params, "tv")
		if err != nil {
			return nil, err
		}
		allowed := c.countrySet()
		cards := make([]catalog.MediaCard, 0, len(items))
		for _, item := range items {
			if item.Adult || !matchesCountry(item.OriginCountry, allowed) {
				continue
			}
			cards = append(cards, toDoramaCard(item))
			if limit > 0 && len(cards) >= limit {
				break
			}
		}
		return cards, nil
	}
	items, err := c.fetch(ctx, "/search/multi", params, "")
	if err != nil {
		return nil, err
	}
	cards := make([]catalog.MediaCard, 0, len(items))
	for _, item := range items {
		if item.Adult {
			continue
		}
		cards = append(cards, toCard(item))
		if limit > 0 && len(cards) >= limit {
			break
		}
	}
	return cards, nil
}

func (c *Client) countrySet() map[string]bool {
	set := make(map[string]bool, len(c.countries))
	for _, country := range c.countries {
		set[strings.ToUpper(country)] = true
	}
	return set
}

func matchesCountry(origin []string, allowed map[string]bool) bool {
	if len(allowed) == 0 {
		return true
	}
	for _, country := range origin {
		if allowed[strings.ToUpper(country)] {
			return true
		}
	}
	return false
}

// Home implements catalog.HomeProvider with the shelves required by the TZ.
func (c *Client) Home(ctx context.Context, category string) ([]catalog.Shelf, error) {
	if c.id == tmdbKidsID {
		return c.homeKids(ctx, category)
	}
	if c.id == "tmdb_asia" {
		if category != "" && category != "doramas" {
			return nil, nil
		}
		params := url.Values{}
		// TMDB discover expects pipe-separated OR values; a comma-encoded list
		// silently returns zero results.
		params.Set("with_origin_country", strings.Join(c.countries, "|"))
		params.Set("sort_by", "popularity.desc")
		items, err := c.fetch(ctx, "/discover/tv", params, "tv")
		if err != nil {
			return nil, err
		}
		cards := make([]catalog.MediaCard, 0, len(items))
		for _, item := range items {
			if item.Adult {
				continue
			}
			cards = append(cards, toDoramaCard(item))
		}
		if len(cards) == 0 {
			return nil, nil
		}
		return []catalog.Shelf{{ID: "doramas", Title: "Дорамы", Items: cards}}, nil
	}

	type shelfSpec struct {
		id          string
		title       string
		endpoint    string
		defaultType string
	}
	var specs []shelfSpec
	switch category {
	case "movies":
		specs = []shelfSpec{
			{"trending", "Тренды недели", "/trending/movie/week", "movie"},
			{"new_releases", "Новые релизы в 4K HDR", "/movie/now_playing", "movie"},
			{"popular_movies", "Популярные фильмы", "/movie/popular", "movie"},
			{"top_rated_movies", "Лучшие фильмы", "/movie/top_rated", "movie"},
		}
	case "series":
		specs = []shelfSpec{
			{"trending", "Тренды недели", "/trending/tv/week", "tv"},
			{"ongoing", "Онгоинги с новыми сериями", "/tv/on_the_air", "tv"},
			{"popular_series", "Популярные сериалы", "/tv/popular", "tv"},
			{"top_rated_series", "Лучшие сериалы", "/tv/top_rated", "tv"},
		}
	default:
		specs = []shelfSpec{
			{"trending", "Тренды недели", "/trending/all/week", ""},
			{"new_releases", "Новые релизы в 4K HDR", "/movie/now_playing", "movie"},
			{"ongoing", "Онгоинги с новыми сериями", "/tv/on_the_air", "tv"},
			{"popular_movies", "Популярные фильмы", "/movie/popular", "movie"},
			{"popular_series", "Популярные сериалы", "/tv/popular", "tv"},
			{"top_rated_movies", "Лучшие фильмы", "/movie/top_rated", "movie"},
		}
	}

	// Fetch shelves concurrently: the shared catalog deadline is 4.5s and
	// sequential requests (especially with cold DoH DNS) can exceed it.
	results := make([]catalog.Shelf, len(specs))
	failures := make([]string, len(specs))
	var group errgroup.Group
	var mu sync.Mutex
	for i, spec := range specs {
		i, spec := i, spec
		group.Go(func() error {
			items, err := c.fetch(ctx, spec.endpoint, url.Values{}, spec.defaultType)
			if err != nil {
				mu.Lock()
				failures[i] = err.Error()
				mu.Unlock()
				return nil
			}
			cards := make([]catalog.MediaCard, 0, len(items))
			for _, item := range items {
				if item.Adult {
					continue
				}
				cards = append(cards, toCard(item))
			}
			if len(cards) > 0 {
				results[i] = catalog.Shelf{ID: spec.id, Title: spec.title, Items: cards}
			}
			return nil
		})
	}
	_ = group.Wait()

	var shelves []catalog.Shelf
	var errs []string
	for i := range specs {
		if failures[i] != "" {
			errs = append(errs, failures[i])
			continue
		}
		if len(results[i].Items) > 0 {
			shelves = append(shelves, results[i])
		}
	}
	if len(shelves) == 0 && len(errs) > 0 {
		return nil, fmt.Errorf("TMDB: %s", strings.Join(errs, "; "))
	}
	return shelves, nil
}

type kidsCandidate struct {
	mediaType string
	item      tmdbItem
}

// searchKids implements the tmdb_kids search: candidates come from
// /search/multi in TMDB ranking order and are enriched with age
// certifications from detail endpoints (bounded to kidsDetailLimit requests).
func (c *Client) searchKids(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	params := url.Values{}
	params.Set("query", query)
	params.Set("page", "1")
	items, err := c.fetch(ctx, "/search/multi", params, "")
	if err != nil {
		return nil, err
	}
	candidates := make([]kidsCandidate, 0, min(len(items), kidsDetailLimit))
	for _, item := range items {
		if len(candidates) >= kidsDetailLimit {
			break
		}
		if item.Adult || (item.MediaType != "movie" && item.MediaType != "tv") {
			continue
		}
		if !c.matchesKidsGenres(item.GenreIDs) {
			continue
		}
		candidates = append(candidates, kidsCandidate{mediaType: item.MediaType, item: item})
	}
	cards := c.enrichKidsCards(ctx, candidates)
	if limit > 0 && len(cards) > limit {
		cards = cards[:limit]
	}
	return cards, nil
}

// homeKids builds the "Детям" shelf from /discover/movie and /discover/tv.
// A failure of one discover endpoint does not fail the shelf; both failing is
// an error. Only cards with an allowlisted certification are returned.
func (c *Client) homeKids(ctx context.Context, category string) ([]catalog.Shelf, error) {
	if category != "" && category != "kids" {
		return nil, nil
	}
	type discoverResult struct {
		items []tmdbItem
		err   error
	}
	var (
		movieRes discoverResult
		tvRes    discoverResult
		group    errgroup.Group
	)
	discover := func(endpoint, mediaType string, params url.Values, dst *discoverResult) {
		params.Set("sort_by", "popularity.desc")
		if genres := c.genresQuery(); genres != "" {
			params.Set("with_genres", genres)
		}
		group.Go(func() error {
			items, err := c.fetch(ctx, endpoint, params, mediaType)
			*dst = discoverResult{items: items, err: err}
			return nil
		})
	}
	movieParams := url.Values{}
	movieParams.Set("certification_country", "US")
	movieParams.Set("certification.lte", "PG")
	movieParams.Set("region", "US")
	tvParams := url.Values{}
	discover("/discover/movie", "movie", movieParams, &movieRes)
	// TMDB does not document certification filters for /discover/tv; the
	// per-item content_ratings allowlist check is the source of truth.
	discover("/discover/tv", "tv", tvParams, &tvRes)
	_ = group.Wait()
	if movieRes.err != nil && tvRes.err != nil {
		return nil, fmt.Errorf("TMDB kids discover: movie: %v; tv: %v", movieRes.err, tvRes.err)
	}
	candidates := make([]kidsCandidate, 0, kidsHomeCandidateLimit*2)
	if movieRes.err == nil {
		candidates = c.appendKidsCandidates(candidates, movieRes.items, kidsHomeCandidateLimit)
	}
	if tvRes.err == nil {
		candidates = c.appendKidsCandidates(candidates, tvRes.items, kidsHomeCandidateLimit)
	}
	cards := c.enrichKidsCards(ctx, candidates)
	if len(cards) == 0 {
		return nil, nil
	}
	return []catalog.Shelf{{ID: kidsShelfID, Title: kidsShelfTitle, Items: cards}}, nil
}

// appendKidsCandidates filters candidates by adult flag, media type and the
// configured kids genre ids (local fail-closed check, independent of whether
// discover honored with_genres).
func (c *Client) appendKidsCandidates(dst []kidsCandidate, items []tmdbItem, max int) []kidsCandidate {
	added := 0
	for _, item := range items {
		if max > 0 && added >= max {
			break
		}
		if item.Adult || (item.MediaType != "movie" && item.MediaType != "tv") {
			continue
		}
		if !c.matchesKidsGenres(item.GenreIDs) {
			continue
		}
		dst = append(dst, kidsCandidate{mediaType: item.MediaType, item: item})
		added++
	}
	return dst
}

func (c *Client) enrichKidsCards(ctx context.Context, candidates []kidsCandidate) []catalog.MediaCard {
	if len(candidates) == 0 {
		return []catalog.MediaCard{}
	}
	type enriched struct {
		card catalog.MediaCard
		ok   bool
	}
	results := make([]enriched, len(candidates))
	var group errgroup.Group
	group.SetLimit(kidsDetailConcurrency)
	for i, cand := range candidates {
		i, cand := i, cand
		group.Go(func() error {
			if cand.item.Adult {
				return nil
			}
			mediaType := cand.mediaType
			if mediaType == "" {
				mediaType = cand.item.MediaType
			}
			rating, err := c.fetchAgeRating(ctx, mediaType, cand.item.ID)
			if err != nil || !c.ratingAllowed(mediaType, rating) {
				return nil
			}
			item := cand.item
			item.MediaType = mediaType
			results[i] = enriched{card: toKidsCard(item, rating), ok: true}
			return nil
		})
	}
	_ = group.Wait()
	cards := make([]catalog.MediaCard, 0, len(candidates))
	for _, res := range results {
		if res.ok {
			cards = append(cards, res.card)
		}
	}
	return cards
}

func (c *Client) fetchAgeRating(ctx context.Context, mediaType string, id int) (string, error) {
	switch mediaType {
	case "movie":
		var payload MovieReleaseDates
		endpoint := fmt.Sprintf("/movie/%d/release_dates", id)
		if err := c.getJSON(ctx, endpoint, nil, &payload); err != nil {
			return "", err
		}
		return ExtractMovieCertification(payload), nil
	case "tv":
		var payload TVContentRatings
		endpoint := fmt.Sprintf("/tv/%d/content_ratings", id)
		if err := c.getJSON(ctx, endpoint, nil, &payload); err != nil {
			return "", err
		}
		return ExtractTVCertification(payload), nil
	default:
		return "", fmt.Errorf("TMDB: неизвестный тип медиа %q", mediaType)
	}
}

func (c *Client) ratingAllowed(mediaType, rating string) bool {
	norm := NormalizeRating(rating)
	if norm == "" {
		return false
	}
	if !c.hasCertification(norm) {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(mediaType)) {
	case "movie":
		return !strings.HasPrefix(norm, "TV-")
	case "tv":
		// US TV ratings are TV-*, RU ratings are numeric "+" (0+, 6+).
		// Plain movie ratings G/PG must not leak into the TV set (fail closed).
		return strings.HasPrefix(norm, "TV-") || strings.HasSuffix(norm, "+")
	default:
		return false
	}
}

func (c *Client) hasCertification(norm string) bool {
	for _, allowed := range c.certifications {
		if allowed == norm {
			return true
		}
	}
	return false
}

func (c *Client) matchesKidsGenres(genreIDs []int) bool {
	if len(c.genres) == 0 {
		return true
	}
	if len(genreIDs) == 0 {
		return false
	}
	for _, genre := range c.genres {
		for _, id := range genreIDs {
			if id == genre {
				return true
			}
		}
	}
	return false
}

func (c *Client) genresQuery() string {
	if len(c.genres) == 0 {
		return ""
	}
	parts := make([]string, 0, len(c.genres))
	for _, genre := range c.genres {
		parts = append(parts, strconv.Itoa(genre))
	}
	return strings.Join(parts, "|")
}

func toKidsCard(item tmdbItem, rating string) catalog.MediaCard {
	card := toCard(item)
	card.Category = "kids"
	card.AgeRating = NormalizeRating(rating)
	return card
}

// NormalizeRating canonicalizes an age rating for allowlist comparison.
func NormalizeRating(rating string) string {
	return strings.ToUpper(strings.TrimSpace(rating))
}

func normalizeCertifications(values []string) []string {
	normalized := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		norm := NormalizeRating(value)
		if norm == "" || seen[norm] {
			continue
		}
		seen[norm] = true
		normalized = append(normalized, norm)
	}
	if len(normalized) == 0 {
		for _, value := range defaultKidsCertifications {
			if norm := NormalizeRating(value); norm != "" {
				normalized = append(normalized, norm)
			}
		}
	}
	return normalized
}

func normalizeGenres(values []int) []int {
	out := make([]int, 0, len(values))
	seen := make(map[int]bool, len(values))
	for _, value := range values {
		if value <= 0 || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// MovieReleaseDates mirrors the /movie/{id}/release_dates response payload.
type MovieReleaseDates struct {
	Results []MovieReleaseCountry `json:"results"`
}

// MovieReleaseCountry is a single country entry of release_dates.
type MovieReleaseCountry struct {
	Country      string         `json:"iso_3166_1"`
	ReleaseDates []MovieRelease `json:"release_dates"`
}

// MovieRelease is one release date entry with its certification.
type MovieRelease struct {
	Certification string `json:"certification"`
}

// TVContentRatings mirrors the /tv/{id}/content_ratings response payload.
type TVContentRatings struct {
	Results []TVCertification `json:"results"`
}

// TVCertification is a single country content rating entry.
type TVCertification struct {
	Country       string `json:"iso_3166_1"`
	Rating        string `json:"rating"`
	Certification string `json:"certification,omitempty"`
}

// ExtractMovieCertification picks a movie certification from release_dates.
// Only US and RU ratings are trusted; unknown countries are ignored (fail
// closed for kids, so e.g. a Canadian "G" cannot accidentally match).
func ExtractMovieCertification(payload MovieReleaseDates) string {
	pick := func(country string) string {
		for _, entry := range payload.Results {
			if !strings.EqualFold(strings.TrimSpace(entry.Country), country) {
				continue
			}
			for _, release := range entry.ReleaseDates {
				if cert := strings.TrimSpace(release.Certification); cert != "" {
					return cert
				}
			}
		}
		return ""
	}
	for _, country := range []string{"US", "RU"} {
		if cert := pick(country); cert != "" {
			return cert
		}
	}
	return ""
}

// ExtractTVCertification picks a TV content rating. Only US and RU ratings are
// trusted; unknown countries are ignored (fail closed for kids).
func ExtractTVCertification(payload TVContentRatings) string {
	ratingOf := func(entry TVCertification) string {
		if rating := strings.TrimSpace(entry.Rating); rating != "" {
			return rating
		}
		return strings.TrimSpace(entry.Certification)
	}
	pick := func(country string) string {
		for _, entry := range payload.Results {
			if !strings.EqualFold(strings.TrimSpace(entry.Country), country) {
				continue
			}
			if rating := ratingOf(entry); rating != "" {
				return rating
			}
		}
		return ""
	}
	for _, country := range []string{"US", "RU"} {
		if rating := pick(country); rating != "" {
			return rating
		}
	}
	return ""
}

func toCard(item tmdbItem) catalog.MediaCard {
	card := catalog.MediaCard{
		ID:          fmt.Sprintf("tmdb:%d", item.ID),
		TMDBID:      intPtr(item.ID),
		RatingTMDB:  item.VoteAverage,
		PosterURL:   imageURL(defaultImageBase, item.PosterPath),
		BackdropURL: imageURL(backdropBase, item.BackdropPath),
		Overview:    strings.TrimSpace(item.Overview),
		Genres:      genreNames(item.GenreIDs),
	}
	if item.MediaType == "tv" {
		card.MediaType = "series"
		card.Category = "series"
		card.Title = firstNonEmpty(item.Name, item.Title)
		card.OriginalTitle = firstNonEmpty(item.OriginalName, item.OriginalTitle)
		card.Year = parseYear(item.FirstAirDate)
	} else {
		card.MediaType = "movie"
		card.Category = "movies"
		card.Title = firstNonEmpty(item.Title, item.Name)
		card.OriginalTitle = firstNonEmpty(item.OriginalTitle, item.OriginalName)
		card.Year = parseYear(item.ReleaseDate)
	}
	return card
}

func toDoramaCard(item tmdbItem) catalog.MediaCard {
	id := item.ID
	return catalog.MediaCard{
		ID:            fmt.Sprintf("tmdb:%d", item.ID),
		TMDBID:        &id,
		MediaType:     "dorama",
		Category:      "doramas",
		Title:         firstNonEmpty(item.Name, item.Title),
		OriginalTitle: firstNonEmpty(item.OriginalName, item.OriginalTitle),
		Year:          parseYear(item.FirstAirDate),
		RatingTMDB:    item.VoteAverage,
		PosterURL:     imageURL(defaultImageBase, item.PosterPath),
		BackdropURL:   imageURL(backdropBase, item.BackdropPath),
		Overview:      strings.TrimSpace(item.Overview),
		Genres:        genreNames(item.GenreIDs),
	}
}

func imageURL(base, path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	return base + path
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func parseYear(date string) int {
	if len(date) < 4 {
		return 0
	}
	year, err := strconv.Atoi(date[:4])
	if err != nil {
		return 0
	}
	return year
}

func intPtr(v int) *int { return &v }
