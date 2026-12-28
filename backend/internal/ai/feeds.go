// Package ai parses curated AI-series RSS/Atom/JSON feeds (no Python, native
// encoding/xml + encoding/json) and exposes them as a catalog provider.
package ai

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"hash/fnv"
	"io"
	"regexp"
	"strings"
)

// Entry is a normalized item from an AI-series feed.
type Entry struct {
	ID           string
	Title        string
	URL          string
	ThumbnailURL string
	Description  string
	Published    string
	EngineTags   []string

	// oEmbed enrichment metadata (filled by EnrichEntries when a lookup succeeds).
	AuthorName   string
	AuthorURL    string
	ProviderName string
	OEmbedURL    string
}

var engineModels = []struct {
	name    string
	pattern *regexp.Regexp
}{
	{"Sora", regexp.MustCompile(`(?i)(?:^|[^a-z0-9])sora(?:[^a-z0-9]|$)`)},
	{"Runway", regexp.MustCompile(`(?i)(?:^|[^a-z0-9])runway(?:[ ._-]?gen[ ._-]?[0-9]+)?(?:[^a-z0-9]|$)`)},
	{"Kling", regexp.MustCompile(`(?i)(?:^|[^a-z0-9])kling(?:[^a-z0-9]|$)`)},
	{"Veo", regexp.MustCompile(`(?i)(?:^|[^a-z0-9])veo(?:[ ._-]?[0-9]+)?(?:[^a-z0-9]|$)`)},
}

// DetectEngineTags extracts generative model tags (Sora, Runway, Kling, Veo).
func DetectEngineTags(parts ...string) []string {
	text := strings.Join(parts, " ")
	seen := map[string]bool{}
	var tags []string
	for _, model := range engineModels {
		if model.pattern.MatchString(text) && !seen[model.name] {
			seen[model.name] = true
			tags = append(tags, model.name)
		}
	}
	return tags
}

type rssDocument struct {
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
	Description string `xml:"description"`
	Enclosure   struct {
		URL string `xml:"url,attr"`
	} `xml:"enclosure"`
}

type atomDocument struct {
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	ID        string `xml:"id"`
	VideoID   string `xml:"videoId"`
	Title     string `xml:"title"`
	Published string `xml:"published"`
	Updated   string `xml:"updated"`
	Links     []struct {
		Href string `xml:"href,attr"`
		Rel  string `xml:"rel,attr"`
	} `xml:"link"`
	Group struct {
		Thumbnail struct {
			URL string `xml:"url,attr"`
		} `xml:"thumbnail"`
		Description string `xml:"description"`
	} `xml:"group"`
	MediaDescription string `xml:"description"`
}

type jsonFeedDocument struct {
	Items []jsonFeedItem `json:"items"`
}

type jsonFeedItem struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	URL           string   `json:"url"`
	ExternalURL   string   `json:"external_url"`
	ThumbnailURL  string   `json:"thumbnail_url"`
	Image         string   `json:"image"`
	BannerImage   string   `json:"banner_image"`
	Description   string   `json:"description"`
	Summary       string   `json:"summary"`
	ContentText   string   `json:"content_text"`
	ContentHTML   string   `json:"content_html"`
	Published     string   `json:"published"`
	DatePublished string   `json:"date_published"`
	DateModified  string   `json:"date_modified"`
	Tags          []string `json:"tags"`
	Attachments   []struct {
		URL      string `json:"url"`
		MimeType string `json:"mime_type"`
	} `json:"attachments"`
}

var rssImageRe = regexp.MustCompile(`(?i)<img[^>]+src\s*=\s*["']([^"']+)["']`)

// firstImageURL extracts the first <img src> from an RSS description. Many
// feeds (Internet Archive, WordPress) do not expose an enclosure and embed
// the poster image in escaped HTML instead.
func firstImageURL(description string) string {
	match := rssImageRe.FindStringSubmatch(description)
	if len(match) < 2 {
		return ""
	}
	value := strings.TrimSpace(match[1])
	if len(value) < 8 || (!strings.HasPrefix(value, "http://") && !strings.HasPrefix(value, "https://")) {
		return ""
	}
	return value
}

// ParseFeed sniffs the feed format (RSS 2.0, Atom, JSON) and returns entries.
// extraTags (from the manifest feed definition) are merged into engine tag
// detection.
func ParseFeed(body []byte, extraTags ...string) ([]Entry, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("пустой фид")
	}
	joinedTags := strings.Join(extraTags, " ")
	switch trimmed[0] {
	case '<':
		if bytes.Contains(trimmed, []byte("<rss")) || bytes.Contains(trimmed, []byte("<channel>")) {
			return parseRSS(trimmed, joinedTags)
		}
		return parseAtom(trimmed, joinedTags)
	case '{', '[':
		return parseJSON(trimmed, joinedTags)
	default:
		return nil, fmt.Errorf("неизвестный формат фида")
	}
}

// ensureEntryID gives id-less feed items a stable fallback id so cards from
// different entries never collide under the same empty id.
func ensureEntryID(entry *Entry) {
	if entry.ID != "" {
		return
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(entry.Title + "|" + entry.URL + "|" + entry.Published))
	entry.ID = fmt.Sprintf("fallback-%x", h.Sum64())
}

