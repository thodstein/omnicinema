// Package okru implements a key-free metadata provider for OK.ru video search.
// It reuses the anonymous HTML search flow (including the VK ID auto-login
// interstitial handling) of the OK.ru balancer adapter: search cards are read
// from the server-rendered <video-search-result> JSON payload with a fallback
// to rendered HTML cards.
package okru

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/transport"
	"github.com/thodstein/omnicinema/backend/internal/videocards"
)

const (
	defaultID         = "okru"
	defaultShelfTitle = "OK.ru"
	defaultHomeQuery  = "фильм"
	browserUA         = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	maxResponseBytes  = 8 << 20
	homeCardsLimit    = videocards.HomeLimit
	vkIDMarker        = "anonymVKIDAutologin"
)

var (
	reVideoID     = regexp.MustCompile(`^\d{1,20}$`)
	reCardStart   = regexp.MustCompile(`class="video-card js-movie-card[^"]*"`)
	reCardID      = regexp.MustCompile(`\bdata-id="(\d+)"`)
	reCardName    = regexp.MustCompile(`(?s)class="video_search_result_name"\s+title="([^"]*)"`)
	reCardDur     = regexp.MustCompile(`class="video-card_duration">([0-9:]+)<`)
	reCardImage   = regexp.MustCompile(`(?s)<img[^>]+src="([^"]+)"`)
	reSearchProps = regexp.MustCompile(`(?s)<video-search-result[^>]*\bdata-props="([^"]*)"`)
	reLinkID      = regexp.MustCompile(`/video/(\d+)`)
	reExternalTag = regexp.MustCompile(`(?i)youtube|vk|rutube|dailymotion|vimeo|external|embed|live`)
	reTitleTags   = regexp.MustCompile(`(?i)(?:смотреть\s+онлайн|в\s+хорошем\s+качестве|онлайн|бесплатно|\bfull\s*hd\b|\bhd\b|\b1080p\b|\b720p\b|\b480p\b|\b360p\b|\b4k\b|\buhd\b|\bhdr\b)`)
	reFormAction  = regexp.MustCompile(`(?s)<form[^>]*action="([^"]+)"`)
)

// Options configures the OK.ru metadata provider. base_url and
// source_url_template come from the manifest.
type Options struct {
	ID                string
	BaseURL           string
	Query             string
	ShelfTitle        string
	SourceURLTemplate string
	HTTPClient        *http.Client
}

// Client is a catalog.Provider backed by the OK.ru anonymous video search.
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

// New creates the OK.ru metadata provider.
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
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	// Copy the shared client (never mutate the split-tunnel client) and add a
	// per-provider cookie jar for the anonymous VK ID auto-login session.
	clone := *httpClient
	if clone.Jar == nil {
		if jar, err := cookiejar.New(nil); err == nil {
			clone.Jar = jar
		}
	}
	return &Client{
		id:         id,
		baseURL:    base,
		query:      query,
		shelfTitle: shelfTitle,
		sourceTmpl: strings.TrimSpace(opts.SourceURLTemplate),
		http:       &clone,
	}
}

// ID implements catalog.Provider.
func (c *Client) ID() string { return c.id }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string { return videocards.CategoriesSupported() }

type okruFlexString string

func (v *okruFlexString) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*v = ""
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*v = okruFlexString(s)
		return nil
	}
	*v = okruFlexString(strings.Trim(trimmed, `"`))
	return nil
}

type okruFlexNumber float64

func (v *okruFlexNumber) UnmarshalJSON(data []byte) error {
	raw := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if raw == "" || raw == "null" {
		*v = 0
		return nil
	}
	number, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		*v = 0
		return nil
	}
	*v = okruFlexNumber(number)
	return nil
}

type okruSearchProps struct {
	Videos struct {
		List []struct {
			Name          string `json:"name"`
			ImageURL      string `json:"imageUrl"`
			OpenMovieLink string `json:"openMovieLink"`
			Movie         struct {
				ID          okruFlexString `json:"id"`
				Provider    okruFlexString `json:"provider"`
				Title       string         `json:"title"`
				Description string         `json:"description"`
				ImageURL    string         `json:"imageUrl"`
				Duration    okruFlexNumber `json:"duration"`
			} `json:"movie"`
		} `json:"list"`
	} `json:"videos"`
}

type okruCard struct {
	ID          string
	Title       string
	Description string
	Image       string
	Duration    int
}

