package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// Wikimedia is a key-free balancer adapter for Wikimedia Commons video files.
// Media ids carry the Commons page title (wikimedia:File:<name>); the adapter
// resolves the title through the public MediaWiki API:
// GET {base}/w/api.php?action=query&titles=<title>&prop=videoinfo&viprop=url|derivatives|size|mime
// and emits the original file plus every usable transcode (WebM/MP4/HLS),
// sorted by height. Verified live 2027-01-02 (File:Ocean in Sommaroy.webm).
// Wikimedia requires a descriptive User-Agent on API requests.
type Wikimedia struct {
	id         string
	baseURL    string
	http       *http.Client
	categories []string
}

var (
	_ streams.Balancer           = (*Wikimedia)(nil)
	_ streams.RequestBalancer    = (*Wikimedia)(nil)
	_ streams.ApplicableBalancer = (*Wikimedia)(nil)
)

const (
	wikimediaProviderName     = "wikimedia"
	wikimediaUserAgent        = "OmniCinema/0.4 (https://github.com/thodstein/omnicinema)"
	wikimediaMaxResponseBytes = 8 << 20
	wikimediaSearchLimit      = 5
	wikimediaMaxOptions       = 12
)

type wikimediaAPIError struct {
	Code string `json:"code"`
	Info string `json:"info"`
}

