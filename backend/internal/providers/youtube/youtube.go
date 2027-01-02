// Package youtube implements a key-free metadata provider backed by the public
// Piped API (a YouTube front-end index). Interchangeable Piped instances come
// from the manifest (metadata_providers.*.instances); dead instances are
// cooled down in memory so the provider never hammers a failed mirror. Video
// page URLs and thumbnails are built from manifest URL templates.
package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/innertube"
	"github.com/thodstein/omnicinema/backend/internal/transport"
	"github.com/thodstein/omnicinema/backend/internal/videocards"
)

const (
	defaultID         = "youtube"
	defaultShelfTitle = "YouTube"
	defaultHomeQuery  = "документальный фильм"
	userAgent         = "OmniCinema-Hub/1.0"
	maxResponseBytes  = 4 << 20
	instanceCooldown  = 60 * time.Second
	homeCardsLimit    = videocards.HomeLimit
)

var reVideoID = regexp.MustCompile(`^[A-Za-z0-9_-]{6,64}$`)

// Options configures the YouTube metadata provider. All endpoints/templates
// come from the manifest.
type Options struct {
	ID                   string
	BaseURL              string
	Instances            []string
	Query                string
	ShelfTitle           string
	SourceURLTemplate    string
	ThumbnailURLTemplate string
	// HTTPClient is used for the Piped instances (split-tunnel/parser proxy).
	HTTPClient *http.Client
	// InnerTubeClient is used for the InnerTube WEB search fallback on
	// BaseURL (SNI-fronted client when the manifest declares front_sni);
	// nil falls back to HTTPClient.
	InnerTubeClient *http.Client
}

// Client is a catalog.Provider backed by Piped instances with an InnerTube
// search fallback.
type Client struct {
	id         string
	baseURL    string
	instances  []string
	query      string
	shelfTitle string
	sourceTmpl string
	thumbTmpl  string
	http       *http.Client
	innerTube  *http.Client
	now        func() time.Time

	mu        sync.Mutex
	cooldowns map[string]time.Time
}

var (
	_ catalog.Provider     = (*Client)(nil)
	_ catalog.HomeProvider = (*Client)(nil)
)

// New creates the YouTube metadata provider.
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
	instances := make([]string, 0, len(opts.Instances))
	for _, instance := range opts.Instances {
		trimmed := strings.TrimRight(strings.TrimSpace(instance), "/")
		if trimmed != "" {
			instances = append(instances, trimmed)
		}
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{
		id:         id,
		baseURL:    strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/"),
		instances:  instances,
		query:      query,
		shelfTitle: shelfTitle,
		sourceTmpl: strings.TrimSpace(opts.SourceURLTemplate),
		thumbTmpl:  strings.TrimSpace(opts.ThumbnailURLTemplate),
		http:       httpClient,
		innerTube:  opts.InnerTubeClient,
		now:        time.Now,
		cooldowns:  make(map[string]time.Time),
	}
}

// innerTubeHTTP returns the client for the InnerTube search fallback: the
// dedicated SNI-fronted client when configured, otherwise the general one.
func (c *Client) innerTubeHTTP() *http.Client {
	if c.innerTube != nil {
		return c.innerTube
	}
	return c.http
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider. YouTube cards carry no age rating
// (Kids is fail-closed: the catalog filters them out).
func (c *Client) Categories() []string { return videocards.CategoriesSupported() }

type pipedSearchItem struct {
	URL          string `json:"url"`
	Type         string `json:"type"`
	Title        string `json:"title"`
	UploaderName string `json:"uploaderName"`
	Duration     int    `json:"duration"`
	Views        int64  `json:"views"`
	Thumbnail    string `json:"thumbnail"`
	ThumbnailURL string `json:"thumbnailUrl"`
	IsShort      bool   `json:"isShort"`
}

type pipedSearchResponse struct {
	Items []pipedSearchItem `json:"items"`
}

// Search implements catalog.Provider via Piped /search?filter=videos.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("youtube: пустой поисковый запрос")
	}
	if len(c.instances) == 0 {
		return nil, errors.New("youtube: instances не заданы в манифесте")
	}
	limit = videocards.NormalizeLimit(limit)
	items, err := c.searchPiped(ctx, query)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	cards := make([]catalog.MediaCard, 0, limit)
	for _, item := range items {
		videoID := pipedVideoID(item.URL)
		if videoID == "" || seen[videoID] {
			continue
		}
		if kind := strings.ToLower(strings.TrimSpace(item.Type)); kind != "" && kind != "stream" {
			continue
		}
		if item.IsShort {
			continue
		}
		if item.Duration > 0 && item.Duration < videocards.MinVideoSeconds {
			continue
		}
		title := videocards.CleanTitle(item.Title)
		if title == "" || videocards.IsNoiseTitle(title) {
			continue
		}
		seen[videoID] = true
		card := c.buildCard(videoID, title, item)
		cards = append(cards, card)
		if len(cards) >= limit {
			break
		}
	}
	if cards == nil {
		cards = []catalog.MediaCard{}
	}
	return cards, nil
}

