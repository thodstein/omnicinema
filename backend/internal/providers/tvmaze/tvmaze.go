// Package tvmaze implements the TVMaze public metadata provider (TV shows) for
// the series catalog segment. The API is key-free; TVMaze ratings are not
// mapped to TMDB/KP fields to avoid distorting those scores.
package tvmaze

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

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

const (
	defaultLimit = 20
	userAgent    = "OmniCinema-Hub/1.0"
)

var htmlTagPattern = regexp.MustCompile(`(?s)<[^>]*>`)

// cleanSummary strips HTML tags/entities from the TVMaze summary and
// collapses whitespace so the overview fits the MediaCard contract.
func cleanSummary(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	stripped := htmlTagPattern.ReplaceAllString(raw, " ")
	unescaped := html.UnescapeString(stripped)
	return strings.Join(strings.Fields(unescaped), " ")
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

// Client is a TVMaze public API client.
type Client struct {
	baseURL string
	http    *http.Client
}

var _ catalog.Provider = (*Client)(nil)

// New creates a TVMaze client. baseURL comes from the manifest and is required.
func New(baseURL string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"), http: httpClient}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return "tvmaze" }

// Categories implements catalog.Provider. TVMaze indexes TV shows only.
func (c *Client) Categories() []string { return []string{"series"} }

type searchResult struct {
	Score float64 `json:"score"`
	Show  show    `json:"show"`
}

type show struct {
	ID        int      `json:"id"`
	Name      string   `json:"name"`
	Premiered string   `json:"premiered"`
	Genres    []string `json:"genres"`
	Rating    struct {
		Average float64 `json:"average"`
	} `json:"rating"`
	Image struct {
		Medium   string `json:"medium"`
		Original string `json:"original"`
	} `json:"image"`
	Externals struct {
		IMDB string `json:"imdb"`
		TVDB int    `json:"thetvdb"`
	} `json:"externals"`
	Type     string `json:"type"`
	Language string `json:"language"`
	Network  struct {
		Name    string `json:"name"`
		Country struct {
			Code string `json:"code"`
		} `json:"country"`
	} `json:"network"`
	Summary string `json:"summary"`
}

// Search implements catalog.Provider via GET /search/shows?q=….
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("TVMaze: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, errors.New("TVMaze: base_url не задан")
	}
	if limit <= 0 {
		limit = defaultLimit
	}

	params := url.Values{}
	params.Set("q", query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/search/shows?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("TVMaze: не удалось создать запрос: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("TVMaze: запрос не выполнен: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, fmt.Errorf("TVMaze: HTTP %d: превышен лимит запросов", resp.StatusCode)
		}
		return nil, fmt.Errorf("TVMaze: ошибка HTTP %d", resp.StatusCode)
	}

	var payload []searchResult
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("TVMaze: некорректный JSON в ответе: %w", err)
	}

	cards := make([]catalog.MediaCard, 0, len(payload))
	for _, item := range payload {
		card, ok := toCard(item.Show)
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

func toCard(s show) (catalog.MediaCard, bool) {
	if s.ID <= 0 {
		return catalog.MediaCard{}, false
	}
	name := strings.TrimSpace(s.Name)
	if name == "" {
		return catalog.MediaCard{}, false
	}
	poster := strings.TrimSpace(s.Image.Original)
	if !isHTTPURL(poster) {
		poster = strings.TrimSpace(s.Image.Medium)
	}
	if !isHTTPURL(poster) {
		poster = ""
	}
	card := catalog.MediaCard{
		ID:            "tvmaze:" + strconv.Itoa(s.ID),
		MediaType:     "series",
		Category:      "series",
		Title:         name,
		OriginalTitle: name,
		Year:          parseYear(s.Premiered),
		PosterURL:     poster,
		Overview:      cleanSummary(s.Summary),
		Genres:        cleanGenres(s.Genres),
	}
	if imdb := strings.TrimSpace(s.Externals.IMDB); imdb != "" {
		card.IMDBID = &imdb
	}
	if s.Rating.Average > 0 && s.Rating.Average <= 10 {
		card.Rating = s.Rating.Average
		card.RatingSource = "tvmaze"
	}
	return card, true
}

func isHTTPURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

func parseYear(date string) int {
	date = strings.TrimSpace(date)
	if len(date) < 4 {
		return 0
	}
	year, err := strconv.Atoi(date[:4])
	if err != nil {
		return 0
	}
	return year
}
