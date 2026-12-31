// Package vkvideo implements a key-free metadata provider for VK Video. It
// mirrors the anonymous token + catalog.getVideoSearchWeb2 flow of the VK Video
// balancer adapter: the token endpoint, API base URL and client id come from
// the manifest. Cards keep enough data (owner_id_video_id, title, duration,
// image) for the exact resolve path in the balancer.
package vkvideo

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
	"sync"
	"time"
	"unicode"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/transport"
	"github.com/thodstein/omnicinema/backend/internal/videocards"
)

const (
	defaultID          = "vkvideo"
	defaultShelfTitle  = "VK Видео"
	defaultHomeQuery   = "фильм"
	browserUA          = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	maxResponseBytes   = 12 << 20
	tokenFallbackTTL   = 24 * time.Hour
	tokenSafety        = 60 * time.Second
	tokenFormScopes    = "audio_anonymous,video_anonymous,photos_anonymous,profile_anonymous"
	providerAPIVersion = "5.264"
	homeCardsLimit     = videocards.HomeLimit
)

var (
	reNoisePhrases  = regexp.MustCompile(`(?i)blu[\s-]?ray|bd[\s-]?rip|web[\s-]?dl|web[\s-]?rip|full[\s-]?hd|hevc|h[\s.]?265|x265|avc|h[\s.]?264|x264|dvdrip|hdtv|remux`)
	reNoiseCyrillic = regexp.MustCompile(`(?i)дубляж\w*|многоголос\w*|лиценз\w*|озвуч\w*|субтитр\w*|смотреть|онлайн|бесплатно`)
	reAgeMarker     = regexp.MustCompile(`\b\d{1,2}\s*\+`)
	reTitleBrackets = regexp.MustCompile(`\([^()]*\)|\[[^\[\]]*\]`)
	reTitleExt      = regexp.MustCompile(`(?i)\.(?:mp4|mkv|webm|avi|mov|m4v)\s*$`)

	noiseTokens = map[string]bool{
		"4k": true, "uhd": true, "hdr": true, "hdr10": true, "sdr": true,
		"hd": true, "fhd": true, "fullhd": true, "bluray": true, "bdrip": true,
		"webdl": true, "webrip": true, "hdtv": true, "dvdrip": true, "remux": true,
		"hevc": true, "h265": true, "x265": true, "avc": true, "h264": true, "x264": true,
		"1080p": true, "1080i": true, "720p": true, "2160p": true, "1440p": true,
		"480p": true, "360p": true, "240p": true, "144p": true,
	}
	noiseNumbers = map[string]bool{
		"144": true, "240": true, "360": true, "480": true, "720": true, "1080": true, "1440": true, "2160": true,
	}
)

// Options configures the VK Video metadata provider. Endpoints come from the
// manifest (base_url, auth_url, client_id, source_url_template).
type Options struct {
	ID                string
	BaseURL           string
	AuthURL           string
	ClientID          string
	Query             string
	ShelfTitle        string
	SourceURLTemplate string
	HTTPClient        *http.Client
}

// Client is a catalog.Provider backed by the VK Video anonymous API.
type Client struct {
	id         string
	baseURL    string
	authURL    string
	clientID   string
	query      string
	shelfTitle string
	sourceTmpl string
	http       *http.Client
	now        func() time.Time

	mu           sync.Mutex
	token        string
	tokenExpires time.Time
}

var (
	_ catalog.Provider     = (*Client)(nil)
	_ catalog.HomeProvider = (*Client)(nil)
)

// New creates the VK Video metadata provider.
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
		authURL:    strings.TrimSpace(opts.AuthURL),
		clientID:   strings.TrimSpace(opts.ClientID),
		query:      query,
		shelfTitle: shelfTitle,
		sourceTmpl: strings.TrimSpace(opts.SourceURLTemplate),
		http:       httpClient,
		now:        time.Now,
	}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string { return videocards.CategoriesSupported() }

type vkImage struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// UnmarshalJSON accepts VK's object form ({url,width,height}), an array of
// sized images (the largest is picked) and a plain URL string.
func (img *vkImage) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var raw string
		if err := json.Unmarshal(data, &raw); err != nil {
			return nil
		}
		img.URL = raw
		return nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var list []vkImage
		if err := json.Unmarshal(data, &list); err != nil {
			return nil
		}
		best := vkImage{}
		for _, item := range list {
			if strings.TrimSpace(item.URL) == "" {
				continue
			}
			if best.URL == "" || item.Width*item.Height > best.Width*best.Height {
				best = item
			}
		}
		*img = best
		return nil
	}
	type plain vkImage
	var obj plain
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	*img = vkImage(obj)
	return nil
}

