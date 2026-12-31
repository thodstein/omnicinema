// Package rutube implements a key-free metadata provider backed by Rutube's
// public search API. Cards keep the Rutube video id ("rutube:<id>") so the
// Rutube balancer can resolve the exact video without another search.
package rutube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/transport"
	"github.com/thodstein/omnicinema/backend/internal/videocards"
)

const (
	defaultID         = "rutube"
	defaultShelfTitle = "RuTube"
	defaultHomeQuery  = "фильм"
	browserUA         = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	maxResponseBytes  = 8 << 20
	searchLimit       = 30
	homeCardsLimit    = videocards.HomeLimit
)

var reVideoID = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

// Options configures the RuTube metadata provider. base_url and
// source_url_template come from the manifest.
type Options struct {
	ID                string
	BaseURL           string
	Query             string
	ShelfTitle        string
	SourceURLTemplate string
	HTTPClient        *http.Client
}

// Client is a catalog.Provider backed by Rutube search.
type Client struct {
	id         string
	baseURL    string
	query      string
	shelfTitle string
	sourceTmpl string
	http       *http.Client
}

var (
	_ catalog.Provider     = (*Client)(nil)
	_ catalog.HomeProvider = (*Client)(nil)
)

// New creates the RuTube metadata provider.
func New(opts Options) *Client {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = defaultID
	}
	shelfTitle := strings.TrimSpace(opts.ShelfTitle)
	if shelfTitle == "" {
		shelfTitle = defaultShelfTitle
	}
	query := strings.TrimSpace(opts.Query)
	if query == "" {
		query = defaultHomeQuery
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{
		id:         id,
		baseURL:    strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/"),
		query:      query,
		shelfTitle: shelfTitle,
		sourceTmpl: strings.TrimSpace(opts.SourceURLTemplate),
		http:       httpClient,
	}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string { return videocards.CategoriesSupported() }

type rutubeAuthor struct {
	Name string `json:"name"`
}

type rutubeCategory struct {
	Name string `json:"name"`
}

type rutubeVideo struct {
	ID           string         `json:"id"`
	Title        string         `json:"title"`
	Description  string         `json:"description"`
	Duration     int            `json:"duration"`
	ThumbnailURL string         `json:"thumbnail_url"`
	Author       rutubeAuthor   `json:"author"`
	Category     rutubeCategory `json:"category"`
	IsAdult      bool           `json:"is_adult"`
	IsHidden     bool           `json:"is_hidden"`
	IsDeleted    bool           `json:"is_deleted"`
	IsLocked     bool           `json:"is_locked"`
	IsAudio      bool           `json:"is_audio"`
	IsPaid       bool           `json:"is_paid"`
	IsLivestream bool           `json:"is_livestream"`
	IsOnAir      bool           `json:"is_on_air"`
}

type searchResponse struct {
	Results []rutubeVideo `json:"results"`
}

// Search implements catalog.Provider.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("rutube: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, errors.New("rutube: base_url не задан в манифесте")
	}
	limit = videocards.NormalizeLimit(limit)
	requestLimit := searchLimit
	if limit > requestLimit {
		requestLimit = limit
	}
	endpoint := c.baseURL + "/api/search/video/?" + url.Values{
		"query": {query},
		"limit": {strconv.Itoa(requestLimit)},
	}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("rutube: некорректный запрос поиска")
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Referer", c.baseURL+"/")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("rutube: поиск недоступен: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if readErr != nil {
		return nil, fmt.Errorf("rutube: чтение ответа поиска: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("rutube: поиск HTTP %d", resp.StatusCode)
	}
	var payload searchResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("rutube: разбор ответа поиска: %w", err)
	}
	seen := map[string]bool{}
	cards := make([]catalog.MediaCard, 0, limit)
	for _, video := range payload.Results {
		if video.IsAdult || video.IsHidden || video.IsDeleted || video.IsLocked ||
			video.IsAudio || video.IsPaid || video.IsLivestream || video.IsOnAir {
			continue
		}
		id := strings.TrimSpace(video.ID)
		if !reVideoID.MatchString(id) || seen[id] {
			continue
		}
		title := videocards.CleanTitle(video.Title)
		if title == "" || videocards.IsNoiseTitle(title) {
			continue
		}
		if video.Duration > 0 && video.Duration < videocards.MinVideoSeconds {
			continue
		}
		seen[id] = true
		mediaType, category := classify(video, title)
		poster := strings.TrimSpace(video.ThumbnailURL)
		if !videocards.IsHTTPURL(poster) {
			poster = ""
		}
		sourceURL := videocards.RenderTemplate(c.sourceTmpl, map[string]string{"video_id": id})
		if !videocards.IsHTTPURL(sourceURL) {
			sourceURL = ""
		}
		cards = append(cards, catalog.MediaCard{
			ID:        "rutube:" + id,
			MediaType: mediaType,
			Category:  category,
			Title:     title,
			Year:      videocards.ExtractYear(title),
			PosterURL: poster,
			Overview:  videocards.CleanOverview(video.Description),
			SourceURL: sourceURL,
		})
		if len(cards) >= limit {
			break
		}
	}
	if cards == nil {
		cards = []catalog.MediaCard{}
	}
	return cards, nil
}

// Home implements catalog.HomeProvider.
func (c *Client) Home(ctx context.Context, category string) ([]catalog.Shelf, error) {
	if category != "" && !stringInSlice(category, videocards.CategoriesSupported()) {
		return []catalog.Shelf{}, nil
	}
	cards, err := c.Search(ctx, c.query, homeCardsLimit)
	if err != nil {
		return nil, err
	}
	if category != "" {
		cards = videocards.FilterByCategory(cards, category)
	}
	return videocards.Shelves(c.id, c.shelfTitle, cards), nil
}

func classify(video rutubeVideo, title string) (string, string) {
	category := strings.ToLower(strings.TrimSpace(video.Category.Name))
	switch {
	case category == "сериалы":
		return "series", "series"
	case category == "концерты":
		return "concert", "concerts"
	case category == "клипы" || category == "музыка":
		return "clip", "clips"
	case category == "фильмы" || category == "кино":
		return "movie", "movies"
	}
	return videocards.Classify(title, video.Duration)
}

func stringInSlice(value string, list []string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