// Search implements catalog.Provider.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("okru: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, errors.New("okru: base_url не задан в манифесте")
	}
	limit = videocards.NormalizeLimit(limit)
	endpoint := c.baseURL + "/video/search?" + url.Values{"st.v.sq": {query}}.Encode()
	page, err := c.getPage(ctx, endpoint, c.baseURL+"/")
	if err != nil {
		return nil, fmt.Errorf("okru: поиск: %w", err)
	}
	cards := parseSearchCards(page)
	seen := map[string]bool{}
	out := make([]catalog.MediaCard, 0, limit)
	for _, card := range cards {
		if !reVideoID.MatchString(card.ID) || seen[card.ID] {
			continue
		}
		rawTitle := strings.TrimSpace(html.UnescapeString(card.Title))
		if rawTitle == "" {
			continue
		}
		title := cleanTitle(rawTitle)
		if title == "" {
			title = rawTitle
		}
		if videocards.IsNoiseTitle(title) {
			continue
		}
		if card.Duration > 0 && card.Duration < videocards.MinVideoSeconds {
			continue
		}
		seen[card.ID] = true
		mediaType, category := videocards.Classify(title, card.Duration)
		poster := strings.TrimSpace(html.UnescapeString(card.Image))
		if !videocards.IsHTTPURL(poster) {
			poster = ""
		}
		sourceURL := videocards.RenderTemplate(c.sourceTmpl, map[string]string{"video_id": card.ID})
		if !videocards.IsHTTPURL(sourceURL) {
			sourceURL = ""
		}
		year := videocards.ExtractYear(rawTitle)
		if year == 0 {
			year = videocards.ExtractYear(card.Description)
		}
		out = append(out, catalog.MediaCard{
			ID:        "okru:" + card.ID,
			MediaType: mediaType,
			Category:  category,
			Title:     title,
			Year:      year,
			PosterURL: poster,
			Overview:  videocards.CleanOverview(card.Description),
			SourceURL: sourceURL,
		})
		if len(out) >= limit {
			break
		}
	}
	if out == nil {
		out = []catalog.MediaCard{}
	}
	return out, nil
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

func (c *Client) getPage(ctx context.Context, pageURL, referer string) (string, error) {
	for attempt := 0; attempt < 3; attempt++ {
		page, err := c.getPageOnce(ctx, pageURL, referer)
		if err != nil {
			return "", err
		}
		if !isVKIDInterstitial(page) {
			return page, nil
		}
		if attempt == 2 {
			return "", errors.New("VK ID-заглушка страницы")
		}
		_ = c.submitVKIDAutologin(ctx, page, pageURL)
	}
	return "", errors.New("VK ID-заглушка страницы")
}

