// Package trakt implements the Trakt.tv metadata provider (search/movie,show).
package trakt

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

const defaultBaseURL = "https://api.trakt.tv"

// Client is a Trakt API client authenticated by TRAKT_CLIENT_ID.
type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

// New creates a Trakt client.
func New(baseURL, apiKey string, httpClient *http.Client) *Client {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultBaseURL
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), apiKey: strings.TrimSpace(apiKey), http: httpClient}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return "trakt" }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string { return []string{"movies", "series"} }

type traktIds struct {
	Trakt int    `json:"trakt"`
	Slug  string `json:"slug"`
	IMDB  string `json:"imdb"`
	TMDB  int    `json:"tmdb"`
}

type traktMedia struct {
	Title  string   `json:"title"`
	Year   int      `json:"year"`
	IDs    traktIds `json:"ids"`
	Rating float64  `json:"rating"`
}

type traktSearchItem struct {
	Type  string     `json:"type"`
	Movie traktMedia `json:"movie"`
	Show  traktMedia `json:"show"`
}

// Search implements catalog.Provider via /search/movie,show.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	if c.apiKey == "" {
		return nil, fmt.Errorf("TRAKT_CLIENT_ID не задан")
	}
	params := url.Values{}
	params.Set("query", query)
	params.Set("limit", "20")
	params.Set("page", "1")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/search/movie,show?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("trakt-api-key", c.apiKey)
	req.Header.Set("trakt-api-version", "2")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Trakt: HTTP %d", resp.StatusCode)
	}
	var payload []traktSearchItem
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("Trakt: %w", err)
	}
	cards := make([]catalog.MediaCard, 0, len(payload))
	for _, item := range payload {
		var card catalog.MediaCard
		switch item.Type {
		case "movie":
			card = toCard(item.Movie, "movie", "movies")
		case "show":
			card = toCard(item.Show, "series", "series")
		default:
			continue
		}
		if card.Title == "" {
			continue
		}
		cards = append(cards, card)
		if limit > 0 && len(cards) >= limit {
			break
		}
	}
	return cards, nil
}

func toCard(media traktMedia, mediaType, category string) catalog.MediaCard {
	card := catalog.MediaCard{
		ID:        "trakt:" + strconv.Itoa(media.IDs.Trakt),
		MediaType: mediaType,
		Category:  category,
		Title:     media.Title,
		Year:      media.Year,
	}
	if media.IDs.TMDB > 0 {
		tmdbID := media.IDs.TMDB
		card.TMDBID = &tmdbID
	}
	if media.IDs.IMDB != "" {
		imdbID := media.IDs.IMDB
		card.IMDBID = &imdbID
	}
	return card
}
