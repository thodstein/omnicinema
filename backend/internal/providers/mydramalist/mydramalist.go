// Package mydramalist implements the key-free MyDramaList metadata provider
// for the doramas segment. MyDramaList has no public JSON API without a key,
// so the adapter scrapes the HTML search page and optionally enriches the top
// results with detail-page metadata (native title, content rating).
package mydramalist

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/sync/errgroup"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

const (
	providerID   = "mydramalist_adapter"
	defaultLimit = 20
	// maxBodyBytes bounds every downloaded search/detail HTML page (2 MiB).
	maxBodyBytes = 2 << 20
	// detailTopN limits how many leading search results are enriched with
	// detail pages; the rest stay pure search-page cards.
	detailTopN = 2
	// detailConcurrency bounds parallel detail-page requests.
	detailConcurrency = 2
	// detailTimeout caps detail enrichment so a slow detail page never eats
	// the whole catalog search timeout.
	detailTimeout    = 1500 * time.Millisecond
	browserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	acceptHTML       = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"
	acceptLanguage   = "en-US,en;q=0.9"
)

var (
	cardIDPattern    = regexp.MustCompile(`^mdl-(\d+)$`)
	cardHrefPattern  = regexp.MustCompile(`^/(\d+)-`)
	yearPattern      = regexp.MustCompile(`\b(19|20)\d{2}\b`)
	ageRatingPattern = regexp.MustCompile(`^\d{1,2}\+?$`)
	noResultsMarker  = []byte("There were no results matching the query.")
)

// Client is a MyDramaList HTML scraper implementing catalog.Provider.
type Client struct {
	baseURL string
	origin  string
	http    *http.Client
	details bool
}

// New creates a MyDramaList provider. baseURL comes from the manifest and is
// required; httpClient is supplied by the caller (split-tunnel transport).
// Detail-page enrichment is enabled by default (WithDetails toggles it).
func New(baseURL string, httpClient *http.Client) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	origin := ""
	if parsed, err := url.Parse(baseURL); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		origin = parsed.Scheme + "://" + parsed.Host
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{baseURL: baseURL, origin: origin, http: httpClient, details: true}
}

// ID implements catalog.Provider. It matches the manifest provider id.
func (c *Client) ID() string { return providerID }

// Categories implements catalog.Provider.
func (c *Client) Categories() []string { return []string{"doramas"} }

// WithDetails enables or disables optional detail-page enrichment (native
// title and content rating for the top detailTopN results). Detail failures
// are ignored and never fail the search. Enabled by default.
func (c *Client) WithDetails(enabled bool) *Client {
	c.details = enabled
	return c
}

type searchHit struct {
	card       catalog.MediaCard
	detailPath string
}

type detailInfo struct {
	NativeTitle string
	AgeRating   string
}

// Search implements catalog.Provider via GET /search?adv=titles&q=…&page=1.
// All cards are mapped to MediaType "dorama" / Category "doramas"; the MDL
// score is intentionally not copied into RatingTMDB.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("MyDramaList: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, errors.New("MyDramaList: base_url не задан")
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	params := url.Values{}
	params.Set("adv", "titles")
	params.Set("q", query)
	params.Set("page", "1")
	body, err := c.getHTML(ctx, c.baseURL+"/search?"+params.Encode())
	if err != nil {
		return nil, err
	}
	if bytes.Contains(body, noResultsMarker) {
		return []catalog.MediaCard{}, nil
	}
	hits, err := c.parseSearchPage(body, limit)
	if err != nil {
		return nil, err
	}
	if len(hits) == 0 {
		return nil, errors.New("MyDramaList: не удалось разобрать результаты поиска")
	}
	cards := make([]catalog.MediaCard, len(hits))
	paths := make([]string, len(hits))
	for i, hit := range hits {
		cards[i] = hit.card
		paths[i] = hit.detailPath
	}
	if c.details {
		c.enrichDetails(ctx, cards, paths)
	}
	return cards, nil
}

func (c *Client) getHTML(ctx context.Context, target string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("MyDramaList: не удалось создать запрос: %w", err)
	}
	req.Header.Set("User-Agent", browserUserAgent)
	req.Header.Set("Accept", acceptHTML)
	req.Header.Set("Accept-Language", acceptLanguage)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("MyDramaList: ошибка запроса: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		switch resp.StatusCode {
		case http.StatusForbidden:
			return nil, fmt.Errorf("MyDramaList: доступ запрещён (HTTP %d, возможна защита Cloudflare)", resp.StatusCode)
		case http.StatusTooManyRequests:
			return nil, fmt.Errorf("MyDramaList: превышен лимит запросов (HTTP %d)", resp.StatusCode)
		default:
			return nil, fmt.Errorf("MyDramaList: HTTP %d", resp.StatusCode)
		}
	}
	body, err := readLimitedBody(resp.Body, maxBodyBytes)
	if err != nil {
		return nil, fmt.Errorf("MyDramaList: не удалось прочитать ответ: %w", err)
	}
	if isCloudflareChallenge(body) {
		return nil, errors.New("MyDramaList: страница проверки Cloudflare (Just a moment), доступ временно ограничен")
	}
	return body, nil
}

