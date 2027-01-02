// Package vimeo implements the Vimeo Staff Picks metadata provider backed by
// the public RSS/Atom feed configured in the manifest (base_url). Vimeo's
// search API requires a token, so search filters the feed entries by query
// tokens. Card ids are "vimeo:<numeric id>". Streams are resolved separately
// by the vimeo balancer via the player config endpoint.
package vimeo

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/transport"
	"github.com/thodstein/omnicinema/backend/internal/videocards"
)

const (
	defaultID         = "vimeo"
	defaultShelfTitle = "Vimeo Staff Picks"
	category          = "clips"
	mediaType         = "clip"
	userAgent         = "OmniCinema/0.4 (https://github.com/thodstein/omnicinema)"
	maxBodyBytes      = 4 << 20
	homeLimit         = videocards.HomeLimit
)

var (
	reClipGUID      = regexp.MustCompile(`(?i)clip(\d{2,20})`)
	reVimeoLinkID   = regexp.MustCompile(`(?i)vimeo\.com/(?:channels/[^/?#]+/|video/|groups/[^/?#]+/videos/|showcase/[^/?#]+/video/)?(\d{2,20})(?:[/?#]|$)`)
	rePlayerVideoID = regexp.MustCompile(`(?i)/video/(\d{2,20})(?:[/?#]|$)`)
	reNumericID     = regexp.MustCompile(`^\d{2,20}$`)
)

// Options configures the Vimeo provider. base_url is the RSS/Atom feed URL
// (e.g. the Staff Picks channel feed) and player_base_url the player origin
// from the manifest entry.
type Options struct {
	ID                string
	BaseURL           string
	PlayerBaseURL     string
	Query             string
	ShelfTitle        string
	SourceURLTemplate string
	HTTPClient        *http.Client
}

// Provider is a catalog.Provider backed by a Vimeo RSS/Atom feed.
type Provider struct {
	id         string
	baseURL    string
	playerBase string
	shelfTitle string
	sourceTmpl string
	http       *http.Client
}

var (
	_ catalog.Provider     = (*Provider)(nil)
	_ catalog.HomeProvider = (*Provider)(nil)
)

// New creates the Vimeo feed provider.
func New(opts Options) *Provider {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = defaultID
	}
	shelfTitle := strings.TrimSpace(opts.ShelfTitle)
	if shelfTitle == "" {
		shelfTitle = defaultShelfTitle
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &Provider{
		id:         id,
		baseURL:    strings.TrimSpace(opts.BaseURL),
		playerBase: strings.TrimRight(strings.TrimSpace(opts.PlayerBaseURL), "/"),
		shelfTitle: shelfTitle,
		sourceTmpl: strings.TrimSpace(opts.SourceURLTemplate),
		http:       httpClient,
	}
}

// ID implements catalog.Provider.
func (p *Provider) ID() string { return p.id }

// PlayerBaseURL returns the manifest-configured player origin (used by the
// vimeo balancer/player integration).
func (p *Provider) PlayerBaseURL() string { return p.playerBase }

// Categories implements catalog.Provider. Vimeo Staff Picks is short films and
// clips, never a kids provider.
func (p *Provider) Categories() []string { return []string{category} }

// Search implements catalog.Provider by filtering feed entries on every query
// token (case-insensitive over title, overview and author).
func (p *Provider) Search(ctx context.Context, query string, limit int) ([]catalog.MediaCard, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("vimeo: пустой поисковый запрос")
	}
	if p.baseURL == "" {
		return nil, errors.New("vimeo: base_url не задан в манифесте")
	}
	limit = videocards.NormalizeLimit(limit)
	entries, err := p.fetchFeed(ctx)
	if err != nil {
		return nil, err
	}
	tokens := strings.Fields(strings.ToLower(query))
	return p.buildCards(entries, tokens, limit), nil
}

// Home implements catalog.HomeProvider returning the feed entries as shelves.
func (p *Provider) Home(ctx context.Context, categoryFilter string) ([]catalog.Shelf, error) {
	if categoryFilter != "" && categoryFilter != category {
		return []catalog.Shelf{}, nil
	}
	entries, err := p.fetchFeed(ctx)
	if err != nil {
		return nil, err
	}
	cards := p.buildCards(entries, nil, homeLimit)
	if categoryFilter != "" {
		cards = videocards.FilterByCategory(cards, categoryFilter)
	}
	return videocards.Shelves(p.id, p.shelfTitle, cards), nil
}