func (c *Client) buildCard(videoID, title string, item pipedSearchItem) catalog.MediaCard {
	mediaType, category := videocards.Classify(title, item.Duration)
	thumbnail := strings.TrimSpace(item.ThumbnailURL)
	if thumbnail == "" {
		thumbnail = strings.TrimSpace(item.Thumbnail)
	}
	if !videocards.IsHTTPURL(thumbnail) {
		thumbnail = videocards.RenderTemplate(c.thumbTmpl, map[string]string{"video_id": videoID})
	}
	if !videocards.IsHTTPURL(thumbnail) {
		thumbnail = ""
	}
	sourceURL := videocards.RenderTemplate(c.sourceTmpl, map[string]string{"video_id": videoID})
	if !videocards.IsHTTPURL(sourceURL) {
		sourceURL = ""
	}
	overview := ""
	if uploader := videocards.CleanTitle(item.UploaderName); uploader != "" {
		overview = "Канал: " + uploader
	}
	card := catalog.MediaCard{
		ID:        "youtube:" + videoID,
		MediaType: mediaType,
		Category:  category,
		Title:     title,
		Year:      videocards.ExtractYear(title),
		PosterURL: thumbnail,
		Overview:  overview,
		SourceURL: sourceURL,
	}
	return card
}

// Home implements catalog.HomeProvider: returns the provider shelf and its
// contribution to the shared "Все источники" gallery.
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

// searchPiped searches YouTube through the manifest Piped instances and falls
// back to YouTube's own InnerTube WEB search when every instance fails or is
// cooling down, so the catalog shelf survives dead Piped mirrors.
func (c *Client) searchPiped(ctx context.Context, query string) ([]pipedSearchItem, error) {
	items, err := c.searchPipedInstances(ctx, query)
	if err == nil {
		return items, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	fallback, fallbackErr := c.searchInnerTube(ctx, query)
	if fallbackErr == nil {
		return fallback, nil
	}
	return nil, errors.Join(err, fallbackErr)
}

func (c *Client) searchPipedInstances(ctx context.Context, query string) ([]pipedSearchItem, error) {
	var lastErr error
	for _, instance := range c.instances {
		if c.inCooldown(instance) {
			continue
		}
		items, err := c.searchInstance(ctx, instance, query)
		if err != nil {
			c.markFailure(instance)
			lastErr = err
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		c.markSuccess(instance)
		return items, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, errors.New("youtube: все Piped-инстансы временно недоступны")
}

// searchInnerTube posts a WEB search to the manifest base_url through
// internal/innertube and maps the items to the Piped item shape. A valid
// response without videos yields an empty slice and nil error.
func (c *Client) searchInnerTube(ctx context.Context, query string) ([]pipedSearchItem, error) {
	if c.baseURL == "" {
		return nil, errors.New("youtube: base_url не задан в манифесте")
	}
	found, err := innertube.Search(ctx, c.innerTubeHTTP(), c.baseURL, query)
	if err != nil {
		return nil, fmt.Errorf("youtube: %w", transport.SafeNetworkError(err))
	}
	out := make([]pipedSearchItem, 0, len(found))
	for _, item := range found {
		out = append(out, pipedSearchItem{
			URL:          "/watch?v=" + item.VideoID,
			Type:         "stream",
			Title:        item.Title,
			UploaderName: item.Uploader,
			Duration:     item.Duration,
			IsShort:      item.IsShort,
		})
	}
	return out, nil
}

func (c *Client) searchInstance(ctx context.Context, instance, query string) ([]pipedSearchItem, error) {
	endpoint := instance + "/search?" + url.Values{
		"q":      {query},
		"filter": {"videos"},
	}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("youtube: некорректный запрос поиска")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("youtube: Piped недоступен: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if readErr != nil {
		return nil, fmt.Errorf("youtube: чтение ответа Piped: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("youtube: Piped HTTP %d", resp.StatusCode)
	}
	var payload pipedSearchResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("youtube: разбор ответа Piped: %w", err)
	}
	return payload.Items, nil
}

func (c *Client) inCooldown(instance string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	until, ok := c.cooldowns[instance]
	if !ok {
		return false
	}
	if c.now().Before(until) {
		return true
	}
	delete(c.cooldowns, instance)
	return false
}

func (c *Client) markFailure(instance string) {
	c.mu.Lock()
	c.cooldowns[instance] = c.now().Add(instanceCooldown)
	c.mu.Unlock()
}

func (c *Client) markSuccess(instance string) {
	c.mu.Lock()
	delete(c.cooldowns, instance)
	c.mu.Unlock()
}

func pipedVideoID(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}
	parsed, err := url.Parse(rawURL)
	if err == nil {
		if id := strings.TrimSpace(parsed.Query().Get("v")); reVideoID.MatchString(id) {
			return id
		}
		path := strings.Trim(parsed.Path, "/")
		for _, prefix := range []string{"watch/", "shorts/", "embed/"} {
			if strings.HasPrefix(path, prefix) {
				id := strings.TrimPrefix(path, prefix)
				if idx := strings.IndexAny(id, "/?#"); idx >= 0 {
					id = id[:idx]
				}
				if reVideoID.MatchString(id) {
					return id
				}
			}
		}
	}
	// Bare video ids are not accepted from Piped urls; only /watch?v= or
	// explicit path forms above.
	return ""
}

func stringInSlice(value string, list []string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