func readLimitedBody(r io.Reader, maxBytes int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("ответ превышает лимит %d байт", maxBytes)
	}
	return body, nil
}

func isCloudflareChallenge(body []byte) bool {
	return bytes.Contains(body, []byte("Just a moment")) ||
		bytes.Contains(body, []byte("just a moment")) ||
		bytes.Contains(body, []byte("cf-browser-verification")) ||
		bytes.Contains(body, []byte("Attention Required! | Cloudflare"))
}

func (c *Client) parseSearchPage(body []byte, limit int) ([]searchHit, error) {
	if limit <= 0 {
		limit = defaultLimit
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("MyDramaList: ошибка разбора HTML: %w", err)
	}
	var cardNodes []*html.Node
	findAllNodes(doc, func(n *html.Node) bool {
		if n.Type != html.ElementNode || n.Data != "div" {
			return false
		}
		_, ok := cardDigits(n)
		return ok
	}, &cardNodes)

	hits := make([]searchHit, 0, len(cardNodes))
	seen := make(map[string]bool, len(cardNodes))
	for _, node := range cardNodes {
		id, ok := cardDigits(node)
		if !ok || seen[id] {
			continue
		}
		title, href, ok := titleLink(node)
		if !ok {
			continue
		}
		seen[id] = true
		hits = append(hits, searchHit{
			card: catalog.MediaCard{
				ID:        "mdl:" + id,
				MediaType: "dorama",
				Category:  "doramas",
				Title:     title,
				Year:      metaYear(node),
				PosterURL: cardPoster(node, c.origin),
			},
			detailPath: href,
		})
		if len(hits) >= limit {
			break
		}
	}
	return hits, nil
}

func cardDigits(n *html.Node) (string, bool) {
	if n == nil || n.Type != html.ElementNode {
		return "", false
	}
	match := cardIDPattern.FindStringSubmatch(strings.TrimSpace(attrValue(n, "id")))
	if len(match) != 2 {
		return "", false
	}
	return match[1], true
}

func titleLink(root *html.Node) (title, href string, ok bool) {
	var headings []*html.Node
	findAllNodes(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "h6" && hasClass(n, "title")
	}, &headings)
	for _, heading := range headings {
		anchor := findFirstNode(heading, func(n *html.Node) bool {
			if n.Type != html.ElementNode || n.Data != "a" {
				return false
			}
			return cardHrefPattern.MatchString(strings.TrimSpace(attrValue(n, "href")))
		})
		if anchor == nil {
			continue
		}
		title = cleanText(textContent(anchor))
		href = strings.TrimSpace(attrValue(anchor, "href"))
		if title != "" && href != "" {
			return title, href, true
		}
	}
	return "", "", false
}

func metaYear(root *html.Node) int {
	var muted []*html.Node
	findAllNodes(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && hasClass(n, "text-muted")
	}, &muted)
	for _, node := range muted {
		match := yearPattern.FindString(cleanText(textContent(node)))
		if match == "" {
			continue
		}
		if year, err := strconv.Atoi(match); err == nil {
			return year
		}
	}
	return 0
}

func cardPoster(root *html.Node, origin string) string {
	var images []*html.Node
	findAllNodes(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "img"
	}, &images)
	ordered := make([]*html.Node, 0, len(images))
	for _, img := range images {
		if hasClass(img, "cover") {
			ordered = append(ordered, img)
		}
	}
	for _, img := range images {
		if !hasClass(img, "cover") {
			ordered = append(ordered, img)
		}
	}
	for _, img := range ordered {
		for _, attr := range []string{"data-src", "src"} {
			raw := strings.TrimSpace(attrValue(img, attr))
			if raw == "" || strings.HasPrefix(strings.ToLower(raw), "data:") {
				continue
			}
			if poster := normalizePoster(raw, origin); poster != "" {
				return poster
			}
		}
	}
	return ""
}