type vkVideo struct {
	ID          int64   `json:"id"`
	OwnerID     int64   `json:"owner_id"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Duration    int     `json:"duration"`
	Type        string  `json:"type"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	Image       vkImage `json:"image"`
	FirstFrame  vkImage `json:"first_frame"`
}

type vkCatalogItem struct {
	Video vkVideo `json:"video"`
}

type vkSearchResponse struct {
	CatalogVideos []vkCatalogItem `json:"catalog_videos"`
	Videos        []vkCatalogItem `json:"videos"`
}

// Search implements catalog.Provider.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("vkvideo: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, errors.New("vkvideo: base_url не задан в манифесте")
	}
	if c.authURL == "" {
		return nil, errors.New("vkvideo: auth_url не задан в манифесте")
	}
	if c.clientID == "" {
		return nil, errors.New("vkvideo: client_id не задан в манифесте")
	}
	limit = videocards.NormalizeLimit(limit)
	items, err := c.search(ctx, query)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	cards := make([]catalog.MediaCard, 0, limit)
	for _, video := range items {
		if video.ID <= 0 || video.OwnerID == 0 {
			continue
		}
		if kind := strings.ToLower(strings.TrimSpace(video.Type)); kind != "" && kind != "video" {
			continue
		}
		key := fmt.Sprintf("%d_%d", video.OwnerID, video.ID)
		if seen[key] {
			continue
		}
		rawTitle := videocards.CleanTitle(video.Title)
		if rawTitle == "" {
			continue
		}
		if video.Duration > 0 && video.Duration < videocards.MinVideoSeconds {
			continue
		}
		if videocards.IsNoiseTitle(rawTitle) {
			continue
		}
		title := cleanVKTitle(rawTitle)
		if title == "" {
			title = rawTitle
		}
		seen[key] = true
		mediaType, category := videocards.Classify(title, video.Duration)
		poster := strings.TrimSpace(video.Image.URL)
		if !videocards.IsHTTPURL(poster) {
			poster = strings.TrimSpace(video.FirstFrame.URL)
		}
		if !videocards.IsHTTPURL(poster) {
			poster = ""
		}
		sourceURL := videocards.RenderTemplate(c.sourceTmpl, map[string]string{
			"owner_id": strconv.FormatInt(video.OwnerID, 10),
			"video_id": strconv.FormatInt(video.ID, 10),
		})
		if !videocards.IsHTTPURL(sourceURL) {
			sourceURL = ""
		}
		year := videocards.ExtractYear(rawTitle)
		if year == 0 {
			year = videocards.ExtractYear(video.Description)
		}
		cards = append(cards, catalog.MediaCard{
			ID:        fmt.Sprintf("vkvideo:%s", key),
			MediaType: mediaType,
			Category:  category,
			Title:     title,
			Year:      year,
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

func (c *Client) search(ctx context.Context, query string) ([]vkVideo, error) {
	form := url.Values{"q": {query}}
	var payload vkSearchResponse
	if err := c.postAPI(ctx, "catalog.getVideoSearchWeb2", form, &payload); err != nil {
		return nil, fmt.Errorf("vkvideo: поиск: %w", err)
	}
	items := payload.CatalogVideos
	if len(items) == 0 {
		items = payload.Videos
	}
	videos := make([]vkVideo, 0, len(items))
	for _, item := range items {
		videos = append(videos, item.Video)
	}
	return videos, nil
}

func (c *Client) accessToken(ctx context.Context, force bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !force && c.token != "" && c.now().Before(c.tokenExpires.Add(-tokenSafety)) {
		return c.token, nil
	}
	form := url.Values{
		"app_id":                  {c.clientID},
		"version":                 {"1"},
		"client_id":               {c.clientID},
		"isApiOauthAnonymEnabled": {"false"},
		"scopes":                  {tokenFormScopes},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.authURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", errors.New("vkvideo: некорректный запрос токена")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("vkvideo: получение анонимного токена: %w", transport.SafeNetworkError(err))
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	if readErr != nil {
		return "", fmt.Errorf("vkvideo: чтение токена: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("vkvideo: токен HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Type  string `json:"type"`
		Error string `json:"error"`
		Data  struct {
			AccessToken string `json:"access_token"`
			Expires     int64  `json:"expires"`
			ExpiredAt   int64  `json:"expired_at"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("vkvideo: некорректный ответ токена: %w", err)
	}
	token := strings.TrimSpace(payload.Data.AccessToken)
	if token == "" || (payload.Type != "" && !strings.EqualFold(payload.Type, "okay")) {
		return "", errors.New("vkvideo: пустой анонимный токен")
	}
	expiresUnix := payload.Data.Expires
	if expiresUnix == 0 {
		expiresUnix = payload.Data.ExpiredAt
	}
	expires := c.now().Add(tokenFallbackTTL)
	if expiresUnix > 0 {
		if candidate := time.Unix(expiresUnix, 0); candidate.After(c.now()) {
			expires = candidate
		}
	}
	c.token = token
	c.tokenExpires = expires
	return token, nil
}

func (c *Client) invalidateToken(token string) {
	c.mu.Lock()
	if c.token == token {
		c.token = ""
		c.tokenExpires = time.Time{}
	}
	c.mu.Unlock()
}

func (c *Client) postAPI(ctx context.Context, method string, form url.Values, dest any) error {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.accessToken(ctx, attempt > 0)
		if err != nil {
			return err
		}
		payload := url.Values{}
		for key, values := range form {
			for _, value := range values {
				payload.Add(key, value)
			}
		}
		payload.Set("access_token", token)
		endpoint := c.baseURL + "/method/" + method + "?v=" + providerAPIVersion + "&client_id=" + url.QueryEscape(c.clientID)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(payload.Encode()))
		if err != nil {
			return errors.New("vkvideo: некорректный запрос")
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("User-Agent", browserUA)
		req.Header.Set("Accept", "application/json")
		resp, err := c.http.Do(req)
		if err != nil {
			return fmt.Errorf("vkvideo: %s: %w", method, transport.SafeNetworkError(err))
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
		_ = resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("vkvideo: чтение ответа %s: %w", method, readErr)
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			c.invalidateToken(token)
			lastErr = fmt.Errorf("vkvideo: %s HTTP %d", method, resp.StatusCode)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("vkvideo: %s HTTP %d", method, resp.StatusCode)
		}
		var envelope struct {
			Response json.RawMessage `json:"response"`
			Error    *struct {
				Code    int    `json:"error_code"`
				Message string `json:"error_msg"`
			} `json:"error"`
		}
		if err := json.Unmarshal(body, &envelope); err != nil {
			return fmt.Errorf("vkvideo: некорректный ответ %s: %w", method, err)
		}
		if envelope.Error != nil {
			apiErr := fmt.Errorf("vkvideo: %s: ошибка API %d: %s", method, envelope.Error.Code, envelope.Error.Message)
			if envelope.Error.Code == 1116 || envelope.Error.Code == 5 {
				c.invalidateToken(token)
				lastErr = apiErr
				if ctx.Err() != nil {
					return ctx.Err()
				}
				continue
			}
			return apiErr
		}
		if len(envelope.Response) == 0 || string(envelope.Response) == "null" {
			return nil
		}
		if err := json.Unmarshal(envelope.Response, dest); err != nil {
			return fmt.Errorf("vkvideo: разбор данных %s: %w", method, err)
		}
		return nil
	}
	if lastErr != nil {
		return lastErr
	}
	return errors.New("vkvideo: не удалось выполнить запрос")
}

func cleanVKTitle(raw string) string {
	cleaned := html.UnescapeString(strings.TrimSpace(raw))
	cleaned = reTitleBrackets.ReplaceAllString(cleaned, " ")
	cleaned = reTitleExt.ReplaceAllString(cleaned, " ")
	cleaned = reNoisePhrases.ReplaceAllString(cleaned, " ")
	cleaned = reNoiseCyrillic.ReplaceAllString(cleaned, " ")
	cleaned = reAgeMarker.ReplaceAllString(cleaned, " ")
	tokens := strings.FieldsFunc(cleaned, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	kept := make([]string, 0, len(tokens))
	for _, token := range tokens {
		lower := strings.ToLower(token)
		if noiseTokens[lower] || noiseNumbers[lower] {
			continue
		}
		kept = append(kept, token)
	}
	return strings.Join(kept, " ")
}

func stringInSlice(value string, list []string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
