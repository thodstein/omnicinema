// Package peertube implements a key-free metadata provider backed by the
// public SepiaSearch index (PeerTube federated search). Card ids encode the
// origin instance host and video uuid ("peertube:<host>:<uuid>") so the
// PeerTube balancer resolves the exact video without another search.
package peertube

import (
	"context"
	"crypto/tls"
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
	defaultID         = "peertube"
	defaultShelfTitle = "PeerTube"
	defaultHomeQuery  = "documentary"
	userAgent         = "OmniCinema-Hub/1.0"
	maxResponseBytes  = 8 << 20
	homeCardsLimit    = videocards.HomeLimit
	// SepiaSearch responses for large page sizes can stall on some networks;
	// fetch small pages sequentially and return partial results on later
	// failures so one slow page never fails the whole search.
	searchPageSize = 3
	searchMaxPages = 4
)

var reUUID = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

// Options configures the PeerTube metadata provider. base_url and
// source_url_template come from the manifest.
type Options struct {
	ID                string
	BaseURL           string
	Query             string
	ShelfTitle        string
	SourceURLTemplate string
	HTTPClient        *http.Client
}

// Client is a catalog.Provider backed by SepiaSearch.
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

// New creates the PeerTube metadata provider.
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
	return &Client{
		id:         id,
		baseURL:    strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/"),
		query:      query,
		shelfTitle: shelfTitle,
		sourceTmpl: strings.TrimSpace(opts.SourceURLTemplate),
		http:       tls12Client(opts.HTTPClient),
	}
}

// tls12Client builds a private HTTP client derived from the shared one and
// caps TLS at 1.2 for SepiaSearch. Verified live (2026-12-31, RU network):
// sepiasearch.org responses larger than ~16 KB stall after the first TLS
// record over TLS 1.3, and reused keep-alive connections stall on subsequent
// paged requests; TLS 1.2 with fresh connections completes each page in under
// a second. The base client/transport is never mutated.
func tls12Client(base *http.Client) *http.Client {
	if base == nil {
		base = &http.Client{}
	}
	clone := *base
	source, ok := base.Transport.(*http.Transport)
	if base.Transport == nil {
		source, ok = http.DefaultTransport.(*http.Transport), true
	}
	if !ok || source == nil {
		return &clone
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12}
	if source.TLSClientConfig != nil {
		tlsConfig = source.TLSClientConfig.Clone()
		tlsConfig.MinVersion = tls.VersionTLS12
		tlsConfig.MaxVersion = tls.VersionTLS12
	}
	transport := &http.Transport{
		Proxy:                 source.Proxy,
		DialContext:           source.DialContext,
		Dial:                  source.Dial,
		DialTLS:               source.DialTLS,
		DialTLSContext:        source.DialTLSContext,
		TLSClientConfig:       tlsConfig,
		TLSHandshakeTimeout:   source.TLSHandshakeTimeout,
		ResponseHeaderTimeout: source.ResponseHeaderTimeout,
		ExpectContinueTimeout: source.ExpectContinueTimeout,
		MaxIdleConns:          source.MaxIdleConns,
		MaxIdleConnsPerHost:   source.MaxIdleConnsPerHost,
		IdleConnTimeout:       source.IdleConnTimeout,
		DisableKeepAlives:     true, // fresh connection per paged request (see above)
		DisableCompression:    source.DisableCompression,
		ForceAttemptHTTP2:     false,
		TLSNextProto:          map[string]func(string, *tls.Conn) http.RoundTripper{},
	}
	clone.Transport = transport
	return &clone
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string { return videocards.CategoriesSupported() }

type searchVideo struct {
	UUID                 string   `json:"uuid"`
	Name                 string   `json:"name"`
	Description          string   `json:"description"`
	TruncatedDescription string   `json:"truncatedDescription"`
	Duration             int      `json:"duration"`
	ThumbnailURL         string   `json:"thumbnailUrl"`
	ThumbnailPath        string   `json:"thumbnailPath"`
	PreviewURL           string   `json:"previewUrl"`
	PreviewPath          string   `json:"previewPath"`
	URL                  string   `json:"url"`
	EmbedURL             string   `json:"embedUrl"`
	PublishedAt          string   `json:"publishedAt"`
	IsLive               bool     `json:"isLive"`
	NSFW                 bool     `json:"nsfw"`
	Tags                 []string `json:"tags"`
	Account              struct {
		Host string `json:"host"`
	} `json:"account"`
	Channel struct {
		Host string `json:"host"`
	} `json:"channel"`
}

type searchResponse struct {
	Data []searchVideo `json:"data"`
}

// Search implements catalog.Provider.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("peertube: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, errors.New("peertube: base_url не задан в манифесте")
	}
	limit = videocards.NormalizeLimit(limit)
	seen := map[string]bool{}
	cards := make([]catalog.MediaCard, 0, limit)
	var lastErr error
	anyResponse := false
	for page := 0; page < searchMaxPages && len(cards) < limit; page++ {
		data, err := c.fetchPage(ctx, query, searchPageSize, page*searchPageSize)
		if err != nil {
			lastErr = err
			break
		}
		anyResponse = true
		if len(data) == 0 {
			break
		}
		cards = c.appendCards(cards, data, seen, limit)
		if len(data) < searchPageSize || ctx.Err() != nil {
			break
		}
	}
	if !anyResponse && lastErr != nil {
		return nil, lastErr
	}
	if cards == nil {
		cards = []catalog.MediaCard{}
	}
	return cards, nil
}