func normalizePoster(raw, origin string) string {
	raw = strings.TrimSpace(html.UnescapeString(raw))
	if raw == "" || strings.HasPrefix(strings.ToLower(raw), "data:") {
		return ""
	}
	switch {
	case strings.HasPrefix(raw, "//"):
		return "https:" + raw
	case strings.HasPrefix(raw, "http://"), strings.HasPrefix(raw, "https://"):
		return raw
	case strings.HasPrefix(raw, "/") && origin != "":
		return origin + raw
	default:
		return ""
	}
}

func (c *Client) enrichDetails(ctx context.Context, cards []catalog.MediaCard, paths []string) {
	n := len(cards)
	if len(paths) < n {
		n = len(paths)
	}
	if n > detailTopN {
		n = detailTopN
	}
	if n == 0 {
		return
	}
	detailCtx, cancel := context.WithTimeout(ctx, detailTimeout)
	defer cancel()
	var group errgroup.Group
	group.SetLimit(detailConcurrency)
	for i := 0; i < n; i++ {
		i := i
		group.Go(func() error {
			info, err := c.fetchDetails(detailCtx, paths[i])
			if err != nil {
				return nil
			}
			if info.NativeTitle != "" {
				cards[i].OriginalTitle = info.NativeTitle
			}
			if info.AgeRating != "" {
				cards[i].AgeRating = info.AgeRating
			}
			return nil
		})
	}
	_ = group.Wait()
}

func (c *Client) fetchDetails(ctx context.Context, detailPath string) (detailInfo, error) {
	detailPath = strings.TrimSpace(detailPath)
	if detailPath == "" {
		return detailInfo{}, errors.New("MyDramaList: пустая ссылка на страницу тайтла")
	}
	if !strings.HasPrefix(detailPath, "/") {
		detailPath = "/" + detailPath
	}
	body, err := c.getHTML(ctx, c.baseURL+detailPath)
	if err != nil {
		return detailInfo{}, err
	}
	return parseDetailPage(body)
}

func parseDetailPage(body []byte) (detailInfo, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return detailInfo{}, fmt.Errorf("MyDramaList: ошибка разбора HTML: %w", err)
	}
	var labels []*html.Node
	findAllNodes(doc, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "b" && hasClass(n, "inline")
	}, &labels)
	var info detailInfo
	for _, label := range labels {
		raw := cleanText(textContent(label))
		raw = strings.TrimSpace(strings.TrimSuffix(raw, ":"))
		switch strings.ToLower(raw) {
		case "native title":
			if info.NativeTitle == "" {
				info.NativeTitle = cleanText(siblingText(label))
			}
		case "content rating":
			if info.AgeRating == "" {
				info.AgeRating = parseAgeRating(siblingText(label))
			}
		}
		if info.NativeTitle != "" && info.AgeRating != "" {
			break
		}
	}
	return info, nil
}

func siblingText(label *html.Node) string {
	var b strings.Builder
	for sib := label.NextSibling; sib != nil; sib = sib.NextSibling {
		if sib.Type == html.ElementNode && sib.Data == "b" && hasClass(sib, "inline") {
			break
		}
		collectText(&b, sib)
	}
	return b.String()
}

func parseAgeRating(raw string) string {
	fields := strings.Fields(cleanText(raw))
	if len(fields) == 0 {
		return ""
	}
	token := fields[0]
	if !ageRatingPattern.MatchString(token) {
		return ""
	}
	return token
}

func findFirstNode(n *html.Node, match func(*html.Node) bool) *html.Node {
	if n == nil {
		return nil
	}
	if match(n) {
		return n
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if found := findFirstNode(child, match); found != nil {
			return found
		}
	}
	return nil
}

func findAllNodes(n *html.Node, match func(*html.Node) bool, out *[]*html.Node) {
	if n == nil {
		return
	}
	if match(n) {
		*out = append(*out, n)
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		findAllNodes(child, match, out)
	}
}

func textContent(n *html.Node) string {
	var b strings.Builder
	collectText(&b, n)
	return b.String()
}

func collectText(b *strings.Builder, n *html.Node) {
	if n == nil {
		return
	}
	if n.Type == html.TextNode {
		b.WriteString(n.Data)
		return
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		collectText(b, child)
	}
}

func cleanText(s string) string {
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}

func hasClass(n *html.Node, class string) bool {
	if n == nil || n.Type != html.ElementNode {
		return false
	}
	for _, field := range strings.Fields(attrValue(n, "class")) {
		if field == class {
			return true
		}
	}
	return false
}

func attrValue(n *html.Node, key string) string {
	if n == nil {
		return ""
	}
	for _, attr := range n.Attr {
		if strings.EqualFold(attr.Key, key) {
			return attr.Val
		}
	}
	return ""
}
