// Package animevost implements the AnimeVost metadata provider (Russian
// dubbed anime catalog). Card ids are "animevost:<id>". Search and home
// shelves are parsed from the public site markup; the manifest base_url may
// point either at the site (https://animevost.org) or at the public JSON API
// host (https://api.animevost.org) — the sibling host is derived
// deterministically from the configured host, never hardcoded here. Streams
// are resolved separately by the animevost balancer via the GetInfo API.
package animevost

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/transport"
	"github.com/thodstein/omnicinema/backend/internal/videocards"
)

const (
	defaultID         = "animevost"
	defaultShelfTitle = "АнимеВост"
	category          = "doramas"
	mediaType         = "dorama"
	browserUA         = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	maxBodyBytes      = 4 << 20
	homeLimit         = 24
	apiPathPrefix     = "/animevost/api/v0.2"
)

var (
	reShortstoryStart = regexp.MustCompile(`(?i)<div[^>]*class="[^"]*\bshortstory\b[^"]*"[^>]*>`)
	reHeadBlock       = regexp.MustCompile(`(?is)<div[^>]*class="[^"]*\bshortstoryHead\b[^"]*"[^>]*>.*?<a[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	reIDFromURL       = regexp.MustCompile(`/(\d+)(?:-[^/?#]*)?\.html(?:[?#]|$)`)
	reNumericID       = regexp.MustCompile(`^\d{1,12}$`)
	reYearField       = regexp.MustCompile(`(?is)<strong>\s*Год выхода:\s*</strong>\s*(\d{4})`)
	reGenreField      = regexp.MustCompile(`(?is)<strong>\s*Жанр:\s*</strong>\s*([^<]+)`)
	reDescField       = regexp.MustCompile(`(?is)<strong>\s*Описание:\s*</strong>(.*?)</p>`)
	reImgTag          = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	reAttrSrc         = regexp.MustCompile(`(?i)\bsrc\s*=\s*["']([^"']+)["']`)
	reHTMLTags        = regexp.MustCompile(`(?is)<[^>]*>`)
	reProgressSuffix  = regexp.MustCompile(`\s*\[[^\]]*\]\s*$`)
)

// Options configures the AnimeVost metadata provider. base_url, query,
// shelf_title and source_url_template come from the manifest entry.
type Options struct {
	ID                string
	BaseURL           string
	Query             string
	ShelfTitle        string
	SourceURLTemplate string
	HTTPClient        *http.Client
}

// Provider is a catalog.Provider backed by the AnimeVost catalog.
type Provider struct {
	id         string
	apiBase    string
	siteBase   string
	query      string
	shelfTitle string
	sourceTmpl string
	http       *http.Client
}

var (
	_ catalog.Provider     = (*Provider)(nil)
	_ catalog.HomeProvider = (*Provider)(nil)
)

// New creates the AnimeVost metadata provider.
func New(opts Options) *Provider {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = defaultID
	}
	shelfTitle := strings.TrimSpace(opts.ShelfTitle)
	if shelfTitle == "" {
		shelfTitle = defaultShelfTitle
	}
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	apiBase, siteBase := resolveBases(base)
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 20 * time.Second}
	}
	return &Provider{
		id:         id,
		apiBase:    apiBase,
		siteBase:   siteBase,
		query:      strings.TrimSpace(opts.Query),
		shelfTitle: shelfTitle,
		sourceTmpl: strings.TrimSpace(opts.SourceURLTemplate),
		http:       httpClient,
	}
}

// resolveBases derives the API host and the public site host from the
// manifest base_url. A configured host without the "api." prefix points at
// the site; the API host is its "api." sibling (and vice versa). Loopback or
// private test servers use the same origin for both roles.
func resolveBases(base string) (apiBase, siteBase string) {
	if base == "" {
		return "", ""
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" {
		return base, base
	}
	host := parsed.Hostname()
	if host == "" || isLocalHost(host) {
		return base, base
	}
	port := ""
	if p := parsed.Port(); p != "" {
		port = ":" + p
	}
	scheme := parsed.Scheme
	if scheme == "" {
		scheme = "https"
	}
	apiHost := "api." + host
	siteHost := host
	if strings.HasPrefix(strings.ToLower(host), "api.") {
		apiHost = host
		siteHost = host[len("api."):]
	}
	return scheme + "://" + apiHost + port, scheme + "://" + siteHost + port
}

