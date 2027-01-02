package torrents

import (
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/transport"
)

// BT4G queries the public key-free BT4G RSS search endpoint
// (https://bt4gprx.com/search?q=<query>&page=rss). Each RSS item carries a
// magnet link in <link> (sometimes <enclosure>) and an HTML-ish <description>
// with size, category and info hash. BT4G does not report seeders.

const (
	bt4gDefaultID = "bt4g_public"
	bt4gTracker   = "BT4G"
)

var (
	bt4gBRTagRE    = regexp.MustCompile(`(?i)<br\s*/?>`)
	bt4gHTMLTagRE  = regexp.MustCompile(`<[^>]+>`)
	bt4gMagnetRE   = regexp.MustCompile(`(?i)magnet:\?[^\s"'<>]+`)
	bt4gHashRE     = regexp.MustCompile(`(?i)\b[0-9a-f]{40}\b`)
	bt4gSizeLineRE = regexp.MustCompile(`(?i)^\s*(\d+(?:[.,]\d+)?)\s*(kib|mib|gib|tib|pib|kb|mb|gb|tb|pb|bytes|b|k|m|g|t)\s*$`)
	bt4gSizeTextRE = regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(kib|mib|gib|tib|pib|kb|mb|gb|tb|pb|bytes|b|k|m|g|t)\b`)
)

var bt4gSizeMultipliers = map[string]float64{
	"b":     1,
	"bytes": 1,
	"k":     1e3,
	"kb":    1e3,
	"kib":   1 << 10,
	"m":     1e6,
	"mb":    1e6,
	"mib":   1 << 20,
	"g":     1e9,
	"gb":    1e9,
	"gib":   1 << 30,
	"t":     1e12,
	"tb":    1e12,
	"tib":   1 << 40,
	"pib":   1 << 50,
}

// BT4GClient queries BT4G RSS search. The type is exported with the NewBT4G
// constructor contract; see NewBT4G.
type BT4G struct {
	baseURL string
	id      string
	http    *http.Client
}

// NewBT4G creates a BT4G aggregator client. id comes from the manifest and is
// exposed through ID(); nil httpClient falls back to default transport
// behaviour. The client is wrapped with a redirect guard.
func NewBT4G(baseURL, id string, httpClient *http.Client) *BT4G {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	id = strings.TrimSpace(id)
	if id == "" {
		id = bt4gDefaultID
	}
	return &BT4G{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		id:      id,
		http:    transport.NewRedirectGuardedClient(httpClient),
	}
}

// ID implements Searcher.
func (c *BT4G) ID() string { return c.id }

type bt4gRSS struct {
	XMLName xml.Name    `xml:"rss"`
	Channel bt4gChannel `xml:"channel"`
}

type bt4gChannel struct {
	Items []bt4gItem `xml:"item"`
}

type bt4gItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
	Description string `xml:"description"`
	Enclosures  []struct {
		URL  string `xml:"url,attr"`
		Type string `xml:"type,attr"`
	} `xml:"enclosure"`
}

// Search queries /search?q=<query>&page=rss and parses the RSS feed. BT4G has
// no seeders figure (Seeders stays 0) and size is parsed from the description
// or title when available. Invalid items are skipped and results are
// deduplicated by info hash.
func (c *BT4G) Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("BT4G: пустой поисковый запрос")
	}
	if c.baseURL == "" {
		return nil, fmt.Errorf("BT4G: base_url не задан")
	}
	params := url.Values{}
	params.Set("q", query)
	params.Set("page", "rss")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/search?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("BT4G: %w", transport.SafeNetworkError(err))
	}
	req.Header.Set("Accept", "application/rss+xml, application/xml;q=0.9, */*;q=0.8")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("BT4G: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("BT4G: HTTP %d", resp.StatusCode)
	}
	body, err := readLimitedBody(resp, "BT4G")
	if err != nil {
		return nil, err
	}
	var feed bt4gRSS
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, fmt.Errorf("BT4G: %w", err)
	}
	out := make([]Result, 0, len(feed.Channel.Items))
	seen := make(map[string]bool, len(feed.Channel.Items))
	for _, item := range feed.Channel.Items {
		magnet := bt4gExtractMagnet(item)
		descTitle, category, descHash, descSize := bt4gParseDescription(item.Description)
		title := strings.TrimSpace(item.Title)
		if title == "" {
			title = descTitle
		}
		if title == "" {
			continue
		}
		hash := strings.ToLower(strings.TrimSpace(infoHashFromMagnet(magnet)))
		if hash == "" {
			hash = descHash
		}
		if hash == "" || isZeroInfoHash(hash) {
			continue
		}
		if magnet == "" {
			magnet = magnetFromHash(hash)
		}
		if bt4gLooksAdult(title, category) {
			continue
		}
		if seen[hash] {
			continue
		}
		seen[hash] = true
		size := descSize
		if size <= 0 {
			size = bt4gSizeFromText(item.Title)
		}
		if size <= 0 {
			size = bt4gSizeFromText(item.Description)
		}
		out = append(out, Result{
			Title:       title,
			MagnetURI:   magnet,
			InfoHash:    hash,
			SizeBytes:   size,
			Seeders:     0,
			Tracker:     bt4gTracker,
			Category:    category,
			PublishDate: bt4gParsePubDate(item.PubDate),
		})
	}
	return out, nil
}

// bt4gExtractMagnet looks for a magnet URI with a btih hash in the item link,
// enclosures or description (in that order).
func bt4gExtractMagnet(item bt4gItem) string {
	candidates := make([]string, 0, 2+len(item.Enclosures))
	if link := strings.TrimSpace(html.UnescapeString(item.Link)); link != "" {
		candidates = append(candidates, link)
	}
	for _, enc := range item.Enclosures {
		if u := strings.TrimSpace(html.UnescapeString(enc.URL)); u != "" {
			candidates = append(candidates, u)
		}
	}
	if desc := strings.TrimSpace(html.UnescapeString(item.Description)); desc != "" {
		candidates = append(candidates, desc)
	}
	for _, candidate := range candidates {
		lower := strings.ToLower(candidate)
		if strings.HasPrefix(lower, "magnet:?") {
			cleaned := strings.TrimRight(strings.TrimSpace(candidate), ".,;")
			if bt4gHasInfoHash(cleaned) {
				return cleaned
			}
		}
		if m := bt4gMagnetRE.FindString(candidate); m != "" {
			cleaned := strings.TrimRight(strings.TrimSpace(m), ".,;")
			if bt4gHasInfoHash(cleaned) {
				return cleaned
			}
		}
	}
	return ""
}

func bt4gHasInfoHash(magnet string) bool {
	return strings.Contains(strings.ToLower(magnet), "urn:btih:") && infoHashFromMagnet(magnet) != ""
}

// bt4gParseDescription extracts title, category, info hash and size from the
// BT4G description format: "Title<br>Size<br>Category<br>InfoHash".
func bt4gParseDescription(desc string) (title, category, hash string, size int64) {
	if strings.TrimSpace(desc) == "" {
		return "", "", "", 0
	}
	cleaned := html.UnescapeString(desc)
	cleaned = bt4gBRTagRE.ReplaceAllString(cleaned, "\n")
	cleaned = bt4gHTMLTagRE.ReplaceAllString(cleaned, "")
	rawLines := strings.Split(cleaned, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		line = strings.TrimSpace(strings.Trim(line, "\r"))
		if line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return "", "", "", 0
	}
	used := make([]bool, len(lines))
	for i, line := range lines {
		if hash == "" {
			if m := bt4gHashRE.FindString(line); m != "" {
				hash = strings.ToLower(m)
				used[i] = true
				continue
			}
		}
		if size == 0 {
			if v := bt4gParseSize(line); v > 0 {
				size = v
				used[i] = true
				continue
			}
		}
	}
	first := lines[0]
	if !used[0] && !strings.HasPrefix(strings.ToLower(first), "magnet:?") {
		title = first
	}
	for i := 1; i < len(lines); i++ {
		if used[i] {
			continue
		}
		cand := strings.TrimSpace(lines[i])
		if cand == "" || cand == title {
			continue
		}
		if strings.HasPrefix(strings.ToLower(cand), "magnet:?") {
			continue
		}
		category = cand
		break
	}
	return title, category, hash, size
}

// bt4gParseSize parses a complete size token such as "3.30MB" or "2,58 GiB".
func bt4gParseSize(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if m := bt4gSizeLineRE.FindStringSubmatch(raw); m != nil {
		return bt4gSizeValue(m[1], m[2])
	}
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
		return n
	}
	return 0
}

// bt4gSizeFromText finds the first "<number><unit>" size occurrence in text.
func bt4gSizeFromText(text string) int64 {
	if strings.TrimSpace(text) == "" {
		return 0
	}
	m := bt4gSizeTextRE.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	return bt4gSizeValue(m[1], m[2])
}

func bt4gSizeValue(numRaw, unitRaw string) int64 {
	numRaw = strings.ReplaceAll(strings.TrimSpace(numRaw), ",", ".")
	value, err := strconv.ParseFloat(numRaw, 64)
	if err != nil || value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	mult, ok := bt4gSizeMultipliers[strings.ToLower(strings.TrimSpace(unitRaw))]
	if !ok || mult <= 0 {
		return 0
	}
	bytes := value * mult
	if math.IsNaN(bytes) || math.IsInf(bytes, 0) || bytes >= float64(math.MaxInt64) {
		return 0
	}
	return int64(bytes)
}

// bt4gParsePubDate normalises the RSS pubDate to RFC3339 when parseable. BT4G
// emits dates without a space after the comma ("Fri,1 Jan 2027 19:17:39 -0000").
func bt4gParsePubDate(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	normalized := raw
	if comma := strings.Index(normalized, ","); comma >= 0 && comma+1 < len(normalized) && normalized[comma+1] != ' ' {
		normalized = normalized[:comma+1] + " " + normalized[comma+1:]
	}
	layouts := []string{
		time.RFC1123Z,
		time.RFC1123,
		"Mon, 2 Jan 2006 15:04:05 -0700",
		"Mon, 2 Jan 2006 15:04:05 MST",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, normalized); err == nil {
			return parsed.UTC().Format(time.RFC3339)
		}
	}
	return raw
}

// bt4gLooksAdult drops obvious adult junk from the general resolve pipeline.
func bt4gLooksAdult(title, category string) bool {
	switch strings.ToLower(strings.TrimSpace(category)) {
	case "adult", "xxx", "porn", "porno":
		return true
	}
	lowerTitle := strings.ToLower(title)
	for _, marker := range []string{"porn", "onlyfans", "sxyprn", "brazzers", "xvideos", "xnxx", "hentai"} {
		if strings.Contains(lowerTitle, marker) {
			return true
		}
	}
	return false
}
