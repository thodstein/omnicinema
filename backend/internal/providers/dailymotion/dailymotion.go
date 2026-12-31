// Package dailymotion provides key-free metadata for concerts and clips from
// the public Dailymotion Data API (api.dailymotion.com). Stream URLs are
// resolved separately by the dailymotion balancer via the player metadata
// endpoint configured in the manifest.
package dailymotion

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/transport"
)

// Client implements a Dailymotion catalog provider for one category.
type Client struct {
	id           string
	apiBase      string
	playerBase   string
	category     string
	mediaType    string
	shelfTitle   string
	defaultQuery string
	http         *http.Client
}

// New creates a Dailymotion provider instance. id is the manifest provider id
// (e.g. dailymotion_concerts), category is concerts|clips.
func New(id, apiBase, playerBase, category, mediaType, shelfTitle, defaultQuery string, httpClient *http.Client) *Client {
	if strings.TrimSpace(id) == "" {
		id = "dailymotion_" + category
	}
	// apiBase/playerBase must come from the manifest (no hardcoded domains).
	if strings.TrimSpace(mediaType) == "" {
		mediaType = "clip"
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{
		id:           id,
		apiBase:      strings.TrimRight(strings.TrimSpace(apiBase), "/"),
		playerBase:   strings.TrimRight(strings.TrimSpace(playerBase), "/"),
		category:     category,
		mediaType:    mediaType,
		shelfTitle:   shelfTitle,
		defaultQuery: defaultQuery,
		http:         httpClient,
	}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string {
	if c.category == "" {
		return nil
	}
	return []string{c.category}
}

type videoList struct {
	List []struct {
		ID              string `json:"id"`
		Title           string `json:"title"`
		Thumbnail480URL string `json:"thumbnail_480_url"`
		URL             string `json:"url"`
		Duration        int    `json:"duration"`
		CreatedTime     int64  `json:"created_time"`
		Owner           struct {
			Screenname string `json:"screenname"`
		} `json:"owner"`
	} `json:"list"`
}

// Search implements catalog.Provider.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("Dailymotion: пустой поисковый запрос")
	}
	if c.apiBase == "" {
		return nil, fmt.Errorf("Dailymotion: base_url не задан в манифесте")
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	params := url.Values{}
	params.Set("search", query)
	params.Set("fields", "id,title,thumbnail_480_url,url,duration,created_time,owner.screenname")
	params.Set("limit", strconv.Itoa(limit))
	params.Set("page", "1")
	endpoint := c.apiBase + "/videos?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Dailymotion: запрос: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, fmt.Errorf("Dailymotion: HTTP 429: превышен лимит запросов")
		}
		return nil, fmt.Errorf("Dailymotion: HTTP %d", resp.StatusCode)
	}
	var payload videoList
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("Dailymotion: некорректный JSON: %w", err)
	}
	cards := make([]catalog.MediaCard, 0, len(payload.List))
	seen := map[string]bool{}
	for _, item := range payload.List {
		id := strings.TrimSpace(item.ID)
		title := strings.TrimSpace(item.Title)
		if id == "" || title == "" || seen[id] {
			continue
		}
		seen[id] = true
		year := 0
		if item.CreatedTime > 0 {
			year = time.Unix(item.CreatedTime, 0).UTC().Year()
		}
		poster := strings.TrimSpace(item.Thumbnail480URL)
		if !isHTTPURL(poster) {
			poster = ""
		}
		sourceURL := strings.TrimSpace(item.URL)
		if !isHTTPURL(sourceURL) {
			sourceURL = ""
		}
		cards = append(cards, catalog.MediaCard{
			ID:            "dailymotion:" + id,
			MediaType:     c.mediaType,
			Category:      c.category,
			Title:         title,
			OriginalTitle: strings.TrimSpace(item.Owner.Screenname),
			Year:          year,
			PosterURL:     poster,
			SourceURL:     sourceURL,
		})
		if limit > 0 && len(cards) >= limit {
			break
		}
	}
	return cards, nil
}

// Home implements catalog.HomeProvider.
func (c *Client) Home(ctx context.Context, category string) ([]catalog.Shelf, error) {
	if category != "" && category != c.category {
		return nil, nil
	}
	query := c.defaultQuery
	if strings.TrimSpace(query) == "" {
		query = c.category
	}
	cards, err := c.Search(ctx, query, 24)
	if err != nil {
		return nil, err
	}
	if len(cards) == 0 {
		return nil, nil
	}
	title := c.shelfTitle
	if title == "" {
		title = c.category
	}
	return []catalog.Shelf{{ID: c.category, Title: title, Items: cards}}, nil
}

var reVideoID = regexp.MustCompile(`(?:/video/|dai\.ly/|/embed/video/)([A-Za-z0-9_-]{1,32})`)
var reStrictID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

func isHTTPURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

// DailymotionID extracts the video id from MediaID or a Dailymotion URL.
// Only a strict [A-Za-z0-9_-]{1,32} token is ever returned, so paths or
// traversal fragments can never reach the player metadata endpoint.
func DailymotionID(mediaID, sourceURL string) string {
	mediaID = strings.TrimSpace(mediaID)
	if strings.HasPrefix(mediaID, "dailymotion:") {
		id := strings.TrimSpace(strings.TrimPrefix(mediaID, "dailymotion:"))
		if reStrictID.MatchString(id) {
			return id
		}
		return ""
	}
	if mediaID != "" && reStrictID.MatchString(mediaID) {
		return mediaID
	}
	trimmedURL := strings.TrimSpace(sourceURL)
	if trimmedURL == "" {
		return ""
	}
	parsed, err := url.Parse(trimmedURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return ""
	}
	if match := reVideoID.FindStringSubmatch(parsed.Host + parsed.Path); len(match) == 2 && reStrictID.MatchString(match[1]) {
		return match[1]
	}
	return ""
}
