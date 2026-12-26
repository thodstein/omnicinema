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

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

const (
	defaultBaseURL   = "https://api.themoviedb.org/3"
	defaultLanguage  = "ru-RU"
	defaultImageBase = "https://image.tmdb.org/t/p/w500"
	backdropBase     = "https://image.tmdb.org/t/p/w1280"
)

// Client is a TMDB API client. The asia mode serves the doramas segment
// (provider id `tmdb_asia`, countries KR/JP/CN/TW/TH) using the same API key.
type Client struct {
	baseURL   string
	apiKey    string
	language  string
	http      *http.Client
	id        string
	category  string
	countries []string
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
	if c.id == "tmdb_asia" {
		return []string{"doramas"}
	}
	return []string{"movies", "series"}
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
}

type tmdbResponse struct {
	Results []tmdbItem `json:"results"`
}

func (c *Client) fetch(ctx context.Context, endpoint string, params url.Values, defaultType string) ([]tmdbItem, error) {
	if c.apiKey == "" {
		return nil, fmt.Errorf("TMDB_API_KEY не задан")
	}
	params.Set("api_key", c.apiKey)
	params.Set("language", c.language)
	params.Set("include_adult", "false")
	fullURL := c.baseURL + endpoint + "?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("TMDB %s: HTTP %d", endpoint, resp.StatusCode)
	}
	var payload tmdbResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("TMDB %s: %w", endpoint, err)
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

// Search implements catalog.Provider via /search/multi (general) or
// /search/tv restricted to the configured Asian countries (doramas).
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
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
	var shelves []catalog.Shelf
	add := func(id, title, endpoint, defaultType string) error {
		items, err := c.fetch(ctx, endpoint, url.Values{}, defaultType)
		if err != nil {
			return err
		}
		cards := make([]catalog.MediaCard, 0, len(items))
		for _, item := range items {
			if item.Adult {
				continue
			}
			cards = append(cards, toCard(item))
		}
		if len(cards) > 0 {
			shelves = append(shelves, catalog.Shelf{ID: id, Title: title, Items: cards})
		}
		return nil
	}

	var errs []string
	try := func(id, title, endpoint, defaultType string) {
		if err := add(id, title, endpoint, defaultType); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if c.id == "tmdb_asia" {
		if category != "" && category != "doramas" {
			return nil, nil
		}
		params := url.Values{}
		params.Set("with_origin_country", strings.Join(c.countries, ","))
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
	switch category {
	case "movies":
		try("trending", "Тренды недели", "/trending/movie/week", "movie")
		try("new_releases", "Новые релизы в 4K HDR", "/movie/now_playing", "movie")
	case "series":
		try("trending", "Тренды недели", "/trending/tv/week", "tv")
		try("ongoing", "Онгоинги с новыми сериями", "/tv/on_the_air", "tv")
	default:
		try("trending", "Тренды недели", "/trending/all/week", "")
		try("new_releases", "Новые релизы в 4K HDR", "/movie/now_playing", "movie")
		try("ongoing", "Онгоинги с новыми сериями", "/tv/on_the_air", "tv")
	}
	if len(shelves) == 0 && len(errs) > 0 {
		return nil, fmt.Errorf("TMDB: %s", strings.Join(errs, "; "))
	}
	return shelves, nil
}

func toCard(item tmdbItem) catalog.MediaCard {
	card := catalog.MediaCard{
		ID:          fmt.Sprintf("tmdb:%d", item.ID),
		TMDBID:      intPtr(item.ID),
		RatingTMDB:  item.VoteAverage,
		PosterURL:   imageURL(defaultImageBase, item.PosterPath),
		BackdropURL: imageURL(backdropBase, item.BackdropPath),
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