func mergeEngineTags(detected []string, extra ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, tag := range detected {
		if !seen[tag] {
			seen[tag] = true
			out = append(out, tag)
		}
	}
	for _, tag := range DetectEngineTags(extra...) {
		if !seen[tag] {
			seen[tag] = true
			out = append(out, tag)
		}
	}
	return out
}

func parseRSS(body []byte, extraTags string) ([]Entry, error) {
	var doc rssDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("RSS: %w", err)
	}
	entries := make([]Entry, 0, len(doc.Channel.Items))
	for _, item := range doc.Channel.Items {
		title := strings.TrimSpace(item.Title)
		if title == "" {
			continue
		}
		id := strings.TrimSpace(item.GUID)
		if id == "" {
			id = strings.TrimSpace(item.Link)
		}
		description := strings.TrimSpace(item.Description)
		thumbnail := strings.TrimSpace(item.Enclosure.URL)
		if thumbnail == "" {
			thumbnail = firstImageURL(description)
		}
		entry := Entry{
			ID:           id,
			Title:        title,
			URL:          strings.TrimSpace(item.Link),
			ThumbnailURL: thumbnail,
			Description:  description,
			Published:    strings.TrimSpace(item.PubDate),
		}
		entry.EngineTags = mergeEngineTags(DetectEngineTags(entry.Title, entry.Description), extraTags)
		ensureEntryID(&entry)
		entries = append(entries, entry)
	}
	return entries, nil
}

func parseAtom(body []byte, extraTags string) ([]Entry, error) {
	var doc atomDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("Atom: %w", err)
	}
	entries := make([]Entry, 0, len(doc.Entries))
	for _, raw := range doc.Entries {
		title := strings.TrimSpace(raw.Title)
		if title == "" {
			continue
		}
		id := strings.TrimSpace(raw.VideoID)
		if id == "" {
			id = strings.TrimSpace(raw.ID)
		}
		var link string
		for _, candidate := range raw.Links {
			if candidate.Rel == "alternate" || candidate.Rel == "" {
				link = candidate.Href
				break
			}
		}
		if link == "" && len(raw.Links) > 0 {
			link = raw.Links[0].Href
		}
		description := raw.MediaDescription
		if description == "" {
			description = raw.Group.Description
		}
		published := raw.Published
		if published == "" {
			published = raw.Updated
		}
		entry := Entry{
			ID:           id,
			Title:        title,
			URL:          strings.TrimSpace(link),
			ThumbnailURL: strings.TrimSpace(raw.Group.Thumbnail.URL),
			Description:  strings.TrimSpace(description),
			Published:    strings.TrimSpace(published),
		}
		entry.EngineTags = mergeEngineTags(DetectEngineTags(entry.Title, entry.Description), extraTags)
		ensureEntryID(&entry)
		entries = append(entries, entry)
	}
	return entries, nil
}

func parseJSON(body []byte, extraTags string) ([]Entry, error) {
	var items []jsonFeedItem
	if body[0] == '[' {
		if err := json.Unmarshal(body, &items); err != nil {
			return nil, fmt.Errorf("JSON-фид: %w", err)
		}
	} else {
		var doc jsonFeedDocument
		if err := json.Unmarshal(body, &doc); err != nil {
			return nil, fmt.Errorf("JSON-фид: %w", err)
		}
		items = doc.Items
	}
	entries := make([]Entry, 0, len(items))
	for _, item := range items {
		title := strings.TrimSpace(item.Title)
		if title == "" {
			continue
		}
		itemURL := strings.TrimSpace(item.URL)
		if !isHTTPValue(itemURL) {
			itemURL = strings.TrimSpace(item.ExternalURL)
		}
		if !isHTTPValue(itemURL) {
			itemURL = ""
		}
		thumbnail := ""
		for _, candidate := range []string{item.ThumbnailURL, item.Image, item.BannerImage} {
			if isHTTPValue(candidate) {
				thumbnail = strings.TrimSpace(candidate)
				break
			}
		}
		if thumbnail == "" {
			for _, att := range item.Attachments {
				if strings.HasPrefix(strings.ToLower(strings.TrimSpace(att.MimeType)), "image/") && isHTTPValue(att.URL) {
					thumbnail = strings.TrimSpace(att.URL)
					break
				}
			}
		}
		description := firstNonEmpty(item.Description, item.Summary, item.ContentText, item.ContentHTML)
		published := firstNonEmpty(item.Published, item.DatePublished, item.DateModified)
		entry := Entry{
			ID:           strings.TrimSpace(item.ID),
			Title:        title,
			URL:          itemURL,
			ThumbnailURL: thumbnail,
			Description:  description,
			Published:    published,
		}
		if entry.ID == "" {
			entry.ID = entry.URL
		}
		entry.EngineTags = mergeEngineTags(DetectEngineTags(entry.Title, entry.Description, strings.Join(item.Tags, " ")), extraTags)
		ensureEntryID(&entry)
		entries = append(entries, entry)
	}
	return entries, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func isHTTPValue(raw string) bool {
	raw = strings.TrimSpace(raw)
	return strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://")
}

// LimitReaderBody reads a feed body up to maxBytes.
func LimitReaderBody(r io.Reader) ([]byte, error) {
	const maxBytes = 2 << 20
	body, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBytes {
		return nil, fmt.Errorf("фид больше %d байт", maxBytes)
	}
	return body, nil
}