type wikimediaDerivative struct {
	Src          string `json:"src"`
	Type         string `json:"type"`
	TranscodeKey string `json:"transcodekey"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Bandwidth    int64  `json:"bandwidth"`
}

type wikimediaVideoInfo struct {
	URL         string                `json:"url"`
	Width       int                   `json:"width"`
	Height      int                   `json:"height"`
	Duration    float64               `json:"duration"`
	Mime        string                `json:"mime"`
	Size        int64                 `json:"size"`
	Derivatives []wikimediaDerivative `json:"derivatives"`
}

type wikimediaPage struct {
	PageID    int                  `json:"pageid"`
	Title     string               `json:"title"`
	VideoInfo []wikimediaVideoInfo `json:"videoinfo"`
}

// NewWikimedia creates a Wikimedia Commons balancer adapter. baseURL comes
// from the manifest (https://commons.wikimedia.org in production).
func NewWikimedia(baseURL, id string, httpClient *http.Client) *Wikimedia {
	id = strings.TrimSpace(id)
	if id == "" {
		id = "wikimedia"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return &Wikimedia{
		id:      id,
		baseURL: base,
		http:    newRedirectValidatingClient(httpClient, base),
	}
}

// ID implements streams.Balancer.
func (w *Wikimedia) ID() string { return w.id }

// SetCategories applies the declarative categories from the manifest.
func (w *Wikimedia) SetCategories(categories []string) {
	w.categories = normalizeCategories(categories)
}

// AppliesTo restricts Wikimedia to requests that carry a Commons file title
// (wikimedia:<title> or a commons.wikimedia.org/wiki/File:... source URL).
// Title-only search is available when SearchRequest is called directly but is
// not triggered for every movie resolve.
func (w *Wikimedia) AppliesTo(req streams.ResolveRequest) bool {
	if wikimediaRequestTitle(req) == "" {
		return false
	}
	if len(w.categories) > 0 {
		return categoryAllows(req, w.categories...)
	}
	return categoryAllows(req, "movies", "series", "concerts", "clips", "kids", "anime", "doramas")
}

// Search implements streams.Balancer.
func (w *Wikimedia) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("wikimedia: пустой запрос")
	}
	if strings.HasPrefix(strings.ToLower(query), "file:") {
		return w.SearchRequest(ctx, streams.ResolveRequest{MediaID: "wikimedia:" + query})
	}
	return w.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

// SearchRequest implements streams.RequestBalancer.
func (w *Wikimedia) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if w.baseURL == "" {
		return nil, errors.New("wikimedia: base_url не задан в манифесте")
	}
	title := wikimediaRequestTitle(req)
	if title == "" {
		queries := uniqueNonEmpty(req.Title, req.OriginalTitle)
		if len(queries) == 0 {
			return nil, errors.New("wikimedia: пустой запрос")
		}
		var (
			lastErr    error
			anySuccess bool
		)
		for _, query := range queries {
			found, err := w.searchTitle(ctx, query, req)
			if err != nil {
				lastErr = err
				if ctx.Err() != nil {
					return nil, err
				}
				continue
			}
			anySuccess = true
			if found != "" {
				title = found
				break
			}
		}
		if title == "" {
			if lastErr != nil && !anySuccess {
				return nil, lastErr
			}
			return nil, fmt.Errorf("wikimedia: %w", streams.ErrNoMatch)
		}
	}
	page, err := w.fetchVideoInfo(ctx, title)
	if err != nil {
		return nil, err
	}
	return w.buildOptions(page, req)
}

func wikimediaRequestTitle(req streams.ResolveRequest) string {
	mediaID := strings.TrimSpace(req.MediaID)
	const prefix = "wikimedia:"
	if len(mediaID) > len(prefix) && strings.EqualFold(mediaID[:len(prefix)], prefix) {
		title := strings.TrimSpace(mediaID[len(prefix):])
		if title == "" {
			return ""
		}
		if !strings.HasPrefix(strings.ToLower(title), "file:") {
			title = "File:" + title
		}
		return title
	}
	rawURL := strings.TrimSpace(req.SourceURL)
	if rawURL == "" {
		return ""
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	host := strings.TrimPrefix(normalizeTargetHost(parsed.Hostname()), "www.")
	if host != "commons.wikimedia.org" {
		return ""
	}
	const wikiPrefix = "/wiki/"
	path := parsed.EscapedPath()
	if !strings.HasPrefix(path, wikiPrefix) {
		return ""
	}
	title, err := url.PathUnescape(strings.TrimPrefix(path, wikiPrefix))
	if err != nil {
		return ""
	}
	title = strings.TrimSpace(title)
	if title == "" || !strings.HasPrefix(strings.ToLower(title), "file:") {
		return ""
	}
	return title
}

func wikimediaCleanTitle(raw string) string {
	title := strings.TrimSpace(raw)
	if strings.Contains(title, "%") {
		if decoded, err := url.PathUnescape(title); err == nil {
			title = decoded
		}
	}
	title = strings.ReplaceAll(title, "_", " ")
	if strings.HasPrefix(strings.ToLower(title), "file:") {
		title = strings.TrimSpace(title[len("file:"):])
	}
	return strings.TrimSpace(stripTitleDecorations(title))
}

func (w *Wikimedia) requestAPI(ctx context.Context, params url.Values) ([]byte, error) {
	endpoint := strings.TrimRight(w.baseURL, "/") + "/w/api.php?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("wikimedia: некорректный запрос API")
	}
	// Wikimedia's User-Agent policy requires a descriptive client identifier.
	req.Header.Set("User-Agent", wikimediaUserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := w.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("wikimedia: API недоступен: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, wikimediaMaxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("wikimedia: чтение ответа API: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wikimedia: API HTTP %d", resp.StatusCode)
	}
	return body, nil
}

func (w *Wikimedia) searchTitle(ctx context.Context, query string, req streams.ResolveRequest) (string, error) {
	params := url.Values{
		"action":      {"query"},
		"list":        {"search"},
		"srsearch":    {"filetype:video " + query},
		"srnamespace": {"6"},
		"srlimit":     {strconv.Itoa(wikimediaSearchLimit)},
		"format":      {"json"},
	}
	body, err := w.requestAPI(ctx, params)
	if err != nil {
		return "", err
	}
	var payload struct {
		Query struct {
			Search []struct {
				Title string `json:"title"`
			} `json:"search"`
		} `json:"query"`
		Error *wikimediaAPIError `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("wikimedia: разбор поиска: %w", err)
	}
	if payload.Error != nil {
		return "", fmt.Errorf("wikimedia: поиск: %s (%s)", payload.Error.Info, payload.Error.Code)
	}
	for _, item := range payload.Query.Search {
		title := strings.TrimSpace(item.Title)
		if title == "" {
			continue
		}
		if titlesMatch(wikimediaCleanTitle(title), req.Title, req.OriginalTitle, query) {
			return title, nil
		}
	}
	return "", nil
}

