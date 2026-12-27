// Package jikan implements the Jikan v4 (MyAnimeList) public metadata provider
// for the doramas/anime catalog segment. The API is key-free but rate-limited;
// HTTP 429 is surfaced as an error to the caller.
package jikan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

const (
	maxPageSize = 20
	userAgent   = "OmniCinema-Hub/1.0"
)

// Client is a Jikan v4 API client.
type Client struct {
	baseURL string
	http    *http.Client
}

var _ catalog.Provider = (*Client)(nil)

// New creates a Jikan client. baseURL comes from the manifest and is required.
func New(baseURL string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"), http: httpClient}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return "jikan" }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string { return []string{"doramas"} }

type response struct {
	Data []anime `json:"data"`
}

type titleEntry struct {
	Type  string `json:"type"`
	Title string `json:"title"`
}

type imageSet struct {
	ImageURL      string `json:"image_url"`
	LargeImageURL string `json:"large_image_url"`
	SmallImageURL string `json:"small_image_url"`
}

type anime struct {
	MalID         int          `json:"mal_id"`
	Title         string       `json:"title"`
	TitleEnglish  string       `json:"title_english"`
	TitleJapanese string       `json:"title_japanese"`
	Titles        []titleEntry `json:"titles"`
	Year          int          `json:"year"`
	Aired         struct {
		From string `json:"from"`
	} `json:"aired"`
	Score  float64 `json:"score"`
	Type   string  `json:"type"`
	Images struct {
		JPG  imageSet `json:"jpg"`
		WebP imageSet `json:"webp"`
	} `json:"images"`
}

// Search implements catalog.Provider via GET /anime?q=…&limit=…&sfw=true.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("Jikan: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, errors.New("Jikan: base_url не задан")
	}
	pageSize := limit
	if pageSize <= 0 || pageSize > maxPageSize {
		pageSize = maxPageSize
	}

	params := url.Values{}
	params.Set("q", query)
	params.Set("limit", strconv.Itoa(pageSize))
	params.Set("sfw", "true")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/anime?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("Jikan: не удалось создать запрос: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Jikan: запрос не выполнен: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, fmt.Errorf("Jikan: HTTP %d: превышен лимит запросов", resp.StatusCode)
		}
		return nil, fmt.Errorf("Jikan: ошибка HTTP %d", resp.StatusCode)
	}

	var payload response
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("Jikan: некорректный JSON в ответе: %w", err)
	}

	cards := make([]catalog.MediaCard, 0, len(payload.Data))
	for _, item := range payload.Data {
		card, ok := toCard(item)
		if !ok {
			continue
		}
		cards = append(cards, card)
		if limit > 0 && len(cards) >= limit {
			break
		}
	}
	return cards, nil
}

func toCard(a anime) (catalog.MediaCard, bool) {
	if a.MalID <= 0 {
		return catalog.MediaCard{}, false
	}
	russian := ""
	for _, entry := range a.Titles {
		if strings.EqualFold(strings.TrimSpace(entry.Type), "Russian") {
			if title := strings.TrimSpace(entry.Title); title != "" {
				russian = title
				break
			}
		}
	}
	title := firstNonEmpty(russian, a.TitleEnglish, a.Title, a.TitleJapanese)
	if title == "" {
		return catalog.MediaCard{}, false
	}
	original := firstNonEmpty(a.TitleJapanese, a.TitleEnglish, a.Title)
	year := a.Year
	if year <= 0 {
		year = parseYear(a.Aired.From)
	}
	return catalog.MediaCard{
		ID:            "jikan:" + strconv.Itoa(a.MalID),
		MediaType:     "dorama",
		Category:      "doramas",
		Title:         title,
		OriginalTitle: original,
		Year:          year,
		Rating:        jikanRating(a.Score),
		RatingSource:  "jikan",
		PosterURL:     posterURL(a.Images.JPG, a.Images.WebP),
	}, true
}

func jikanRating(score float64) float64 {
	if score > 0 && score <= 10 {
		return score
	}
	return 0
}

func posterURL(jpg, webp imageSet) string {
	for _, candidate := range []string{
		jpg.LargeImageURL, jpg.ImageURL, jpg.SmallImageURL,
		webp.LargeImageURL, webp.ImageURL, webp.SmallImageURL,
	} {
		if isHTTPURL(candidate) {
			return strings.TrimSpace(candidate)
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

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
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