type feedEntry struct {
	Title        string
	Link         string
	Description  string
	GUID         string
	Published    string
	Author       string
	ThumbnailURL string
	PlayerURL    string
}

type mrssContent struct {
	Medium    string        `xml:"medium,attr"`
	Duration  string        `xml:"duration,attr"`
	URL       string        `xml:"url,attr"`
	Player    mrssPlayer    `xml:"player"`
	Thumbnail mrssThumbnail `xml:"thumbnail"`
	Credit    string        `xml:"credit"`
	Title     string        `xml:"title"`
}

type mrssPlayer struct {
	URL string `xml:"url,attr"`
}

type mrssThumbnail struct {
	URL    string `xml:"url,attr"`
	Width  string `xml:"width,attr"`
	Height string `xml:"height,attr"`
}

type rssDoc struct {
	Channel struct {
		Title string `xml:"title"`
		Items []struct {
			Title       string          `xml:"title"`
			Link        string          `xml:"link"`
			Description string          `xml:"description"`
			PubDate     string          `xml:"pubDate"`
			GUID        string          `xml:"guid"`
			Content     []mrssContent   `xml:"content"`
			Thumbnail   []mrssThumbnail `xml:"thumbnail"`
			Player      []mrssPlayer    `xml:"player"`
			Credits     []string        `xml:"credit"`
		} `xml:"item"`
	} `xml:"channel"`
}