func (w *Wikimedia) fetchVideoInfo(ctx context.Context, title string) (wikimediaPage, error) {
	params := url.Values{
		"action":    {"query"},
		"titles":    {title},
		"prop":      {"videoinfo"},
		"viprop":    {"url|derivatives|size|mime"},
		"redirects": {"1"},
		"format":    {"json"},
	}
	body, err := w.requestAPI(ctx, params)
	if err != nil {
		return wikimediaPage{}, err
	}
	var payload struct {
		Query struct {
			Pages map[string]wikimediaPage `json:"pages"`
		} `json:"query"`
		Error *wikimediaAPIError `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return wikimediaPage{}, fmt.Errorf("wikimedia: разбор ответа API: %w", err)
	}
	if payload.Error != nil {
		return wikimediaPage{}, fmt.Errorf("wikimedia: API: %s (%s)", payload.Error.Info, payload.Error.Code)
	}
	keys := make([]string, 0, len(payload.Query.Pages))
	for key := range payload.Query.Pages {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		page := payload.Query.Pages[key]
		if len(page.VideoInfo) == 0 {
			continue
		}
		return page, nil
	}
	return wikimediaPage{}, fmt.Errorf("wikimedia: %w", streams.ErrNoMatch)
}

func (w *Wikimedia) buildOptions(page wikimediaPage, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	type wikimediaEntry struct {
		url       string
		quality   string
		height    int
		bandwidth int64
		key       string
		original  bool
		size      int64
		source    string
	}
	var entries []wikimediaEntry
	seen := map[string]bool{}
	appendEntry := func(entry wikimediaEntry) {
		if entry.url == "" || seen[entry.url] {
			return
		}
		seen[entry.url] = true
		entries = append(entries, entry)
	}
	for _, info := range page.VideoInfo {
		if raw := strings.TrimSpace(info.URL); raw != "" {
			if validated, err := validateEmbedURL(raw, w.baseURL); err == nil {
				quality := "Auto"
				if info.Height > 0 {
					quality = normalizeQuality(strconv.Itoa(info.Height) + "p")
				}
				source := "mp4"
				if strings.Contains(strings.ToLower(info.Mime), "mpegurl") || strings.Contains(strings.ToLower(validated), ".m3u8") {
					source = "hls"
				}
				appendEntry(wikimediaEntry{
					url:      validated,
					quality:  quality,
					height:   info.Height,
					key:      "original",
					original: true,
					size:     info.Size,
					source:   source,
				})
			}
		}
		for index, derivative := range info.Derivatives {
			raw := strings.TrimSpace(derivative.Src)
			if raw == "" {
				continue
			}
			validated, err := validateEmbedURL(raw, w.baseURL)
			if err != nil {
				continue
			}
			height := derivative.Height
			quality := "Auto"
			if height > 0 {
				quality = normalizeQuality(strconv.Itoa(height) + "p")
			}
			if quality == "Auto" {
				quality = normalizeQuality(firstNonEmpty(derivative.TranscodeKey, validated))
			}
			key := strings.TrimSpace(derivative.TranscodeKey)
			if key == "" {
				key = fmt.Sprintf("deriv-%d", index)
			}
			source := "mp4"
			if strings.Contains(strings.ToLower(derivative.Type), "mpegurl") || strings.Contains(strings.ToLower(validated), ".m3u8") {
				source = "hls"
			}
			appendEntry(wikimediaEntry{
				url:       validated,
				quality:   quality,
				height:    height,
				bandwidth: derivative.Bandwidth,
				key:       key,
				source:    source,
			})
		}
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("wikimedia: нет доступных потоков: %w", streams.ErrNoMatch)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].height != entries[j].height {
			return entries[i].height > entries[j].height
		}
		if entries[i].original != entries[j].original {
			return !entries[i].original
		}
		if entries[i].bandwidth != entries[j].bandwidth {
			return entries[i].bandwidth > entries[j].bandwidth
		}
		return entries[i].url < entries[j].url
	})
	title := wikimediaCleanTitle(page.Title)
	if title == "" {
		title = strings.TrimSpace(firstNonEmpty(req.Title, req.OriginalTitle))
	}
	if title == "" {
		title = wikimediaProviderName
	}
	pageTitle := strings.TrimSpace(page.Title)
	options := make([]streams.StreamOption, 0, len(entries))
	usedSourceIDs := map[string]bool{}
	for _, entry := range entries {
		sourceID := fmt.Sprintf("%s:%s:%s", w.id, pageTitle, entry.key)
		if usedSourceIDs[sourceID] {
			sourceID = fmt.Sprintf("%s:%d", sourceID, len(options))
		}
		usedSourceIDs[sourceID] = true
		opt, ok := option(wikimediaProviderName, sourceID, title, entry.quality, entry.url, "", false)
		if !ok {
			continue
		}
		if entry.source == "hls" {
			opt.SourceType = "hls"
		}
		if entry.size > 0 {
			opt.SizeBytes = entry.size
		}
		options = append(options, opt)
		if len(options) >= wikimediaMaxOptions {
			break
		}
	}
	if len(options) == 0 {
		return nil, fmt.Errorf("wikimedia: нет доступных потоков: %w", streams.ErrNoMatch)
	}
	return options, nil
}
