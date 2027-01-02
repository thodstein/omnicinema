package balancers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// NASA resolves direct MP4 files from the public NASA Image and Video Library
// (https://images-api.nasa.gov): search?media_type=video[&nasa_id=...] yields
// the item's asset collection href; GET <collection.json> returns the file
// list (~orig/~large/~medium/~small/~mobile/~preview MP4s). Verified live
// 2027-01-02 (A1Launch, KSC-19850101-... collections). Derivative MP4s are
// preferred over ~orig to save bandwidth; http asset URLs are upgraded to
// https when the API base is public.
type NASA struct {
	id         string
	baseURL    string
	http       *http.Client
	categories []string
}

var (
	_ streams.Balancer           = (*NASA)(nil)
	_ streams.RequestBalancer    = (*NASA)(nil)
	_ streams.ApplicableBalancer = (*NASA)(nil)
)

const (
	nasaProviderName     = "nasa"
	nasaUserAgent        = "OmniCinema-Hub/1.0"
	nasaMaxResponseBytes = 8 << 20
	nasaMaxOptions       = 8
	nasaSearchPageSize   = 10
)

var (
	reNASAID          = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.\-]{0,255}$`)
	reNASAFileVariant = regexp.MustCompile(`(?i)~([a-z0-9]+)\.mp4$`)
)

type nasaItemData struct {
	NasaID      string `json:"nasa_id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	MediaType   string `json:"media_type"`
	DateCreated string `json:"date_created"`
	Center      string `json:"center"`
}

type nasaSearchItem struct {
	Href string         `json:"href"`
	Data []nasaItemData `json:"data"`
}

type nasaSearchResponse struct {
	Collection struct {
		Items []nasaSearchItem `json:"items"`
	} `json:"collection"`
}

// NewNASA creates a NASA Image and Video Library balancer adapter. baseURL
// comes from the manifest (https://images-api.nasa.gov in production).
func NewNASA(baseURL, id string, httpClient *http.Client) *NASA {
	id = strings.TrimSpace(id)
	if id == "" {
		id = "nasa"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return &NASA{
		id:      id,
		baseURL: base,
		http:    newRedirectValidatingClient(httpClient, base),
	}
}

// ID implements streams.Balancer.
func (n *NASA) ID() string { return n.id }

// SetCategories applies the declarative categories from the manifest.
func (n *NASA) SetCategories(categories []string) {
	n.categories = normalizeCategories(categories)
}

// AppliesTo restricts NASA to requests carrying a nasa:<id> media id or a
// non-empty title (title search). Empty requests are ignored.
func (n *NASA) AppliesTo(req streams.ResolveRequest) bool {
	if nasaMediaID(req.MediaID) == "" && strings.TrimSpace(firstNonEmpty(req.Title, req.OriginalTitle)) == "" {
		return false
	}
	if len(n.categories) > 0 {
		return categoryAllows(req, n.categories...)
	}
	return true
}

// Search implements streams.Balancer.
func (n *NASA) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("nasa: пустой запрос")
	}
	if id := nasaMediaID("nasa:" + query); id != "" && !strings.ContainsAny(query, " ") {
		return n.SearchRequest(ctx, streams.ResolveRequest{MediaID: "nasa:" + id})
	}
	return n.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

// SearchRequest implements streams.RequestBalancer.
func (n *NASA) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if n.baseURL == "" {
		return nil, errors.New("nasa: base_url не задан в манифесте")
	}
	id := nasaMediaID(req.MediaID)
	query := strings.TrimSpace(firstNonEmpty(req.Title, req.OriginalTitle))
	if id == "" && query == "" {
		return nil, fmt.Errorf("nasa: пустой запрос: %w", streams.ErrNoMatch)
	}
	items, err := n.search(ctx, id, query)
	if err != nil {
		return nil, err
	}
	item, ok := nasaPickItem(items, id, req)
	if !ok {
		return nil, fmt.Errorf("nasa: %w", streams.ErrNoMatch)
	}
	href, err := nasaSecureURL(item.Href, n.baseURL)
	if err != nil {
		return nil, fmt.Errorf("nasa: ссылка на коллекцию: %w", err)
	}
	files, err := n.fetchCollection(ctx, href)
	if err != nil {
		return nil, err
	}
	return n.buildOptions(item, files, req)
}

