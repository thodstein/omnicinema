// Package itunes implements a key-free fallback metadata provider based on the
// public iTunes Search API (movies + TV shows). It keeps OmniCinema search
// usable without TMDB/Kinopoisk/Trakt API keys; priority in the manifest is
// lower than the primary providers.
package itunes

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
)

const defaultBaseURL = "https://itunes.apple.com"

// Client is an iTunes Search API client.
type Client struct {
	baseURL  string
	language string
	id       string
	http     *http.Client
}

// New creates an iTunes fallback provider. id is taken from the manifest
// (e.g. itunes_fallback) so health tracking distinguishes it from other providers.
func New(baseURL, language, id string, httpClient *http.Client) *Client {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultBaseURL
	}
	if strings.TrimSpace(language) == "" {
		language = "ru_ru"
	}
	if strings.TrimSpace(id) == "" {
		id = "itunes_fallback"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), language: language, id: id, http: httpClient}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string { return []string{"movies", "series"} }

type searchResponse struct {
	ResultCount int            `json:"resultCount"`
	Results     []itunesResult `json:"results"`
}

type itunesResult struct {
	TrackID        int64  `json:"trackId"`
	CollectionID   int64  `json:"collectionId"`
	TrackName      string `json:"trackName"`
	CollectionName string `json:"collectionName"`
	ArtistName     string `json:"artistName"`
	ReleaseDate    string `json:"releaseDate"`
	ArtworkURL     string `json:"artworkUrl100"`
	PrimaryGenre   string `json:"primaryGenreName"`
	TrackViewURL   string `json:"trackViewUrl"`
	Kind           string `json:"kind"`
}

func (c *Client) search(ctx context.Context, term, media string) ([]itunesResult, error) {
	params := url.Values{}
	params.Set("term", term)
	params.Set("media", media)
	params.Set("country", "RU")
	params.Set("lang", c.language)
	params.Set("limit", "15")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/search?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("iTunes %s: HTTP %d", media, resp.StatusCode)
	}
	var payload searchResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("iTunes %s: %w", media, err)
	}
	return payload.Results, nil
}

// Search implements catalog.Provider: queries movies and TV shows in parallel.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("пустой поисковый запрос")
	}
	if limit <= 0 {
		limit = 20
	}
	var movies, shows []itunesResult
	var movieErr, showErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		movies, movieErr = c.search(ctx, query, "movie")
	}()
	go func() {
		defer wg.Done()
		shows, showErr = c.search(ctx, query, "tvShow")
	}()
	wg.Wait()
	if movieErr != nil && showErr != nil {
		return nil, fmt.Errorf("iTunes: %v; %v", movieErr, showErr)
	}
	cards := make([]catalog.MediaCard, 0, len(movies)+len(shows))
	seen := map[string]bool{}
	for _, item := range movies {
		card, ok := toMovieCard(item)
		if !ok || seen[card.ID] {
			continue
		}
		seen[card.ID] = true
		cards = append(cards, card)
		if len(cards) >= limit {
			return cards, nil
		}
	}
	for _, item := range shows {
		card, ok := toSeriesCard(item)
		if !ok || seen[card.ID] {
			continue
		}
		seen[card.ID] = true
		cards = append(cards, card)
		if len(cards) >= limit {
			break
		}
	}
	return cards, nil
}

func artwork(url string) string {
	return strings.ReplaceAll(strings.TrimSpace(url), "100x100bb", "600x600bb")
}

func yearOf(date string) int {
	if len(date) < 4 {
		return 0
	}
	year, err := strconv.Atoi(date[:4])
	if err != nil {
		return 0
	}
	return year
}

func toMovieCard(item itunesResult) (catalog.MediaCard, bool) {
	title := strings.TrimSpace(item.TrackName)
	if title == "" || item.TrackID == 0 {
		return catalog.MediaCard{}, false
	}
	return catalog.MediaCard{
		ID:        "itunes:movie:" + strconv.FormatInt(item.TrackID, 10),
		MediaType: "movie",
		Category:  "movies",
		Title:     title,
		Year:      yearOf(item.ReleaseDate),
		PosterURL: artwork(item.ArtworkURL),
	}, true
}

func toSeriesCard(item itunesResult) (catalog.MediaCard, bool) {
	title := strings.TrimSpace(item.CollectionName)
	if title == "" {
		title = strings.TrimSpace(item.TrackName)
	}
	id := item.CollectionID
	if title == "" || id == 0 {
		return catalog.MediaCard{}, false
	}
	card := catalog.MediaCard{
		ID:        "itunes:series:" + strconv.FormatInt(id, 10),
		MediaType: "series",
		Category:  "series",
		Title:     title,
		Year:      yearOf(item.ReleaseDate),
		PosterURL: artwork(item.ArtworkURL),
	}
	if artist := strings.TrimSpace(item.ArtistName); artist != "" {
		card.OriginalTitle = artist
	}
	return card, true
}