func isLocalHost(host string) bool {
	normalized := strings.ToLower(strings.Trim(host, "[]"))
	if normalized == "localhost" || strings.HasSuffix(normalized, ".local") {
		return true
	}
	if ip := net.ParseIP(normalized); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
	}
	return false
}

// ID implements catalog.Provider.
func (p *Provider) ID() string { return p.id }

// Categories implements catalog.Provider. AnimeVost is a dorama/anime source;
// it is never registered as a kids provider.
func (p *Provider) Categories() []string { return []string{category} }

// Search implements catalog.Provider via the site advanced search page.
func (p *Provider) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("animevost: пустой поисковый запрос")
	}
	if p.siteBase == "" {
		return nil, errors.New("animevost: base_url не задан в манифесте")
	}
	limit = videocards.NormalizeLimit(limit)
	body, err := p.fetchHTML(ctx, p.searchURL(query))
	if err != nil {
		return nil, err
	}
	return p.parseCards(body, limit), nil
}

// Home implements catalog.HomeProvider. It reads the site front page or, when
// the manifest sets a default query, the advanced search results for it.
func (p *Provider) Home(ctx context.Context, categoryFilter string) ([]catalog.Shelf, error) {
	if categoryFilter != "" && categoryFilter != category {
		return nil, nil
	}
	if p.siteBase == "" {
		return nil, errors.New("animevost: base_url не задан в манифесте")
	}
	endpoint := p.siteBase + "/"
	if p.query != "" {
		endpoint = p.searchURL(p.query)
	}
	body, err := p.fetchHTML(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	cards := p.parseCards(body, homeLimit)
	if len(cards) == 0 {
		return nil, nil
	}
	return []catalog.Shelf{{ID: p.id, Title: p.shelfTitle, Items: cards}}, nil
}

func (p *Provider) searchURL(query string) string {
	values := url.Values{
		"do":           {"search"},
		"mode":         {"advanced"},
		"subaction":    {"search"},
		"story":        {query},
		"search_start": {"0"},
		"full_search":  {"1"},
	}
	return p.siteBase + "/index.php?" + values.Encode()
}

func (p *Provider) getInfoURL(id string) string {
	if p.apiBase == "" || id == "" {
		return ""
	}
	return p.apiBase + apiPathPrefix + "/GetInfo/" + url.PathEscape(id)
}

func (p *Provider) fetchHTML(ctx context.Context, endpoint string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", errors.New("animevost: некорректный запрос страницы")
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7")
	req.Header.Set("Referer", p.siteBase+"/")
	resp, err := p.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("animevost: страница недоступна: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("animevost: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return "", fmt.Errorf("animevost: чтение ответа: %w", err)
	}
	if len(body) > maxBodyBytes {
		return "", errors.New("animevost: ответ слишком большой")
	}
	return string(body), nil
}

func splitShortstories(page string) []string {
	starts := reShortstoryStart.FindAllStringIndex(page, -1)
	if len(starts) == 0 {
		return nil
	}
	blocks := make([]string, 0, len(starts))
	for i, start := range starts {
		end := len(page)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		blocks = append(blocks, page[start[0]:end])
	}
	return blocks
}

func (p *Provider) parseCards(page string, limit int) []catalog.MediaCard {
	blocks := splitShortstories(page)
	cards := make([]catalog.MediaCard, 0, limit)
	seen := make(map[string]bool, limit)
	for _, block := range blocks {
		if len(cards) >= limit {
			break
		}
		card, ok := p.parseBlock(block)
		if !ok || seen[card.ID] {
			continue
		}
		seen[card.ID] = true
		cards = append(cards, card)
	}
	return cards
}

func (p *Provider) parseBlock(block string) (catalog.MediaCard, bool) {
	head := reHeadBlock.FindStringSubmatch(block)
	if len(head) < 3 {
		return catalog.MediaCard{}, false
	}
	rawLink := strings.TrimSpace(html.UnescapeString(head[1]))
	linkURL := resolveURL(p.siteBase, rawLink)
	id := ""
	if parsed, err := url.Parse(linkURL); err == nil {
		if match := reIDFromURL.FindStringSubmatch(parsed.Path); len(match) == 2 {
			id = match[1]
		}
	}
	if id == "" && rawLink != "" {
		if match := reIDFromURL.FindStringSubmatch(rawLink); len(match) == 2 {
			id = match[1]
		}
	}
	if !reNumericID.MatchString(id) {
		return catalog.MediaCard{}, false
	}
	title, originalTitle := splitTitle(head[2])
	if title == "" {
		return catalog.MediaCard{}, false
	}

	year := 0
	if match := reYearField.FindStringSubmatch(block); len(match) == 2 {
		if parsed, err := strconv.Atoi(match[1]); err == nil {
			year = parsed
		}
	}
	var genres []string
	if match := reGenreField.FindStringSubmatch(block); len(match) == 2 {
		genres = cleanGenres(match[1])
	}
	overview := ""
	if match := reDescField.FindStringSubmatch(block); len(match) == 2 {
		overview = videocards.CleanOverview(stripHTML(match[1]))
	}

	sourceURL := ""
	if videocards.IsHTTPURL(linkURL) {
		sourceURL = linkURL
	}
	if sourceURL == "" && p.sourceTmpl != "" {
		candidate := videocards.RenderTemplate(p.sourceTmpl, map[string]string{"video_id": id})
		if videocards.IsHTTPURL(candidate) {
			sourceURL = candidate
		}
	}
	if sourceURL == "" {
		sourceURL = p.getInfoURL(id)
	}

	return catalog.MediaCard{
		ID:            "animevost:" + id,
		MediaType:     mediaType,
		Category:      category,
		Title:         title,
		OriginalTitle: originalTitle,
		Year:          year,
		PosterURL:     p.blockPoster(block),
		Overview:      overview,
		Genres:        genres,
		SourceURL:     sourceURL,
	}, true
}

func (p *Provider) blockPoster(block string) string {
	tags := reImgTag.FindAllString(block, -1)
	fallback := ""
	for _, tag := range tags {
		match := reAttrSrc.FindStringSubmatch(tag)
		if len(match) != 2 {
			continue
		}
		resolved := resolveURL(p.siteBase, html.UnescapeString(strings.TrimSpace(match[1])))
		if !videocards.IsHTTPURL(resolved) {
			continue
		}
		if strings.Contains(strings.ToLower(tag), "imgradius") {
			return resolved
		}
		if fallback == "" {
			fallback = resolved
		}
	}
	return fallback
}

func splitTitle(raw string) (title, original string) {
	cleaned := cleanInline(raw)
	if cleaned == "" {
		return "", ""
	}
	base := strings.TrimSpace(reProgressSuffix.ReplaceAllString(cleaned, ""))
	if base == "" {
		base = cleaned
	}
	if idx := strings.Index(base, " / "); idx > 0 {
		return strings.TrimSpace(base[:idx]), strings.TrimSpace(base[idx+len(" / "):])
	}
	return base, ""
}

func cleanInline(raw string) string {
	stripped := stripHTML(raw)
	decoded := html.UnescapeString(stripped)
	return strings.Join(strings.Fields(decoded), " ")
}

func stripHTML(raw string) string {
	return reHTMLTags.ReplaceAllString(raw, " ")
}

func cleanGenres(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' })
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, part := range parts {
		value := cleanInline(part)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, value)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func resolveURL(base, ref string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if strings.HasPrefix(ref, "//") {
		scheme := "https"
		if strings.HasPrefix(base, "http://") {
			scheme = "http"
		}
		return scheme + ":" + ref
	}
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		return ref
	}
	if base == "" {
		return ""
	}
	baseURL, err := url.Parse(base + "/")
	if err != nil {
		return ""
	}
	rel, err := url.Parse(ref)
	if err != nil {
		return ""
	}
	resolved := baseURL.ResolveReference(rel)
	if resolved.Scheme != "http" && resolved.Scheme != "https" {
		return ""
	}
	if resolved.Host == "" {
		return ""
	}
	return resolved.String()
}