func (c *Client) getPageOnce(ctx context.Context, pageURL, referer string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", errors.New("некорректный запрос страницы")
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7")
	if strings.TrimSpace(referer) != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("страница недоступна: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", fmt.Errorf("чтение страницы: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("страница HTTP %d", resp.StatusCode)
	}
	return string(body), nil
}

func isVKIDInterstitial(page string) bool {
	return strings.Contains(page, vkIDMarker) || strings.Contains(page, "AnonymVKIDAutologin")
}

func (c *Client) submitVKIDAutologin(ctx context.Context, page, pageURL string) error {
	action := ""
	if match := reFormAction.FindStringSubmatch(page); len(match) == 2 {
		action = strings.TrimSpace(html.UnescapeString(match[1]))
	}
	if action == "" {
		return errors.New("не найдена форма VK ID")
	}
	actionURL := resolveURL(c.baseURL, action)
	if !isSafeURL(actionURL, c.baseURL) {
		return errors.New("некорректный адрес формы VK ID")
	}
	params := map[string]any{}
	const marker = "let params ="
	if idx := strings.Index(page, marker); idx >= 0 {
		rest := page[idx+len(marker):]
		decoder := json.NewDecoder(strings.NewReader(rest))
		if err := decoder.Decode(&params); err != nil {
			params = nil
		}
	}
	form := url.Values{}
	for key, value := range params {
		switch typed := value.(type) {
		case string:
			form.Set(key, typed)
		case nil:
		default:
			encoded, marshalErr := json.Marshal(typed)
			if marshalErr == nil {
				form.Set(key, strings.Trim(string(encoded), `"`))
			}
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, actionURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", pageURL)
	req.Header.Set("Origin", c.baseURL)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("VK ID autologin: %w", transport.SafeNetworkError(err))
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("VK ID autologin HTTP %d", resp.StatusCode)
	}
	return nil
}

func parseSearchCards(page string) []okruCard {
	if cards := parseSearchProps(page); len(cards) > 0 {
		return cards
	}
	return parseRenderedCards(page)
}

func parseSearchProps(page string) []okruCard {
	match := reSearchProps.FindStringSubmatch(page)
	if len(match) < 2 {
		return nil
	}
	decoded := html.UnescapeString(match[1])
	var props okruSearchProps
	if err := json.Unmarshal([]byte(decoded), &props); err != nil {
		return nil
	}
	cards := make([]okruCard, 0, len(props.Videos.List))
	seen := map[string]bool{}
	for _, item := range props.Videos.List {
		id := strings.TrimSpace(string(item.Movie.ID))
		if id == "" {
			if linkMatch := reLinkID.FindStringSubmatch(item.OpenMovieLink); len(linkMatch) == 2 {
				id = linkMatch[1]
			}
		}
		if !reVideoID.MatchString(id) || seen[id] {
			continue
		}
		provider := strings.TrimSpace(string(item.Movie.Provider))
		if provider != "" && reExternalTag.MatchString(provider) {
			continue
		}
		title := strings.TrimSpace(html.UnescapeString(firstNonEmpty(item.Movie.Title, item.Name)))
		if title == "" {
			continue
		}
		seen[id] = true
		cards = append(cards, okruCard{
			ID:          id,
			Title:       title,
			Description: strings.TrimSpace(item.Movie.Description),
			Image:       strings.TrimSpace(firstNonEmpty(item.Movie.ImageURL, item.ImageURL)),
			Duration:    int(float64(item.Movie.Duration) / 1000),
		})
	}
	return cards
}

func parseRenderedCards(page string) []okruCard {
	starts := reCardStart.FindAllStringIndex(page, -1)
	if len(starts) == 0 {
		return nil
	}
	cards := make([]okruCard, 0, len(starts))
	for i, pos := range starts {
		end := len(page)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		block := page[pos[0]:end]
		idMatch := reCardID.FindStringSubmatch(block)
		nameMatch := reCardName.FindStringSubmatch(block)
		if len(idMatch) < 2 || len(nameMatch) < 2 {
			continue
		}
		id := strings.TrimSpace(idMatch[1])
		if !reVideoID.MatchString(id) {
			continue
		}
		title := strings.TrimSpace(html.UnescapeString(nameMatch[1]))
		if title == "" {
			continue
		}
		duration := 0
		if durMatch := reCardDur.FindStringSubmatch(block); len(durMatch) == 2 {
			duration = parseDuration(durMatch[1])
		}
		image := ""
		if imgMatch := reCardImage.FindStringSubmatch(block); len(imgMatch) == 2 {
			image = strings.TrimSpace(html.UnescapeString(imgMatch[1]))
		}
		cards = append(cards, okruCard{ID: id, Title: title, Image: image, Duration: duration})
	}
	return cards
}

func parseDuration(raw string) int {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) == 0 {
		return 0
	}
	total := 0
	for _, part := range parts {
		value, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || value < 0 {
			return 0
		}
		total = total*60 + value
	}
	return total
}

func cleanTitle(raw string) string {
	cleaned := reTitleTags.ReplaceAllString(stripDecorations(raw), " ")
	return strings.Join(strings.Fields(cleaned), " ")
}

var (
	reDecorBrackets = regexp.MustCompile(`\([^()]*\)|\[[^\[\]]*\]`)
	reDecorExt      = regexp.MustCompile(`(?i)\.(?:mp4|mkv|webm|avi|mov|m4v)\s*$`)
)

func stripDecorations(raw string) string {
	clean := html.UnescapeString(strings.TrimSpace(raw))
	clean = reDecorBrackets.ReplaceAllString(clean, " ")
	clean = reDecorExt.ReplaceAllString(clean, " ")
	return clean
}

func resolveURL(base, ref string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		return ref
	}
	if strings.HasPrefix(ref, "//") {
		scheme := "https"
		if strings.HasPrefix(base, "http://") {
			scheme = "http"
		}
		return scheme + ":" + ref
	}
	if strings.HasPrefix(ref, "/") {
		return base + ref
	}
	baseURL, err := url.Parse(base + "/")
	if err != nil {
		return base + "/" + ref
	}
	rel, err := url.Parse(ref)
	if err != nil {
		return base + "/" + ref
	}
	return baseURL.ResolveReference(rel).String()
}

func isSafeURL(rawURL, baseURL string) bool {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if isLocalBase(baseURL) {
		return host != ""
	}
	if ip := net.ParseIP(host); ip != nil {
		if !(ip.IsGlobalUnicast() && !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast()) {
			return false
		}
		return allowedVKIDHost(host, baseHostname(baseURL))
	}
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || !strings.Contains(host, ".") {
		return false
	}
	// Upstream-controlled form action from the VK ID interstitial must stay
	// within the configured base host or the OK.ru/VK ID login domains.
	return allowedVKIDHost(host, baseHostname(baseURL))
}

func baseHostname(baseURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(strings.Trim(parsed.Hostname(), "[]"), "."))
}

func allowedVKIDHost(host, baseHost string) bool {
	if host == "" {
		return false
	}
	if baseHost != "" && host == baseHost {
		return true
	}
	for _, allowed := range []string{"ok.ru", "vk.com", "vk.ru", "vk.me"} {
		if host == allowed || strings.HasSuffix(host, "."+allowed) {
			return true
		}
	}
	return false
}

func isLocalBase(baseURL string) bool {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Hostname() == "" {
		return false
	}
	host := strings.ToLower(strings.Trim(parsed.Hostname(), "[]"))
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
	}
	return host == "localhost" || strings.HasSuffix(host, ".local")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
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
