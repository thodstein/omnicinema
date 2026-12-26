// Package shikimori implements the Shikimori metadata provider (anime/dorama
// search) used by the doramas segment.
package shikimori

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

const defaultBaseURL = "https://shikimori.one/api"

// Client is a Shikimori API client (public API, requires a descriptive User-Agent).
type Client struct {
	baseURL  string
	origin   string
	language string
	http     *http.Client
}

// New creates a Shikimori client. baseURL points to the API root (…/api).
func New(baseURL, language string, httpClient *http.Client) *Client {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultBaseURL
	}
	baseURL = strings.TrimRight(baseURL, "/")
	origin := ""
	if parsed, err := url.Parse(baseURL); err == nil {
		origin = parsed.Scheme + "://" + parsed.Host
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{baseURL: baseURL, origin: origin, language: language, http: httpClient}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return "shikimori" }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string { return []string{"doramas"} }

type shikimoriAnime struct {
	ID      int      `json:"id"`
	Name    string   `json:"name"`
	Russian string   `json:"russian"`
	Kind    string   `json:"kind"`
	Score   flexText `json:"score"`
	AiredOn string   `json:"aired_on"`
	Image   struct {
		Original string `json:"original"`
		Preview  string `json:"preview"`
	} `json:"image"`
}

// flexText accepts either a JSON string or number (Shikimori mixes both).
type flexText string

func (f *flexText) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "null" {
		*f = ""
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		*f = flexText(text)
		return nil
	}
	*f = flexText(trimmed)
	return nil
}

// Search implements catalog.Provider via GET /animes?search=…&limit=….
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	params := url.Values{}
	params.Set("search", query)
	params.Set("limit", "20")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/animes?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Shikimori: HTTP %d", resp.StatusCode)
	}
	var payload []shikimoriAnime
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("Shikimori: %w", err)
	}
	cards := make([]catalog.MediaCard, 0, len(payload))
	for _, anime := range payload {
		if anime.ID == 0 {
			continue
		}
		title := strings.TrimSpace(anime.Russian)
		if title == "" {
			title = strings.TrimSpace(anime.Name)
		}
		if title == "" {
			continue
		}
		poster := anime.Image.Original
		if poster == "" {
			poster = anime.Image.Preview
		}
		cards = append(cards, catalog.MediaCard{
			ID:            "shikimori:" + strconv.Itoa(anime.ID),
			MediaType:     "dorama",
			Category:      "doramas",
			Title:         title,
			OriginalTitle: strings.TrimSpace(anime.Name),
			Year:          parseYear(anime.AiredOn),
			PosterURL:     absoluteURL(c.origin, poster),
		})
		if limit > 0 && len(cards) >= limit {
			break
		}
	}
	return cards, nil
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

func absoluteURL(origin, path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return origin + path
}