func nasaMediaID(raw string) string {
	raw = strings.TrimSpace(raw)
	const prefix = "nasa:"
	if len(raw) <= len(prefix) || !strings.EqualFold(raw[:len(prefix)], prefix) {
		return ""
	}
	id := strings.TrimSpace(raw[len(prefix):])
	if !reNASAID.MatchString(id) {
		return ""
	}
	return id
}

func (n *NASA) search(ctx context.Context, nasaID, query string) ([]nasaSearchItem, error) {
	params := url.Values{}
	params.Set("media_type", "video")
	if nasaID != "" {
		params.Set("nasa_id", nasaID)
	} else {
		params.Set("q", query)
		params.Set("page_size", strconv.Itoa(nasaSearchPageSize))
	}
	endpoint := strings.TrimRight(n.baseURL, "/") + "/search?" + params.Encode()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("nasa: некорректный запрос поиска")
	}
	httpReq.Header.Set("User-Agent", nasaUserAgent)
	httpReq.Header.Set("Accept", "application/json")
	resp, err := n.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("nasa: поиск недоступен: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, nasaMaxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("nasa: чтение ответа поиска: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("nasa: поиск HTTP %d", resp.StatusCode)
	}
	var payload nasaSearchResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("nasa: разбор ответа поиска: %w", err)
	}
	return payload.Collection.Items, nil
}

func nasaItemDataFor(item nasaSearchItem) (nasaItemData, bool) {
	for _, data := range item.Data {
		if strings.TrimSpace(data.Title) != "" || strings.TrimSpace(data.NasaID) != "" {
			return data, true
		}
	}
	if len(item.Data) > 0 {
		return item.Data[0], true
	}
	return nasaItemData{}, false
}

func nasaPickItem(items []nasaSearchItem, nasaID string, req streams.ResolveRequest) (nasaSearchItem, bool) {
	for _, item := range items {
		if strings.TrimSpace(item.Href) == "" {
			continue
		}
		data, hasData := nasaItemDataFor(item)
		if hasData && data.MediaType != "" && !strings.EqualFold(strings.TrimSpace(data.MediaType), "video") {
			continue
		}
		if nasaID != "" {
			if hasData && strings.TrimSpace(data.NasaID) != "" && !strings.EqualFold(strings.TrimSpace(data.NasaID), nasaID) {
				continue
			}
			return item, true
		}
		if !hasData || !titleMatchesRequest(strings.TrimSpace(data.Title), req) {
			continue
		}
		if req.Year > 0 {
			if year := nasaDateYear(data.DateCreated); year > 0 && absInt(year-req.Year) > 1 {
				continue
			}
		}
		return item, true
	}
	return nasaSearchItem{}, false
}

func nasaDateYear(raw string) int {
	raw = strings.TrimSpace(raw)
	if len(raw) < 4 {
		return 0
	}
	year, err := strconv.Atoi(raw[:4])
	if err != nil {
		return 0
	}
	return year
}

// nasaSecureURL validates an upstream URL (public host, no userinfo) and
// upgrades http to https when the manifest base is a public host.
func nasaSecureURL(raw, baseURL string) (string, error) {
	raw = strings.TrimSpace(raw)
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", errors.New("некорректная ссылка")
	}
	if parsed.Scheme == "http" && !isLocalBaseURL(baseURL) {
		parsed.Scheme = "https"
	}
	return validateEmbedURL(parsed.String(), baseURL)
}