type atomDoc struct {
	Entries []struct {
		Title     string          `xml:"title"`
		ID        string          `xml:"id"`
		Published string          `xml:"published"`
		Updated   string          `xml:"updated"`
		Summary   string          `xml:"summary"`
		Content   string          `xml:"content"`
		Links     []atomLink      `xml:"link"`
		Thumbnail []mrssThumbnail `xml:"thumbnail"`
		Player    []mrssPlayer    `xml:"player"`
		Author    struct {
			Name string `xml:"name"`
		} `xml:"author"`
	} `xml:"entry"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

func parseFeed(body []byte) ([]feedEntry, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, errors.New("vimeo: пустой ответ фида")
	}
	var rss rssDoc
	if err := xml.Unmarshal(body, &rss); err != nil {
		return nil, fmt.Errorf("vimeo: разбор фида: %w", err)
	}
	entries := make([]feedEntry, 0, len(rss.Channel.Items))
	for _, item := range rss.Channel.Items {
		entry := feedEntry{
			Title:       item.Title,
			Link:        strings.TrimSpace(item.Link),
			Description: item.Description,
			GUID:        strings.TrimSpace(item.GUID),
			Published:   item.PubDate,
		}
		for _, thumb := range item.Thumbnail {
			if entry.ThumbnailURL == "" {
				entry.ThumbnailURL = strings.TrimSpace(thumb.URL)
			}
		}
		for _, player := range item.Player {
			if entry.PlayerURL == "" {
				entry.PlayerURL = strings.TrimSpace(player.URL)
			}
		}
		for _, credit := range item.Credits {
			if entry.Author == "" {
				entry.Author = strings.TrimSpace(credit)
			}
		}
		for _, content := range item.Content {
			if entry.ThumbnailURL == "" {
				entry.ThumbnailURL = strings.TrimSpace(content.Thumbnail.URL)
			}
			if entry.PlayerURL == "" {
				entry.PlayerURL = strings.TrimSpace(content.Player.URL)
			}
			if entry.Author == "" {
				entry.Author = strings.TrimSpace(content.Credit)
			}
		}
		entries = append(entries, entry)
	}
	if len(entries) > 0 {
		return entries, nil
	}
	var atom atomDoc
	if err := xml.Unmarshal(body, &atom); err != nil {
		return nil, fmt.Errorf("vimeo: разбор фида: %w", err)
	}
	for _, item := range atom.Entries {
		entry := feedEntry{
			Title:       item.Title,
			Description: item.Summary,
			GUID:        strings.TrimSpace(item.ID),
			Published:   strings.TrimSpace(item.Published),
			Author:      strings.TrimSpace(item.Author.Name),
		}
		if entry.Description == "" {
			entry.Description = item.Content
		}
		if entry.Published == "" {
			entry.Published = strings.TrimSpace(item.Updated)
		}
		entry.Link = pickAtomLink(item.Links)
		for _, thumb := range item.Thumbnail {
			if entry.ThumbnailURL == "" {
				entry.ThumbnailURL = strings.TrimSpace(thumb.URL)
			}
		}
		for _, player := range item.Player {
			if entry.PlayerURL == "" {
				entry.PlayerURL = strings.TrimSpace(player.URL)
			}
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func pickAtomLink(links []atomLink) string {
	fallback := ""
	for _, link := range links {
		href := strings.TrimSpace(link.Href)
		if !videocards.IsHTTPURL(href) {
			continue
		}
		rel := strings.ToLower(strings.TrimSpace(link.Rel))
		if rel == "" || rel == "alternate" {
			return href
		}
		if fallback == "" {
			fallback = href
		}
	}
	return fallback
}

func (p *Provider) fetchFeed(ctx context.Context) ([]feedEntry, error) {
	if p.baseURL == "" {
		return nil, errors.New("vimeo: base_url не задан в манифесте")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL, nil)
	if err != nil {
		return nil, errors.New("vimeo: некорректный запрос фида")
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml;q=0.9, text/xml;q=0.8, */*;q=0.5")
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("vimeo: фид недоступен: %w", transport.SafeNetworkError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("vimeo: фид HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("vimeo: чтение фида: %w", err)
	}
	if len(body) > maxBodyBytes {
		return nil, errors.New("vimeo: ответ слишком большой")
	}
	return parseFeed(body)
}

func (p *Provider) buildCards(entries []feedEntry, tokens []string, limit int) []catalog.MediaCard {
	cards := make([]catalog.MediaCard, 0, limit)
	seen := make(map[string]bool, limit)
	for _, entry := range entries {
		if len(cards) >= limit {
			break
		}
		id := extractID(entry)
		if id == "" {
			continue
		}
		title := videocards.CleanTitle(entry.Title)
		if title == "" {
			continue
		}
		overview := videocards.CleanOverview(entry.Description)
		if len(tokens) > 0 {
			haystack := strings.ToLower(title + " " + overview + " " + entry.Author + " " + entry.GUID)
			if !matchesAllTokens(haystack, tokens) {
				continue
			}
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		card := p.toCard(id, title, overview, entry)
		cards = append(cards, card)
	}
	return cards
}

func matchesAllTokens(haystack string, tokens []string) bool {
	for _, token := range tokens {
		if token == "" {
			continue
		}
		if !strings.Contains(haystack, token) {
			return false
		}
	}
	return true
}

func (p *Provider) toCard(id, title, overview string, entry feedEntry) catalog.MediaCard {
	poster := strings.TrimSpace(entry.ThumbnailURL)
	if !videocards.IsHTTPURL(poster) {
		poster = ""
	}
	sourceURL := ""
	if p.sourceTmpl != "" {
		candidate := videocards.RenderTemplate(p.sourceTmpl, map[string]string{"video_id": id})
		if videocards.IsHTTPURL(candidate) {
			sourceURL = candidate
		}
	}
	if sourceURL == "" && videocards.IsHTTPURL(entry.Link) {
		sourceURL = strings.TrimSpace(entry.Link)
	}
	if sourceURL == "" {
		if origin := originOf(p.baseURL); origin != "" {
			sourceURL = origin + "/" + id
		} else if p.playerBase != "" {
			sourceURL = p.playerBase + "/video/" + id
		}
	}
	return catalog.MediaCard{
		ID:        "vimeo:" + id,
		MediaType: mediaType,
		Category:  category,
		Title:     title,
		Year:      parseFeedYear(entry.Published),
		PosterURL: poster,
		Overview:  overview,
		SourceURL: sourceURL,
	}
}

func extractID(entry feedEntry) string {
	if match := reClipGUID.FindStringSubmatch(entry.GUID); len(match) == 2 && reNumericID.MatchString(match[1]) {
		return match[1]
	}
	if match := reVimeoLinkID.FindStringSubmatch(entry.Link); len(match) == 2 && reNumericID.MatchString(match[1]) {
		return match[1]
	}
	if match := reVimeoLinkID.FindStringSubmatch(entry.GUID); len(match) == 2 && reNumericID.MatchString(match[1]) {
		return match[1]
	}
	if match := rePlayerVideoID.FindStringSubmatch(entry.PlayerURL); len(match) == 2 && reNumericID.MatchString(match[1]) {
		return match[1]
	}
	trimmedGUID := strings.TrimSpace(entry.GUID)
	if reNumericID.MatchString(trimmedGUID) {
		return trimmedGUID
	}
	return ""
}

func parseFeedYear(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	for _, layout := range []string{
		time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822, time.RFC3339,
		"Mon, 2 Jan 2006 15:04:05 -0700",
	} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.Year()
		}
	}
	return videocards.ExtractYear(raw)
}

func originOf(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host
}
