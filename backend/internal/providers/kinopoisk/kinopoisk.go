// Package kinopoisk implements the Kinopoisk Unofficial API metadata provider.
package kinopoisk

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

const defaultBaseURL = "https://kinopoiskapiunofficial.tech/api"

// Client is a Kinopoisk Unofficial API client.
type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

// New creates a Kinopoisk client.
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
func (c *Client) ID() string { return "kinopoisk_unofficial" }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string { return []string{"movies", "series"} }

type kpFilm struct {
	FilmID         int    `json:"filmId"`
	NameRu         string `json:"nameRu"`
	NameEn         string `json:"nameEn"`
	Year           string `json:"year"`
	Rating         string `json:"rating"`
	PosterURL      string `json:"posterUrl"`
	PosterURLSmall string `json:"posterUrlPreview"`
	Type           string `json:"type"`
}

type kpResponse struct {
	Films []kpFilm `json:"films"`
}

// Search implements catalog.Provider.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	if c.apiKey == "" {
		return nil, fmt.Errorf("KP_API_KEY не задан")
	}
	params := url.Values{}
	params.Set("keyword", query)
	params.Set("page", "1")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v2.1/films/search-by-keyword?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-KEY", c.apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Kinopoisk: HTTP %d", resp.StatusCode)
	}
	var payload kpResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("Kinopoisk: %w", err)
	}
	cards := make([]catalog.MediaCard, 0, len(payload.Films))
	for _, film := range payload.Films {
		if film.FilmID == 0 {
			continue
		}
		cards = append(cards, toCard(film))
		if limit > 0 && len(cards) >= limit {
			break
		}
	}
	return cards, nil
}

func toCard(film kpFilm) catalog.MediaCard {
	id := film.FilmID
	card := catalog.MediaCard{
		ID:        fmt.Sprintf("kp:%d", id),
		KPID:      &id,
		Title:     firstNonEmpty(film.NameRu, film.NameEn),
		Year:      parseYear(film.Year),
		RatingKP:  parseRating(film.Rating),
		PosterURL: firstNonEmpty(film.PosterURL, film.PosterURLSmall),
	}
	if strings.Contains(film.Type, "SERIES") {
		card.MediaType = "series"
		card.Category = "series"
	} else {
		card.MediaType = "movie"
		card.Category = "movies"
	}
	card.OriginalTitle = firstNonEmpty(film.NameEn, film.NameRu)
	return card
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func parseYear(value string) int {
	value = strings.TrimSpace(value)
	if len(value) < 4 {
		return 0
	}
	year, err := strconv.Atoi(value[:4])
	if err != nil {
		return 0
	}
	return year
}

func parseRating(value string) float64 {
	rating, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil {
		return 0
	}
	return rating
}