func (n *NASA) fetchCollection(ctx context.Context, href string) ([]string, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, href, nil)
	if err != nil {
		return nil, errors.New("nasa: некорректный запрос коллекции")
	}
	httpReq.Header.Set("User-Agent", nasaUserAgent)
	httpReq.Header.Set("Accept", "application/json")
	resp, err := n.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("nasa: коллекция недоступна: %w", safeNetworkError(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, nasaMaxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("nasa: чтение коллекции: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("nasa: коллекция HTTP %d", resp.StatusCode)
	}
	var files []string
	if err := json.Unmarshal(body, &files); err != nil {
		return nil, fmt.Errorf("nasa: разбор коллекции: %w", err)
	}
	return files, nil
}

func nasaParseMP4File(raw, baseURL string) (string, string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Path == "" {
		return "", "", false
	}
	if !strings.HasSuffix(strings.ToLower(parsed.Path), ".mp4") {
		return "", "", false
	}
	variant := ""
	if match := reNASAFileVariant.FindStringSubmatch(path.Base(parsed.Path)); len(match) == 2 {
		variant = strings.ToLower(match[1])
	}
	validated, err := nasaSecureURL(trimmed, baseURL)
	if err != nil {
		return "", "", false
	}
	return validated, variant, true
}

func nasaVariantQuality(variant string) string {
	switch strings.ToLower(strings.TrimSpace(variant)) {
	case "large", "orig":
		return "1080p"
	case "medium":
		return "720p"
	case "small", "mobile", "preview":
		return "SD"
	default:
		return "Auto"
	}
}

// nasaVariantOrder prefers compact derivative MP4s (medium/large/small) over
// the huge ~orig original to save bandwidth.
func nasaVariantOrder(variant string) int {
	switch strings.ToLower(strings.TrimSpace(variant)) {
	case "medium":
		return 0
	case "large":
		return 1
	case "small":
		return 2
	case "":
		return 3
	case "mobile":
		return 4
	case "preview":
		return 5
	case "orig":
		return 6
	default:
		return 7
	}
}

func (n *NASA) buildOptions(item nasaSearchItem, files []string, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	data, _ := nasaItemDataFor(item)
	title := strings.TrimSpace(data.Title)
	if title == "" {
		title = strings.TrimSpace(firstNonEmpty(req.Title, req.OriginalTitle))
	}
	if title == "" {
		title = nasaProviderName
	}
	nasaID := strings.TrimSpace(data.NasaID)
	if nasaID == "" {
		nasaID = nasaMediaID(req.MediaID)
	}
	if nasaID == "" {
		nasaID = "nasa"
	}
	type nasaFileEntry struct {
		url     string
		variant string
		quality string
	}
	type nasaParsedFile struct {
		url     string
		variant string
	}
	var parsedFiles []nasaParsedFile
	hasDerived := false
	for _, raw := range files {
		validated, variant, ok := nasaParseMP4File(raw, n.baseURL)
		if !ok {
			continue
		}
		switch variant {
		case "large", "medium", "small", "mobile", "preview", "":
			hasDerived = true
		}
		parsedFiles = append(parsedFiles, nasaParsedFile{url: validated, variant: variant})
	}
	seen := map[string]bool{}
	var entries []nasaFileEntry
	for _, file := range parsedFiles {
		if file.variant == "orig" && hasDerived {
			continue
		}
		if seen[file.url] {
			continue
		}
		seen[file.url] = true
		entries = append(entries, nasaFileEntry{
			url:     file.url,
			variant: file.variant,
			quality: nasaVariantQuality(file.variant),
		})
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("nasa: нет доступных MP4-файлов: %w", streams.ErrNoMatch)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		oi, oj := nasaVariantOrder(entries[i].variant), nasaVariantOrder(entries[j].variant)
		if oi != oj {
			return oi < oj
		}
		return entries[i].url < entries[j].url
	})
	options := make([]streams.StreamOption, 0, len(entries))
	for index, entry := range entries {
		key := entry.variant
		if key == "" {
			key = "file"
		}
		sourceID := fmt.Sprintf("%s:%s:%s:%d", n.id, nasaID, key, index)
		opt, ok := option(nasaProviderName, sourceID, title, entry.quality, entry.url, "", false)
		if !ok {
			continue
		}
		options = append(options, opt)
		if len(options) >= nasaMaxOptions {
			break
		}
	}
	if len(options) == 0 {
		return nil, fmt.Errorf("nasa: нет доступных MP4-файлов: %w", streams.ErrNoMatch)
	}
	return options, nil
}