func (c *Client) fetchPage(ctx context.Context, query string, count, start int) ([]searchVideo, error) {
	values := url.Values{
		"search": {query},
		"count":  {strconv.Itoa(count)},
		"start":  {strconv.Itoa(start)},
		"nsfw":   {"false"},
	}
	endpoint := c.baseURL + "/api/v1/search/videos?" + values.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("peertube: некорректный запрос поиска")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("peertube: поиск недоступен: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if readErr != nil {
		return nil, fmt.Errorf("peertube: чтение ответа поиска: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("peertube: поиск HTTP %d", resp.StatusCode)
	}
	var payload searchResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("peertube: разбор ответа поиска: %w", err)
	}
	return payload.Data, nil
}

func (c *Client) appendCards(cards []catalog.MediaCard, data []searchVideo, seen map[string]bool, limit int) []catalog.MediaCard {
	for _, video := range data {
		if len(cards) >= limit {
			break
		}
		if video.IsLive || video.NSFW {
			continue
		}
		uuid := strings.TrimSpace(video.UUID)
		if !reUUID.MatchString(uuid) {
			continue
		}
		host := videoHost(video)
		if host == "" {
			continue
		}
		key := host + ":" + uuid
		if seen[key] {
			continue
		}
		title := videocards.CleanTitle(video.Name)
		if title == "" || videocards.IsNoiseTitle(title) {
			continue
		}
		if video.Duration > 0 && video.Duration < videocards.MinVideoSeconds {
			continue
		}
		seen[key] = true
		mediaType, category := videocards.Classify(title, video.Duration)
		sourceURL := videocards.RenderTemplate(c.sourceTmpl, map[string]string{
			"host": host,
			"uuid": uuid,
		})
		if !videocards.IsHTTPURL(sourceURL) {
			sourceURL = strings.TrimSpace(video.URL)
			if !videocards.IsHTTPURL(sourceURL) {
				sourceURL = strings.TrimSpace(video.EmbedURL)
			}
		}
		poster := strings.TrimSpace(video.ThumbnailURL)
		if !videocards.IsHTTPURL(poster) {
			poster = strings.TrimSpace(video.PreviewURL)
		}
		if !videocards.IsHTTPURL(poster) {
			poster = resolveInstancePath(video.URL, video.EmbedURL, video.Account.Host, video.ThumbnailPath)
		}
		if !videocards.IsHTTPURL(poster) {
			poster = resolveInstancePath(video.URL, video.EmbedURL, video.Account.Host, video.PreviewPath)
		}
		overviewText := strings.TrimSpace(video.TruncatedDescription)
		if overviewText == "" {
			overviewText = video.Description
		}
		cards = append(cards, catalog.MediaCard{
			ID:        "peertube:" + key,
			MediaType: mediaType,
			Category:  category,
			Title:     title,
			Year:      videocards.ExtractYear(video.PublishedAt),
			PosterURL: poster,
			Overview:  videocards.CleanOverview(overviewText),
			Genres:    cleanTags(video.Tags),
			SourceURL: sourceURL,
		})
	}
	return cards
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

func videoHost(video searchVideo) string {
	for _, raw := range []string{video.URL, video.EmbedURL} {
		parsed, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || parsed.Host == "" {
			continue
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			continue
		}
		return strings.ToLower(parsed.Host)
	}
	for _, host := range []string{video.Account.Host, video.Channel.Host} {
		trimmed := strings.ToLower(strings.TrimSpace(host))
		if trimmed != "" && !strings.ContainsAny(trimmed, "/\\ ") {
			return trimmed
		}
	}
	return ""
}

func resolveInstancePath(videoURL, embedURL, accountHost, path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	for _, raw := range []string{videoURL, embedURL} {
		parsed, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			continue
		}
		if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
			return path
		}
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		return parsed.Scheme + "://" + parsed.Host + path
	}
	host := strings.TrimSpace(accountHost)
	if host == "" {
		return ""
	}
	if strings.Contains(host, "://") {
		return strings.TrimRight(host, "/") + "/" + strings.TrimLeft(path, "/")
	}
	return "https://" + strings.TrimRight(host, "/") + "/" + strings.TrimLeft(path, "/")
}

func cleanTags(tags []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		trimmed := strings.TrimSpace(tag)
		if trimmed == "" || seen[strings.ToLower(trimmed)] {
			continue
		}
		seen[strings.ToLower(trimmed)] = true
		out = append(out, trimmed)
		if len(out) >= 8 {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func stringInSlice(value string, list []string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
